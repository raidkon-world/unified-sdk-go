package stream

import (
	"errors"
	"io"
	"net"
	"path/filepath"
	"testing"
	"time"
)

type timeoutErr struct{}

func (this timeoutErr) Error() string   { return "timeout" }
func (this timeoutErr) Timeout() bool   { return true }
func (this timeoutErr) Temporary() bool { return true }

type fakeRWC struct {
	readChunks   [][]byte
	readErr      error
	readErrAtEnd bool
	writeErr     error
	written      []byte
	closed       bool

	readDeadline  time.Time
	writeDeadline time.Time
}

func (this *fakeRWC) Read(p []byte) (int, error) {
	if len(this.readChunks) == 0 {
		if this.readErr != nil {
			return 0, this.readErr
		}
		return 0, io.EOF
	}
	ch := this.readChunks[0]
	this.readChunks = this.readChunks[1:]
	n := copy(p, ch)
	if len(this.readChunks) == 0 && this.readErrAtEnd {
		return n, this.readErr
	}
	return n, nil
}

func (this *fakeRWC) Write(p []byte) (int, error) {
	if this.writeErr != nil {
		return 0, this.writeErr
	}
	this.written = append(this.written, p...)
	return len(p), nil
}

func (this *fakeRWC) Close() error {
	this.closed = true
	return nil
}

func (this *fakeRWC) SetReadDeadline(t time.Time) error {
	this.readDeadline = t
	return nil
}

func (this *fakeRWC) SetWriteDeadline(t time.Time) error {
	this.writeDeadline = t
	return nil
}

type fakeSocketStream struct {
	Interface
	meta    map[string]any
	enabled bool
}

func (this *fakeSocketStream) GetCryptoMeta() map[string]any { return this.meta }
func (this *fakeSocketStream) IsCryptoEnabled() bool         { return this.enabled }
func (this *fakeSocketStream) EnableCrypto(enable bool, method CryptoMethod) bool {
	_ = method
	this.enabled = enable
	return true
}

func TestSocketConnStreamCrypto(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()
	s := NewSocketStream(c1, "pipe://test")
	if s.IsCryptoEnabled() {
		t.Fatal("crypto should start disabled")
	}
	if !s.EnableCrypto(true, CryptoMethodTLSClient) {
		t.Fatal("enable crypto failed")
	}
	if !s.IsCryptoEnabled() || s.GetCryptoMeta() == nil {
		t.Fatal("crypto meta mismatch")
	}
	if s.Conn() != c1 {
		t.Fatal("Conn() must return underlying net.Conn")
	}
	alt := OfConn(c2)
	sc, ok := alt.(*SocketConnStream)
	if !ok || sc.Conn() != c2 {
		t.Fatal("OfConn mismatch")
	}
	if !alt.EnableCrypto(false, CryptoMethodTLSClient) || alt.GetCryptoMeta() != nil {
		t.Fatal("disable crypto mismatch")
	}
	proxy := OfSocket(s)
	if proxy.GetCryptoMeta() == nil {
		t.Fatal("socket proxy delegate mismatch")
	}
}

func TestTimeoutToDurationAndConstructors(t *testing.T) {
	d := timeoutToDuration(-1, -2)
	if d != 0 {
		t.Fatalf("expected zero duration, got %v", d)
	}
	d = timeoutToDuration(1, 500)
	if d != time.Second+500*time.Microsecond {
		t.Fatalf("duration mismatch: %v", d)
	}

	rwc := &fakeRWC{}
	s := FromReadWriteCloser(rwc, "x")
	if s.GetURI() != "x" || s.GetChunkSize() != 8192 || !s.IsBlocking() {
		t.Fatal("constructor defaults mismatch")
	}

	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()
	ns := FromNetConn(c1, "")
	if ns.GetURI() == "" {
		t.Fatal("expected auto uri from remote addr")
	}
}

func TestRwcStreamReadWriteStateAndOptions(t *testing.T) {
	f := &fakeRWC{
		readChunks:   [][]byte{[]byte("he"), []byte("llo")},
		readErr:      io.EOF,
		readErrAtEnd: true,
	}
	s := FromReadWriteCloser(f, "uri")
	if got := string(s.Read(0)); got != "hello" {
		t.Fatalf("read all mismatch: %q", got)
	}
	if !s.EOF() {
		t.Fatal("eof flag must be set")
	}

	f2 := &fakeRWC{readChunks: [][]byte{[]byte("abcde")}}
	s2 := FromReadWriteCloser(f2, "uri2")
	if got := string(s2.Read(3)); got != "abc" {
		t.Fatalf("bounded read mismatch: %q", got)
	}

	f3 := &fakeRWC{readErr: timeoutErr{}}
	s3 := FromReadWriteCloser(f3, "uri3")
	_ = s3.Read(5)
	if !s3.IsTimedOut() {
		t.Fatal("timedOut must be true after timeout read error")
	}

	f4 := &fakeRWC{writeErr: timeoutErr{}}
	s4 := FromReadWriteCloser(f4, "uri4")
	if s4.Write([]byte("x")) != 0 || !s4.IsTimedOut() {
		t.Fatal("write timeout handling mismatch")
	}

	f5 := &fakeRWC{}
	s5 := FromReadWriteCloser(f5, "uri5")
	if s5.Write(nil) != 0 {
		t.Fatal("write empty should be zero")
	}
	if s5.Write([]byte("ab")) != 2 || string(f5.written) != "ab" {
		t.Fatal("write mismatch")
	}

	s5.SetChunkSize(128)
	s5.SetReadBuffer(16)
	s5.SetWriteBuffer(32)
	if s5.GetChunkSize() != 128 || s5.GetReadBuffer() != 16 || s5.GetWriteBuffer() != 32 {
		t.Fatal("buffer/chunk getters mismatch")
	}
	s5.SetReadTimeout(2, 3)
	if s5.GetReadTimeoutSeconds() != 2 || s5.GetReadTimeoutMicroseconds() != 3 {
		t.Fatal("timeout getters mismatch")
	}
	s5.SetBlocking(false)
	if s5.IsBlocking() {
		t.Fatal("blocking flag mismatch")
	}
	if f5.readDeadline.IsZero() || f5.writeDeadline.IsZero() {
		t.Fatal("deadline methods were not called")
	}
	s5.SetBlocking(true)
	if !s5.IsBlocking() {
		t.Fatal("blocking true mismatch")
	}

	// no-op APIs
	s5.Flush()
	if s5.Seek(1, SeekBegin) != -1 || s5.Tell() != 0 || s5.GetStat() != nil {
		t.Fatal("seek/tell/stat mismatch")
	}
	if !s5.IsReadable() || !s5.IsWritable() || s5.IsSeekable() || !s5.IsBinary() || !s5.IsLocal() || s5.IsTty() {
		t.Fatal("capability flags mismatch")
	}
	if s5.GetUnreadBytes() != 0 || !s5.IsReadableForSelect() || !s5.IsWritableForSelect() || s5.IsExceptForSelect() {
		t.Fatal("select flags mismatch")
	}
	if s5.SupportsLock() || s5.Lock(LockShared) || s5.Unlock() {
		t.Fatal("lock defaults mismatch")
	}

	s5.Close()
	if !s5.IsClosed() || !f5.closed {
		t.Fatal("close mismatch")
	}
	// idempotent close and read/write after close
	s5.Close()
	if s5.Write([]byte("x")) != 0 || s5.Read(1) != nil || s5.IsReadable() || s5.IsWritable() {
		t.Fatal("closed behavior mismatch")
	}
}

func TestProxyAndSocketProxy(t *testing.T) {
	f := &fakeRWC{readChunks: [][]byte{[]byte("abc")}}
	base := FromReadWriteCloser(f, "proxy://x")
	p := Of(base)
	if p.GetURI() != "proxy://x" || p.IsClosed() {
		t.Fatal("proxy constructor mismatch")
	}
	if got := string(p.Read(3)); got != "abc" {
		t.Fatalf("proxy plain read mismatch: %q", got)
	}
	if p.Write([]byte("hi")) != 2 {
		t.Fatal("proxy plain write mismatch")
	}

	p.OverrideOnRead(func(length int, inner func(int) []byte) []byte {
		b := inner(length)
		return append(b, '!')
	})
	if got := string(p.Read(1)); got != "!" {
		t.Fatalf("proxy hook read mismatch: %q", got)
	}
	p.OverrideOnWrite(func(data []byte, inner func([]byte) int) int {
		return inner(data[:1])
	})
	if p.Write([]byte("ab")) != 0 {
		t.Fatal("proxy write must return 0 on short/expanded write")
	}
	p.OverrideOnWrite(func(data []byte, inner func([]byte) int) int { return -1 })
	if p.Write([]byte("a")) != 0 {
		t.Fatal("proxy write must return 0 on <=0")
	}

	rd := CreateRead(base, func(length int, inner func(int) []byte) []byte { return []byte("r") })
	if string(rd.Read(1)) != "r" {
		t.Fatal("CreateRead mismatch")
	}
	wr := CreateWrite(base, func(data []byte, inner func([]byte) int) int { return len(data) })
	if wr.Write([]byte("z")) != 1 {
		t.Fatal("CreateWrite mismatch")
	}
	_ = wr.EOF()
	wr.Flush()
	_ = wr.Seek(0, SeekBegin)
	_ = wr.Tell()
	_ = wr.GetStat()
	_ = wr.IsReadable()
	_ = wr.IsWritable()
	_ = wr.IsSeekable()
	_ = wr.IsBinary()
	_ = wr.IsTimedOut()
	_ = wr.IsBlocking()
	_ = wr.GetUnreadBytes()
	_ = wr.IsReadableForSelect()
	_ = wr.IsWritableForSelect()
	_ = wr.IsExceptForSelect()
	wr.SetBlocking(true)
	wr.SetReadTimeout(0, 0)
	wr.SetChunkSize(1)
	wr.SetReadBuffer(2)
	wr.SetWriteBuffer(3)
	_ = wr.GetReadTimeoutSeconds()
	_ = wr.GetReadTimeoutMicroseconds()
	_ = wr.GetChunkSize()
	_ = wr.GetReadBuffer()
	_ = wr.GetWriteBuffer()
	_ = wr.SupportsLock()
	_ = wr.Lock(LockShared)
	_ = wr.Unlock()
	_ = wr.IsTty()
	_ = wr.IsLocal()

	p.Close()
	if !p.IsClosed() || p.Read(1) != nil || p.Write([]byte("x")) != 0 {
		t.Fatal("closed proxy mismatch")
	}

	inner := &fakeSocketStream{
		Interface: FromReadWriteCloser(&fakeRWC{}, "sock://x"),
		meta:      map[string]any{"tls": true},
	}
	sp := OfSocket(inner)
	if sp.GetCryptoMeta()["tls"] != true || sp.IsCryptoEnabled() {
		t.Fatal("socket proxy initial mismatch")
	}
	if !sp.EnableCrypto(true, CryptoMethodTLSClient) || !sp.IsCryptoEnabled() {
		t.Fatal("socket proxy enable mismatch")
	}
}

func TestUnixSocketListenerAndConnect(t *testing.T) {
	if _, err := Connect(""); err == nil {
		t.Fatal("expected error on empty connect path")
	}
	if _, err := Listen(""); err == nil {
		t.Fatal("expected error on empty listen path")
	}

	path := filepath.Join(t.TempDir(), "s", "unix.sock")
	ln, err := Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	accepted := make(chan Interface, 1)
	go func() {
		s, err := ln.Accept()
		if err == nil {
			accepted <- s
		}
	}()

	c, err := Connect(path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	srv := <-accepted
	defer srv.Close()
	if c.GetURI() == "" || srv.GetURI() == "" {
		t.Fatal("expected non-empty uris")
	}
	if c.Write([]byte("ping")) != 4 {
		t.Fatal("write over unix socket failed")
	}
	if string(srv.Read(4)) != "ping" {
		t.Fatal("unix socket payload mismatch")
	}
	// read EOF branch on close
	c.Close()
	_ = srv.Read(4)

	if err := ln.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
		t.Fatalf("listener close mismatch: %v", err)
	}
}

func TestFromAccepted(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	us := FromAccepted(a)
	if us.GetURI() != "unix://accepted" {
		t.Fatalf("unexpected accepted uri: %s", us.GetURI())
	}
}

func TestProxyDoubleCloseAndChunkSizeZero(t *testing.T) {
	base := FromReadWriteCloser(&fakeRWC{readChunks: [][]byte{[]byte("a")}}, "x")
	p := Of(base)
	p.Close()
	p.Close()
	if !p.IsClosed() {
		t.Fatal("proxy should stay closed")
	}

	f := &fakeRWC{readChunks: [][]byte{[]byte("xy")}, readErr: io.EOF, readErrAtEnd: true}
	s := FromReadWriteCloser(f, "chunk")
	s.SetChunkSize(0)
	if got := string(s.Read(0)); got != "xy" {
		t.Fatalf("chunk size zero should fallback: %q", got)
	}
}

func TestUnixSocketErrorPaths(t *testing.T) {
	if _, err := Connect(filepath.Join(t.TempDir(), "missing.sock")); err == nil {
		t.Fatal("expected connect error for missing socket")
	}
	ln, err := Listen(filepath.Join(t.TempDir(), "ok.sock"))
	if err != nil {
		t.Fatal(err)
	}
	ln.Close()
	if _, err := ln.Accept(); err == nil {
		t.Fatal("expected accept error after listener close")
	}
}
