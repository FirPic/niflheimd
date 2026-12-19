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
	go func() { r.Serve(ctx, ln); close(done) }()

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
