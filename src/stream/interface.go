package stream

import "time"

type SeekWhence int

const (
	SeekBegin   SeekWhence = 0
	SeekCurrent SeekWhence = 1
	SeekEnd     SeekWhence = 2
)

type LockOperation int

const (
	LockShared LockOperation = iota + 1
	LockExclusive
	LockUnlock
)

type CryptoMethod int

const (
	CryptoMethodTLSClient CryptoMethod = iota + 1
	CryptoMethodTLSServer
	CryptoMethodTLSv13Client
	CryptoMethodTLSv13Server
)

// StatInfo mirrors minimal stat fields used by stream/fs contracts.
type StatInfo struct {
	Size  int64
	Mode  uint32
	MTime int64
}

// Interface is a Go binding for raidkon.unified.stream.StreamInterface.
type Interface interface {
	Close()
	IsClosed() bool
	GetURI() string

	Read(length int) []byte
	Write(data []byte) int
	EOF() bool
	Flush()

	Seek(offset int64, whence SeekWhence) int64
	Tell() int64
	GetStat() *StatInfo

	IsReadable() bool
	IsWritable() bool
	IsSeekable() bool
	IsBinary() bool

	IsTimedOut() bool
	IsBlocking() bool
	GetUnreadBytes() int

	IsReadableForSelect() bool
	IsWritableForSelect() bool
	IsExceptForSelect() bool

	SetBlocking(blocking bool)
	SetReadTimeout(seconds int, microseconds int)
	SetChunkSize(size int)
	SetReadBuffer(size int)
	SetWriteBuffer(size int)

	GetReadTimeoutSeconds() int
	GetReadTimeoutMicroseconds() int
	GetChunkSize() int
	GetReadBuffer() int
	GetWriteBuffer() int

	SupportsLock() bool
	Lock(operation LockOperation) bool
	Unlock() bool

	IsTty() bool
	IsLocal() bool
}

// SocketStream extends Interface with crypto state hooks.
type SocketStream interface {
	Interface
	GetCryptoMeta() map[string]any
	IsCryptoEnabled() bool
	EnableCrypto(enable bool, method CryptoMethod) bool
}

func timeoutToDuration(sec, usec int) time.Duration {
	if sec < 0 {
		sec = 0
	}
	if usec < 0 {
		usec = 0
	}
	return time.Duration(sec)*time.Second + time.Duration(usec)*time.Microsecond
}
