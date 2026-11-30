// Package ipmitest builds the SDR records tests feed to the daemon.
package ipmitest

// FullRecord encodes an SDR Full Sensor Record (type 0x01) with a Celsius base
// unit. Offsets count the 5-byte header, as in ipmitool's
// sdr_record_full_sensor: the ID type/length byte is at 47 and the name starts
// at 48.
func FullRecord(number byte, name string, m, b, bExp, rExp int, format byte) []byte {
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
