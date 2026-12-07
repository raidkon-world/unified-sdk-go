package stream

import "net"

// SocketConnStream wraps a net.Conn as a SocketStream with TLS hooks stubbed.
type SocketConnStream struct {
	*socketRWC
	cryptoEnabled bool
	cryptoMeta    map[string]any
}

func NewSocketStream(conn net.Conn, uri string) *SocketConnStream {
	if uri == "" && conn != nil {
		uri = conn.RemoteAddr().String()
	}
	return &SocketConnStream{
		socketRWC: &socketRWC{Interface: FromNetConn(conn, uri), conn: conn},
	}
}

func OfConn(conn net.Conn) SocketStream {
	return NewSocketStream(conn, "")
}

type socketRWC struct {
	Interface
	conn net.Conn
}

func (this *SocketConnStream) GetCryptoMeta() map[string]any { return this.cryptoMeta }
func (this *SocketConnStream) IsCryptoEnabled() bool         { return this.cryptoEnabled }
func (this *SocketConnStream) EnableCrypto(enable bool, method CryptoMethod) bool {
	_ = method
	this.cryptoEnabled = enable
	if enable {
		this.cryptoMeta = map[string]any{
			"protocol":     "tls",
			"cipherName":   "stub",
			"cipherBits":   256,
			"cipherVersion": "TLS1.3",
		}
	} else {
		this.cryptoMeta = nil
	}
	return true
}

func (this *SocketConnStream) Conn() net.Conn { return this.socketRWC.conn }
