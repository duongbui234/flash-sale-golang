// internal/search/popular_cron.go
//
// Cron search-popular (spec SP4 §4.8): @Cron('0 2 * * *', { timeZone:
// 'Asia/Ho_Chi_Minh' }) refreshPopular của SearchPopularService
// (search/services/search-popular.service.ts:42-72). Cùng lamMoiPopular với
// GET /search/popular (service_popular.go): một key v1, một TTL, một dạng
// JSON cho cả hai đường ghi lẫn hai đường đọc (popular, suggest).
package search

import (
	"context"
	"errors"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/ddevtk/flash-sale-golang/internal/platform/cron"
	"github.com/ddevtk/flash-sale-golang/internal/platform/worker"
)

// LamMoiPopular là refreshPopular: aggregate top 20 trong 7 ngày rồi
// `SET search:popular:v1:top20 <JSON> EX 3600` (ghi đè). Không trả lỗi: Nest
// nuốt mọi lỗi trong catch (log search.popular.refresh_failed, tăng
// search_popular_refresh_errors_total{error_type}) để @Cron không bao giờ ném
// — nhịp của cron luôn "ack" (phán quyết R-10).
func (c *Cron) LamMoiPopular(ctx context.Context) { c.svc.lamMoiPopular(ctx) }

// JobPopular: @Cron('0 2 * * *', ICT). Không khoá (SET ghi đè, chồng nhịp vô
// hại — spec SP4 §2).
func (c *Cron) JobPopular() cron.Job {
	return cron.Job{Ten: worker.SearchPopular, BieuThuc: "0 0 2 * * *", Loc: locVN, Chay: c.LamMoiPopular}
}

// dangKyLoiPopular: popularRefreshErrors của SearchMetrics
// (search-metrics.ts:79-84) — cùng tên, help, nhãn. Module search (route
// popular, cũng gọi refreshPopular khi cache trượt) và worker search-popular
// cùng process đăng ký vào cùng registry: lần sau dùng lại collector đã có
// thay vì panic như MustRegister.
func dangKyLoiPopular(reg prometheus.Registerer) *prometheus.CounterVec {
	c := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "search_popular_refresh_errors_total",
		Help: "Popular searches daily cron refresh errors",
	}, []string{"error_type"})
	if err := reg.Register(c); err != nil {
		var da prometheus.AlreadyRegisteredError
		if errors.As(err, &da) {
			if cu, ok := da.ExistingCollector.(*prometheus.CounterVec); ok {
				return cu
			}
		}
		panic(err)
	}
	return c
}
