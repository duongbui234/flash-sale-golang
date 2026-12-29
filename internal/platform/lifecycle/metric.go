package lifecycle

import "github.com/prometheus/client_golang/prometheus"

// DangKyMetric đăng ký shutdown_phase_duration_seconds (lifecycle.metrics.ts) và mở sẵn ba
// chuỗi. Như Nest, số đo có sau khi server đã ngừng nghe ở pha 1 nên Prometheus không kịp đọc
// (NB-191); log "pha xong" và "pha vượt budget" là chỗ xem thật.
func (s *Shutdown) DangKyMetric(reg prometheus.Registerer) {
	s.doPha = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name: "shutdown_phase_duration_seconds", Help: "Shutdown phase duration",
		Buckets: []float64{0.1, 0.5, 1, 2, 5, 10, 20, 30},
	}, []string{"phase"})
	reg.MustRegister(s.doPha)
	for _, pha := range []string{"1", "2", "3"} {
		s.doPha.WithLabelValues(pha)
	}
}
