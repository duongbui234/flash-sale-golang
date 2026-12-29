package lifecycle

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Nest (shutdown.service.ts:85-101) đo mỗi pha một lần, kể cả pha không có hook; bucket
// 0.1 0.5 1 2 5 10 20 30.
func TestShutdown_DoThoiGianTungPha(t *testing.T) {
	reg := prometheus.NewRegistry()
	xem := func() string {
		w := httptest.NewRecorder()
		promhttp.HandlerFor(reg, promhttp.HandlerOpts{}).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
		return w.Body.String()
	}
	s := NewShutdown(slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.DangKyMetric(reg)
	for _, pha := range []string{"1", "2", "3"} {
		if d := `shutdown_phase_duration_seconds_count{phase="` + pha + `"} 0`; !strings.Contains(xem(), d+"\n") {
			t.Errorf("trước khi tắt thiếu %s", d)
		}
	}
	s.RegisterPhase2("ngu", func(context.Context) error { time.Sleep(150 * time.Millisecond); return nil })
	if err := s.Run(context.Background(), "SIGTERM"); err != nil {
		t.Fatal(err)
	}
	ra := xem()
	for _, d := range []string{
		"# HELP shutdown_phase_duration_seconds Shutdown phase duration",
		"# TYPE shutdown_phase_duration_seconds histogram",
		`shutdown_phase_duration_seconds_bucket{phase="1",le="0.1"} 1`,
		`shutdown_phase_duration_seconds_bucket{phase="2",le="0.1"} 0`,
		`shutdown_phase_duration_seconds_bucket{phase="2",le="0.5"} 1`,
		`shutdown_phase_duration_seconds_count{phase="1"} 1`,
		`shutdown_phase_duration_seconds_count{phase="2"} 1`,
		`shutdown_phase_duration_seconds_count{phase="3"} 1`,
	} {
		if !strings.Contains(ra, d+"\n") {
			t.Errorf("thiếu dòng %q", d)
		}
	}
	for _, le := range []string{"0.1", "0.5", "1", "2", "5", "10", "20", "30", "+Inf"} {
		if !strings.Contains(ra, `phase="3",le="`+le+`"`) {
			t.Errorf("thiếu bucket %s", le)
		}
	}
	if n := strings.Count(ra, `_bucket{phase="3"`); n != 9 {
		t.Errorf("%d bucket, muốn 9", n)
	}
}
