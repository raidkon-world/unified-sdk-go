package ufsr

import (
	"strings"
	"sync"

	"github.com/raidkon-world/unified-sdk-go/stream"
)

type contentStream struct {
	mu            sync.Mutex
	size          int
	position      int
	closed        bool
	eof           bool
	mode          string
	uri           string
	writeBuffer   string
	readFn        func(offset int, length int) string
	persistFn     func(payload string) bool
	persistAppend func(chunk string) bool
}

func newContentStream(size int, mode string, uri string, readFn func(offset int, length int) string) stream.Interface {
	return &contentStream{size: size, mode: mode, uri: uri, readFn: readFn}
}

func newWritableContentStream(
	size int,
	mode string,
	uri string,
	readFn func(offset int, length int) string,
	persist func(payload string) bool,
	persistAppend func(chunk string) bool,
) stream.Interface {
	s := &contentStream{
		size:          size,
		mode:          mode,
		uri:           uri,
		readFn:        readFn,
		persistFn:     persist,
		persistAppend: persistAppend,
	}
	if modeTruncatesOnOpen(mode) {
		s.size = 0
		s.writeBuffer = ""
	} else if size > 0 {
		s.writeBuffer = readFn(0, size)
	}
	if strings.Contains(mode, "a") {
		s.position = len(s.writeBuffer)
	}
	return s
}

func isReadOnlyMode(mode string) bool {
	return !strings.Contains(mode, "+") && !strings.Contains(mode, "w") && !strings.Contains(mode, "a") && !strings.Contains(mode, "x")
}

func modeTruncatesOnOpen(mode string) bool {
	return strings.Contains(mode, "w") && !strings.Contains(mode, "a")
}

func (this *contentStream) Close() {
	this.mu.Lock()
	this.closed = true
	this.mu.Unlock()
}

func (this *contentStream) IsClosed() bool {
	this.mu.Lock()
	defer this.mu.Unlock()
	return this.closed
}

func (this *contentStream) GetURI() string { return this.uri }

func (this *contentStream) Read(length int) []byte {
	this.mu.Lock()
	if this.closed || this.position >= this.size {
		this.eof = true
		this.mu.Unlock()
		return nil
	}
	pos := this.position
	size := this.size
	readFn := this.readFn
	writeBuffer := this.writeBuffer
	this.mu.Unlock()

	var data string
	if writeBuffer != "" {
		remain := size - pos
		if length <= 0 || length > remain {
			length = remain
		}
		data = writeBuffer[pos : pos+length]
	} else {
		remain := size - pos
		if length <= 0 || length > remain {
			length = remain
		}
		data = readFn(pos, length)
	}
	this.mu.Lock()
	this.position += len(data)
	if this.position >= this.size {
		this.eof = true
	}
	this.mu.Unlock()
	return []byte(data)
}

func (this *contentStream) Write(data []byte) int {
	if len(data) == 0 {
		return 0
	}
	this.mu.Lock()
	if this.closed || isReadOnlyMode(this.mode) {
		this.mu.Unlock()
		return 0
	}
	mode := this.mode
	persistAppend := this.persistAppend
	persistFn := this.persistFn
	pos := this.position
	writeBuffer := this.writeBuffer
	this.mu.Unlock()

	if persistAppend != nil && strings.Contains(mode, "a") {
		if persistAppend(string(data)) {
			this.mu.Lock()
			this.writeBuffer += string(data)
			this.size = len(this.writeBuffer)
			this.position = this.size
			this.eof = false
			this.mu.Unlock()
			return len(data)
		}
		return 0
	}
	if persistFn == nil {
		return 0
	}

	head := ""
	if pos > 0 {
		head = writeBuffer[:pos]
	}
	tailStart := pos + len(data)
	tail := ""
	if tailStart < len(writeBuffer) {
		tail = writeBuffer[tailStart:]
	}
	next := head + string(data) + tail
	if !persistFn(next) {
		return 0
	}

	this.mu.Lock()
	this.writeBuffer = next
	this.size = len(next)
	this.position = pos + len(data)
	this.eof = this.position >= this.size
	this.mu.Unlock()
	return len(data)
}

func (this *contentStream) EOF() bool {
	this.mu.Lock()
	defer this.mu.Unlock()
	return this.eof
}

func (this *contentStream) Flush() {}

func (this *contentStream) Seek(offset int64, whence stream.SeekWhence) int64 {
	this.mu.Lock()
	defer this.mu.Unlock()
	if this.closed {
		return -1
	}
	var base int64
	switch whence {
	case stream.SeekBegin:
		base = 0
	case stream.SeekCurrent:
		base = int64(this.position)
	case stream.SeekEnd:
		base = int64(this.size)
	default:
		return -1
	}
	next := base + offset
	if next < 0 {
		return -1
	}
	if next > int64(this.size) {
		next = int64(this.size)
	}
	this.position = int(next)
	this.eof = this.position >= this.size
	return next
}

func (this *contentStream) Tell() int64 {
	this.mu.Lock()
	defer this.mu.Unlock()
	return int64(this.position)
}

func (this *contentStream) GetStat() *stream.StatInfo {
	this.mu.Lock()
	defer this.mu.Unlock()
	return &stream.StatInfo{Size: int64(this.size)}
}

func (this *contentStream) IsReadable() bool {
	return !this.IsClosed() && (strings.Contains(this.mode, "r") || strings.Contains(this.mode, "+"))
}
func (this *contentStream) IsWritable() bool {
	return !isReadOnlyMode(this.mode) && !this.IsClosed() && (this.persistFn != nil || this.persistAppend != nil)
}
func (this *contentStream) IsSeekable() bool  { return true }
func (this *contentStream) IsBinary() bool    { return strings.Contains(this.mode, "b") }
func (this *contentStream) IsTimedOut() bool  { return false }
func (this *contentStream) IsBlocking() bool  { return true }
func (this *contentStream) GetUnreadBytes() int {
	this.mu.Lock()
	defer this.mu.Unlock()
	if this.position >= this.size {
		return 0
	}
	return this.size - this.position
}
func (this *contentStream) IsReadableForSelect() bool { return this.IsReadable() && !this.EOF() }
func (this *contentStream) IsWritableForSelect() bool { return this.IsWritable() }
func (this *contentStream) IsExceptForSelect() bool   { return false }
func (this *contentStream) SetBlocking(bool)          {}
func (this *contentStream) SetReadTimeout(int, int)   {}
func (this *contentStream) SetChunkSize(int)          {}
func (this *contentStream) SetReadBuffer(int)         {}
func (this *contentStream) SetWriteBuffer(int)        {}
func (this *contentStream) GetReadTimeoutSeconds() int      { return 0 }
func (this *contentStream) GetReadTimeoutMicroseconds() int { return 0 }
func (this *contentStream) GetChunkSize() int               { return 0 }
func (this *contentStream) GetReadBuffer() int              { return 0 }
func (this *contentStream) GetWriteBuffer() int             { return 0 }
func (this *contentStream) SupportsLock() bool              { return false }
func (this *contentStream) Lock(stream.LockOperation) bool  { return false }
func (this *contentStream) Unlock() bool                    { return false }
func (this *contentStream) IsTty() bool                     { return false }
func (this *contentStream) IsLocal() bool                   { return true }
