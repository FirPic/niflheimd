//go:build linux

package openipmi

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/FirPic/niflheimd/internal/ipmibus"
)

const (
	defaultTimeout = 10 * time.Second
	pollSlice      = 100 * time.Millisecond
	recvBufLen     = 256
)

// Device is an open OpenIPMI character device, usable as an ipmibus.Transport.
type Device struct {
	f     *os.File
	msgid atomic.Int64
	// ioctlFn replaces the real ioctl (tests only).
	ioctlFn func(request uintptr, arg unsafe.Pointer) error
}

// Open opens the OpenIPMI device at path, typically /dev/ipmi0.
func Open(path string) (*Device, error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return nil, fmt.Errorf("open IPMI device %s: %w", path, err)
	}
	return &Device{f: f}, nil
}

// Close releases the device.
func (d *Device) Close() error { return d.f.Close() }

// Send issues req to the BMC and waits for the matching reply or ctx.
func (d *Device) Send(ctx context.Context, req ipmibus.Request) (ipmibus.Response, error) {
	if err := ctx.Err(); err != nil {
		return ipmibus.Response{}, err
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultTimeout)
		defer cancel()
	}

	id := d.msgid.Add(1)
	if err := d.sendCommand(id, req); err != nil {
		return ipmibus.Response{}, err
	}
	return d.receive(ctx, id)
}

func (d *Device) sendCommand(id int64, req ipmibus.Request) error {
	addr := systemInterfaceAddr{addrType: systemInterfaceAddrType, channel: bmcChannel}
	msg := ipmiMsg{netfn: req.NetFn, cmd: req.Cmd, dataLen: uint16(len(req.Data))}
	if len(req.Data) > 0 {
		msg.data = &req.Data[0]
	}
	r := ipmiReq{
		addr:    (*byte)(unsafe.Pointer(&addr)),
		addrLen: uint32(unsafe.Sizeof(addr)),
		msgid:   id,
		msg:     msg,
	}

	err := d.ioctl(ioctlSendCommand, unsafe.Pointer(&r))
	runtime.KeepAlive(&addr)
	runtime.KeepAlive(req.Data)
	if err != nil {
		return fmt.Errorf("send IPMI command: %w", err)
	}
	return nil
}

func (d *Device) receive(ctx context.Context, id int64) (ipmibus.Response, error) {
	for {
		if err := d.waitReadable(ctx); err != nil {
			return ipmibus.Response{}, err
		}
		resp, got, err := d.tryReceive(id)
		if err != nil {
			return ipmibus.Response{}, err
		}
		if got {
			return resp, nil
		}
	}
}

// tryReceive reads one pending message; got is false when it was not ours.
func (d *Device) tryReceive(id int64) (resp ipmibus.Response, got bool, err error) {
	var addrBuf [32]byte
	buf := make([]byte, recvBufLen)
	recv := ipmiRecv{
		addr:    &addrBuf[0],
		addrLen: uint32(len(addrBuf)),
		msg:     ipmiMsg{dataLen: uint16(len(buf)), data: &buf[0]},
	}

	err = d.ioctl(ioctlReceiveMsgTrunc, unsafe.Pointer(&recv))
	runtime.KeepAlive(&addrBuf)
	runtime.KeepAlive(buf)
	if errors.Is(err, syscall.EAGAIN) {
		return resp, false, nil
	}
	if err != nil {
		return resp, false, fmt.Errorf("receive IPMI reply: %w", err)
	}
	if recv.msgid != id {
		return resp, false, nil
	}
	resp, err = decodeReply(buf, int(recv.msg.dataLen))
	return resp, err == nil, err
}

func (d *Device) waitReadable(ctx context.Context) error {
	fd := int(d.f.Fd())
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		var set syscall.FdSet
		set.Bits[fd/64] |= 1 << (uint(fd) % 64)
		tv := syscall.NsecToTimeval(int64(pollSlice))
		n, err := syscall.Select(fd+1, &set, nil, nil, &tv)
		if err != nil && !errors.Is(err, syscall.EINTR) {
			return fmt.Errorf("wait for IPMI reply: %w", err)
		}
		if n > 0 {
			return nil
		}
	}
}

func (d *Device) ioctl(request uintptr, arg unsafe.Pointer) error {
	if d.ioctlFn != nil {
		return d.ioctlFn(request, arg)
	}
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, d.f.Fd(), request, uintptr(arg))
	if errno != 0 {
		return errno
	}
	return nil
}
