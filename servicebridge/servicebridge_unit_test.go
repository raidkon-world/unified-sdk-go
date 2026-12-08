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

type rwcOK struct{}

func (this rwcOK) Read(p []byte) (int, error)  { _ = p; return 0, io.EOF }
func (this rwcOK) Write(p []byte) (int, error) { return len(p), nil }
func (this rwcOK) Close() error                { return nil }

type rwcWriteZero struct{}

func (this rwcWriteZero) Read(p []byte) (int, error)  { _ = p; return 0, io.EOF }
func (this rwcWriteZero) Write(p []byte) (int, error) { _ = p; return 0, nil }
func (this rwcWriteZero) Close() error                { return nil }

func TestServiceBridgeErrorsAndBlob(t *testing.T) {
	if (&ServiceBridgeError{}).Error() != "service bridge error" {
		t.Fatal("default error message mismatch")
	}
	if (&SocketError{ServiceBridgeError{Message: "sock"}}).Error() != "sock" {
		t.Fatal("socket error mismatch")
	}
	if (&ProtocolError{ServiceBridgeError{Message: "proto"}}).Error() != "proto" {
		t.Fatal("protocol error mismatch")
	}
	if (&CallRejectedError{Code: "E1"}).Error() != "call rejected: E1" {
		t.Fatal("call rejected default mismatch")
	}
	if (&CallRejectedError{Code: "E1", Message: "m"}).Error() != "m" {
		t.Fatal("call rejected explicit mismatch")
	}

	b := NewBlob([]byte("x"), 0)
	if b.Format() != FormatRaw || string(b.Bytes()) != "x" {
		t.Fatal("blob defaults mismatch")
	}
}

func TestExtractStateAndEvents(t *testing.T) {
	x := &extractState{}
	if x.IsAllowExtract() {
		t.Fatal("extract should be disallowed without peer")
	}
	if _, err := x.ExtractToServer(); err == nil {
		t.Fatal("expected extract denied error")
	}

	evC := &EventNewConnection{Conn: ConnInfo{ID: "1", Role: "r"}}
	if evC.EventType() != EventTypeNewConnection || evC.IsAllowExtract() {
		t.Fatal("new connection event mismatch")
	}
	if _, err := evC.ExtractToServer(); err == nil {
		t.Fatal("expected extract unavailable error")
	}

	evM := &EventNewMessage{Conn: ConnInfo{ID: "1", Role: "r"}, data: protocol.MetaOnly(map[string]any{"a": 1})}
	if evM.EventType() != EventTypeNewMessage || evM.Data().Meta["a"].(int) != 1 || evM.IsAllowExtract() {
		t.Fatal("new message event mismatch")
	}
	if _, err := evM.ExtractToServer(); err == nil {
		t.Fatal("expected extract unavailable error")
	}

	evCall := &EventNewCall{Conn: ConnInfo{ID: "1", Role: "r"}, data: protocol.MetaOnly(nil)}
	if evCall.EventType() != EventTypeNewCall || evCall.IsAllowExtract() {
		t.Fatal("new call event mismatch")
	}
	if _, err := evCall.ExtractToServer(); err == nil {
		t.Fatal("expected extract unavailable error")
	}
	if err := evCall.Resolve(protocol.MetaOnly(nil)); err == nil {
		t.Fatal("expected missing resolve handler error")
	}
	evCall2 := &EventNewCall{}
	if err := evCall2.Reject(&CallRejectedError{}); err == nil {
		t.Fatal("expected missing reject handler error")
	}
	evCall3 := &EventNewCall{}
	evCall3.markCanceled()
	if !evCall3.IsCanceled() || evCall3.Resolve(protocol.MetaOnly(nil)) != nil || evCall3.Reject(&CallRejectedError{}) != nil {
		t.Fatal("canceled call semantics mismatch")
	}

	evCall4 := &EventNewCall{}
	var resolved, rejected int
	evCall4.resolveFn = func(Data) error { resolved++; return nil }
	evCall4.rejectFn = func(*CallRejectedError) error { rejected++; return nil }
	if err := evCall4.Resolve(protocol.MetaOnly(nil)); err != nil || resolved != 1 || rejected != 0 {
		t.Fatal("resolve callback mismatch")
	}
	if err := evCall4.Reject(&CallRejectedError{}); err != nil || rejected != 0 {
		t.Fatal("reject after resolve must be no-op")
	}
}

func TestServerConstructorsLoopAndClose(t *testing.T) {
	if _, err := NewServer(ServerOption{}); err == nil {
		t.Fatal("expected socket/stream required error")
	}

	s1, err := NewServer(ServerOption{Stream: stream.FromReadWriteCloser(rwcOK{}, "x")})
	if err != nil {
		t.Fatal(err)
	}
	if asyncErr := waitLoop(s1.Loop(20)); asyncErr != nil {
		t.Fatal(asyncErr)
	}
	s1.Close()
	s1.Close()

	dir := t.TempDir()
	sock := filepath.Join(dir, "srv.sock")
	s2, err := NewServer(ServerOption{Socket: sock})
	if err != nil {
		t.Fatal(err)
	}
	gotEvent := make(chan Event, 1)
	s2.OnEvent(func(e Event) { gotEvent <- e })
	go func() { _, _ = async.Await(s2.Loop(500)) }()

	time.Sleep(20 * time.Millisecond)
	c, err := NewClient(ClientOption{Socket: sock})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	select {
	case ev := <-gotEvent:
		if ev.EventType() != EventTypeNewConnection {
			t.Fatalf("unexpected event: %s", ev.EventType())
		}
	case <-time.After(200 * time.Millisecond):
		t.Fatal("did not receive new connection event")
	}
	s2.Close()
}

func TestClientDispatchSendCallAndCloseBranches(t *testing.T) {
	c := &Client{
		conn:     protocol.NewConnFromStream(stream.FromReadWriteCloser(rwcOK{}, "ok")),
		sendWait: map[uint64]*async.Promise[bool]{},
		callWait: map[uint64]*async.CallPromise[Data]{},
		done:     make(chan struct{}),
	}
	close(c.done)
	if c.GetStream() != nil {
		t.Fatal("get stream mismatch for nil stream")
	}

	sendP := async.NewPromise[bool]()
	c.sendWait[1] = sendP
	c.dispatchInbound(protocol.Envelope{Op: protocol.OpMessageSendAck, Req: 1})
	if ok, err := async.Await(sendP); err != nil || !ok {
		t.Fatalf("send ack mismatch: %v %v", ok, err)
	}

	callP := async.NewCallPromise[Data](nil)
	c.callWait[2] = callP
	c.dispatchInbound(protocol.Envelope{Op: protocol.OpCallResolve, Req: 2, Body: map[string]any{"x": "y"}})
	if d, err := async.Await(callP); err != nil || d.Meta["x"] != "y" {
		t.Fatalf("call resolve mismatch: %+v %v", d, err)
	}

	callP2 := async.NewCallPromise[Data](nil)
	c.callWait[3] = callP2
	c.dispatchInbound(protocol.Envelope{Op: protocol.OpCallReject, Req: 3, Body: map[string]any{"code": "E", "message": "bad", "meta": map[string]any{"k": "v"}}})
	_, err := async.Await(callP2)
	var cre *CallRejectedError
	if !errors.As(err, &cre) || cre.Code != "E" || cre.Message != "bad" || cre.Meta["k"] != "v" {
		t.Fatalf("call reject mismatch: %v", err)
	}

	c.connID = "cid"
	c.dispatchInbound(protocol.Envelope{Op: protocol.OpPing, Req: 9})
	c.dispatchInbound(protocol.Envelope{Op: protocol.OpPong})
}

func TestClientSendCallErrorAndClose(t *testing.T) {
	badConn := protocol.NewConnFromStream(stream.FromReadWriteCloser(rwcWriteZero{}, "bad"))
	c := &Client{
		conn:     badConn,
		connID:   "c1",
		sendWait: map[uint64]*async.Promise[bool]{},
		callWait: map[uint64]*async.CallPromise[Data]{},
		done:     make(chan struct{}),
	}
	close(c.done)

	sp := c.Send(protocol.MetaOnly(nil))
	if _, err := async.Await(sp); err == nil {
		t.Fatal("send should fail on write error")
	}
	cp := c.Call(protocol.MetaOnly(nil))
	if _, err := async.Await(cp); err == nil {
		t.Fatal("call should fail on write error")
	}

	c.closed = true
	if _, err := async.Await(c.Send(protocol.MetaOnly(nil))); err == nil {
		t.Fatal("send on closed client should fail")
	}
	if _, err := async.Await(c.Call(protocol.MetaOnly(nil))); err == nil {
		t.Fatal("call on closed client should fail")
	}

	c2 := &Client{
		conn:     protocol.NewConnFromStream(stream.FromReadWriteCloser(rwcOK{}, "ok")),
		sendWait: map[uint64]*async.Promise[bool]{},
		callWait: map[uint64]*async.CallPromise[Data]{},
		done:     make(chan struct{}),
	}
	swp := async.NewPromise[bool]()
	cwp := async.NewCallPromise[Data](nil)
	c2.sendWait[1] = swp
	c2.callWait[2] = cwp
	close(c2.done)
	c2.Close()
	c2.Close()
	if _, err := async.Await(swp); err == nil {
		t.Fatal("pending send should be rejected on close")
	}
	if _, err := async.Await(cwp); err == nil {
		t.Fatal("pending call should be canceled on close")
	}

	c3 := &Client{
		sendWait: map[uint64]*async.Promise[bool]{1: async.NewPromise[bool]()},
		callWait: map[uint64]*async.CallPromise[Data]{2: async.NewCallPromise[Data](nil)},
	}
	c3.rejectAllPending(errors.New("x"))
	if len(c3.sendWait) != 0 || len(c3.callWait) != 0 {
		t.Fatal("rejectAllPending must clear maps")
	}
}

func TestClientHandshakeAndPeerProtocolBranches(t *testing.T) {
	// handshake expected-ack failure
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	go func() {
		pc := protocol.NewConn(b)
		_, _ = pc.ReadEnvelope() // consume hello
		_ = pc.WriteEnvelope(protocol.OpPing, "x", 0, nil)
	}()
	c := &Client{conn: protocol.NewConn(a)}
	if err := c.handshake(); err == nil {
		t.Fatal("expected handshake error for wrong ack op")
	}

	// peer dispatch: pong/noop, ping/write, unknown op error, call cancel path.
	p1, p2 := net.Pipe()
	defer p1.Close()
	defer p2.Close()
	peer := &peerConn{
		server:      newDetachedServer(),
		conn:        protocol.NewConn(p1),
		id:          "cid",
		activeCalls: map[uint64]*EventNewCall{},
	}
	go func() {
		pc := protocol.NewConn(p2)
		env, _ := pc.ReadEnvelope()
		if env.Op != protocol.OpPong {
			t.Errorf("expected pong, got %s", env.Op)
		}
	}()
	if err := peer.dispatch(protocol.Envelope{Op: protocol.OpPing, Req: 4}); err != nil {
		t.Fatal(err)
	}
	if err := peer.dispatch(protocol.Envelope{Op: protocol.OpPong}); err != nil {
		t.Fatal(err)
	}
	if err := peer.dispatch(protocol.Envelope{Op: "weird"}); err == nil {
		t.Fatal("expected unknown op error")
	}
	ev := &EventNewCall{}
	peer.activeCalls[5] = ev
	if err := peer.handleCallCancel(protocol.Envelope{Req: 5}); err != nil || !ev.IsCanceled() {
		t.Fatal("call cancel mismatch")
	}
	if err := peer.handleCallCancel(protocol.Envelope{Req: 9}); err != nil {
		t.Fatal(err)
	}
	peer.cleanup()
}

func waitLoop(p async.PromiseInterface[struct{}]) error {
	_, err := async.Await(p)
	return err
}

func TestExtractToServerSuccessAndCached(t *testing.T) {
	srv := newDetachedServer()
	pSrv, pCli := net.Pipe()
	defer pSrv.Close()
	defer pCli.Close()
	peer := &peerConn{
		server:      srv,
		conn:        protocol.NewConn(pSrv),
		activeCalls: map[uint64]*EventNewCall{},
	}
	x := &extractState{peer: peer, allow: true}
	ev := &EventNewConnection{Conn: ConnInfo{ID: "1", Role: "r"}, x: x}
	if !ev.IsAllowExtract() {
		t.Fatal("extract should be allowed before delegation")
	}
	s1, err := ev.ExtractToServer()
	if err != nil || s1 == nil {
		t.Fatalf("extract failed: %v", err)
	}
	s2, err := ev.ExtractToServer()
	if err != nil || s2 != s1 {
		t.Fatal("cached extract server mismatch")
	}
	if ev.IsAllowExtract() {
		t.Fatal("extract must be disallowed after delegation")
	}
	if peer.getServer() != s1 {
		t.Fatal("peer server was not reassigned")
	}
}

func TestPeerHandshakeMessageAndCallHandlers(t *testing.T) {
	srv := newDetachedServer()
	var gotConn, gotMsg, gotCall bool
	srv.OnEvent(func(ev Event) {
		switch e := ev.(type) {
		case *EventNewConnection:
			gotConn = true
			if !e.IsAllowExtract() {
				t.Error("new connection should allow extract")
			}
		case *EventNewMessage:
			gotMsg = true
		case *EventNewCall:
			gotCall = true
			_ = e.Resolve(protocol.MetaOnly(map[string]any{"ok": true}))
		}
	})
	go func() { _, _ = async.Await(srv.Loop(500)) }()

	pSrv, pCli := net.Pipe()
	defer pSrv.Close()
	defer pCli.Close()
	peer := &peerConn{
		server:      srv,
		conn:        protocol.NewConn(pSrv),
		activeCalls: map[uint64]*EventNewCall{},
	}
	go peer.run()

	go func() {
		c := protocol.NewConn(pCli)
		_ = c.WriteEnvelope(protocol.OpConnHello, "", 0, map[string]any{"role": protocol.RoleClient})
		ack, _ := c.ReadEnvelope()
		connID := ack.Conn
		if id, ok := ack.Body["conn_id"].(string); ok {
			connID = id
		}
		_ = c.WriteEnvelope(protocol.OpMessageSend, connID, 1, map[string]any{"ping": "pong"})
		_, _ = c.ReadEnvelope()
		_ = c.WriteEnvelope(protocol.OpCallInvoke, connID, 2, map[string]any{"module": "echo"})
		_, _ = c.ReadEnvelope()
	}()

	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if gotConn && gotMsg && gotCall {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !gotConn || !gotMsg || !gotCall {
		t.Fatalf("events mismatch: conn=%v msg=%v call=%v", gotConn, gotMsg, gotCall)
	}
}

func TestPeerHandshakeErrorBranches(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	peer := &peerConn{
		server:      newDetachedServer(),
		conn:        protocol.NewConn(a),
		activeCalls: map[uint64]*EventNewCall{},
	}
	go func() {
		pc := protocol.NewConn(b)
		_ = pc.WriteEnvelope(protocol.OpPing, "", 0, nil)
	}()
	if err := peer.handshake(); err == nil {
		t.Fatal("expected wrong-op handshake error")
	}

	a2, b2 := net.Pipe()
	defer a2.Close()
	defer b2.Close()
	peer2 := &peerConn{
		server:      newDetachedServer(),
		conn:        protocol.NewConn(a2),
		activeCalls: map[uint64]*EventNewCall{},
	}
	go func() {
		pc := protocol.NewConn(b2)
		_ = pc.WriteEnvelope(protocol.OpConnHello, "", 0, map[string]any{"role": "server"})
	}()
	if err := peer2.handshake(); err == nil {
		t.Fatal("expected invalid role handshake error")
	}
}

func TestPeerCallRejectAndMessageSendError(t *testing.T) {
	srv := newDetachedServer()
	go func() { _, _ = async.Await(srv.Loop(200)) }()

	pSrv, pCli := net.Pipe()
	defer pSrv.Close()
	defer pCli.Close()
	peer := &peerConn{
		server:      srv,
		conn:        protocol.NewConn(pSrv),
		id:          "c1",
		role:        protocol.RoleClient,
		activeCalls: map[uint64]*EventNewCall{},
		extract:     &extractState{peer: nil, allow: false},
	}
	rejectDone := make(chan struct{})
	srv.OnEvent(func(ev Event) {
		if e, ok := ev.(*EventNewCall); ok {
			_ = e.Reject(nil)
			close(rejectDone)
		}
	})
	go func() {
		pc := protocol.NewConn(pCli)
		for i := 0; i < 2; i++ {
			if _, err := pc.ReadEnvelope(); err != nil {
				break
			}
		}
	}()
	if err := peer.handleMessageSend(protocol.Envelope{Req: 1, Body: map[string]any{"x": 1}}); err != nil {
		t.Fatal(err)
	}
	if err := peer.handleCallInvoke(protocol.Envelope{Req: 2, Body: map[string]any{"x": 1}}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-rejectDone:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("timed out waiting for call reject")
	}
	peer.cleanup()
}

func TestClientNewWithStreamOption(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	go func() {
		pc := protocol.NewConn(b)
		env, _ := pc.ReadEnvelope()
		if env.Op != protocol.OpConnHello {
			return
		}
		_ = pc.WriteEnvelope(protocol.OpConnHelloAck, "srv", 0, map[string]any{"conn_id": "srv"})
	}()
	c, err := NewClient(ClientOption{Stream: stream.FromNetConn(a, "test://")})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.GetStream() == nil || c.connID != "srv" {
		t.Fatalf("client stream handshake mismatch: id=%q", c.connID)
	}
}

func TestServerLoopTimeoutAndEmitClosed(t *testing.T) {
	s, err := NewServer(ServerOption{Stream: stream.FromReadWriteCloser(rwcOK{}, "x")})
	if err != nil {
		t.Fatal(err)
	}
	if err := waitLoop(s.Loop(30)); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s.emit(&EventNewMessage{Conn: ConnInfo{ID: "1"}, data: protocol.MetaOnly(nil)})
}

func TestEventNewCallRejectCallback(t *testing.T) {
	ev := &EventNewCall{}
	var rejected bool
	ev.rejectFn = func(err *CallRejectedError) error {
		rejected = true
		if err == nil || err.Code != "error" {
			t.Fatal("reject nil should use default error")
		}
		return nil
	}
	if err := ev.Reject(nil); err != nil || !rejected {
		t.Fatal("reject callback mismatch")
	}
}
