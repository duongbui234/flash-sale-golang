// cmd/api/metric_test.go
//
// /api/v1/metrics của router thật, không hạ tầng (chạy cả ở -short): metric
// cb_* của breaker es-search và search_* của GET /search nằm trong registry
// riêng của obs. Hành vi theo request (ES giả, Redis và Postgres thật) ở
// TestTimKiem_RouterThat_Metric (search_integration_test.go).
package main

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

// Ngay khi router dựng xong (lúc boot), chưa request nào: cb_state
// {name="es-search"} 0 đã có, để cảnh báo CircuitBreakerOpen (`cb_state ==
// 2`, team oncall) luôn có chuỗi của Go để xét (Nest chỉ có chuỗi từ lần đổi
// trạng thái đầu tiên); search_results_zero_total 0 như prom-client của Nest
// (counter không nhãn). Không metric nào lọt vào registry mặc định của
// prometheus. Dựng router lần hai trên CÙNG Obs (hai breaker es-search cùng
// ghi một chuỗi cb_state) ⇒ panic khi đăng ký metric: mỗi lần dựng router cần
// một Obs mới.
func TestRouter_Metrics_BreakerVaSearchLucDung(t *testing.T) {
	d := testDeps()
	h := buildRouter(d)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/metrics", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/metrics = %d %s", w.Code, w.Body)
	}
	dong := strings.Split(w.Body.String(), "\n")
	for _, muon := range []string{
		"# HELP cb_state Circuit breaker current state (0=CLOSED, 1=HALF_OPEN, 2=OPEN)",
		"# TYPE cb_state gauge",
		`cb_state{name="es-search"} 0`,
		"# HELP search_results_zero_total Search queries returning 0 results",
		"# TYPE search_results_zero_total counter",
		"search_results_zero_total 0",
	} {
		if !slices.Contains(dong, muon) {
			t.Errorf("/api/v1/metrics thiếu dòng %q", muon)
		}
	}
	for _, ten := range []string{"cb_calls_total", "cb_state_transitions_total", "search_cache_hit_total", "search_es_errors_total"} {
		if strings.Contains(w.Body.String(), ten) {
			t.Errorf("%s có chuỗi trước request đầu tiên (Nest chỉ có từ lần tăng đầu)", ten)
		}
	}

	mfs, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, mf := range mfs {
		if n := mf.GetName(); strings.HasPrefix(n, "cb_") || strings.HasPrefix(n, "search_") {
			t.Errorf("registry mặc định có %s: metric phải vào registry riêng của obs", n)
		}
	}

	defer func() {
		if recover() == nil {
			t.Error("dựng router lần hai trên cùng Obs: muốn panic khi đăng ký metric trùng")
		}
	}()
	_ = buildMux(d)
}
