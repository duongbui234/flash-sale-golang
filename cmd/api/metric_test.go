// cmd/api/metric_test.go
//
// /api/v1/metrics của router thật, không hạ tầng (chạy cả ở -short): metric
// cb_* của breaker es-search và search_* của GET /search nằm trong registry
// riêng của obs. Hành vi theo request (ES giả, Redis và Postgres thật) ở
// TestTimKiem_RouterThat_Metric (search_integration_test.go).
package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/ddevtk/flash-sale-golang/internal/platform/breaker"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mq"
	"github.com/ddevtk/flash-sale-golang/internal/platform/worker"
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

// datLaiBreakerESBulkIndex: breaker es-bulk-index dựng lại ở lần gọi kế (với
// deps của test), khôi phục khi test xong.
func datLaiBreakerESBulkIndex(t *testing.T) {
	t.Helper()
	cuBr := brBulkES
	motBulkES, brBulkES = sync.Once{}, nil
	t.Cleanup(func() {
		motBulkES, brBulkES = sync.Once{}, cuBr
		if cuBr != nil {
			motBulkES.Do(func() {})
		}
	})
}

// Bộ cb_* dùng chung (routerDeps.MetricBreaker, như run()) phát chuỗi cho cả
// ba breaker của process với đúng nhãn name của Nest — es-search (route),
// rabbitmq-publish (outbox-publisher), es-bulk-index (hai worker search) — để
// cảnh báo CircuitBreakerOpen (`cb_state == 2`) xét được breaker của worker;
// đăng ký một lần, không panic. search_sync_events_total của worker
// search-sync nằm trên CÙNG registry (đăng ký rồi: đăng ký lại báo trùng).
func TestWorkers_MetricBreakerDungChung(t *testing.T) {
	datLaiBreakerESBulkIndex(t)
	d := testDeps()
	d.MQ = &mq.Conn{}
	d.MetricBreaker = breaker.DangKyMetric(d.Obs.Registry())
	h := buildRouter(d)
	for _, ten := range []string{worker.OutboxPublisher, worker.SearchSync, worker.SearchCategoryMoved} {
		if _, err := bangWorker[ten].Tao(d); err != nil {
			t.Fatalf("Tao %s: %v", ten, err)
		}
	}
	if err := breakerESBulkIndex(d).Do(context.Background(), func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/metrics", nil))
	dong := strings.Split(w.Body.String(), "\n")
	for _, muon := range []string{
		`cb_state{name="es-search"} 0`,
		`cb_state{name="rabbitmq-publish"} 0`,
		`cb_state{name="es-bulk-index"} 0`,
		`cb_calls_total{name="es-bulk-index",outcome="success"} 1`,
	} {
		if !slices.Contains(dong, muon) {
			t.Errorf("/api/v1/metrics thiếu dòng %q", muon)
		}
	}

	trung := prometheus.NewCounterVec(prometheus.CounterOpts{Name: "search_sync_events_total", Help: "Search sync consumer events"},
		[]string{"event_type", "status"})
	var da prometheus.AlreadyRegisteredError
	if err := d.Obs.Registry().Register(trung); !errors.As(err, &da) {
		t.Errorf("search_sync_events_total chưa đăng ký vào registry của Obs (Register = %v)", err)
	}
}

// Hai counter feature_flag_* mà rule cảnh báo đọc nằm trên registry của Obs ngay khi router
// dựng xong, và run() mở sẵn chuỗi của chúng cùng số đo pha tắt máy (SP6 lát 1).
func TestRouter_MetricCanhBaoFeatureFlagVaTatMay(t *testing.T) {
	d := testDeps()
	_ = buildRouter(d)
	for ten, nhan := range map[string][]string{
		"feature_flag_kill_switch_toggles_total": {"flag", "new_state"},
		"feature_flag_eval_errors_total":         {"source"},
	} {
		help := map[string]string{"feature_flag_kill_switch_toggles_total": "Kill switch flag toggle events",
			"feature_flag_eval_errors_total": "Feature flag evaluation errors"}[ten]
		var da prometheus.AlreadyRegisteredError
		if err := d.Obs.Registry().Register(prometheus.NewCounterVec(prometheus.CounterOpts{Name: ten, Help: help}, nhan)); !errors.As(err, &da) {
			t.Errorf("%s chưa đăng ký vào registry của Obs (Register = %v)", ten, err)
		}
	}
	raw, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, dong := range []string{"sd.DangKyMetric(observability.Registry())", "featureflag.MoMetric(ctx, pool, observability.Registry(), logger)"} {
		if strings.Count(string(raw), dong) != 1 {
			t.Errorf("main.go: muốn đúng một `%s`", dong)
		}
	}
}

// run() đăng ký bộ cb_* đúng một lần vào registry của Obs và đưa nó vào
// routerDeps.MetricBreaker (run() cần hạ tầng thật nên đọc mã nguồn).
func TestRun_MetricBreakerVaoRouterDeps(t *testing.T) {
	raw, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(raw)
	if n := strings.Count(src, "breaker.DangKyMetric("); n != 1 ||
		!strings.Contains(src, "metricBreaker := breaker.DangKyMetric(observability.Registry())") ||
		!strings.Contains(src, "MetricBreaker: metricBreaker") {
		t.Errorf("main.go: muốn đúng một `metricBreaker := breaker.DangKyMetric(observability.Registry())` (có %d lời gọi) và `MetricBreaker: metricBreaker` trong routerDeps", n)
	}
}
