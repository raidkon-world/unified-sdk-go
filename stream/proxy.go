package stream

type ReadHook func(length int, inner func(int) []byte) []byte
type WriteHook func(data []byte, inner func([]byte) int) int

type Proxy struct {
	backing Interface
	closed  bool
	onRead  ReadHook
	onWrite WriteHook
}

func Of(backing Interface) *Proxy {
	return &Proxy{backing: backing}
}

func CreateRead(backing Interface, onRead ReadHook) Interface {
	p := Of(backing)
	p.onRead = onRead
	return p
}

func CreateWrite(backing Interface, onWrite WriteHook) Interface {
	p := Of(backing)
	p.onWrite = onWrite
	return p
}

func (this *Proxy) OverrideOnRead(onRead ReadHook)    { this.onRead = onRead }
func (this *Proxy) OverrideOnWrite(onWrite WriteHook) { this.onWrite = onWrite }

func (this *Proxy) Close() {
	if this.closed {
		return
	}
	this.closed = true
	this.backing.Close()
}

func (this *Proxy) IsClosed() bool { return this.closed || this.backing.IsClosed() }
func (this *Proxy) GetURI() string { return this.backing.GetURI() }

func (this *Proxy) Read(length int) []byte {
	if this.IsClosed() {
		return nil
	}
	readInner := func(n int) []byte { return this.backing.Read(n) }
	if this.onRead != nil {
		return this.onRead(length, readInner)
	}
	return readInner(length)
}

func (this *Proxy) Write(data []byte) int {
	if this.IsClosed() {
		return 0
	}
	writeInner := func(in []byte) int { return this.backing.Write(in) }
	if this.onWrite == nil {
		return writeInner(data)
	}
	n := this.onWrite(data, writeInner)
	if n <= 0 {
		return 0
	}
	if n < len(data) {
		return 0
	}
	return len(data)
}

func (this *Proxy) EOF() bool                        { return this.backing.EOF() }
func (this *Proxy) Flush()                           { this.backing.Flush() }
func (this *Proxy) Seek(o int64, w SeekWhence) int64 { return this.backing.Seek(o, w) }
func (this *Proxy) Tell() int64                      { return this.backing.Tell() }
func (this *Proxy) GetStat() *StatInfo               { return this.backing.GetStat() }
func (this *Proxy) IsReadable() bool                 { return this.backing.IsReadable() }
func (this *Proxy) IsWritable() bool                 { return this.backing.IsWritable() }
func (this *Proxy) IsSeekable() bool                 { return this.backing.IsSeekable() }
func (this *Proxy) IsBinary() bool                   { return this.backing.IsBinary() }
func (this *Proxy) IsTimedOut() bool                 { return this.backing.IsTimedOut() }
func (this *Proxy) IsBlocking() bool                 { return this.backing.IsBlocking() }
func (this *Proxy) GetUnreadBytes() int              { return this.backing.GetUnreadBytes() }
func (this *Proxy) IsReadableForSelect() bool        { return this.backing.IsReadableForSelect() }
func (this *Proxy) IsWritableForSelect() bool        { return this.backing.IsWritableForSelect() }
func (this *Proxy) IsExceptForSelect() bool          { return this.backing.IsExceptForSelect() }
func (this *Proxy) SetBlocking(b bool)               { this.backing.SetBlocking(b) }
func (this *Proxy) SetReadTimeout(s int, u int)      { this.backing.SetReadTimeout(s, u) }
func (this *Proxy) SetChunkSize(size int)            { this.backing.SetChunkSize(size) }
func (this *Proxy) SetReadBuffer(size int)           { this.backing.SetReadBuffer(size) }
func (this *Proxy) SetWriteBuffer(size int)          { this.backing.SetWriteBuffer(size) }
func (this *Proxy) GetReadTimeoutSeconds() int       { return this.backing.GetReadTimeoutSeconds() }
func (this *Proxy) GetReadTimeoutMicroseconds() int  { return this.backing.GetReadTimeoutMicroseconds() }
func (this *Proxy) GetChunkSize() int                { return this.backing.GetChunkSize() }
func (this *Proxy) GetReadBuffer() int               { return this.backing.GetReadBuffer() }
func (this *Proxy) GetWriteBuffer() int              { return this.backing.GetWriteBuffer() }
func (this *Proxy) SupportsLock() bool               { return this.backing.SupportsLock() }
func (this *Proxy) Lock(op LockOperation) bool       { return this.backing.Lock(op) }
func (this *Proxy) Unlock() bool                     { return this.backing.Unlock() }
func (this *Proxy) IsTty() bool                      { return this.backing.IsTty() }
func (this *Proxy) IsLocal() bool                    { return this.backing.IsLocal() }

type SocketProxy struct {
	*Proxy
	socket SocketStream
}

func OfSocket(s SocketStream) *SocketProxy {
	return &SocketProxy{Proxy: Of(s), socket: s}
}

func (this *SocketProxy) GetCryptoMeta() map[string]any { return this.socket.GetCryptoMeta() }
func (this *SocketProxy) IsCryptoEnabled() bool         { return this.socket.IsCryptoEnabled() }
func (this *SocketProxy) EnableCrypto(enable bool, method CryptoMethod) bool {
	return this.socket.EnableCrypto(enable, method)
}
