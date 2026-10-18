package failsafe

import "testing"

func TestGuard_NoPanicDoesNothing(t *testing.T) {
	f := &fakeRestorer{}
	func() {
		defer Guard(f)
	}()
	if f.calls != 0 {
		t.Errorf("calls = %d, want 0", f.calls)
	}
}

func TestGuard_RestoresThenRepanics(t *testing.T) {
	f := &fakeRestorer{}
	var recovered any
	func() {
		defer func() { recovered = recover() }()
		defer Guard(f)
		panic("boom")
	}()

	if recovered != "boom" {
		t.Errorf("recovered = %v, want the original panic value %q", recovered, "boom")
	}
	if f.calls != 1 {
		t.Errorf("calls = %d, want 1", f.calls)
	}
}
