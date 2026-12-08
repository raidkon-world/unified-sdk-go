package servicebridge

import (
	"errors"
	"io"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/raidkon-world/unified-sdk-go/async"
	"github.com/raidkon-world/unified-sdk-go/servicebridge/protocol"
	"github.com/raidkon-world/unified-sdk-go/stream"
)

type failWriteConn struct {
	net.Conn
}

func (this failWriteConn) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func TestNewClientOptionErrors(t *testing.T) {
	if _, err := NewClient(ClientOption{}); err == nil {
		t.Fatal("expected socket/stream required error")
	}
	if _, err := NewClient(ClientOption{Socket: filepath.Join(t.TempDir(), "missing.sock")}); err == nil {
		t.Fatal("expected connect error for missing socket")
	}
}

func TestNewClientHandshakeFailures(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	go func() { _ = b.Close() }()
	c := &Client{
		stream:   stream.FromNetConn(a, "x"),
		conn:     protocol.NewConn(a),
		sendWait: make(map[uint64]*async.Promise[bool]),
		callWait: make(map[uint64]*async.CallPromise[Data]),
		done:     make(chan struct{}),
	}
	if err := c.handshake(); err == nil {
		t.Fatal("expected handshake error on closed peer")
	}

	a2, b2 := net.Pipe()
	defer a2.Close()
	defer b2.Close()
	go func() {
		pc := protocol.NewConn(b2)
		_, _ = pc.ReadEnvelope()
		_ = pc.WriteEnvelope(protocol.OpPing, "x", 0, nil)
	}()
	c2 := &Client{
		stream:   stream.FromNetConn(a2, "x"),
		conn:     protocol.NewConn(a2),
		sendWait: make(map[uint64]*async.Promise[bool]),
		callWait: make(map[uint64]*async.CallPromise[Data]),
		done:     make(chan struct{}),
	}
	if err := c2.handshake(); err == nil {
		t.Fatal("expected wrong ack op error")
	}
}

func TestClientReadLoopRejectsPending(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	c := &Client{
		stream:   stream.FromNetConn(a, "x"),
		conn:     protocol.NewConn(a),
		sendWait: map[uint64]*async.Promise[bool]{1: async.NewPromise[bool]()},
		callWait: map[uint64]*async.CallPromise[Data]{2: async.NewCallPromise[Data](nil)},
		done:     make(chan struct{}),
	}
	go c.readLoop()
	_ = b.Close()
	select {
	case <-c.done:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("read loop did not exit")
	}
}

func TestEventExtractDelegates(t *testing.T) {
	x := &extractState{peer: &peerConn{}, allow: true}
	evM := &EventNewMessage{x: x}
	if _, err := evM.ExtractToServer(); err != nil {
		t.Fatal(err)
	}
	evC := &EventNewCall{x: x}
	if _, err := evC.ExtractToServer(); err != nil {
		t.Fatal(err)
	}
	evNil := &EventNewMessage{}
	if _, err := evNil.ExtractToServer(); err == nil {
		t.Fatal("expected extract unavailable for nil state")
	}
}

func TestPeerRunAndCleanupBranches(t *testing.T) {
	srv := newDetachedServer()
	go func() { _, _ = async.Await(srv.Loop(200)) }()

	pSrv, pCli := net.Pipe()
	defer pCli.Close()
	srv.in <- stream.FromNetConn(pSrv, "peer://")
	go func() {
		pc := protocol.NewConn(pCli)
		_ = pc.WriteEnvelope(protocol.OpConnHello, "", 0, map[string]any{"role": protocol.RoleClient})
		_, _ = pc.ReadEnvelope()
		_ = pc.WriteEnvelope(protocol.OpPing, "c1", 1, nil)
	}()
	time.Sleep(80 * time.Millisecond)
	srv.Close()

	peer := &peerConn{
		conn:        protocol.NewConnFromStream(stream.FromReadWriteCloser(rwcOK{}, "x")),
		activeCalls: map[uint64]*EventNewCall{1: {Conn: ConnInfo{ID: "1"}}},
	}
	peer.cleanup()
}

func TestPeerHandleMessageSendWriteError(t *testing.T) {
	a, b := net.Pipe()
	defer b.Close()
	peer := &peerConn{
		server: newDetachedServer(),
		conn:   protocol.NewConn(failWriteConn{Conn: a}),
		id:     "c1",
		role:   protocol.RoleClient,
	}
	if err := peer.handleMessageSend(protocol.Envelope{Req: 1, Body: map[string]any{"x": 1}}); err == nil {
		t.Fatal("expected write error")
	}
}

func TestServerLoopAcceptAndClosed(t *testing.T) {
	dir := t.TempDir()
	sock := filepath.Join(dir, "loop.sock")
	s, err := NewServer(ServerOption{Socket: sock})
	if err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = async.Await(s.Loop(300)) }()
	time.Sleep(20 * time.Millisecond)
	c, err := NewClient(ClientOption{Socket: sock})
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	s.Close()
	if err := waitLoop(s.Loop(10)); err != nil {
		t.Fatal(err)
	}
}

func TestServerNewListenError(t *testing.T) {
	if _, err := NewServer(ServerOption{Socket: "/proc/not-a-real-dir/socket.sock"}); err == nil {
		t.Fatal("expected listen error on invalid path")
	}
}

type rwcFailHandshake struct{}

func (this rwcFailHandshake) Read(p []byte) (int, error)  { return 0, io.EOF }
func (this rwcFailHandshake) Write(p []byte) (int, error) { return len(p), nil }
func (this rwcFailHandshake) Close() error                { return nil }

func TestNewClientHandshakeWriteError(t *testing.T) {
	c := &Client{
		stream:   stream.FromReadWriteCloser(&rwcFailHandshake{}, "x"),
		conn:     protocol.NewConnFromStream(stream.FromReadWriteCloser(&rwcFailHandshake{}, "x")),
		sendWait: make(map[uint64]*async.Promise[bool]),
		callWait: make(map[uint64]*async.CallPromise[Data]),
		done:     make(chan struct{}),
	}
	// handshake write succeeds but read fails with EOF
	if err := c.handshake(); err == nil {
		t.Fatal("expected read error")
	}
}
