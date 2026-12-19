package ipmi

import (
	"encoding/hex"
	"math"
	"testing"
)

// fullRecord encodes an SDR Full Sensor Record (type 0x01) with a Celsius base unit.
func fullRecord(number byte, name string, m, b, bExp, rExp int, format byte) []byte {
	rec := make([]byte, 48+len(name))
	rec[2] = 0x51
	rec[3] = 0x01
	rec[4] = byte(len(rec) - 5)
	rec[7] = number
	rec[20] = format << 6
	rec[21] = 1
	rec[24] = byte(m & 0x3FF)
	rec[25] = byte((m&0x3FF)>>8) << 6
	rec[26] = byte(b & 0x3FF)
	rec[27] = byte((b&0x3FF)>>8) << 6
	rec[29] = byte(rExp&0xF)<<4 | byte(bExp&0xF)
	rec[47] = 0xC0 | byte(len(name))
	copy(rec[48:], name)
	return rec
}

func TestParseFull_Exhaust(t *testing.T) {
	f, err := parseFull(fullRecord(0x04, "Exhaust Temp", 1, 0, 0, 0, 0))
	if err != nil {
		t.Fatalf("parseFull: %v", err)
	}
	if f.number != 0x04 || f.name != "Exhaust Temp" || f.m != 1 || f.b != 0 || f.bExp != 0 || f.rExp != 0 || f.format != 0 {
		t.Errorf("parsed = %+v", f)
	}
}

func TestParseFull_NegativeCoefficients(t *testing.T) {
	f, err := parseFull(fullRecord(0x05, "X", -3, -20, -1, -2, 2))
	if err != nil {
		t.Fatalf("parseFull: %v", err)
	}
	if f.m != -3 || f.b != -20 || f.bExp != -1 || f.rExp != -2 || f.format != 2 {
		t.Errorf("parsed = %+v, want m=-3 b=-20 bExp=-1 rExp=-2 format=2", f)
	}
}

func TestConvert(t *testing.T) {
	cases := []struct {
		name string
		f    fullSensor
		raw  byte
		want float64
	}{
		{"identity", fullSensor{m: 1}, 34, 34},
		{"coefficients", fullSensor{m: 2, b: 5, rExp: -1}, 10, 2.5},
		{"twos complement", fullSensor{m: 1, format: 2}, 0xF6, -10},
		{"ones complement", fullSensor{m: 1, format: 1}, 0xF5, -10},
	}
	for _, c := range cases {
		got, err := c.f.convert(c.raw)
		if err != nil || math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%s: convert(%#x) = %v, %v; want %v", c.name, c.raw, got, err, c.want)
		}
	}
}

func TestConvert_RejectsNonAnalogFormat(t *testing.T) {
	if _, err := (fullSensor{m: 1, format: 3}).convert(1); err == nil {
		t.Error("expected an error for analog format 3, got nil")
	}
}

func TestParseFull_Rejects(t *testing.T) {
	good := func() []byte { return fullRecord(0x04, "Exhaust Temp", 1, 0, 0, 0, 0) }
	mutate := map[string]func([]byte) []byte{
		"wrong record type": func(r []byte) []byte { r[3] = 0x02; return r },
		"non-linear":        func(r []byte) []byte { r[23] = 1; return r },
		"not celsius":       func(r []byte) []byte { r[21] = 4; return r },
		"truncated":         func(r []byte) []byte { return r[:30] },
		"name past the end": func(r []byte) []byte { r[47] = 0xC0 | 31; return r },
	}
	for name, fn := range mutate {
		if _, err := parseFull(fn(good())); err == nil {
			t.Errorf("%s: expected an error, got nil", name)
		}
	}
}

// Real "Exhaust Temp" record captured from a Dell iDRAC.
func TestParseFull_RealDellRecord(t *testing.T) {
	rec, _ := hex.DecodeString("190051013720000107017d540101000000001b0000010000010280c230000797c58bff00ffcbc60083880101000000cc457868617573742054656d70")
	f, err := parseFull(rec)
	if err != nil || f.name != "Exhaust Temp" || f.number != 1 {
		t.Errorf("parseFull = %+v, %v; want Exhaust Temp, number 1", f, err)
	}
}
