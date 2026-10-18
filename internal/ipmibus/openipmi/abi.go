//go:build linux

// Package openipmi sends IPMI requests through the Linux OpenIPMI device.
package openipmi

import (
	"fmt"

	"github.com/FirPic/niflheimd/internal/ipmibus"
)

// ioctl request numbers from <linux/ipmi.h> for 64-bit kernels.
const (
	ioctlSendCommand     = 0x8028690d // IPMICTL_SEND_COMMAND
	ioctlReceiveMsgTrunc = 0xc030690b // IPMICTL_RECEIVE_MSG_TRUNC
)

const (
	systemInterfaceAddrType = 0x0c // IPMI_SYSTEM_INTERFACE_ADDR_TYPE
	bmcChannel              = 0x0f // IPMI_BMC_CHANNEL
)

type systemInterfaceAddr struct {
	addrType int32
	channel  int16
	lun      uint8
}

type ipmiMsg struct {
	netfn   uint8
	cmd     uint8
	dataLen uint16
	data    *byte
}

type ipmiReq struct {
	addr    *byte
	addrLen uint32
	msgid   int64
	msg     ipmiMsg
}

type ipmiRecv struct {
	recvType int32
	addr     *byte
	addrLen  uint32
	msgid    int64
	msg      ipmiMsg
}

// decodeReply turns the first n bytes of a received message into a Response:
// byte 0 is the completion code, the rest is data.
func decodeReply(buf []byte, n int) (ipmibus.Response, error) {
	if n <= 0 || n > len(buf) {
		return ipmibus.Response{}, fmt.Errorf("openipmi: invalid reply length %d", n)
	}
	return ipmibus.Response{CompletionCode: buf[0], Data: append([]byte(nil), buf[1:n]...)}, nil
}
