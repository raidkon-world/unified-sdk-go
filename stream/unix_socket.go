package stream

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
)

type UnixSocket struct {
	Interface
}

func Connect(path string) (*UnixSocket, error) {
	if path == "" {
		return nil, fmt.Errorf("stream: empty unix socket path")
	}
	addr := &net.UnixAddr{Name: path, Net: "unix"}
	uc, err := net.DialUnix("unix", nil, addr)
	if err != nil {
		return nil, err
	}
	return &UnixSocket{Interface: FromNetConn(uc, "unix://"+path)}, nil
}

func FromAccepted(conn net.Conn) *UnixSocket {
	return &UnixSocket{Interface: FromNetConn(conn, "unix://accepted")}
}

type UnixListener struct {
	path string
	ln   *net.UnixListener
}

func Listen(path string) (*UnixListener, error) {
	if path == "" {
		return nil, fmt.Errorf("stream: empty unix socket path")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	_ = os.Remove(path)
	addr := &net.UnixAddr{Name: path, Net: "unix"}
	ln, err := net.ListenUnix("unix", addr)
	if err != nil {
		return nil, err
	}
	_ = os.Chmod(path, 0o660)
	return &UnixListener{path: path, ln: ln}, nil
}

func (this *UnixListener) Accept() (Interface, error) {
	c, err := this.ln.AcceptUnix()
	if err != nil {
		return nil, err
	}
	return FromNetConn(c, "unix://"+this.path), nil
}

func (this *UnixListener) Close() error {
	err := this.ln.Close()
	_ = os.Remove(this.path)
	return err
}
