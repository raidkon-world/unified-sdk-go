package servicebridge

import (
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/raidkon-world/unified-sdk-go/async"
	"github.com/raidkon-world/unified-sdk-go/servicebridge/protocol"
	"github.com/raidkon-world/unified-sdk-go/stream"
)

type Client struct {
	stream stream.Interface
	conn   *protocol.Conn
	connID string

	mu       sync.Mutex
	nextReq  uint64
	sendWait map[uint64]*async.Promise[bool]
	callWait map[uint64]*async.CallPromise[Data]
	closed   bool
	done     chan struct{}
}

func NewClient(opt ClientOption) (*Client, error) {
	var s stream.Interface
	if opt.Stream != nil {
		s = opt.Stream
	} else {
		if opt.Socket == "" {
			return nil, &SocketError{ServiceBridgeError{Message: "socket or stream is required"}}
		}
		us, err := stream.Connect(opt.Socket)
		if err != nil {
			return nil, err
		}
		s = us
	}
	c := &Client{
		stream:   s,
		conn:     protocol.NewConnFromStream(s),
		sendWait: make(map[uint64]*async.Promise[bool]),
		callWait: make(map[uint64]*async.CallPromise[Data]),
		done:     make(chan struct{}),
	}
	if err := c.handshake(); err != nil {
		s.Close()
		return nil, err
	}
	go c.readLoop()
	return c, nil
}

func (this *Client) handshake() error {
	if err := this.conn.WriteEnvelope(protocol.OpConnHello, "", 0, map[string]any{
		"role": protocol.RoleClient,
	}); err != nil {
		return err
	}
	env, err := this.conn.ReadEnvelope()
	if err != nil {
		return err
	}
	if env.Op != protocol.OpConnHelloAck {
		return &ProtocolError{ServiceBridgeError{Message: fmt.Sprintf("expected %s", protocol.OpConnHelloAck)}}
	}
	if id, ok := env.Body["conn_id"].(string); ok {
		this.connID = id
	} else {
		this.connID = env.Conn
	}
	return nil
}

func (this *Client) readLoop() {
	defer close(this.done)
	for {
		env, err := this.conn.ReadEnvelope()
		if err != nil {
			this.rejectAllPending(&ServiceBridgeError{Message: "connection closed"})
			return
		}
		this.dispatchInbound(env)
	}
}

func (this *Client) dispatchInbound(env protocol.Envelope) {
	switch env.Op {
	case protocol.OpMessageSendAck:
		this.mu.Lock()
		w := this.sendWait[env.Req]
		delete(this.sendWait, env.Req)
		this.mu.Unlock()
		if w != nil {
			w.Resolve(true)
		}
	case protocol.OpCallResolve:
		this.mu.Lock()
		w := this.callWait[env.Req]
		delete(this.callWait, env.Req)
		this.mu.Unlock()
		if w != nil {
			w.Resolve(protocol.DataFromBody(env.Body))
		}
	case protocol.OpCallReject:
		this.mu.Lock()
		w := this.callWait[env.Req]
		delete(this.callWait, env.Req)
		this.mu.Unlock()
		if w != nil {
			code, _ := env.Body["code"].(string)
			msg, _ := env.Body["message"].(string)
			meta, _ := env.Body["meta"].(map[string]any)
			w.Reject(&CallRejectedError{Code: code, Message: msg, Meta: meta})
		}
	case protocol.OpPing:
		_ = this.conn.WriteEnvelope(protocol.OpPong, this.connID, env.Req, nil)
	case protocol.OpPong:
	}
}

func (this *Client) nextReqID() uint64 {
	return atomic.AddUint64(&this.nextReq, 1)
}

func (this *Client) GetStream() stream.Interface {
	return this.stream
}

func (this *Client) Send(d Data) async.PromiseInterface[bool] {
	req := this.nextReqID()
	p := async.NewPromise[bool]()
	this.mu.Lock()
	if this.closed {
		this.mu.Unlock()
		p.Reject(&ServiceBridgeError{Message: "client is closed"})
		return p
	}
	this.sendWait[req] = p
	this.mu.Unlock()

	if err := this.conn.WriteEnvelope(protocol.OpMessageSend, this.connID, req, d.ToBody()); err != nil {
		this.mu.Lock()
		delete(this.sendWait, req)
		this.mu.Unlock()
		p.Reject(err)
	}
	return p
}

func (this *Client) Call(d Data) async.CallPromiseInterface[Data] {
	req := this.nextReqID()
	p := async.NewCallPromise[Data](func() {
		_ = this.conn.WriteEnvelope(protocol.OpCallCancel, this.connID, req, nil)
	})
	this.mu.Lock()
	if this.closed {
		this.mu.Unlock()
		p.Reject(&ServiceBridgeError{Message: "client is closed"})
		return p
	}
	this.callWait[req] = p
	this.mu.Unlock()

	if err := this.conn.WriteEnvelope(protocol.OpCallInvoke, this.connID, req, d.ToBody()); err != nil {
		this.mu.Lock()
		delete(this.callWait, req)
		this.mu.Unlock()
		p.Reject(err)
	}
	return p
}

func (this *Client) Close() {
	this.mu.Lock()
	if this.closed {
		this.mu.Unlock()
		return
	}
	this.closed = true
	sendWait := this.sendWait
	callWait := this.callWait
	this.sendWait = map[uint64]*async.Promise[bool]{}
	this.callWait = map[uint64]*async.CallPromise[Data]{}
	this.mu.Unlock()

	for _, p := range sendWait {
		p.Reject(&ServiceBridgeError{Message: "client is closed"})
	}
	for _, p := range callWait {
		p.Cancel()
	}
	this.conn.Close()
	<-this.done
}

func (this *Client) rejectAllPending(err error) {
	this.mu.Lock()
	sendWait := this.sendWait
	callWait := this.callWait
	this.sendWait = map[uint64]*async.Promise[bool]{}
	this.callWait = map[uint64]*async.CallPromise[Data]{}
	this.mu.Unlock()
	for _, p := range sendWait {
		p.Reject(err)
	}
	for _, p := range callWait {
		p.Reject(err)
	}
}
