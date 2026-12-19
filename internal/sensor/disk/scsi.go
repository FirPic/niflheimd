package disk

import (
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

const (
	sgIO            = 0x2285 // ioctl: send a SCSI command
	sgDxferFromDev  = -3
	scsiLogSense    = 0x4D
	tempLogPage     = 0x0D
	tempUnavailable = 0xFF
	logBufLen       = 64
	senseLen        = 32
	sgTimeoutMS     = 5000
)

// sgIoHdr mirrors struct sg_io_hdr from <scsi/sg.h>.
type sgIoHdr struct {
	interfaceID    int32
	dxferDirection int32
	cmdLen         uint8
	mxSbLen        uint8
	iovecCount     uint16
	dxferLen       uint32
	dxferp         unsafe.Pointer
	cmdp           unsafe.Pointer
	sbp            unsafe.Pointer
	timeout        uint32
	flags          uint32
	packID         int32
	usrPtr         unsafe.Pointer
	status         uint8
	maskedStatus   uint8
	msgStatus      uint8
	sbLenWr        uint8
	hostStatus     uint16
	driverStatus   uint16
	resid          int32
	duration       uint32
	info           uint32
}

// readSCSITemperature asks a SAS/SCSI disk for its temperature with LOG SENSE
// (Temperature page 0x0D) over SG_IO, the way smartctl does. drivetemp only
// knows ATA disks.
func readSCSITemperature(path string) (int, error) {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return 0, fmt.Errorf("open %s: %w", path, err)
	}
	defer syscall.Close(fd)

	cdb := [10]byte{scsiLogSense, 0, 0x40 | tempLogPage, 0, 0, 0, 0, 0, logBufLen, 0} // cumulative values, 64 bytes
	var buf [logBufLen]byte
	var sense [senseLen]byte
	hdr := sgIoHdr{
		interfaceID:    'S',
		dxferDirection: sgDxferFromDev,
		cmdLen:         uint8(len(cdb)),
		mxSbLen:        senseLen,
		dxferLen:       logBufLen,
		dxferp:         unsafe.Pointer(&buf[0]),
		cmdp:           unsafe.Pointer(&cdb[0]),
		sbp:            unsafe.Pointer(&sense[0]),
		timeout:        sgTimeoutMS,
	}
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), sgIO, uintptr(unsafe.Pointer(&hdr)))
	runtime.KeepAlive(&hdr)
	if errno != 0 {
		return 0, fmt.Errorf("SG_IO on %s: %w", path, errno)
	}
	if hdr.status != 0 || hdr.hostStatus != 0 || hdr.driverStatus&0x0F != 0 {
		return 0, fmt.Errorf("LOG SENSE on %s failed: scsi status %#x, host %#x, driver %#x", path, hdr.status, hdr.hostStatus, hdr.driverStatus)
	}
	return parseTemperatureLog(buf[:])
}

// parseTemperatureLog extracts the current temperature (parameter 0) from a
// Temperature log page: 4-byte header, then parameters of code(2) flags(1)
// length(1) value.
func parseTemperatureLog(page []byte) (int, error) {
	if len(page) < 4 || page[0]&0x3F != tempLogPage {
		return 0, errors.New("not a temperature log page")
	}
	end := min(4+(int(page[2])<<8|int(page[3])), len(page))
	for i := 4; i+4 <= end; i += 4 + int(page[i+3]) {
		if page[i] == 0 && page[i+1] == 0 { // parameter 0: current temperature
			if page[i+3] < 2 || i+6 > end {
				return 0, errors.New("temperature parameter too short")
			}
			if t := page[i+5]; t != tempUnavailable {
				return int(t), nil
			}
			return 0, errors.New("temperature not available")
		}
	}
	return 0, errors.New("temperature parameter missing")
}
