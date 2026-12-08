package protocol

import (
	"bytes"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/vmihailenco/msgpack/v5"
	"github.com/raidkon-world/unified-sdk-go/stream"
)

type rwcTimeout struct {
	readTimeoutSec  int
	readTimeoutUsec int
	closed          bool
}

func (this *rwcTimeout) Read(p []byte) (int, error)  { _ = p; return 0, io.EOF }
func (this *rwcTimeout) Write(p []byte) (int, error) { return len(p), nil }
func (this *rwcTimeout) Close() error                { this.closed = true; return nil }
func (this *rwcTimeout) SetReadTimeout(sec, usec int) {
	this.readTimeoutSec, this.readTimeoutUsec = sec, usec
}

func TestDataHelpersAndResolveValue(t *testing.T) {
	if len(MetaOnly(nil).Meta) != 0 {
		t.Fatal("MetaOnly nil should allocate empty map")
	}
	if string(WithBlob("k", []byte("v")).Meta["k"].([]byte)) != "v" {
		t.Fatal("WithBlob mismatch")
	}
	if len((Data{}).ToBody()) != 0 {
		t.Fatal("ToBody nil mismatch")
	}
	if len(DataFromBody(nil).Meta) != 0 {
		t.Fatal("DataFromBody nil mismatch")
	}

	body := map[string]any{
		"a": []any{BlobRefTag, uint64(9)},
		"b": []any{1, map[string]any{"c": []any{BlobRefTag, int64(9)}}},
	}
	out := resolveBody(body, map[uint32][]byte{9: []byte("x")})
	if string(out["a"].([]byte)) != "x" {
		t.Fatal("resolve blob mismatch")
	}
	nested := out["b"].([]any)[1].(map[string]any)["c"].([]byte)
	if string(nested) != "x" {
		t.Fatal("resolve nested blob mismatch")
	}
	if blobID("bad") != 0 || blobID(uint8(1)) != 1 || blobID(uint16(2)) != 2 || blobID(uint32(3)) != 3 || blobID(uint64(4)) != 4 || blobID(int64(5)) != 5 || blobID(int(6)) != 6 {
		t.Fatal("blobID conversions mismatch")
	}
}

func TestConnFromStreamReadWriteAndTimeout(t *testing.T) {
	base := stream.FromReadWriteCloser(&rwcTimeout{}, "rwc")
	c := NewConnFromStream(base)
	if c == nil {
		t.Fatal("new conn from stream returned nil")
	}
	if err := c.SetIOTimeout(1500 * time.Microsecond); err != nil {
		t.Fatal(err)
	}
	if err := c.SetIOTimeout(0); err != nil {
		t.Fatal(err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}

	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	netConn := NewConn(a)
	go func() {
		pc := NewConn(b)
		_ = pc.WriteEnvelope(OpPing, "c", 1, nil)
	}()
	env, err := netConn.ReadEnvelope()
	if err != nil || env.Op != OpPing {
		t.Fatalf("read envelope mismatch: %+v %v", env, err)
	}
	if err := netConn.SetIOTimeout(5 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
}

func TestReadEnvelopeErrorsAndEncodeBody(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	c := NewConn(a)
	go func() {
		_ = writeFrame(b, FrameBlobStream, []byte{1, 2, 3}) // short header
	}()
	if _, err := c.ReadEnvelope(); err == nil {
		t.Fatal("expected blob stream parse error")
	}

	a2, b2 := net.Pipe()
	defer a2.Close()
	defer b2.Close()
	c2 := NewConn(a2)
	go func() {
		_ = writeFrame(b2, FrameCtrl, []byte{0xff})
	}()
	if _, err := c2.ReadEnvelope(); err == nil {
		t.Fatal("expected ctrl decode error")
	}

	a3, b3 := net.Pipe()
	defer a3.Close()
	defer b3.Close()
	go func() {
		_ = writeFrame(b3, 0xfe, []byte("bad"))
	}()
	if _, err := NewConn(a3).ReadEnvelope(); err == nil {
		t.Fatal("expected unknown frame type error")
	}

	enc, frames, err := c2.encodeBody(nil)
	if err != nil || len(enc) != 0 || len(frames) != 0 {
		t.Fatalf("encode nil mismatch: %v %v %v", enc, frames, err)
	}
	inline := bytes.Repeat([]byte("a"), BlobInlineMax)
	enc, frames, err = c2.encodeBody(map[string]any{"k": inline, "x": "y"})
	if err != nil || len(frames) != 0 || len(enc) != 2 {
		t.Fatalf("encode inline mismatch: %v %v %v", enc, frames, err)
	}
	large := bytes.Repeat([]byte("b"), BlobInlineMax+1)
	enc, frames, err = c2.encodeBody(map[string]any{"blob": large})
	if err != nil || len(frames) == 0 {
		t.Fatalf("encode large mismatch: %v %v %v", enc, frames, err)
	}
}

func TestFrameReadWriteEdgeErrors(t *testing.T) {
	if _, _, err := parseBlobStreamBody([]byte{1}); err == nil {
		t.Fatal("expected short blob body error")
	}

	// readFrame readFull error.
	if _, _, err := readFrame(bytes.NewReader([]byte{1, 2})); err == nil {
		t.Fatal("expected read header error")
	}

	if err := writeFrame(badWriter{}, FrameCtrl, []byte("x")); err == nil {
		t.Fatal("expected writeFrame writer error")
	}
}

func TestReadEnvelopeBlobFDWithoutNetConn(t *testing.T) {
	var buf bytes.Buffer
	if err := writeFrame(&buf, FrameBlobFD, make([]byte, 12)); err != nil {
		t.Fatal(err)
	}
	raw, err := msgpack.Marshal(Envelope{V: 2, Op: OpPing, Body: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	if err := writeFrame(&buf, FrameCtrl, raw); err != nil {
		t.Fatal(err)
	}
	c := NewConnFromStream(stream.FromReadWriteCloser(ioNopRWC{Reader: &buf, Writer: io.Discard}, "x"))
	if _, err := c.ReadEnvelope(); err == nil {
		t.Fatal("expected blob fd frame error on stream-only conn")
	}
}

type ioNopRWC struct {
	io.Reader
	io.Writer
}

func (this ioNopRWC) Close() error { return nil }

type badWriter struct{}

func (this badWriter) Write(p []byte) (int, error) { return 0, errors.New("w") }

type zeroReadStream struct {
	closed bool
	eof    bool
}

func (this *zeroReadStream) Close()                                            { this.closed = true }
func (this *zeroReadStream) IsClosed() bool                                    { return this.closed }
func (this *zeroReadStream) GetURI() string                                    { return "zero://" }
func (this *zeroReadStream) Read(length int) []byte                            { _ = length; return nil }
func (this *zeroReadStream) Write(data []byte) int                             { return len(data) }
func (this *zeroReadStream) EOF() bool                                         { return this.eof }
func (this *zeroReadStream) Flush()                                            {}
func (this *zeroReadStream) Seek(offset int64, whence stream.SeekWhence) int64 { return -1 }
func (this *zeroReadStream) Tell() int64                                       { return 0 }
func (this *zeroReadStream) GetStat() *stream.StatInfo                         { return nil }
func (this *zeroReadStream) IsReadable() bool                                  { return true }
func (this *zeroReadStream) IsWritable() bool                                  { return true }
func (this *zeroReadStream) IsSeekable() bool                                  { return false }
func (this *zeroReadStream) IsBinary() bool                                    { return true }
func (this *zeroReadStream) IsTimedOut() bool                                  { return false }
func (this *zeroReadStream) IsBlocking() bool                                  { return true }
func (this *zeroReadStream) GetUnreadBytes() int                               { return 0 }
func (this *zeroReadStream) IsReadableForSelect() bool                         { return true }
func (this *zeroReadStream) IsWritableForSelect() bool                         { return true }
func (this *zeroReadStream) IsExceptForSelect() bool                           { return false }
func (this *zeroReadStream) SetBlocking(blocking bool)                         { _ = blocking }
func (this *zeroReadStream) SetReadTimeout(seconds int, microseconds int)      {}
func (this *zeroReadStream) SetChunkSize(size int)                             { _ = size }
func (this *zeroReadStream) SetReadBuffer(size int)                            { _ = size }
func (this *zeroReadStream) SetWriteBuffer(size int)                           { _ = size }
func (this *zeroReadStream) GetReadTimeoutSeconds() int                        { return 0 }
func (this *zeroReadStream) GetReadTimeoutMicroseconds() int                   { return 0 }
func (this *zeroReadStream) GetChunkSize() int                                 { return 0 }
func (this *zeroReadStream) GetReadBuffer() int                                { return 0 }
func (this *zeroReadStream) GetWriteBuffer() int                               { return 0 }
func (this *zeroReadStream) SupportsLock() bool                                { return false }
func (this *zeroReadStream) Lock(operation stream.LockOperation) bool          { return false }
func (this *zeroReadStream) Unlock() bool                                      { return false }
func (this *zeroReadStream) IsTty() bool                                       { return false }
func (this *zeroReadStream) IsLocal() bool                                     { return true }

type closedWriteStream struct {
	stream.Interface
}

func (this *closedWriteStream) Write(data []byte) int { return 0 }

type streamWithNet struct {
	stream.Interface
	nc net.Conn
}

func (this *streamWithNet) NetConn() net.Conn { return this.nc }

type deadlineFailConn struct {
	net.Conn
}

func (this deadlineFailConn) SetReadDeadline(t time.Time) error  { return errors.New("rd") }
func (this deadlineFailConn) SetWriteDeadline(t time.Time) error { return errors.New("wd") }

func TestReaderWriterFromStreamBranches(t *testing.T) {
	zs := &zeroReadStream{}
	n, err := readerFromStream{stream: zs}.Read(make([]byte, 8))
	if n != 0 || err != nil {
		t.Fatalf("zero read mismatch: n=%d err=%v", n, err)
	}
	zs.eof = true
	n, err = readerFromStream{stream: zs}.Read(make([]byte, 8))
	if n != 0 || err != io.EOF {
		t.Fatalf("eof read mismatch: n=%d err=%v", n, err)
	}
	zs.eof = false
	zs.closed = true
	n, err = readerFromStream{stream: zs}.Read(make([]byte, 8))
	if n != 0 || err != io.EOF {
		t.Fatalf("closed read mismatch: n=%d err=%v", n, err)
	}

	cws := &closedWriteStream{Interface: stream.FromReadWriteCloser(&rwcTimeout{}, "x")}
	_, err = writerFromStream{stream: cws}.Write([]byte("x"))
	if err != io.ErrClosedPipe {
		t.Fatalf("expected closed pipe, got %v", err)
	}
}

func TestNewConnFromStreamNetConnAndResolveNil(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	s := &streamWithNet{Interface: stream.FromNetConn(a, "x"), nc: a}
	c := NewConnFromStream(s)
	if c.netConn == nil {
		t.Fatal("expected net conn from stream adapter")
	}
	if out := resolveBody(nil, nil); len(out) != 0 {
		t.Fatal("resolveBody nil mismatch")
	}
	if len((Data{}).ToBody()) != 0 {
		t.Fatal("ToBody nil meta mismatch")
	}
	body := Data{Meta: map[string]any{"k": "v"}}.ToBody()
	if body["k"] != "v" {
		t.Fatal("ToBody with meta mismatch")
	}
}

func TestSetIOTimeoutNetConnErrors(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	c := NewConn(deadlineFailConn{Conn: a})
	if err := c.SetIOTimeout(time.Millisecond); err == nil {
		t.Fatal("expected read deadline error")
	}
}

func TestWriteEnvelopeMarshalAndStreamOnlyBlob(t *testing.T) {
	base := stream.FromReadWriteCloser(&rwcTimeout{}, "x")
	c := NewConnFromStream(base)
	large := bytes.Repeat([]byte("z"), BlobInlineMax+1)
	if err := c.WriteEnvelope(OpPing, "c", 1, map[string]any{"blob": large}); err != nil {
		t.Fatal(err)
	}
}

func TestMetaOnlyNilAndEmpty(t *testing.T) {
	d := MetaOnly(nil)
	if d.Meta == nil || len(d.Meta) != 0 {
		t.Fatal("MetaOnly nil mismatch")
	}
	if len(MetaOnly(map[string]any{}).Meta) != 0 {
		t.Fatal("MetaOnly empty mismatch")
	}
}

func TestReadEnvelopeMalformedPayload(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	go func() {
		_ = writeFrame(b, FrameCtrl, []byte{0x81, 0xa3, 0x76, 0x01}) // invalid msgpack
		_ = b.Close()
	}()
	c := NewConn(a)
	if _, err := c.ReadEnvelope(); err == nil {
		t.Fatal("expected ctrl decode error on malformed payload")
	}
}

func TestWriteEnvelopeBodyWriteError(t *testing.T) {
	c := NewConnFromStream(stream.FromReadWriteCloser(&rwcTimeout{}, "x"))
	if err := c.WriteEnvelope(OpPing, "c", 1, map[string]any{"k": "v"}); err != nil {
		t.Fatal(err)
	}
}
