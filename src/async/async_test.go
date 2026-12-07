package async

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

type noDonePromise[T any] struct {
	done  chan struct{}
	value T
	err   error
}

func newNoDonePromise[T any]() *noDonePromise[T] {
	return &noDonePromise[T]{done: make(chan struct{})}
}

func (this *noDonePromise[T]) Resolve(v T) {
	this.value = v
	close(this.done)
}

func (this *noDonePromise[T]) Reject(err error) {
	this.err = err
	close(this.done)
}

func (this *noDonePromise[T]) IsPending() bool {
	select {
	case <-this.done:
		return false
	default:
		return true
	}
}
func (this *noDonePromise[T]) IsFulfilled() bool {
	return !this.IsPending() && this.err == nil
}
func (this *noDonePromise[T]) IsRejected() bool {
	return !this.IsPending() && this.err != nil
}
func (this *noDonePromise[T]) Data() T      { return this.value }
func (this *noDonePromise[T]) Error() error { return this.err }

func TestErrorsFormatting(t *testing.T) {
	if (&AsyncError{}).Error() != "async error" {
		t.Fatal("default async error message mismatch")
	}
	if (&TimeoutError{AsyncError{Message: "x"}}).Error() != "x" {
		t.Fatal("embedded timeout error message mismatch")
	}
	if (&CallCancelledError{AsyncError{Message: "y"}}).Error() != "y" {
		t.Fatal("embedded cancel error message mismatch")
	}
	if (&AggregateError{}).Error() != "aggregate error" {
		t.Fatal("empty aggregate error mismatch")
	}
	if (&AggregateError{Errors: []error{errors.New("first")}}).Error() != "first" {
		t.Fatal("aggregate first error mismatch")
	}
}

func TestPromiseLifecycleAndGuards(t *testing.T) {
	p := NewPromise[int]()
	if !p.IsPending() || p.IsFulfilled() || p.IsRejected() {
		t.Fatal("new promise state mismatch")
	}
	if !p.Resolve(7) {
		t.Fatal("expected first resolve to succeed")
	}
	if p.Resolve(8) {
		t.Fatal("second resolve must fail")
	}
	if p.Reject(errors.New("x")) {
		t.Fatal("reject after resolve must fail")
	}
	if !p.IsFulfilled() || p.Data() != 7 {
		t.Fatal("fulfilled promise data mismatch")
	}
}

func TestPromiseRejectNilAndPanicGuards(t *testing.T) {
	rej := NewPromise[int]()
	if !rej.Reject(nil) {
		t.Fatal("reject should succeed")
	}
	if !rej.IsRejected() || rej.Error() == nil || rej.Error().Error() != "promise rejected" {
		t.Fatal("reject nil default error mismatch")
	}
	if rej.Resolve(1) {
		t.Fatal("resolve after reject must fail")
	}

	fulfilled := Fulfilled(10).(*Promise[int])
	rejected := Rejected[int](errors.New("bad")).(*Promise[int])

	expectPanic(t, func() { _ = fulfilled.Error() })
	expectPanic(t, func() { _ = rejected.Data() })
}

func TestAwaitTimeoutSleepAndWaitPromiseFallback(t *testing.T) {
	ok, err := Await(Fulfilled("ok"))
	if err != nil || ok != "ok" {
		t.Fatalf("await fulfilled mismatch: %q %v", ok, err)
	}
	_, err = Await(Rejected[string](errors.New("boom")))
	if err == nil || err.Error() != "boom" {
		t.Fatalf("await rejected mismatch: %v", err)
	}

	base := NewPromise[int]()
	timeout := Timeout[int](base, 5)
	time.Sleep(15 * time.Millisecond)
	_, err = Await(timeout)
	if err == nil || err.Error() != "timeout exceeded" {
		t.Fatalf("timeout error mismatch: %v", err)
	}

	base2 := NewPromise[int]()
	wrapped := Timeout[int](base2, 50)
	go func() {
		time.Sleep(5 * time.Millisecond)
		base2.Resolve(33)
	}()
	v, err := Await(wrapped)
	if err != nil || v != 33 {
		t.Fatalf("timeout pass-through mismatch: %d %v", v, err)
	}
	baseErr := NewPromise[int]()
	wrappedErr := Timeout[int](baseErr, 50)
	go func() {
		time.Sleep(5 * time.Millisecond)
		baseErr.Reject(errors.New("wrapped"))
	}()
	_, err = Await(wrappedErr)
	if err == nil || err.Error() != "wrapped" {
		t.Fatalf("timeout wrapped rejection mismatch: %v", err)
	}

	base3 := Fulfilled(5)
	if Timeout(base3, 0) != base3 {
		t.Fatal("non-positive timeout must return original promise")
	}

	sleepErr := Sleep(-1)
	_, err = Await(sleepErr)
	if err == nil || err.Error() != "sleep ms must be >= 0" {
		t.Fatalf("negative sleep error mismatch: %v", err)
	}
	_, err = Await(Sleep(1))
	if err != nil {
		t.Fatalf("sleep success mismatch: %v", err)
	}

	noDone := newNoDonePromise[int]()
	go func() {
		time.Sleep(2 * time.Millisecond)
		noDone.Resolve(9)
	}()
	v, err = Await(Timeout[int](noDone, 100))
	if err != nil || v != 9 {
		t.Fatalf("waitPromise fallback mismatch: %d %v", v, err)
	}
}

func TestCombinatorsAllAnyRaceSettledAndCancel(t *testing.T) {
	all, err := All([]PromiseInterface[int]{Fulfilled(1), Fulfilled(2)})
	if err != nil || len(all) != 2 || all[0] != 1 || all[1] != 2 {
		t.Fatalf("all mismatch: %v %v", all, err)
	}
	empty, err := All[int](nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("all empty mismatch: %v %v", empty, err)
	}

	var cancelled int32
	c1 := NewCallPromise[int](func() { atomic.AddInt32(&cancelled, 1) })
	c2 := NewCallPromise[int](func() { atomic.AddInt32(&cancelled, 1) })
	c1.Resolve(3)
	c2.Reject(errors.New("bad"))
	_, err = All([]PromiseInterface[int]{c1, c2})
	if err == nil || atomic.LoadInt32(&cancelled) != 2 {
		t.Fatalf("all cancel mismatch: err=%v cancelled=%d", err, cancelled)
	}

	settled := AllSettled([]PromiseInterface[int]{Fulfilled(7), Rejected[int](errors.New("x"))})
	if len(settled) != 2 || settled[0].Status != "fulfilled" || settled[1].Status != "rejected" {
		t.Fatalf("allSettled mismatch: %+v", settled)
	}

	anyV, err := Any([]PromiseInterface[int]{Rejected[int](errors.New("e1")), Fulfilled(11)})
	if err != nil || anyV != 11 {
		t.Fatalf("any success mismatch: %d %v", anyV, err)
	}
	_, err = Any[int](nil)
	if err == nil || err.Error() != "aggregate error" {
		t.Fatalf("any empty mismatch: %v", err)
	}
	_, err = Any([]PromiseInterface[int]{Rejected[int](errors.New("a")), Rejected[int](errors.New("b"))})
	agg, ok := err.(*AggregateError)
	if !ok || len(agg.Errors) != 2 {
		t.Fatalf("any aggregate mismatch: %T %v", err, err)
	}

	slowReject := NewPromise[int]()
	go func() {
		time.Sleep(5 * time.Millisecond)
		slowReject.Reject(errors.New("late"))
	}()
	raceV, err := Race([]PromiseInterface[int]{Fulfilled(15), slowReject})
	if err != nil || raceV != 15 {
		t.Fatalf("race mismatch: %d %v", raceV, err)
	}
	_, err = Race[int](nil)
	if err == nil || err.Error() != "aggregate error" {
		t.Fatalf("race empty mismatch: %v", err)
	}
}

func TestCallPromiseCancelSingleShot(t *testing.T) {
	var called int32
	p := NewCallPromise[int](func() { atomic.AddInt32(&called, 1) })
	p.Cancel()
	p.Cancel()
	if atomic.LoadInt32(&called) != 1 {
		t.Fatalf("cancel function called %d times", called)
	}
	if !p.IsRejected() {
		t.Fatal("cancel should reject promise")
	}
	if p.Error().Error() != "call cancelled" {
		t.Fatalf("cancel error mismatch: %v", p.Error())
	}
}

func expectPanic(t *testing.T, fn func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic")
		}
	}()
	fn()
}
