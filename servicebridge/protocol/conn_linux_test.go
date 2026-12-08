//go:build linux

package protocol

import (
	"bytes"
	"io"
	"net"
	"path/filepath"
	"testing"

	"github.com/raidkon-world/unified-sdk-go/stream"
)

// ReadEnvelope cannot receive SCM_RIGHTS; test low-level BLOB_FD send/recv.
func TestWriteReadBlobFDFrameLinux(t *testing.T) {
	dir := t.TempDir()
	sock := filepath.Join(dir, "blobfd.sock")

	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	large := bytes.Repeat([]byte{0xcd}, BlobInlineMax+128)
	errCh := make(chan error, 1)
	dataCh := make(chan []byte, 1)

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			errCh <- err
			return
		}
		defer conn.Close()
		uconn, ok := conn.(*net.UnixConn)
		if !ok {
			errCh <- net.InvalidAddrError("expected unix conn")
			return
		}
		_, data, err := readBlobFDFrame(uconn)
		if err != nil {
			errCh <- err
			return
		}
		dataCh <- data
		errCh <- nil
	}()

	client, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	frames := buildBlobFrames(NewConn(client), 1, large)
	if len(frames) != 1 || frames[0].fd < 0 {
		t.Fatalf("expected single memfd frame, got %+v", frames)
	}
	if err := writeBlobFrame(client, frames[0]); err != nil {
		t.Fatal(err)
	}
	if err := <-errCh; err != nil {
		t.Fatal(err)
	}
	got := <-dataCh
	if !bytes.Equal(got, large) {
		t.Fatalf("payload mismatch: %d vs %d", len(got), len(large))
	}
}

func TestBuildBlobFramesBranchesLinux(t *testing.T) {
	large := bytes.Repeat([]byte{0xab}, BlobInlineMax+1)
	if frames := buildBlobFrames(nil, 1, large); len(frames) != 1 || frames[0].typ != FrameBlobStream {
		t.Fatalf("nil conn should use blob stream: %+v", frames)
	}
	if frames := buildBlobFrames(NewConnFromStream(stream.FromReadWriteCloser(ioNopRWC{Reader: bytes.NewReader(nil), Writer: io.Discard}, "x")), 2, large); len(frames) != 1 || frames[0].typ != FrameBlobStream {
		t.Fatalf("stream-only conn should use blob stream: %+v", frames)
	}
}

func TestWriteBlobFrameStreamAndFallbackLinux(t *testing.T) {
	large := bytes.Repeat([]byte{0xef}, BlobInlineMax+64)
	frames := buildBlobFrames(NewConnFromStream(stream.FromReadWriteCloser(ioNopRWC{Reader: bytes.NewReader(nil), Writer: io.Discard}, "x")), 3, large)
	if len(frames) != 1 {
		t.Fatal("expected one frame")
	}

	streamFrame := blobFrame{typ: FrameBlobStream, body: buildBlobStreamFrame(4, []byte("x")).body, fd: -1}
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	readDone := make(chan error, 1)
	go func() {
		_, _, err := readFrame(b)
		readDone <- err
	}()
	if err := writeBlobFrame(a, streamFrame); err != nil {
		t.Fatal(err)
	}
	if err := <-readDone; err != nil {
		t.Fatal(err)
	}

	pipeA, pipeB := net.Pipe()
	defer pipeA.Close()
	defer pipeB.Close()
	memfdFrames := buildBlobFrames(NewConn(pipeA), 5, large)
	if len(memfdFrames) != 1 || memfdFrames[0].fd < 0 {
		t.Fatalf("expected memfd frame over net pipe, got %+v", memfdFrames)
	}
	fallbackDone := make(chan error, 1)
	go func() {
		_, _, err := readFrame(pipeA)
		fallbackDone <- err
	}()
	if err := writeBlobFrame(pipeB, memfdFrames[0]); err != nil {
		t.Fatal(err)
	}
	if err := <-fallbackDone; err != nil {
		t.Fatal(err)
	}
}

func TestConnLargeBlobFDRoundtripLinux(t *testing.T) {
	dir := t.TempDir()
	sock := filepath.Join(dir, "blob-round.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	large := bytes.Repeat([]byte{0xbe}, BlobInlineMax+64)
	errCh := make(chan error, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			errCh <- err
			return
		}
		defer conn.Close()
		c := NewConn(conn)
		env, err := c.ReadEnvelope()
		if err != nil {
			errCh <- err
			return
		}
		got, ok := env.Body["payload"].([]byte)
		if !ok || !bytes.Equal(got, large) {
			errCh <- bytes.ErrTooLarge
			return
		}
		errCh <- nil
	}()

	client, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	c := NewConn(client)
	if err := c.WriteEnvelope(OpCallResolve, "c1", 1, map[string]any{"payload": large}); err != nil {
		t.Fatal(err)
	}
	if err := <-errCh; err != nil {
		t.Fatal(err)
	}
}

func TestReadBlobFDFrameInvalidLinux(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	if _, _, err := readBlobFDFrame(a); err == nil {
		t.Fatal("expected error on non-unix conn")
	}
}
