package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"time"

	"github.com/FirPic/niflheimd/internal/config"
	"github.com/FirPic/niflheimd/internal/metrics"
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

// selfSigned writes a certificate usable as a server, a client and its own CA.
func selfSigned(t *testing.T, dir string) (certPath, keyPath string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "niflheimd-test"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certPath, keyPath = filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644))
	must(os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600))
	return certPath, keyPath
}

func TestLoadTLS(t *testing.T) {
	dir := t.TempDir()
	certPath, keyPath := selfSigned(t, dir)

	if tc, err := loadTLS(config.MetricsConfig{}); tc != nil || err != nil {
		t.Errorf("TLS off: got %v, %v", tc, err)
	}
	if err := os.Chmod(keyPath, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadTLS(config.MetricsConfig{TLSCertFile: certPath, TLSKeyFile: keyPath}); err == nil {
		t.Error("world-readable key: want error")
	}
	if err := os.Chmod(keyPath, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadTLS(config.MetricsConfig{TLSCertFile: certPath, TLSKeyFile: keyPath, TLSClientCAFile: keyPath}); err == nil {
		t.Error("client CA without a certificate: want error")
	}
}

func TestServeOverTLSAndMutualTLS(t *testing.T) {
	dir := t.TempDir()
	certPath, keyPath := selfSigned(t, dir)
	pemBytes, _ := os.ReadFile(certPath)
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(pemBytes)
	clientCert, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		name     string
		clientCA string
		present  bool // client sends its certificate
		wantOK   bool
	}{
		{"tls", "", false, true},
		{"mtls with certificate", certPath, true, true},
		{"mtls without certificate", certPath, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			tc, err := loadTLS(config.MetricsConfig{TLSCertFile: certPath, TLSKeyFile: keyPath, TLSClientCAFile: c.clientCA})
			if err != nil {
				t.Fatal(err)
			}
			reg := metrics.New()
			reg.Gauge("up", "up", 1)
			ln, err := metrics.Listen("127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			go reg.Serve(ctx, ln, "", tc)

			cc := &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
			if c.present {
				cc.Certificates = []tls.Certificate{clientCert}
			}
			client := &http.Client{Transport: &http.Transport{TLSClientConfig: cc}, Timeout: 3 * time.Second}
			resp, err := client.Get("https://" + ln.Addr().String() + "/metrics")
			if err == nil {
				resp.Body.Close()
			}
			if (err == nil) != c.wantOK {
				t.Errorf("err = %v, want ok=%v", err, c.wantOK)
			}

			// A plain-HTTP request must not get the metrics.
			if plain, err := http.Get("http://" + ln.Addr().String() + "/metrics"); err == nil {
				plain.Body.Close()
				if plain.StatusCode == 200 {
					t.Error("plain HTTP served metrics on a TLS listener")
				}
			}
		})
	}
}
