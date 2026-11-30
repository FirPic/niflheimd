// Package ipmi reads temperatures from the BMC's Sensor Data Records.
package ipmi

import (
	"fmt"
	"math"
)

const (
	recordTypeFull   = 0x01
	minFullRecordLen = 48
	// Offsets count the 5-byte record header.
	idTypeLengthOffset = 47
	nameOffset         = 48
	unitCelsius        = 1
	linear             = 0

	formatOnesComplement = 1
	formatTwosComplement = 2
)

// fullSensor holds what is needed to find and convert one Full Sensor Record.
type fullSensor struct {
	number     byte
	name       string
	m, b       int
	bExp, rExp int
	format     byte
}

// parseFull decodes a whole SDR record, header included.
func parseFull(rec []byte) (fullSensor, error) {
	if len(rec) < minFullRecordLen {
		return fullSensor{}, fmt.Errorf("sdr record too short: %d bytes", len(rec))
	}
	if rec[3] != recordTypeFull {
		return fullSensor{}, fmt.Errorf("sdr record type %#x is not a full sensor record", rec[3])
	}
	if rec[21] != unitCelsius {
		return fullSensor{}, fmt.Errorf("sensor base unit %d is not degrees Celsius", rec[21])
	}
	if rec[23] != linear {
		return fullSensor{}, fmt.Errorf("sensor linearization %d is not linear", rec[23])
	}

	nameLen := int(rec[idTypeLengthOffset] & 0x1F)
	if len(rec) < nameOffset+nameLen {
		return fullSensor{}, fmt.Errorf("sdr record truncated: name needs %d bytes", nameLen)
	}

	return fullSensor{
		number: rec[7],
		name:   string(rec[nameOffset : nameOffset+nameLen]),
		m:      signExtend(int(rec[25]>>6)<<8|int(rec[24]), 10),
		b:      signExtend(int(rec[27]>>6)<<8|int(rec[26]), 10),
		bExp:   signExtend(int(rec[29]&0x0F), 4),
		rExp:   signExtend(int(rec[29]>>4), 4),
		format: rec[20] >> 6,
	}, nil
}

func signExtend(v, bits int) int {
	if v&(1<<(bits-1)) != 0 {
		return v - 1<<bits
	}
	return v
}

// convert applies y = (M*x + B*10^bExp) * 10^rExp to a raw reading.
func (f fullSensor) convert(raw byte) (float64, error) {
	var x int
	switch f.format {
	case 0:
		x = int(raw)
	case formatOnesComplement:
		x = int(int8(raw))
		if raw&0x80 != 0 {
			x++
		}
	case formatTwosComplement:
		x = int(int8(raw))
	default:
		return 0, fmt.Errorf("sensor %q has no analog reading (format %d)", f.name, f.format)
	}
	return (float64(f.m*x) + float64(f.b)*math.Pow10(f.bExp)) * math.Pow10(f.rExp), nil
}
