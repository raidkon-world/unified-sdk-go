package servicebridge

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/raidkon-world/unified-sdk-go/async"
	"github.com/raidkon-world/unified-sdk-go/servicebridge/protocol"
	"github.com/raidkon-world/unified-sdk-go/stream"
)

type Server struct {
	path string
	ln   *stream.UnixListener
	in   chan stream.Interface

	mu      sync.Mutex
	onEvent []func(Event)
	connSeq uint64
	closed  bool
}

func NewServer(opt ServerOption) (*Server, error) {
	s := &Server{
		path: opt.Socket,
		in:   make(chan stream.Interface, 8),
	}
	if opt.Stream != nil {
		s.in <- opt.Stream
		return s, nil
	}
	if opt.Socket == "" {
		return nil, &SocketError{ServiceBridgeError{Message: "socket or stream is required"}}
	}
	ln, err := stream.Listen(opt.Socket)
	if err != nil {
		return nil, err
	}
	s.ln = ln
	return s, nil
}

func newDetachedServer() *Server {
	return &Server{in: make(chan stream.Interface, 8)}
}

func (this *Server) OnEvent(callback func(Event)) {
	this.mu.Lock()
	this.onEvent = append(this.onEvent, callback)
	this.mu.Unlock()
}

func (this *Server) Close() {
	this.mu.Lock()
	if this.closed {
		this.mu.Unlock()
		return
	}
	this.closed = true
	handlers := this.onEvent
	this.onEvent = nil
	this.mu.Unlock()
	_ = handlers
	if this.ln != nil {
		_ = this.ln.Close()
	}
	close(this.in)
}

func (this *Server) Loop(ms int) async.PromiseInterface[struct{}] {
	p := async.NewPromise[struct{}]()
	go func() {
		var timeout <-chan time.Time
		if ms > 0 {
			timeout = time.After(time.Duration(ms) * time.Millisecond)
		}
		for {
			if this.isClosed() {
				p.Resolve(struct{}{})
				return
			}
			if timeout != nil {
				select {
				case <-timeout:
					p.Resolve(struct{}{})
					return
				default:
				}
			}

			if this.ln != nil {
				conn, err := this.ln.Accept()
				if err == nil {
					this.runPeer(conn)
				} else if this.isClosed() {
					p.Resolve(struct{}{})
					return
				} else {
					time.Sleep(5 * time.Millisecond)
				}
				continue
			}

			select {
			case conn, ok := <-this.in:
				if !ok {
					p.Resolve(struct{}{})
					return
				}
				this.runPeer(conn)
			case <-time.After(10 * time.Millisecond):
			}
		}
	}()
	return p
}

func (this *Server) isClosed() bool {
	this.mu.Lock()
	defer this.mu.Unlock()
	return this.closed
}

func (this *Server) runPeer(raw stream.Interface) {
	peer := &peerConn{
		server:      this,
		conn:        protocol.NewConnFromStream(raw),
		activeCalls: make(map[uint64]*EventNewCall),
	}
	go peer.run()
}

func (this *Server) emit(ev Event) {
	this.mu.Lock()
	handlers := append([]func(Event){}, this.onEvent...)
	closed := this.closed
	this.mu.Unlock()
	if closed {
		return
	}
	for _, h := range handlers {
		h(ev)
	}
}

func (this *Server) nextConnID() string {
	n := atomic.AddUint64(&this.connSeq, 1)
	return fmt.Sprintf("c%d", n)
}
