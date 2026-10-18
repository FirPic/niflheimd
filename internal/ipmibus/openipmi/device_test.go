//go:build linux

package openipmi

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/FirPic/niflheimd/internal/ipmibus"
)

var _ ipmibus.Transport = (*Device)(nil)

func TestOpen_MissingDevice(t *testing.T) {
	const path = "/nonexistent/ipmi0"
	_, err := Open(path)
	if err == nil || !strings.Contains(err.Error(), path) {
		t.Fatalf("err = %v, want an error naming %s", err, path)
	}
}

func TestSend_ContextAlreadyCancelled(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()

	d := &Device{f: r}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	done := make(chan error, 1)
	go func() {
		_, err := d.Send(ctx, ipmibus.Request{NetFn: 0x06, Cmd: 0x01})
		done <- err
	}()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Send did not return promptly")
	}
}
