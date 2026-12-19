package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ProtonMail/go-crypto/openpgp"
)

var asset = "niflheimd-linux-" + runtime.GOARCH

// release serves one signed release v1.2.3 containing binary.
type release struct {
	binary, sums, sig []byte
	key               *openpgp.Entity
}

func newKey(t *testing.T) *openpgp.Entity {
	t.Helper()
	e, err := openpgp.NewEntity("release", "", "release@example.test", nil)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func sign(t *testing.T, e *openpgp.Entity, msg []byte) []byte {
	t.Helper()
	var sig bytes.Buffer
	if err := openpgp.ArmoredDetachSign(&sig, e, bytes.NewReader(msg), nil); err != nil {
		t.Fatal(err)
	}
	return sig.Bytes()
}

func newRelease(t *testing.T, binary string) release {
	t.Helper()
	key := newKey(t)
	sum := sha256.Sum256([]byte(binary))
	sums := []byte(fmt.Sprintf("%x  %s\n", sum, asset))
	return release{[]byte(binary), sums, sign(t, key, sums), key}
}

func (r release) updater(t *testing.T) Updater {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch {
		case strings.HasSuffix(req.URL.Path, "/latest"):
			fmt.Fprint(w, `{"tag_name":"v1.2.3"}`)
		case strings.HasSuffix(req.URL.Path, "/SHA256SUMS"):
			w.Write(r.sums)
		case strings.HasSuffix(req.URL.Path, "/SHA256SUMS.asc"):
			w.Write(r.sig)
		case strings.HasSuffix(req.URL.Path, "/"+asset):
			w.Write(r.binary)
		default:
			http.NotFound(w, req)
		}
	}))
	t.Cleanup(srv.Close)
	return Updater{Client: srv.Client(), API: srv.URL + "/releases", Download: srv.URL + "/dl", Keys: openpgp.EntityList{r.key}}
}

func TestLatest(t *testing.T) {
	tag, err := newRelease(t, "x").updater(t).Latest(context.Background())
	if err != nil || tag != "v1.2.3" {
		t.Fatalf("Latest = %q, %v", tag, err)
	}
}

func TestFetch_Valid(t *testing.T) {
	dir := t.TempDir()
	path, err := newRelease(t, "new binary").updater(t).Fetch(context.Background(), "v1.2.3", dir)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if string(got) != "new binary" {
		t.Errorf("binary = %q", got)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o700 {
		t.Errorf("mode = %v, want 0700", fi.Mode().Perm())
	}
}

func TestFetch_Rejects(t *testing.T) {
	good := newRelease(t, "new binary")
	other := newRelease(t, "new binary")
	tests := map[string]func(r *release){
		"signed by another key": func(r *release) { r.sig = sign(t, other.key, r.sums) },
		"tampered sums":         func(r *release) { r.sums = []byte(strings.Replace(string(r.sums), "  ", " 0 ", 1)) },
		"tampered binary":       func(r *release) { r.binary = []byte("evil") },
		"missing signature":     func(r *release) { r.sig = nil },
		"asset not listed":      func(r *release) { r.sums = []byte("00  other\n"); r.sig = sign(t, r.key, r.sums) },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			r := good
			mutate(&r)
			dir := t.TempDir()
			if _, err := r.updater(t).Fetch(context.Background(), "v1.2.3", dir); err == nil {
				t.Fatal("Fetch accepted it")
			}
			if entries, _ := os.ReadDir(dir); len(entries) != 0 {
				t.Errorf("left %d files behind", len(entries))
			}
		})
	}
}

func TestFetch_RefusesOversizedAnswer(t *testing.T) {
	u := newRelease(t, "x").updater(t)
	if _, err := u.get(context.Background(), u.Download+"/v1.2.3/"+asset, 0); err == nil {
		t.Error("get accepted a body over the limit")
	}
}

func TestFetch_BadTag(t *testing.T) {
	if _, err := newRelease(t, "x").updater(t).Fetch(context.Background(), "../v1.2.3", filepath.Join(t.TempDir())); err == nil {
		t.Error("Fetch accepted a tag with a path in it")
	}
}

func TestNewer(t *testing.T) {
	tests := []struct {
		tag, cur string
		want     bool
		wantErr  bool
	}{
		{"v1.2.4", "v1.2.3", true, false},
		{"v1.10.0", "v1.9.9", true, false},
		{"v2.0.0", "v1.99.99", true, false},
		{"v1.2.3", "v1.2.3", false, false},
		{"v1.2.2", "v1.2.3", false, false},
		{"v1.2.3", "dev", false, true},
		{"1.2.3", "v1.0.0", false, true},
		{"v1.2.3-rc1", "v1.0.0", false, true},
	}
	for _, tc := range tests {
		got, err := Newer(tc.tag, tc.cur)
		if got != tc.want || (err != nil) != tc.wantErr {
			t.Errorf("Newer(%q, %q) = %v, %v", tc.tag, tc.cur, got, err)
		}
	}
}

func TestNew_NoKeyRefuses(t *testing.T) {
	u := newRelease(t, "x").updater(t)
	u.Keys = New().Keys
	if _, err := u.Fetch(context.Background(), "v1.2.3", t.TempDir()); err == nil {
		t.Error("Fetch accepted a release with no key compiled in")
	}
}
