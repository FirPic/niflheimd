//go:build linux

package openipmi

import (
	"context"
	"errors"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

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

// fakeKernel plays the OpenIPMI driver: replies lists, in order, what each
// receive ioctl returns. A reply with msgid 0 is addressed to the request.
type fakeKernel struct {
	sentID  int64
	replies []fakeReply
}

type fakeReply struct {
	foreignID int64 // msgid of someone else's reply; 0 means ours
	errno     error
	data      []byte
}

func (k *fakeKernel) ioctl(request uintptr, arg unsafe.Pointer) error {
	if request == ioctlSendCommand {
		k.sentID = (*ipmiReq)(arg).msgid
		return nil
	}
	if len(k.replies) == 0 {
		return syscall.EAGAIN
	}
	reply := k.replies[0]
	if len(k.replies) > 1 {
		k.replies = k.replies[1:]
	}
	if reply.errno != nil {
		return reply.errno
	}
	recv := (*ipmiRecv)(arg)
	recv.msgid = reply.foreignID
	if recv.msgid == 0 {
		recv.msgid = k.sentID
	}
	copy(unsafe.Slice(recv.msg.data, recvBufLen), reply.data)
	recv.msg.dataLen = uint16(len(reply.data))
	return nil
}

// readableDevice returns a Device whose descriptor is always readable, so the
// wait for a reply never blocks.
func readableDevice(t *testing.T, k *fakeKernel) *Device {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close(); w.Close() })
	if _, err := w.Write([]byte{0}); err != nil {
		t.Fatal(err)
	}
	return &Device{f: r, ioctlFn: k.ioctl}
}

func TestSend_SkipsForeignRepliesAndEAGAIN(t *testing.T) {
	k := &fakeKernel{replies: []fakeReply{
		{errno: syscall.EAGAIN},
		{foreignID: 999, data: []byte{0x00, 0xFF}},
		{data: []byte{0x00, 0xA2, 0x02}},
	}}
	d := readableDevice(t, k)

	resp, err := d.Send(context.Background(), ipmibus.Request{NetFn: 0x06, Cmd: 0x01})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if resp.CompletionCode != 0 || string(resp.Data) != string([]byte{0xA2, 0x02}) {
		t.Errorf("resp = %+v, want our reply, not the foreign one", resp)
	}
}

func TestSend_TimesOutWhenOurReplyNeverComes(t *testing.T) {
	k := &fakeKernel{replies: []fakeReply{{foreignID: 999, data: []byte{0x00}}}}
	d := readableDevice(t, k)

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err := d.Send(ctx, ipmibus.Request{NetFn: 0x06, Cmd: 0x01}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want context.DeadlineExceeded", err)
	}
}

func TestSend_ReceiveErrorIsReported(t *testing.T) {
	k := &fakeKernel{replies: []fakeReply{{errno: syscall.EIO}}}
	d := readableDevice(t, k)

	if _, err := d.Send(context.Background(), ipmibus.Request{NetFn: 0x06, Cmd: 0x01}); !errors.Is(err, syscall.EIO) {
		t.Errorf("err = %v, want EIO", err)
	}
}
