//go:build linux

package protocol

import (
	"encoding/binary"
	"net"
	"syscall"

	"golang.org/x/sys/unix"
)

type blobFrame struct {
	typ  byte
	body []byte
	fd   int // >=0 → send with SCM_RIGHTS (BLOB_FD)
}

func buildBlobFrames(c *Conn, id uint32, data []byte) []blobFrame {
	if len(data) <= BlobInlineMax {
		return nil
	}
	if c == nil || c.netConn == nil {
		return []blobFrame{buildBlobStreamFrame(id, data)}
	}
	fd, err := unix.MemfdCreate("st-blob", 0)
	if err != nil {
		return []blobFrame{buildBlobStreamFrame(id, data)}
	}
	if _, err := unix.Write(fd, data); err != nil {
		_ = unix.Close(fd)
		return []blobFrame{buildBlobStreamFrame(id, data)}
	}
	body := make([]byte, 12)
	binary.LittleEndian.PutUint32(body[0:4], id)
	binary.LittleEndian.PutUint64(body[4:12], uint64(len(data)))
	return []blobFrame{{typ: FrameBlobFD, body: body, fd: fd}}
}

func writeBlobFrame(w net.Conn, bf blobFrame) error {
	if bf.fd < 0 {
		return writeFrame(w, bf.typ, bf.body)
	}
	memfd := bf.fd
	defer func() { _ = unix.Close(memfd) }()

	raw := make([]byte, 17)
	raw[0] = bf.typ
	binary.LittleEndian.PutUint32(raw[1:5], uint32(len(bf.body)))
	copy(raw[5:], bf.body)

	uconn, ok := w.(*net.UnixConn)
	if !ok {
		return streamFallback(w, bf.body, memfd)
	}
	file, err := uconn.File()
	if err != nil {
		return streamFallback(w, bf.body, memfd)
	}
	defer file.Close()
	sock := int(file.Fd())

	control := unix.UnixRights(memfd)
	if err := unix.Sendmsg(sock, raw, control, nil, 0); err != nil {
		return streamFallback(w, bf.body, memfd)
	}
	return nil
}

func streamFallback(w net.Conn, hdr []byte, memfd int) error {
	id := binary.LittleEndian.Uint32(hdr[0:4])
	sz := binary.LittleEndian.Uint64(hdr[4:12])
	if _, err := unix.Seek(memfd, 0, 0); err != nil {
		return err
	}
	data := make([]byte, sz)
	var got int
	for got < len(data) {
		n, err := unix.Read(memfd, data[got:])
		if err != nil {
			return err
		}
		got += n
	}
	if uint64(len(data)) != sz {
		return syscall.EIO
	}
	return writeFrame(w, FrameBlobStream, buildBlobStreamFrame(id, data).body)
}

func readBlobFDFrame(r net.Conn) (uint32, []byte, error) {
	uconn, ok := r.(*net.UnixConn)
	if !ok {
		return 0, nil, syscall.ENOTSUP
	}
	file, err := uconn.File()
	if err != nil {
		return 0, nil, err
	}
	defer file.Close()
	sock := int(file.Fd())

	buf := make([]byte, 17)
	oob := make([]byte, unix.CmsgSpace(4))
	n, oobn, _, _, err := unix.Recvmsg(sock, buf, oob, 0)
	if err != nil {
		return 0, nil, err
	}
	if n < 17 || buf[0] != FrameBlobFD {
		return 0, nil, syscall.EIO
	}
	body := buf[5:17]
	id := binary.LittleEndian.Uint32(body[0:4])
	sz := binary.LittleEndian.Uint64(body[4:12])

	var memfd int = -1
	msgs, err := unix.ParseSocketControlMessage(oob[:oobn])
	if err != nil {
		return 0, nil, err
	}
	for _, m := range msgs {
		fds, err := unix.ParseUnixRights(&m)
		if err == nil && len(fds) > 0 {
			memfd = fds[0]
			break
		}
	}
	if memfd < 0 {
		return 0, nil, syscall.EBADF
	}
	defer unix.Close(memfd)
	data, err := unix.Mmap(memfd, 0, int(sz), unix.PROT_READ, unix.MAP_PRIVATE)
	if err != nil {
		return 0, nil, err
	}
	defer unix.Munmap(data)
	out := make([]byte, sz)
	copy(out, data)
	return id, out, nil
}

// tryReadBlobFDFrame peeks for BLOB_FD and consumes SCM_RIGHTS frame when present.
func tryReadBlobFDFrame(r net.Conn) (uint32, []byte, bool, error) {
	uconn, ok := r.(*net.UnixConn)
	if !ok {
		return 0, nil, false, nil
	}
	file, err := uconn.File()
	if err != nil {
		return 0, nil, false, nil
	}
	defer file.Close()
	sock := int(file.Fd())

	one := make([]byte, 1)
	_, _, _, _, err = unix.Recvmsg(sock, one, nil, unix.MSG_PEEK)
	if err != nil {
		return 0, nil, false, err
	}
	if one[0] != FrameBlobFD {
		return 0, nil, false, nil
	}
	id, data, err := readBlobFDFrame(uconn)
	return id, data, true, err
}
