package async

import (
	"time"
)

func Await[T any](promise PromiseInterface[T]) (T, error) {
	var zero T
	for promise.IsPending() {
		time.Sleep(time.Millisecond)
	}
	if promise.IsRejected() {
		return zero, promise.Error()
	}
	return promise.Data(), nil
}

func Timeout[T any](promise PromiseInterface[T], timeoutMs int) PromiseInterface[T] {
	if timeoutMs <= 0 {
		return promise
	}
	p := NewPromise[T]()
	go func() {
		select {
		case <-time.After(time.Duration(timeoutMs) * time.Millisecond):
			p.Reject(&TimeoutError{AsyncError{Message: "timeout exceeded"}})
		case <-waitPromise(promise):
			v, err := Await(promise)
			if err != nil {
				p.Reject(err)
				return
			}
			p.Resolve(v)
		}
	}()
	return p
}

func Sleep(ms int) PromiseInterface[struct{}] {
	p := NewPromise[struct{}]()
	if ms < 0 {
		p.Reject(&AsyncError{Message: "sleep ms must be >= 0"})
		return p
	}
	go func() {
		time.Sleep(time.Duration(ms) * time.Millisecond)
		p.Resolve(struct{}{})
	}()
	return p
}

func waitPromise[T any](p PromiseInterface[T]) <-chan struct{} {
	if w, ok := p.(interface{ Done() <-chan struct{} }); ok {
		return w.Done()
	}
	ch := make(chan struct{})
	go func() {
		for p.IsPending() {
			time.Sleep(time.Millisecond)
		}
		close(ch)
	}()
	return ch
}
