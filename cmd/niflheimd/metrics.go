package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/FirPic/niflheimd/internal/config"
	"github.com/FirPic/niflheimd/internal/metrics"
)

// checkPrivate refuses a secret file that "other" can read.
func checkPrivate(key, path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("%s: %w", key, err)
	}
	if info.Mode().Perm()&0o007 != 0 {
		return fmt.Errorf("%s %s is readable by everyone: chmod 640 it", key, path)
	}
	return nil
}

// loadTLS builds the server's TLS settings, or returns nil when TLS is off.
// With a client CA, scrapers must present a certificate it signed.
// shortcut: files are read once at startup, so a renewed certificate needs a
// restart; upgrade with a GetCertificate that rereads them.
func loadTLS(cfg config.MetricsConfig) (*tls.Config, error) {
	if cfg.TLSCertFile == "" {
		return nil, nil
	}
	if err := checkPrivate("metrics.tls_key_file", cfg.TLSKeyFile); err != nil {
		return nil, err
	}
	cert, err := tls.LoadX509KeyPair(cfg.TLSCertFile, cfg.TLSKeyFile)
	if err != nil {
		return nil, fmt.Errorf("metrics TLS certificate: %w", err)
	}
	tc := &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}}
	if cfg.TLSClientCAFile != "" {
		pem, err := os.ReadFile(cfg.TLSClientCAFile)
		if err != nil {
			return nil, fmt.Errorf("metrics.tls_client_ca_file: %w", err)
		}
		tc.ClientCAs = x509.NewCertPool()
		if !tc.ClientCAs.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("metrics.tls_client_ca_file %s holds no PEM certificate", cfg.TLSClientCAFile)
		}
		tc.ClientAuth = tls.RequireAndVerifyClientCert
	}
	return tc, nil
}

// readToken returns the bearer token in path. The file must not be readable by
// "other": the token is the only thing between the network and the metrics.
func readToken(path string) (string, error) {
	if err := checkPrivate("metrics.token_file", path); err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("metrics.token_file: %w", err)
	}
	token := strings.TrimSpace(string(data))
	if len(token) < 16 {
		return "", fmt.Errorf("metrics.token_file %s: the token must be at least 16 characters", path)
	}
	return token, nil
}

// startMetrics binds listen and serves /metrics until ctx is done. An empty
// listen disables the endpoint and returns a nil registry, which records nothing.
func startMetrics(ctx context.Context, cfg config.MetricsConfig) (*metrics.Registry, error) {
	if cfg.Listen == "" {
		return nil, nil
	}
	var token string
	if cfg.TokenFile != "" {
		var err error
		if token, err = readToken(cfg.TokenFile); err != nil {
			return nil, err
		}
	}
	tlsCfg, err := loadTLS(cfg)
	if err != nil {
		return nil, err
	}
	ln, err := metrics.Listen(cfg.Listen)
	if err != nil {
		return nil, err
	}
	reg := metrics.New()
	reg.Gauge("niflheimd_build_info", "Always 1; the version is a label.", 1, "version", version)
	reg.Gauge("niflheimd_start_time_seconds", "Unix time the process started.", float64(time.Now().Unix()))
	go reg.Serve(ctx, ln, token, tlsCfg)
	slog.Info("metrics endpoint listening", "addr", ln.Addr().String(), "tls", tlsCfg != nil, "mtls", cfg.TLSClientCAFile != "", "token", token != "")
	return reg, nil
}
