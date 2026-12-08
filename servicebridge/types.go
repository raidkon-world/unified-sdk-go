package servicebridge

import (
	"sync"

	"github.com/raidkon-world/unified-sdk-go/servicebridge/protocol"
)

// Data is an alias for protocol.Data.
type Data = protocol.Data

// ConnInfo identifies a peer connection.
type ConnInfo struct {
	ID   string
	Role string
}

// Event is a server-side event from client connections.
type Event interface {
	event()
	EventType() string
}

const (
	EventTypeNewConnection = "newConnection"
	EventTypeNewMessage    = "newMessage"
	EventTypeNewCall       = "newCall"
)

const (
	FormatRaw = 1
	FormatBin = 2
)

type Blob struct {
	payload []byte
	format  int
}

func NewBlob(payload []byte, format int) *Blob {
	if format == 0 {
		format = FormatRaw
	}
	return &Blob{payload: payload, format: format}
}

func (this *Blob) Format() int   { return this.format }
func (this *Blob) Bytes() []byte { return this.payload }

type extractState struct {
	mu        sync.Mutex
	peer      *peerConn
	allow     bool
	extracted *Server
}

func (this *extractState) IsAllowExtract() bool {
	this.mu.Lock()
	defer this.mu.Unlock()
	return this.allow && this.peer != nil
}

func (this *extractState) ExtractToServer() (*Server, error) {
	this.mu.Lock()
	defer this.mu.Unlock()
	if this.extracted != nil {
		return this.extracted, nil
	}
	if !this.allow || this.peer == nil {
		return nil, &ServiceBridgeError{Message: "extract is not allowed"}
	}
	s := newDetachedServer()
	this.peer.setServer(s)
	this.allow = false
	this.extracted = s
	return s, nil
}

type EventNewConnection struct {
	Conn ConnInfo
	x    *extractState
}

func (this *EventNewConnection) event()            { _ = EventTypeNewConnection }
func (this *EventNewConnection) EventType() string { return EventTypeNewConnection }
func (this *EventNewConnection) IsAllowExtract() bool {
	return this.x != nil && this.x.IsAllowExtract()
}
func (this *EventNewConnection) ExtractToServer() (*Server, error) {
	if this.x == nil {
		return nil, &ServiceBridgeError{Message: "extract is not available"}
	}
	return this.x.ExtractToServer()
}

type EventNewMessage struct {
	Conn ConnInfo
	data Data
	x    *extractState
}

func (this *EventNewMessage) event()               { _ = EventTypeNewMessage }
func (this *EventNewMessage) EventType() string    { return EventTypeNewMessage }
func (this *EventNewMessage) Data() Data           { return this.data }
func (this *EventNewMessage) IsAllowExtract() bool { return this.x != nil && this.x.IsAllowExtract() }
func (this *EventNewMessage) ExtractToServer() (*Server, error) {
	if this.x == nil {
		return nil, &ServiceBridgeError{Message: "extract is not available"}
	}
	return this.x.ExtractToServer()
}

type EventNewCall struct {
	Conn ConnInfo
	data Data
	x    *extractState

	mu        sync.Mutex
	canceled  bool
	done      bool
	resolveFn func(Data) error
	rejectFn  func(*CallRejectedError) error
}

func (this *EventNewCall) event()               { _ = EventTypeNewCall }
func (this *EventNewCall) EventType() string    { return EventTypeNewCall }
func (this *EventNewCall) Data() Data           { return this.data }
func (this *EventNewCall) IsAllowExtract() bool { return this.x != nil && this.x.IsAllowExtract() }
func (this *EventNewCall) ExtractToServer() (*Server, error) {
	if this.x == nil {
		return nil, &ServiceBridgeError{Message: "extract is not available"}
	}
	return this.x.ExtractToServer()
}

func (this *EventNewCall) IsCanceled() bool {
	this.mu.Lock()
	defer this.mu.Unlock()
	return this.canceled
}

func (this *EventNewCall) markCanceled() {
	this.mu.Lock()
	this.canceled = true
	this.mu.Unlock()
}

func (this *EventNewCall) Resolve(d Data) error {
	this.mu.Lock()
	if this.canceled || this.done {
		this.mu.Unlock()
		return nil
	}
	this.done = true
	fn := this.resolveFn
	this.mu.Unlock()
	if fn == nil {
		return &ServiceBridgeError{Message: "resolve handler is missing"}
	}
	return fn(d)
}

func (this *EventNewCall) Reject(err *CallRejectedError) error {
	this.mu.Lock()
	if this.canceled || this.done {
		this.mu.Unlock()
		return nil
	}
	this.done = true
	fn := this.rejectFn
	this.mu.Unlock()
	if fn == nil {
		return &ServiceBridgeError{Message: "reject handler is missing"}
	}
	if err == nil {
		err = &CallRejectedError{Code: "error", Message: "call rejected"}
	}
	return fn(err)
}
