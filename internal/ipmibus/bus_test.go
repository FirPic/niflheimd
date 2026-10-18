package ipmibus

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeTransport struct {
	mu          sync.Mutex
	reqs        []Request
	times       []time.Time
	inflight    int32
	maxInflight int32
	code        byte
	gate        chan struct{}
	entered     chan struct{}
}

func newFakeTransport() *fakeTransport {
	return &fakeTransport{entered: make(chan struct{}, 64)}
}

func (f *fakeTransport) Send(ctx context.Context, req Request) (Response, error) {
	n := atomic.AddInt32(&f.inflight, 1)
	defer atomic.AddInt32(&f.inflight, -1)
	for {
		m := atomic.LoadInt32(&f.maxInflight)
		if n <= m || atomic.CompareAndSwapInt32(&f.maxInflight, m, n) {
			break
		}
	}

	f.mu.Lock()
	f.reqs = append(f.reqs, req)
	f.times = append(f.times, time.Now())
	f.mu.Unlock()
	f.entered <- struct{}{}

	if f.gate != nil {
		<-f.gate
	}
	return Response{CompletionCode: f.code}, nil
}

func (f *fakeTransport) sent() []Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Request(nil), f.reqs...)
}

func TestBus_SerializesRequests(t *testing.T) {
	ft := newFakeTransport()
	b := New(ft, 0)
	defer b.Close()

	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if _, err := b.Do(context.Background(), Normal, Request{NetFn: 0x06, Cmd: byte(i)}); err != nil {
				t.Errorf("Do: %v", err)
			}
		}(i)
	}
	wg.Wait()

	if got := atomic.LoadInt32(&ft.maxInflight); got != 1 {
		t.Errorf("max concurrent Send = %d, want 1", got)
	}
	if got := len(ft.sent()); got != 5 {
		t.Errorf("sent %d requests, want 5", got)
	}
}

func TestBus_EnforcesMinInterval(t *testing.T) {
	const interval = 50 * time.Millisecond
	ft := newFakeTransport()
	b := New(ft, interval)
	defer b.Close()

	for i := 0; i < 3; i++ {
		if _, err := b.Do(context.Background(), Normal, Request{}); err != nil {
			t.Fatalf("Do: %v", err)
		}
	}

	for i := 1; i < len(ft.times); i++ {
		if gap := ft.times[i].Sub(ft.times[i-1]); gap < interval {
			t.Errorf("gap %d = %v, want >= %v", i, gap, interval)
		}
	}
}

func TestBus_CompletionError(t *testing.T) {
	ft := newFakeTransport()
	ft.code = 0xC1
	b := New(ft, 0)
	defer b.Close()

	_, err := b.Do(context.Background(), Normal, Request{})
	var ce *CompletionError
	if !errors.As(err, &ce) {
		t.Fatalf("err = %v, want *CompletionError", err)
	}
	if ce.Code != 0xC1 {
		t.Errorf("Code = %#x, want 0xC1", ce.Code)
	}
}

func TestBus_ContextCancelledWhileQueued(t *testing.T) {
	ft := newFakeTransport()
	ft.gate = make(chan struct{})
	b := New(ft, 0)
	defer b.Close()

	first := make(chan error, 1)
	go func() {
		_, err := b.Do(context.Background(), Normal, Request{Cmd: 1})
		first <- err
	}()
	<-ft.entered

	ctx, cancel := context.WithCancel(context.Background())
	second := make(chan error, 1)
	go func() {
		_, err := b.Do(ctx, Normal, Request{Cmd: 2})
		second <- err
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()

	if err := <-second; !errors.Is(err, context.Canceled) {
		t.Errorf("second err = %v, want context.Canceled", err)
	}
	ft.gate <- struct{}{}
	if err := <-first; err != nil {
		t.Errorf("first err = %v", err)
	}
	if got := ft.sent(); len(got) != 1 || got[0].Cmd != 1 {
		t.Errorf("sent = %+v, want only the first request", got)
	}
}

func TestBus_HighPriorityJumpsQueue(t *testing.T) {
	ft := newFakeTransport()
	ft.gate = make(chan struct{})
	b := New(ft, 0)
	defer b.Close()

	submit := func(p Priority, cmd byte) {
		go func() { _, _ = b.Do(context.Background(), p, Request{Cmd: cmd}) }()
		time.Sleep(30 * time.Millisecond)
	}
	submit(Normal, 1)
	<-ft.entered
	submit(Normal, 2)
	submit(Normal, 3)
	submit(High, 4)

	for i := 0; i < 4; i++ {
		ft.gate <- struct{}{}
		if i < 3 {
			<-ft.entered
		}
	}

	var got []byte
	for _, r := range ft.sent() {
		got = append(got, r.Cmd)
	}
	if want := []byte{1, 4, 2, 3}; string(got) != string(want) {
		t.Errorf("send order = %v, want %v", got, want)
	}
}

func TestBus_CloseFailsQueuedRequests(t *testing.T) {
	ft := newFakeTransport()
	ft.gate = make(chan struct{})
	b := New(ft, 0)

	go func() { _, _ = b.Do(context.Background(), Normal, Request{Cmd: 1}) }()
	<-ft.entered

	queued := make(chan error, 1)
	go func() {
		_, err := b.Do(context.Background(), Normal, Request{Cmd: 2})
		queued <- err
	}()
	time.Sleep(30 * time.Millisecond)

	closed := make(chan struct{})
	go func() { b.Close(); close(closed) }()

	select {
	case err := <-queued:
		if !errors.Is(err, ErrClosed) {
			t.Errorf("queued err = %v, want ErrClosed", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("queued Do did not return after Close")
	}
	ft.gate <- struct{}{}
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not return")
	}
}

func TestBus_DoAfterClose(t *testing.T) {
	b := New(newFakeTransport(), 0)
	b.Close()
	if _, err := b.Do(context.Background(), Normal, Request{}); !errors.Is(err, ErrClosed) {
		t.Errorf("err = %v, want ErrClosed", err)
	}
}

func TestBus_SetMinInterval(t *testing.T) {
	ft := newFakeTransport()
	b := New(ft, 0)
	defer b.Close()

	b.SetMinInterval(50 * time.Millisecond)
	for i := 0; i < 2; i++ {
		if _, err := b.Do(context.Background(), Normal, Request{}); err != nil {
			t.Fatalf("Do: %v", err)
		}
	}
	if gap := ft.times[1].Sub(ft.times[0]); gap < 50*time.Millisecond {
		t.Errorf("gap = %v, want >= 50ms after SetMinInterval", gap)
	}
}
