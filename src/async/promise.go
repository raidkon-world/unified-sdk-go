package async

import (
	"fmt"
	"sync"
)

type PromiseInterface[T any] interface {
	IsPending() bool
	IsFulfilled() bool
	IsRejected() bool
	Data() T
	Error() error
}

type CallPromiseInterface[T any] interface {
	PromiseInterface[T]
	Cancel()
}

type Promise[T any] struct {
	mu    sync.RWMutex
	done  chan struct{}
	state int
	data  T
	err   error
}

func NewPromise[T any]() *Promise[T] {
	return &Promise[T]{done: make(chan struct{})}
}

func Fulfilled[T any](v T) PromiseInterface[T] {
	p := NewPromise[T]()
	p.Resolve(v)
	return p
}

func Rejected[T any](err error) PromiseInterface[T] {
	p := NewPromise[T]()
	p.Reject(err)
	return p
}

func (this *Promise[T]) Resolve(v T) bool {
	this.mu.Lock()
	defer this.mu.Unlock()
	if this.state != 0 {
		return false
	}
	this.data = v
	this.state = 1
	close(this.done)
	return true
}

func (this *Promise[T]) Reject(err error) bool {
	this.mu.Lock()
	defer this.mu.Unlock()
	if this.state != 0 {
		return false
	}
	if err == nil {
		err = fmt.Errorf("promise rejected")
	}
	this.err = err
	this.state = 2
	close(this.done)
	return true
}

func (this *Promise[T]) IsPending() bool {
	this.mu.RLock()
	defer this.mu.RUnlock()
	return this.state == 0
}
func (this *Promise[T]) IsFulfilled() bool {
	this.mu.RLock()
	defer this.mu.RUnlock()
	return this.state == 1
}
func (this *Promise[T]) IsRejected() bool {
	this.mu.RLock()
	defer this.mu.RUnlock()
	return this.state == 2
}
func (this *Promise[T]) Done() <-chan struct{} { return this.done }

func (this *Promise[T]) Data() T {
	this.mu.RLock()
	defer this.mu.RUnlock()
	if this.state != 1 {
		panic("promise is not fulfilled")
	}
	return this.data
}

func (this *Promise[T]) Error() error {
	this.mu.RLock()
	defer this.mu.RUnlock()
	if this.state != 2 {
		panic("promise is not rejected")
	}
	return this.err
}

type CallPromise[T any] struct {
	*Promise[T]
	cancelOnce sync.Once
	cancelFn   func()
}

func NewCallPromise[T any](cancelFn func()) *CallPromise[T] {
	return &CallPromise[T]{Promise: NewPromise[T](), cancelFn: cancelFn}
}

func (this *CallPromise[T]) Cancel() {
	this.cancelOnce.Do(func() {
		if this.cancelFn != nil {
			this.cancelFn()
		}
		_ = this.Reject(&CallCancelledError{AsyncError{Message: "call cancelled"}})
	})
}
