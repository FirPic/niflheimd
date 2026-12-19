// Package metrics serves a few gauges and counters in the Prometheus text
// format. A nil *Registry is valid and records nothing, so callers need no
// "metrics enabled" checks.
package metrics

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

type family struct {
	help   string
	series map[string]float64 // rendered labels -> value
}

// Registry holds the current value of every series.
type Registry struct {
	mu         sync.Mutex
	fams       map[string]*family
	collectors []func()
}

func New() *Registry { return &Registry{fams: make(map[string]*family)} }

// Gauge sets a series; labels are alternating names and values. A name ending
// in _total is typed as a counter, anything else as a gauge.
func (r *Registry) Gauge(name, help string, v float64, labels ...string) {
	r.update(name, help, labels, func(float64) float64 { return v })
}

// Inc adds one to a counter series.
func (r *Registry) Inc(name, help string, labels ...string) {
	r.update(name, help, labels, func(old float64) float64 { return old + 1 })
}

// Collect registers fn to run before every scrape, for values read on demand.
func (r *Registry) Collect(fn func()) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.collectors = append(r.collectors, fn)
}

func (r *Registry) update(name, help string, labels []string, f func(float64) float64) {
	if r == nil {
		return
	}
	key := renderLabels(labels)
	r.mu.Lock()
	defer r.mu.Unlock()
	fam := r.fams[name]
	if fam == nil {
		fam = &family{help: help, series: make(map[string]float64)}
		r.fams[name] = fam
	}
	fam.series[key] = f(fam.series[key])
}

var labelEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)

func renderLabels(labels []string) string {
	if len(labels) == 0 {
		return ""
	}
	parts := make([]string, 0, len(labels)/2)
	for i := 0; i+1 < len(labels); i += 2 {
		parts = append(parts, fmt.Sprintf(`%s="%s"`, labels[i], labelEscaper.Replace(labels[i+1])))
	}
	return "{" + strings.Join(parts, ",") + "}"
}

// ServeHTTP writes every series, sorted so the output is stable.
func (r *Registry) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	r.mu.Lock()
	collectors := append([]func(){}, r.collectors...)
	r.mu.Unlock()
	// Run outside the lock: a collector calls Gauge.
	for _, fn := range collectors {
		fn()
	}

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	r.mu.Lock()
	defer r.mu.Unlock()
	r.write(w)
}

func (r *Registry) write(w io.Writer) {
	names := make([]string, 0, len(r.fams))
	for n := range r.fams {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		fam := r.fams[n]
		typ := "gauge"
		if strings.HasSuffix(n, "_total") {
			typ = "counter"
		}
		fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s %s\n", n, fam.help, n, typ)
		keys := make([]string, 0, len(fam.series))
		for k := range fam.series {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(w, "%s%s %g\n", n, k, fam.series[k])
		}
	}
}

// Listen binds addr. Doing it apart from Serve lets the caller fail at
// startup when the port is taken.
func Listen(addr string) (net.Listener, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("metrics listener: %w", err)
	}
	return ln, nil
}

// Serve answers /metrics on ln until ctx is done.
func (r *Registry) Serve(ctx context.Context, ln net.Listener) {
	mux := http.NewServeMux()
	mux.Handle("/metrics", r)
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	_ = srv.Serve(ln)
}
