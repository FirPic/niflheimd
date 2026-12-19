package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadToken(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string, mode os.FileMode) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, mode); err != nil { // umask may have narrowed the mode
			t.Fatal(err)
		}
		return p
	}
	const tok = "0123456789abcdef0123"

	if got, err := readToken(write("ok", tok+"\n", 0o640)); err != nil || got != tok {
		t.Errorf("0640: got %q, %v", got, err)
	}
	for name, p := range map[string]string{
		"world-readable": write("open", tok, 0o644),
		"too short":      write("short", "abc", 0o600),
		"missing":        filepath.Join(dir, "nope"),
	} {
		if _, err := readToken(p); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}
