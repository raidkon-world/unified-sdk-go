package servicebridge

import (
	"fmt"
	"sync"

	"github.com/raidkon-world/unified-sdk-go/servicebridge/protocol"
)

type peerConn struct {
	serverMu sync.RWMutex
	server   *Server
	conn     *protocol.Conn
	id       string
	role     string

	mu          sync.Mutex
	activeCalls map[uint64]*EventNewCall
	extract     *extractState
}

func (this *peerConn) setServer(s *Server) {
	this.serverMu.Lock()
	this.server = s
	this.serverMu.Unlock()
}

func (this *peerConn) getServer() *Server {
	this.serverMu.RLock()
	defer this.serverMu.RUnlock()
	return this.server
}

func (this *peerConn) run() {
	defer this.cleanup()
	if err := this.handshake(); err != nil {
		return
	}
	for {
		env, err := this.conn.ReadEnvelope()
		if err != nil {
			return
		}
		if err := this.dispatch(env); err != nil {
			return
		}
	}
}

func (this *peerConn) cleanup() {
	this.mu.Lock()
	calls := this.activeCalls
	this.activeCalls = nil
	this.mu.Unlock()

	for _, c := range calls {
		c.markCanceled()
	}
	_ = this.conn.Close()
}

func (this *peerConn) handshake() error {
	env, err := this.conn.ReadEnvelope()
	if err != nil {
		return err
	}
	if env.Op != protocol.OpConnHello {
		return fmt.Errorf("%w: expected %s, got %s", &ProtocolError{ServiceBridgeError{Message: "protocol error"}}, protocol.OpConnHello, env.Op)
	}
	role, _ := env.Body["role"].(string)
	if role != "" && role != protocol.RoleClient {
		return fmt.Errorf("%w: invalid role %q", &ProtocolError{ServiceBridgeError{Message: "protocol error"}}, role)
	}
	this.role = protocol.RoleClient
	this.id = this.getServer().nextConnID()

	if err := this.conn.WriteEnvelope(protocol.OpConnHelloAck, this.id, 0, map[string]any{
		"conn_id": this.id,
	}); err != nil {
		return err
	}
	this.extract = &extractState{peer: this, allow: true}
	this.getServer().emit(&EventNewConnection{Conn: ConnInfo{ID: this.id, Role: this.role}, x: this.extract})
	return nil
}

func (this *peerConn) dispatch(env protocol.Envelope) error {
	switch env.Op {
	case protocol.OpMessageSend:
		return this.handleMessageSend(env)
	case protocol.OpCallInvoke:
		return this.handleCallInvoke(env)
	case protocol.OpCallCancel:
		return this.handleCallCancel(env)
	case protocol.OpPing:
		return this.conn.WriteEnvelope(protocol.OpPong, this.id, env.Req, nil)
	case protocol.OpPong:
		return nil
	default:
		return fmt.Errorf("%w: unexpected op %q", &ProtocolError{ServiceBridgeError{Message: "protocol error"}}, env.Op)
	}
}

func (this *peerConn) handleMessageSend(env protocol.Envelope) error {
	data := protocol.DataFromBody(env.Body)
	if err := this.conn.WriteEnvelope(protocol.OpMessageSendAck, this.id, env.Req, nil); err != nil {
		return err
	}
	ev := &EventNewMessage{Conn: ConnInfo{ID: this.id, Role: this.role}, data: data, x: this.extract}
	go this.getServer().emit(ev)
	return nil
}

func (this *peerConn) handleCallInvoke(env protocol.Envelope) error {
	data := protocol.DataFromBody(env.Body)
	ev := &EventNewCall{
		Conn: ConnInfo{ID: this.id, Role: this.role},
		data: data,
		x:    this.extract,
	}
	ev.resolveFn = func(d Data) error {
		this.mu.Lock()
		delete(this.activeCalls, env.Req)
		this.mu.Unlock()
		return this.conn.WriteEnvelope(protocol.OpCallResolve, this.id, env.Req, d.ToBody())
	}
	ev.rejectFn = func(err *CallRejectedError) error {
		this.mu.Lock()
		delete(this.activeCalls, env.Req)
		this.mu.Unlock()
		if err == nil {
			err = &CallRejectedError{Code: "error", Message: "call rejected"}
		}
		body := map[string]any{"code": err.Code, "message": err.Message}
		if err.Meta != nil {
			body["meta"] = err.Meta
		}
		return this.conn.WriteEnvelope(protocol.OpCallReject, this.id, env.Req, body)
	}
	this.mu.Lock()
	this.activeCalls[env.Req] = ev
	this.mu.Unlock()
	go this.getServer().emit(ev)
	return nil
}

func (this *peerConn) handleCallCancel(env protocol.Envelope) error {
	this.mu.Lock()
	ev, ok := this.activeCalls[env.Req]
	if ok {
		delete(this.activeCalls, env.Req)
	}
	this.mu.Unlock()
	if ok && ev != nil {
		ev.markCanceled()
	}
	return nil
}
