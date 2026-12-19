package metrics

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func scrape(t *testing.T, r *Registry) string {
	t.Helper()
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	return rec.Body.String()
}

func TestRendersSortedTypedSeries(t *testing.T) {
	r := New()
	r.Gauge("b_temp", "temp", 41.5, "sensor", `a"b`)
	r.Gauge("b_temp", "temp", 40, "sensor", "a")
	r.Inc("a_errors_total", "errors", "sensor", "a")
	r.Inc("a_errors_total", "errors", "sensor", "a")
	r.Collect(func() { r.Gauge("c_lazy", "lazy", 1) })

	want := `# HELP a_errors_total errors
# TYPE a_errors_total counter
a_errors_total{sensor="a"} 2
# HELP b_temp temp
# TYPE b_temp gauge
b_temp{sensor="a"} 40
b_temp{sensor="a\"b"} 41.5
# HELP c_lazy lazy
# TYPE c_lazy gauge
c_lazy 1
`
	if got := scrape(t, r); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestNilRegistryIsInert(t *testing.T) {
	var r *Registry
	r.Gauge("x", "x", 1)
	r.Inc("y_total", "y")
	r.Collect(func() {})
}

func TestServeAnswersMetricsAndStopsWithContext(t *testing.T) {
	r := New()
	r.Gauge("up", "up", 1)
	ln, err := Listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.Serve(ctx, ln, "", nil); close(done) }()

	resp, err := http.Get("http://" + ln.Addr().String() + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(body), "up 1\n") {
		t.Fatalf("body = %q", body)
	}
	cancel()
	<-done
}

func TestHandlerAuthAndMethods(t *testing.T) {
	r := New()
	r.Gauge("up", "up", 1)
	srv := httptest.NewServer(r.handler("s3cret"))
	defer srv.Close()

	do := func(method, path, auth string) int {
		req, _ := http.NewRequest(method, srv.URL+path, nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	for _, c := range []struct {
		method, path, auth string
		want               int
	}{
		{"GET", "/metrics", "Bearer s3cret", 200},
		{"HEAD", "/metrics", "Bearer s3cret", 200},
		{"GET", "/metrics", "", 401},
		{"GET", "/metrics", "Bearer wrong", 401},
		{"GET", "/metrics", "s3cret", 401},
		{"GET", "/metrics", "Basic s3cret", 401},
		{"POST", "/metrics", "Bearer s3cret", 405},
		{"GET", "/", "Bearer s3cret", 404},
	} {
		if got := do(c.method, c.path, c.auth); got != c.want {
			t.Errorf("%s %s auth=%q: status %d, want %d", c.method, c.path, c.auth, got, c.want)
		}
	}
}

func TestHandlerWithoutTokenIsOpen(t *testing.T) {
	r := New()
	srv := httptest.NewServer(r.handler(""))
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}
}
