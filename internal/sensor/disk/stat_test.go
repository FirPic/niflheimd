package disk

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadStat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stat")
	line := "     1234      56    78910     1112     1314      15     1617     1819        0     2021     2223        0        0        0        0\n"
	if err := os.WriteFile(path, []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := readStat(path)
	if err != nil {
		t.Fatalf("readStat: %v", err)
	}
	want := ioStat{reads: 1234, writes: 1314, readSectors: 78910, writeSectors: 1617}
	if got != want {
		t.Errorf("readStat = %+v, want %+v", got, want)
	}
}

func TestReadStat_Errors(t *testing.T) {
	dir := t.TempDir()
	short := filepath.Join(dir, "short")
	if err := os.WriteFile(short, []byte("1 2 3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readStat(short); err == nil {
		t.Error("expected an error for a short line, got nil")
	}
	if _, err := readStat(filepath.Join(dir, "missing")); err == nil {
		t.Error("expected an error for a missing file, got nil")
	}
	bad := filepath.Join(dir, "bad")
	if err := os.WriteFile(bad, []byte("a b c d e f g h\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readStat(bad); err == nil {
		t.Error("expected an error for non-numeric fields, got nil")
	}
}
