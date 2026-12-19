// Package update finds the latest release and downloads it, checking that it
// was published by the project before anything is run.
//
// The release carries SHA256SUMS and SHA256SUMS.asc, an armored detached GPG
// signature of it made by the release workflow. The public key is compiled
// in (release-key.asc), so a hijacked download host cannot get a binary accepted.
package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
)

// releaseKey is the project's armored public key; it is empty until one is set.
//
//go:embed release-key.asc
var releaseKey string

const (
	maxBinary = 64 << 20
	maxSmall  = 1 << 20
)

// Updater talks to a release host. The zero value is not usable: use New.
type Updater struct {
	Client *http.Client
	// API serves GET /releases/latest; Download serves /<tag>/<asset>.
	API, Download string
	Keys          openpgp.EntityList
}

// New returns an Updater for the project's GitHub releases.
func New() Updater {
	keys, _ := openpgp.ReadArmoredKeyRing(strings.NewReader(releaseKey))
	return Updater{
		Client:   &http.Client{Timeout: 2 * time.Minute},
		API:      "https://api.github.com/repos/FirPic/niflheimd/releases",
		Download: "https://github.com/FirPic/niflheimd/releases/download",
		Keys:     keys,
	}
}

// Latest returns the tag of the newest published release.
func (u Updater) Latest(ctx context.Context) (string, error) {
	body, err := u.get(ctx, u.API+"/latest", maxSmall)
	if err != nil {
		return "", err
	}
	var rel struct {
		Tag string `json:"tag_name"`
	}
	if err := json.Unmarshal(body, &rel); err != nil || rel.Tag == "" {
		return "", errors.New("unexpected answer from the release API")
	}
	if _, err := parse(rel.Tag); err != nil {
		return "", err
	}
	return rel.Tag, nil
}

// Fetch downloads the binary of release tag into dir and returns its path. It
// fails unless the checksums are signed by the project and match the binary.
func (u Updater) Fetch(ctx context.Context, tag, dir string) (string, error) {
	if _, err := parse(tag); err != nil {
		return "", err
	}
	asset := "niflheimd-linux-" + runtime.GOARCH
	sums, err := u.get(ctx, u.url(tag, "SHA256SUMS"), maxSmall)
	if err != nil {
		return "", err
	}
	sig, err := u.get(ctx, u.url(tag, "SHA256SUMS.asc"), maxSmall)
	if err != nil {
		return "", err
	}
	if len(u.Keys) == 0 {
		return "", errors.New("no release signing key is compiled in: cannot verify a release")
	}
	if _, err := openpgp.CheckArmoredDetachedSignature(u.Keys, bytes.NewReader(sums), bytes.NewReader(sig), nil); err != nil {
		return "", fmt.Errorf("SHA256SUMS signature is invalid, refusing this release: %w", err)
	}
	want, err := checksum(sums, asset)
	if err != nil {
		return "", err
	}
	bin, err := u.get(ctx, u.url(tag, asset), maxBinary)
	if err != nil {
		return "", err
	}
	if got := sha256.Sum256(bin); hex.EncodeToString(got[:]) != want {
		return "", fmt.Errorf("%s does not match its signed checksum", asset)
	}
	path := filepath.Join(dir, "niflheimd")
	return path, os.WriteFile(path, bin, 0o700)
}

func (u Updater) url(tag, asset string) string { return u.Download + "/" + tag + "/" + asset }

// get reads a URL, failing past limit bytes so a bad host cannot fill the disk.
func (u Updater) get(ctx context.Context, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := u.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("GET %s: larger than %d bytes", url, limit)
	}
	return body, nil
}

// checksum finds name in sha256sum output ("<hex>  <name>" per line).
func checksum(sums []byte, name string) (string, error) {
	for _, line := range bytes.Split(sums, []byte("\n")) {
		if f := strings.Fields(string(line)); len(f) == 2 && f[1] == name {
			return f[0], nil
		}
	}
	return "", fmt.Errorf("no %s in this release", name)
}

// Newer reports whether tag is a later version than current. Both are
// vMAJOR.MINOR.PATCH; a development build ("dev") cannot be compared.
func Newer(tag, current string) (bool, error) {
	a, err := parse(tag)
	if err != nil {
		return false, err
	}
	b, err := parse(current)
	if err != nil {
		return false, fmt.Errorf("current version: %w", err)
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i], nil
		}
	}
	return false, nil
}

// parse reads vX.Y.Z. shortcut: pre-release suffixes are rejected, the
// release workflow only publishes plain tags; upgrade when it does otherwise.
func parse(v string) ([3]int, error) {
	var n [3]int
	parts := strings.Split(strings.TrimPrefix(v, "v"), ".")
	if !strings.HasPrefix(v, "v") || len(parts) != 3 {
		return n, fmt.Errorf("%q is not a vMAJOR.MINOR.PATCH version", v)
	}
	for i, p := range parts {
		x, err := strconv.Atoi(p)
		if err != nil || x < 0 {
			return n, fmt.Errorf("%q is not a vMAJOR.MINOR.PATCH version", v)
		}
		n[i] = x
	}
	return n, nil
}
