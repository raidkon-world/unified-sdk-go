package protocol

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vmihailenco/msgpack/v5"
	"github.com/raidkon-world/unified-sdk-go/stream"
)

// Conn wraps a Unix stream with framed CTRL/BLOB messages.
// Reads must happen from a single goroutine; writes are serialized.
type Conn struct {
	raw     stream.Interface
	netConn net.Conn
	writeMu sync.Mutex
	nextID  uint32
}

type readerFromStream struct{ stream stream.Interface }
type writerFromStream struct{ stream stream.Interface }

func (this readerFromStream) Read(p []byte) (int, error) {
	b := this.stream.Read(len(p))
	if len(b) == 0 {
		if this.stream.EOF() || this.stream.IsClosed() {
			return 0, io.EOF
		}
		return 0, nil
	}
	copy(p, b)
	return len(b), nil
}

func (this writerFromStream) Write(p []byte) (int, error) {
	n := this.stream.Write(p)
	if n == 0 && len(p) > 0 {
		return 0, io.ErrClosedPipe
	}
	return n, nil
}

// NewConn wraps a net.Conn.
func NewConn(c net.Conn) *Conn {
	return &Conn{
		raw:     stream.FromNetConn(c, c.RemoteAddr().String()),
		netConn: c,
	}
}

func NewConnFromStream(s stream.Interface) *Conn {
	c := &Conn{raw: s}
	if n, ok := s.(interface{ NetConn() net.Conn }); ok {
		c.netConn = n.NetConn()
	}
	return c
}

func (this *Conn) Close() error {
	this.raw.Close()
	return nil
}

func readFull(r io.Reader, buf []byte) error {
	_, err := io.ReadFull(r, buf)
	return err
}

// ReadEnvelope reads blob frames then one CTRL envelope and resolves @blob refs in body.
func (this *Conn) ReadEnvelope() (Envelope, error) {
	return this.readEnvelopeLocked()
}

func (this *Conn) readEnvelopeLocked() (Envelope, error) {
	pending := make(map[uint32][]byte)

	for {
		if this.netConn != nil {
			if id, data, ok, err := tryReadBlobFDFrame(this.netConn); ok {
				if err != nil {
					return Envelope{}, fmt.Errorf("blob fd: %w", err)
				}
				pending[id] = data
				continue
			} else if err != nil {
				return Envelope{}, err
			}
		}

		ft, body, err := readFrame(readerFromStream{stream: this.raw})
		if err != nil {
			return Envelope{}, err
		}
		switch ft {
		case FrameBlobStream:
			id, data, err := parseBlobStreamBody(body)
			if err != nil {
				return Envelope{}, err
			}
			pending[id] = data
		case FrameBlobFD:
			return Envelope{}, fmt.Errorf("blob fd frame requires unix socket SCM_RIGHTS path")
		case FrameCtrl:
			var env Envelope
			if err := msgpack.Unmarshal(body, &env); err != nil {
				return Envelope{}, fmt.Errorf("ctrl decode: %w", err)
			}
			env.Body = resolveBody(env.Body, pending)
			return env, nil
		default:
			return Envelope{}, fmt.Errorf("unknown frame type 0x%02x", ft)
		}
	}
}

// WriteEnvelope sends blobs then CTRL for body.
func (this *Conn) WriteEnvelope(op, connID string, req uint64, body map[string]any) error {
	this.writeMu.Lock()
	defer this.writeMu.Unlock()

	encoded, frames, err := this.encodeBody(body)
	if err != nil {
		return err
	}
	for _, bf := range frames {
		if this.netConn == nil {
			if bf.typ != FrameBlobStream {
				continue
			}
			if err := writeFrame(writerFromStream{stream: this.raw}, bf.typ, bf.body); err != nil {
				return err
			}
			continue
		}
		if err := writeBlobFrame(this.netConn, bf); err != nil {
			return err
		}
	}
	env := Envelope{V: 2, Op: op, Conn: connID, Req: req, Body: encoded}
	raw, err := msgpack.Marshal(env)
	if err != nil {
		return err
	}
	return writeFrame(writerFromStream{stream: this.raw}, FrameCtrl, raw)
}

// SetIOTimeout sets read/write deadlines on the underlying connection.
func (this *Conn) SetIOTimeout(d time.Duration) error {
	var t time.Time
	if d > 0 {
		t = time.Now().Add(d)
	}
	if this.netConn != nil {
		if err := this.netConn.SetReadDeadline(t); err != nil {
			return err
		}
		return this.netConn.SetWriteDeadline(t)
	}
	sec := int(d / time.Second)
	usec := int((d % time.Second) / time.Microsecond)
	this.raw.SetReadTimeout(sec, usec)
	return nil
}

func (this *Conn) encodeBody(meta map[string]any) (map[string]any, []blobFrame, error) {
	if meta == nil {
		return map[string]any{}, nil, nil
	}
	out := make(map[string]any, len(meta))
	var frames []blobFrame

	for k, v := range meta {
		b, ok := v.([]byte)
		if !ok {
			out[k] = v
			continue
		}
		if len(b) <= BlobInlineMax {
			out[k] = b
			continue
		}
		id := atomic.AddUint32(&this.nextID, 1)
		bfs := buildBlobFrames(this, id, b)
		frames = append(frames, bfs...)
		out[k] = []any{BlobRefTag, id}
	}
	return out, frames, nil
}

func resolveBody(body map[string]any, blobs map[uint32][]byte) map[string]any {
	if body == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(body))
	for k, v := range body {
		out[k] = resolveValue(v, blobs)
	}
	return out
}

func resolveValue(v any, blobs map[uint32][]byte) any {
	switch t := v.(type) {
	case []any:
		if len(t) == 2 {
			if tag, ok := t[0].(string); ok && tag == BlobRefTag {
				id := blobID(t[1])
				if b, ok := blobs[id]; ok {
					return b
				}
			}
		}
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = resolveValue(x, blobs)
		}
		return out
	case map[string]any:
		return resolveBody(t, blobs)
	default:
		return v
	}
}

func blobID(v any) uint32 {
	switch id := v.(type) {
	case uint8:
		return uint32(id)
	case uint16:
		return uint32(id)
	case uint32:
		return id
	case uint64:
		return uint32(id)
	case int64:
		return uint32(id)
	case int:
		return uint32(id)
	default:
		return 0
	}
}

func readFrame(r io.Reader) (byte, []byte, error) {
	hdr := make([]byte, 5)
	if err := readFull(r, hdr); err != nil {
		return 0, nil, err
	}
	ft := hdr[0]
	ln := binary.LittleEndian.Uint32(hdr[1:5])
	if ln > 512*1024*1024 {
		return 0, nil, fmt.Errorf("frame too large: %d", ln)
	}
	body := make([]byte, ln)
	if err := readFull(r, body); err != nil {
		return 0, nil, err
	}
	return ft, body, nil
}

func writeFrame(w io.Writer, ft byte, body []byte) error {
	hdr := make([]byte, 5)
	hdr[0] = ft
	binary.LittleEndian.PutUint32(hdr[1:5], uint32(len(body)))
	if _, err := w.Write(hdr); err != nil {
		return err
	}
	if len(body) == 0 {
		return nil
	}
	_, err := w.Write(body)
	return err
}

func buildBlobStreamFrame(id uint32, data []byte) blobFrame {
	body := make([]byte, 12+len(data))
	binary.LittleEndian.PutUint32(body[0:4], id)
	binary.LittleEndian.PutUint64(body[4:12], uint64(len(data)))
	copy(body[12:], data)
	return blobFrame{typ: FrameBlobStream, body: body}
}

func parseBlobStreamBody(body []byte) (uint32, []byte, error) {
	if len(body) < 12 {
		return 0, nil, fmt.Errorf("blob stream header short")
	}
	id := binary.LittleEndian.Uint32(body[0:4])
	sz := binary.LittleEndian.Uint64(body[4:12])
	if uint64(len(body)-12) != sz {
		return 0, nil, fmt.Errorf("blob stream size mismatch")
	}
	data := make([]byte, sz)
	copy(data, body[12:])
	return id, data, nil
}
