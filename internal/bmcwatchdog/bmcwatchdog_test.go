package bmcwatchdog

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/FirPic/niflheimd/internal/ipmibus"
)

// log records the fan and BMC calls in the order they happen.
type rig struct {
	calls   []string
	timer   byte // first byte of the Get reply: running flag and use
	getErr  error
	fanErr  map[string]error
	bmcErrs map[byte]error // by IPMI command
}

func (r *rig) Do(_ context.Context, _ ipmibus.Priority, req ipmibus.Request) (ipmibus.Response, error) {
	r.calls = append(r.calls, fmt.Sprintf("ipmi %#02x % x", req.Cmd, req.Data))
	if req.Cmd == cmdGet {
		return ipmibus.Response{Data: []byte{r.timer, 0, 0, 0, 0, 0, 0, 0}}, r.getErr
	}
	return ipmibus.Response{}, r.bmcErrs[req.Cmd]
}

type fakeFan struct{ r *rig }

func (f fakeFan) call(name string) error {
	f.r.calls = append(f.r.calls, name)
	return f.r.fanErr[name]
}
func (f fakeFan) Probe(context.Context) error       { return f.call("probe") }
func (f fakeFan) EnterManual(context.Context) error { return f.call("manual") }
func (f fakeFan) SetPWM(context.Context, int) error { return f.call("pwm") }
func (f fakeFan) RestoreAuto(context.Context) error { return f.call("auto") }

func newFan(r *rig, timeout time.Duration) *Fan { return Wrap(fakeFan{r}, r, timeout) }

func check(t *testing.T, r *rig, want ...string) {
	t.Helper()
	if !reflect.DeepEqual(r.calls, want) {
		t.Errorf("calls = %q\nwant    %q", r.calls, want)
	}
}

func TestEnterManualArmsBeforeManualMode(t *testing.T) {
	r := &rig{}
	if err := newFan(r, 90*time.Second).EnterManual(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Set: OEM use, power down, no pre-timeout, clear the OEM flag, 900 x 100 ms (0x0384).
	check(t, r, "ipmi 0x25 ", "ipmi 0x24 05 02 00 20 84 03", "ipmi 0x22 ", "manual")
}

func TestEnterManualWithoutTimeoutDoesNotArm(t *testing.T) {
	r := &rig{}
	if err := newFan(r, 0).EnterManual(context.Background()); err != nil {
		t.Fatal(err)
	}
	check(t, r, "manual")
}

func TestEnterManualRefusesAForeignTimer(t *testing.T) {
	r := &rig{timer: timerRunning | 0x04} // the kernel's ipmi_watchdog (SMS/OS)
	err := newFan(r, 90*time.Second).EnterManual(context.Background())
	if !errors.Is(err, ErrBusy) {
		t.Fatalf("err = %v, want ErrBusy", err)
	}
	check(t, r, "ipmi 0x25 ")
}

func TestEnterManualTakesOverItsOwnLeftoverTimer(t *testing.T) {
	r := &rig{timer: timerRunning | useOEM}
	if err := newFan(r, 90*time.Second).EnterManual(context.Background()); err != nil {
		t.Fatal(err)
	}
	check(t, r, "ipmi 0x25 ", "ipmi 0x24 05 02 00 20 84 03", "ipmi 0x22 ", "manual")
}

func TestEnterManualFailsWhenArmingFails(t *testing.T) {
	r := &rig{bmcErrs: map[byte]error{cmdSet: errors.New("bmc busy")}}
	if err := newFan(r, 90*time.Second).EnterManual(context.Background()); err == nil {
		t.Fatal("want an error")
	}
	check(t, r, "ipmi 0x25 ", "ipmi 0x24 05 02 00 20 84 03")
}

func TestSetPWMPetsAfterEachWrite(t *testing.T) {
	r := &rig{}
	f := newFan(r, 90*time.Second)
	for range 2 {
		if err := f.SetPWM(context.Background(), 40); err != nil {
			t.Fatal(err)
		}
	}
	check(t, r, "pwm", "ipmi 0x22 ", "pwm", "ipmi 0x22 ")
}

func TestSetPWMDoesNotPetAFailedWrite(t *testing.T) {
	r := &rig{fanErr: map[string]error{"pwm": errors.New("write failed")}}
	if err := newFan(r, 90*time.Second).SetPWM(context.Background(), 40); err == nil {
		t.Fatal("want an error")
	}
	check(t, r, "pwm")
}

func TestSetPWMReportsAFailedPet(t *testing.T) {
	r := &rig{bmcErrs: map[byte]error{cmdReset: errors.New("bmc busy")}}
	if err := newFan(r, 90*time.Second).SetPWM(context.Background(), 40); err == nil {
		t.Fatal("want an error: the loop must stop and restore auto mode")
	}
}

func TestRestoreAutoStopsItsTimerAfterAuto(t *testing.T) {
	r := &rig{timer: timerRunning | useOEM}
	if err := newFan(r, 90*time.Second).RestoreAuto(context.Background()); err != nil {
		t.Fatal(err)
	}
	check(t, r, "auto", "ipmi 0x25 ", "ipmi 0x24 05 00 00 20 fa ff")
}

func TestRestoreAutoLeavesAForeignTimerAlone(t *testing.T) {
	for name, timer := range map[string]byte{
		"running, another use": timerRunning | 0x04,
		"stopped, another use": 0x04,
	} {
		t.Run(name, func(t *testing.T) {
			r := &rig{timer: timer}
			if err := newFan(r, 0).RestoreAuto(context.Background()); err != nil {
				t.Fatal(err)
			}
			check(t, r, "auto", "ipmi 0x25 ")
		})
	}
}

// A Set that worked followed by a Reset that failed leaves a stopped timer loaded
// with its action: clear it, or a later Reset would start it.
func TestRestoreAutoClearsAStoppedTimerOfItsOwn(t *testing.T) {
	r := &rig{timer: useOEM}
	if err := newFan(r, 0).RestoreAuto(context.Background()); err != nil {
		t.Fatal(err)
	}
	check(t, r, "auto", "ipmi 0x25 ", "ipmi 0x24 05 00 00 20 fa ff")
}

func TestRestoreAutoKeepsTheTimerArmedWhenAutoFails(t *testing.T) {
	r := &rig{timer: timerRunning | useOEM, fanErr: map[string]error{"auto": errors.New("bmc busy")}}
	if err := newFan(r, 90*time.Second).RestoreAuto(context.Background()); err == nil {
		t.Fatal("want an error")
	}
	check(t, r, "auto")
}

func TestRestoreAutoReportsAFailedStop(t *testing.T) {
	r := &rig{timer: timerRunning | useOEM, bmcErrs: map[byte]error{cmdSet: errors.New("bmc busy")}}
	if err := newFan(r, 0).RestoreAuto(context.Background()); err == nil {
		t.Fatal("want an error so the restore is retried")
	}
}

func TestRestoreAutoIgnoresABMCWithoutWatchdog(t *testing.T) {
	r := &rig{getErr: &ipmibus.CompletionError{Code: completionInvalidCommand}}
	if err := newFan(r, 0).RestoreAuto(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestShortGetReplyIsAnError(t *testing.T) {
	f := newFan(&rig{}, 0)
	f.bus = shortBus{}
	if err := f.RestoreAuto(context.Background()); err == nil {
		t.Fatal("want an error")
	}
}

type shortBus struct{}

func (shortBus) Do(context.Context, ipmibus.Priority, ipmibus.Request) (ipmibus.Response, error) {
	return ipmibus.Response{Data: []byte{0x45}}, nil
}
