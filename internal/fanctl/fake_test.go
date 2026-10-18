package fanctl

import (
	"context"

	"github.com/FirPic/niflheimd/internal/ipmibus"
)

type fakeCommander struct {
	reqs []ipmibus.Request
	resp ipmibus.Response
	err  error
}

func (f *fakeCommander) Do(_ context.Context, _ ipmibus.Priority, req ipmibus.Request) (ipmibus.Response, error) {
	f.reqs = append(f.reqs, req)
	return f.resp, f.err
}

func deviceIDReply(manufacturer uint32) ipmibus.Response {
	return ipmibus.Response{Data: []byte{
		0x20, 0x01, 0x00, 0x00, 0x02, 0x00,
		byte(manufacturer), byte(manufacturer >> 8), byte(manufacturer >> 16),
		0x00, 0x00,
	}}
}
