// Package ipmibus serializes every request to the BMC through one worker.
package ipmibus

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// ErrClosed is returned by Do once the bus has been closed.
var ErrClosed = errors.New("ipmibus: bus closed")

// Request is a raw IPMI command.
type Request struct {
	NetFn, Cmd byte
	Data       []byte
}

// Response is a raw IPMI reply; Data excludes the completion code.
type Response struct {
	CompletionCode byte
	Data           []byte
}

// Transport sends one request to the BMC and waits for its reply.
type Transport interface {
	Send(ctx context.Context, req Request) (Response, error)
}

// Priority orders requests waiting on the bus.
type Priority int

const (
	Normal Priority = iota
	High
)

// Commander is what callers use to talk to the BMC.
type Commander interface {
	Do(ctx context.Context, p Priority, req Request) (Response, error)
}

// CompletionError reports a non-zero IPMI completion code.
type CompletionError struct{ Code byte }

func (e *CompletionError) Error() string {
	return fmt.Sprintf("ipmi completion code %#02x", e.Code)
}

type result struct {
	resp Response
	err  error
}

type pending struct {
	ctx   context.Context
	req   Request
	reply chan result
}

// Bus owns the transport and sends one request at a time.
type Bus struct {
	transport   Transport
	minInterval time.Duration

	mu     sync.Mutex
	cond   *sync.Cond
	queue  []*pending
	closed bool
	done   chan struct{}
}

// New starts the worker; call Close to stop it.
func New(t Transport, minInterval time.Duration) *Bus {
	b := &Bus{transport: t, minInterval: minInterval, done: make(chan struct{})}
	b.cond = sync.NewCond(&b.mu)
	go b.run()
	return b
}

// Do queues req and waits for its reply.
func (b *Bus) Do(ctx context.Context, p Priority, req Request) (Response, error) {
	if err := ctx.Err(); err != nil {
		return Response{}, err
	}
	pd := &pending{ctx: ctx, req: req, reply: make(chan result, 1)}
	if err := b.enqueue(p, pd); err != nil {
		return Response{}, err
	}

	select {
	case r := <-pd.reply:
		return r.resp, r.err
	case <-ctx.Done():
		return Response{}, ctx.Err()
	}
}

// Close stops the worker and fails every queued request with ErrClosed.
func (b *Bus) Close() {
	b.mu.Lock()
	if !b.closed {
		b.closed = true
		for _, pd := range b.queue {
			pd.reply <- result{err: ErrClosed}
		}
		b.queue = nil
		b.cond.Broadcast()
	}
	b.mu.Unlock()
	<-b.done
}

func (b *Bus) enqueue(_ Priority, pd *pending) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return ErrClosed
	}
	b.queue = append(b.queue, pd)
	b.cond.Signal()
	return nil
}

func (b *Bus) next() *pending {
	b.mu.Lock()
	defer b.mu.Unlock()
	for !b.closed && len(b.queue) == 0 {
		b.cond.Wait()
	}
	if b.closed {
		return nil
	}
	pd := b.queue[0]
	b.queue = b.queue[1:]
	return pd
}

func (b *Bus) run() {
	defer close(b.done)
	var last time.Time
	for {
		pd := b.next()
		if pd == nil {
			return
		}
		if err := pd.ctx.Err(); err != nil {
			pd.reply <- result{err: err}
			continue
		}
		if err := b.waitInterval(pd.ctx, last); err != nil {
			pd.reply <- result{err: err}
			continue
		}
		pd.reply <- b.send(pd)
		last = time.Now()
	}
}

func (b *Bus) waitInterval(ctx context.Context, last time.Time) error {
	wait := b.minInterval - time.Since(last)
	if wait <= 0 {
		return nil
	}
	select {
	case <-time.After(wait):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (b *Bus) send(pd *pending) result {
	resp, err := b.transport.Send(pd.ctx, pd.req)
	if err != nil {
		return result{err: err}
	}
	if resp.CompletionCode != 0 {
		return result{resp: resp, err: &CompletionError{Code: resp.CompletionCode}}
	}
	return result{resp: resp}
}
