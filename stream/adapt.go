package stream

import (
	"io"
	"net"
	"sync"
	"time"
)

type deadlineConn interface {
	SetReadDeadline(t time.Time) error
	SetWriteDeadline(t time.Time) error
}

type rwcStream struct {
	mu        sync.Mutex
	rwc       io.ReadWriteCloser
	uri       string
	closed    bool
	eof       bool
	timedOut  bool
	blocking  bool
	chunkSize int
	readBuf   int
	writeBuf  int
	timeout   time.Duration
}

func FromReadWriteCloser(rwc io.ReadWriteCloser, uri string) Interface {
	return &rwcStream{
		rwc:       rwc,
		uri:       uri,
		blocking:  true,
		chunkSize: 8192,
	}
}

func FromNetConn(c net.Conn, uri string) Interface {
	if uri == "" {
		uri = c.RemoteAddr().String()
	}
	return FromReadWriteCloser(c, uri)
}

func (this *rwcStream) Close() {
	this.mu.Lock()
	if this.closed {
		this.mu.Unlock()
		return
	}
	this.closed = true
	_ = this.rwc.Close()
	this.mu.Unlock()
}

func (this *rwcStream) IsClosed() bool { this.mu.Lock(); defer this.mu.Unlock(); return this.closed }
func (this *rwcStream) GetURI() string { return this.uri }

func (this *rwcStream) Read(length int) []byte {
	this.mu.Lock()
	if this.closed {
		this.mu.Unlock()
		return nil
	}
	rwc := this.rwc
	chunk := this.chunkSize
	if chunk <= 0 {
		chunk = 8192
	}
	this.mu.Unlock()

	if length <= 0 {
		buf := make([]byte, 0, chunk)
		tmp := make([]byte, chunk)
		for {
			n, err := rwc.Read(tmp)
			if n > 0 {
				buf = append(buf, tmp[:n]...)
			}
			if err != nil {
				this.mu.Lock()
				if ne, ok := err.(net.Error); ok && ne.Timeout() {
					this.timedOut = true
				}
				if err == io.EOF {
					this.eof = true
				}
				this.mu.Unlock()
				break
			}
		}
		return buf
	}

	out := make([]byte, length)
	n, err := rwc.Read(out)
	if err != nil {
		this.mu.Lock()
		if ne, ok := err.(net.Error); ok && ne.Timeout() {
			this.timedOut = true
		}
		if err == io.EOF {
			this.eof = true
		}
		this.mu.Unlock()
	}
	return out[:n]
}

func (this *rwcStream) Write(data []byte) int {
	this.mu.Lock()
	if this.closed || len(data) == 0 {
		this.mu.Unlock()
		return 0
	}
	rwc := this.rwc
	this.mu.Unlock()
	n, err := rwc.Write(data)
	if err != nil {
		this.mu.Lock()
		if ne, ok := err.(net.Error); ok && ne.Timeout() {
			this.timedOut = true
		}
		this.mu.Unlock()
	}
	return n
}

func (this *rwcStream) EOF() bool                        { this.mu.Lock(); defer this.mu.Unlock(); return this.eof }
func (this *rwcStream) Flush()                           { _ = this }
func (this *rwcStream) Seek(_ int64, _ SeekWhence) int64 { return -1 }
func (this *rwcStream) Tell() int64                      { return 0 }
func (this *rwcStream) GetStat() *StatInfo               { return nil }
func (this *rwcStream) IsReadable() bool                 { return !this.IsClosed() }
func (this *rwcStream) IsWritable() bool                 { return !this.IsClosed() }
func (this *rwcStream) IsSeekable() bool                 { return false }
func (this *rwcStream) IsBinary() bool                   { return true }
func (this *rwcStream) IsTimedOut() bool {
	this.mu.Lock()
	defer this.mu.Unlock()
	return this.timedOut
}
func (this *rwcStream) IsBlocking() bool {
	this.mu.Lock()
	defer this.mu.Unlock()
	return this.blocking
}
func (this *rwcStream) GetUnreadBytes() int       { return 0 }
func (this *rwcStream) IsReadableForSelect() bool { return !this.IsClosed() }
func (this *rwcStream) IsWritableForSelect() bool { return !this.IsClosed() }
func (this *rwcStream) IsExceptForSelect() bool   { return false }
func (this *rwcStream) SetChunkSize(size int) {
	this.mu.Lock()
	this.chunkSize = size
	this.mu.Unlock()
}
func (this *rwcStream) SetReadBuffer(size int) { this.mu.Lock(); this.readBuf = size; this.mu.Unlock() }
func (this *rwcStream) SetWriteBuffer(size int) {
	this.mu.Lock()
	this.writeBuf = size
	this.mu.Unlock()
}
func (this *rwcStream) GetChunkSize() int {
	this.mu.Lock()
	defer this.mu.Unlock()
	return this.chunkSize
}
func (this *rwcStream) GetReadBuffer() int {
	this.mu.Lock()
	defer this.mu.Unlock()
	return this.readBuf
}
func (this *rwcStream) GetWriteBuffer() int {
	this.mu.Lock()
	defer this.mu.Unlock()
	return this.writeBuf
}
func (this *rwcStream) SupportsLock() bool        { return false }
func (this *rwcStream) Lock(_ LockOperation) bool { return false }
func (this *rwcStream) Unlock() bool              { return false }
func (this *rwcStream) IsTty() bool               { return false }
func (this *rwcStream) IsLocal() bool             { return true }
func (this *rwcStream) GetReadTimeoutSeconds() int {
	this.mu.Lock()
	defer this.mu.Unlock()
	return int(this.timeout / time.Second)
}
func (this *rwcStream) GetReadTimeoutMicroseconds() int {
	this.mu.Lock()
	defer this.mu.Unlock()
	return int((this.timeout % time.Second) / time.Microsecond)
}

func (this *rwcStream) SetBlocking(blocking bool) {
	this.mu.Lock()
	this.blocking = blocking
	var t time.Time
	if !blocking {
		t = time.Now()
	}
	if dc, ok := this.rwc.(deadlineConn); ok {
		_ = dc.SetReadDeadline(t)
		_ = dc.SetWriteDeadline(t)
	}
	this.mu.Unlock()
}

func (this *rwcStream) SetReadTimeout(seconds int, microseconds int) {
	d := timeoutToDuration(seconds, microseconds)
	this.mu.Lock()
	this.timeout = d
	if dc, ok := this.rwc.(deadlineConn); ok {
		_ = dc.SetReadDeadline(time.Now().Add(d))
	}
	this.mu.Unlock()
}
