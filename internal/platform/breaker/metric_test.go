package breaker

import (
	"context"
	"errors"
	"log/slog"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Metric cb_* của breaker so với ResilienceMetrics và CircuitBreakerService
// của Nest (resilience/resilience.metrics.ts, circuit-breaker.service.ts:33-93).
// Đọc qua promhttp như Prometheus scrape /api/v1/metrics.

// vanBanMetric: thân text của reg như /metrics trả.
func vanBanMetric(t *testing.T, reg *prometheus.Registry) string {
	t.Helper()
	rec := httptest.NewRecorder()
	promhttp.HandlerFor(reg, promhttp.HandlerOpts{}).ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	return rec.Body.String()
}

// dongMetric: các dòng mẫu (không phải # HELP/# TYPE) có tiền tố ten, theo
// thứ tự của /metrics.
func dongMetric(t *testing.T, reg *prometheus.Registry, ten string) []string {
	t.Helper()
	var kq []string
	for _, d := range strings.Split(vanBanMetric(t, reg), "\n") {
		if strings.HasPrefix(d, ten+"{") || strings.HasPrefix(d, ten+" ") {
			kq = append(kq, d)
		}
	}
	return kq
}

func soDongMetric(t *testing.T, reg *prometheus.Registry, ten string, muon ...string) {
	t.Helper()
	if got := dongMetric(t, reg, ten); strings.Join(got, "\n") != strings.Join(muon, "\n") {
		t.Errorf("%s:\n  %s\nmuốn:\n  %s", ten, strings.Join(got, "\n  "), strings.Join(muon, "\n  "))
	}
}

func moiCoMetric(cfg Config) (*Breaker, *prometheus.Registry) {
	reg := prometheus.NewRegistry()
	return New(cfg, slog.New(&ghiLog{}), DangKyMetric(reg)), reg
}

// Tên, help, kiểu và nhãn trùng resilience.metrics.ts. cb_state của breaker
// có ngay lúc dựng (0, CLOSED) để `cb_state == 2` của cảnh báo
// CircuitBreakerOpen luôn có chuỗi để xét; Nest chỉ set cb_state ở sự kiện
// open/halfOpen/close nên trước lần đổi trạng thái đầu tiên không có chuỗi
// nào. cb_calls_total và cb_state_transitions_total chỉ có chuỗi khi có lần
// đầu, như Nest.
func TestMetric_TenHelpVaCbStateLucDung(t *testing.T) {
	_, reg := moiCoMetric(CauHinhESSearch())
	van := vanBanMetric(t, reg)
	for _, d := range []string{
		"# HELP cb_state Circuit breaker current state (0=CLOSED, 1=HALF_OPEN, 2=OPEN)",
		"# TYPE cb_state gauge",
		`cb_state{name="es-search"} 0`,
	} {
		if !slices.Contains(strings.Split(van, "\n"), d) {
			t.Errorf("/metrics thiếu dòng %q:\n%s", d, van)
		}
	}
	for _, ten := range []string{"cb_calls_total", "cb_state_transitions_total"} {
		if strings.Contains(van, ten) {
			t.Errorf("%s có chuỗi trước lời gọi đầu tiên:\n%s", ten, van)
		}
	}

	// Sau một lời gọi và một lần đổi trạng thái: help và kiểu của hai counter.
	synctest.Test(t, func(t *testing.T) {
		b, reg := moiCoMetric(CauHinhESSearch())
		for range 5 {
			_ = b.Do(context.Background(), thatBai)
		}
		van := vanBanMetric(t, reg)
		for _, d := range []string{
			"# HELP cb_calls_total Circuit breaker call outcomes",
			"# TYPE cb_calls_total counter",
			"# HELP cb_state_transitions_total Circuit breaker state transitions",
			"# TYPE cb_state_transitions_total counter",
		} {
			if !slices.Contains(strings.Split(van, "\n"), d) {
				t.Errorf("/metrics thiếu dòng %q:\n%s", d, van)
			}
		}
	})
}

// loiHetHanMang giả lỗi hết hạn của net/http (chờ header quá
// ResponseHeaderTimeout) hay của dial: net.Error có Timeout() true.
type loiHetHanMang struct{}

func (loiHetHanMang) Error() string   { return "net/http: timeout awaiting response headers" }
func (loiHetHanMang) Timeout() bool   { return true }
func (loiHetHanMang) Temporary() bool { return true }

// cb_calls_total{name,outcome}: bốn outcome của classifyOutcome
// (circuit-breaker.service.ts:88-93). Nest xét chữ của lỗi: "Breaker is open"
// ⇒ short-circuit; "timed out"/"timeout" (không phân biệt hoa thường) ⇒
// timeout; còn lại ⇒ fail. Go xét kiểu: ErrOpen ⇒ short-circuit; hết Timeout
// của breaker (ErrTimeout) hay lỗi có Timeout() true trong chuỗi bọc (hết hạn
// chờ header hay dial của client ES — Nest: TimeoutError 'Request timed out',
// ConnectionError 'Connect Timeout Error', đều chứa "timeout") ⇒ timeout; lỗi
// khác, kể cả panic ⇒ fail.
func TestMetric_CbCalls_BonOutcome(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg := CauHinhESSearch()
		cfg.NguongLuot = 1000 // không mở trong lúc đếm các outcome
		b, reg := moiCoMetric(cfg)
		ctx := context.Background()
		_ = b.Do(ctx, thanhCong)
		_ = b.Do(ctx, thanhCong)
		_ = b.Do(ctx, thatBai)
		_ = b.Do(ctx, func(context.Context) error { panic("x") })
		_ = b.Do(ctx, func(context.Context) error { return loiHetHanMang{} })
		_ = b.Do(ctx, func(context.Context) error { return errors.Join(errors.New("bọc"), loiHetHanMang{}) })
		xong := make(chan struct{})
		if err := b.Do(ctx, func(ctx context.Context) error {
			defer close(xong)
			<-ctx.Done()
			return ctx.Err()
		}); !errors.Is(err, ErrTimeout) {
			t.Fatalf("err = %v, muốn hết giờ", err)
		}
		<-xong
		soDongMetric(t, reg, "cb_calls_total",
			`cb_calls_total{name="es-search",outcome="fail"} 2`,
			`cb_calls_total{name="es-search",outcome="success"} 2`,
			`cb_calls_total{name="es-search",outcome="timeout"} 3`,
		)
	})

	synctest.Test(t, func(t *testing.T) {
		b, reg := moiCoMetric(CauHinhESSearch())
		for range 5 {
			_ = b.Do(context.Background(), thatBai)
		}
		daChay := false
		if err := b.Do(context.Background(), func(context.Context) error { daChay = true; return nil }); err != ErrOpen || daChay {
			t.Fatalf("err = %v, fn chạy %v; muốn ErrOpen, không chạy", err, daChay)
		}
		soDongMetric(t, reg, "cb_calls_total",
			`cb_calls_total{name="es-search",outcome="fail"} 5`,
			`cb_calls_total{name="es-search",outcome="short-circuit"} 1`,
		)
	})
}

// cb_state (0=CLOSED, 1=HALF_OPEN, 2=OPEN) và cb_state_transitions_total
// theo đúng từng lần đổi trạng thái, cùng lúc với log cb_state, kể cả lần sang
// HALF_OPEN do hẹn giờ (không cần request). Khác Nest (NB-030): from luôn là
// trạng thái thật trước đó — mở lại từ HALF_OPEN ghi from="HALF_OPEN", Nest
// ghi cứng from: 'CLOSED' ở sự kiện open (circuit-breaker.service.ts:70).
func TestMetric_CbStateVaTransitions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b, reg := moiCoMetric(CauHinhESSearch())
		trangThai := func(muon string) {
			t.Helper()
			soDongMetric(t, reg, "cb_state", `cb_state{name="es-search"} `+muon)
		}
		ctx := context.Background()
		for range 4 {
			_ = b.Do(ctx, thatBai)
		}
		trangThai("0")
		_ = b.Do(ctx, thatBai) // lần thứ 5: mở
		trangThai("2")
		time.Sleep(30 * time.Second)
		synctest.Wait()
		trangThai("1")         // hẹn giờ, chưa có request nào
		_ = b.Do(ctx, thatBai) // lượt thử lỗi: mở lại
		trangThai("2")
		time.Sleep(30 * time.Second)
		synctest.Wait()
		trangThai("1")
		_ = b.Do(ctx, thanhCong) // lượt thử ổn: đóng
		trangThai("0")

		soDongMetric(t, reg, "cb_state_transitions_total",
			`cb_state_transitions_total{from="CLOSED",name="es-search",to="OPEN"} 1`,
			`cb_state_transitions_total{from="HALF_OPEN",name="es-search",to="CLOSED"} 1`,
			`cb_state_transitions_total{from="HALF_OPEN",name="es-search",to="OPEN"} 1`,
			`cb_state_transitions_total{from="OPEN",name="es-search",to="HALF_OPEN"} 2`,
		)
	})
}

// Breaker không có Metric (nil) vẫn chạy như cũ; hai breaker dựng trên cùng
// registry (router dựng hai lần trên một Obs) dùng chung các chuỗi.
func TestMetric_NilVaDangKyHaiLan(t *testing.T) {
	b := New(CauHinhESSearch(), nil, nil)
	if err := b.Do(context.Background(), thanhCong); err != nil {
		t.Fatalf("breaker không metric: %v", err)
	}
	reg := prometheus.NewRegistry()
	b1 := New(CauHinhESSearch(), nil, DangKyMetric(reg))
	b2 := New(CauHinhESSearch(), nil, DangKyMetric(reg))
	_ = b1.Do(context.Background(), thanhCong)
	_ = b2.Do(context.Background(), thanhCong)
	soDongMetric(t, reg, "cb_calls_total", `cb_calls_total{name="es-search",outcome="success"} 2`)
}
