package breaker

import (
	"errors"

	"github.com/prometheus/client_golang/prometheus"
)

// Metric là ba metric cb_* của ResilienceMetrics bên Nest
// (resilience/resilience.metrics.ts), cùng tên, help, kiểu và nhãn, để cảnh
// báo CircuitBreakerOpen (`cb_state == 2`, for 1m, team oncall) và dashboard
// của Nest dùng được nguyên cho Go. Một Metric dùng chung cho mọi breaker của
// process; nhãn name phân biệt từng breaker, như Nest.
type Metric struct {
	chuyen    *prometheus.CounterVec // cb_state_transitions_total{name,from,to}
	goi       *prometheus.CounterVec // cb_calls_total{name,outcome}
	trangThai *prometheus.GaugeVec   // cb_state{name}
}

// DangKyMetric dựng ba metric và đăng ký vào reg (registry riêng của obs,
// không phải registry mặc định). Đăng ký hai lần vào một registry là lỗi lập
// trình (hai breaker cùng ghi một chuỗi cb_state) ⇒ panic, như MustRegister.
func DangKyMetric(reg prometheus.Registerer) *Metric {
	m := &Metric{
		chuyen: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "cb_state_transitions_total",
			Help: "Circuit breaker state transitions",
		}, []string{"name", "from", "to"}),
		goi: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "cb_calls_total",
			Help: "Circuit breaker call outcomes",
		}, []string{"name", "outcome"}),
		trangThai: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "cb_state",
			Help: "Circuit breaker current state (0=CLOSED, 1=HALF_OPEN, 2=OPEN)",
		}, []string{"name"}),
	}
	reg.MustRegister(m.chuyen, m.goi, m.trangThai)
	return m
}

// giaTriCbState: giá trị của cb_state theo help của Nest (0=CLOSED,
// 1=HALF_OPEN, 2=OPEN; circuit-breaker.service.ts:71, :76, :81). Khác thứ tự
// của kiểu trangThai.
func giaTriCbState(s trangThai) float64 {
	switch s {
	case mo:
		return 2
	case nuaMo:
		return 1
	}
	return 0
}

// datTrangThai đặt cb_state{name=ten}. m nil thì không làm gì.
func (m *Metric) datTrangThai(ten string, s trangThai) {
	if m == nil {
		return
	}
	m.trangThai.WithLabelValues(ten).Set(giaTriCbState(s))
}

// ghiChuyen ghi một lần đổi trạng thái: cb_state_transitions_total{name,
// from, to} tăng 1 và cb_state theo trạng thái mới. from là trạng thái thật
// trước đó, như log cb_state của Go (NB-030: Nest ghi cứng from 'CLOSED' ở sự
// kiện open, kể cả khi mở lại từ HALF_OPEN — circuit-breaker.service.ts:70).
// Gọi khi đang giữ b.mu, để gauge theo đúng thứ tự các lần đổi.
func (m *Metric) ghiChuyen(ten string, ch chuyen) {
	if m == nil {
		return
	}
	m.chuyen.WithLabelValues(ten, ch.tu.String(), ch.den.String()).Inc()
	m.datTrangThai(ten, ch.den)
}

// ghiGoi tăng cb_calls_total{name, outcome} cho kết cục err của một lời gọi Do.
func (m *Metric) ghiGoi(ten string, err error) {
	if m == nil {
		return
	}
	m.goi.WithLabelValues(ten, ketCucGoi(err)).Inc()
}

// ketCucGoi là classifyOutcome của Nest (circuit-breaker.service.ts:88-93),
// vốn xét CHỮ của lỗi: chứa "Breaker is open" ⇒ short-circuit; chứa "timed
// out" hay "timeout" (không phân biệt hoa thường) ⇒ timeout; còn lại ⇒ fail.
// Chữ lỗi của Go khác của Node, nên Go xét KIỂU lỗi cho cùng các loại:
//   - nil ⇒ success;
//   - ErrOpen ('Breaker is open' của opossum) ⇒ short-circuit;
//   - hết Timeout của breaker (ErrTimeout, 'Timed out after 1500ms') ⇒ timeout;
//   - lỗi có Timeout() true trong chuỗi bọc (net.Error: client ES hết hạn chờ
//     header hay dial) ⇒ timeout. Nest: TimeoutError 'Request timed out' và
//     ConnectionError 'Connect Timeout Error' của @elastic/transport đều chứa
//     "timeout". Chỉ tới được breaker khi requestTimeout × số lượt thử của
//     client ES dưới 1500 ms;
//   - còn lại (lỗi ES, lỗi map, panic) ⇒ fail.
//
// Còn khác Nest: client ES hết hạn đọc thân giữa chừng (Nest: ConnectionError
// 'Body Timeout Error' ⇒ timeout; Go: lỗi đọc thân thường ⇒ fail), và lỗi ES
// mà chữ tình cờ chứa "timeout". Cả hai chỉ đổi nhãn outcome, không đổi máy
// trạng thái.
func ketCucGoi(err error) string {
	switch {
	case err == nil:
		return "success"
	case errors.Is(err, ErrOpen):
		return "short-circuit"
	case errors.Is(err, ErrTimeout):
		return "timeout"
	}
	var hh interface{ Timeout() bool }
	if errors.As(err, &hh) && hh.Timeout() {
		return "timeout"
	}
	return "fail"
}
