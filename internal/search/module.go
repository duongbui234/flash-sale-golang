// internal/search/module.go
package search

import (
	"context"
	"log/slog"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/productview"
	"github.com/ddevtk/flash-sale-golang/internal/platform/breaker"
	"github.com/ddevtk/flash-sale-golang/internal/platform/es"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

// Deps nằm ở module.go (không ở handler*.go) vì nó mang kiểu pgx: ADR-004 §5
// luật 5 cấm file handler*.go chạm kiểu DB.
type Deps struct {
	// Pool: popular đọc search.search_log (lát 1d.1 Task 9); /search đọc
	// catalog.product_view (FTS) và ghi search.search_log (lát 1d.2). Suggest
	// không đọc DB.
	Pool *pgxpool.Pool
	// Redis: cache v2 của suggest và /search, khoá, key popular v1 (cùng DB
	// với Nest).
	Redis *goredis.Client
	// ES: client dùng chung với /health/ready, cấu hình như Nest (§13.2).
	ES     *es.Client
	Guards guard.Set
	Log    *slog.Logger
	// Metric: registry riêng của obs (obs.Obs.Registry), nơi module đăng ký
	// metric cb_* của breaker es-search và search_* của /search. nil: không
	// phát metric.
	Metric prometheus.Registerer
	// MetricBreaker: bộ metric cb_* dùng chung của process (cmd/api đăng ký
	// một lần, chung với breaker rabbitmq-publish và es-bulk-index của
	// worker). nil ⇒ New tự đăng ký bộ cb_* vào Metric (nếu Metric khác nil).
	MetricBreaker *breaker.Metric
}

type Module struct {
	h      *handler
	guards guard.Set
	ghiLog *ghiSearchLog
}

// New dựng service trên Redis, client ES và store (sqlc searchdb trên Pool,
// chờ lấy kết nối tối đa pg.HanLayKetNoi như Nest), cùng ba phụ thuộc của
// /search (spec SP1 §13.B):
//   - MỘT breaker es-search cho cả module, tức cả process (Nest bọc
//     searchViaElasticsearch một lần ở constructor — search.service.ts:67;
//     breaker dính theo tên). Log cb_state đi qua logger của module; metric
//     cb_* (cb_state = 0 ngay lúc dựng) qua d.MetricBreaker (nil ⇒ tự đăng
//     ký vào d.Metric), search_* vào d.Metric;
//   - store FTS trên Pool (newStoreFTS: lấy kết nối 10 s, câu 8 s);
//   - bộ ghi search_log dùng CHUNG store với popular (themSearchLog).
func New(d Deps) *Module {
	kho := newStore(poolCoHan{pool: d.Pool, han: pg.HanLayKetNoi})
	ghiLog := moiGhiSearchLog(kho, d.Log)
	svc := newService(d.Redis, d.ES, kho, d.Log)
	mb := d.MetricBreaker
	if d.Metric != nil {
		if mb == nil {
			mb = breaker.DangKyMetric(d.Metric)
		}
		svc.metric = dangKyMetricTimKiem(d.Metric)
		svc.loiPopular = dangKyLoiPopular(d.Metric)
	}
	svc.ngat = breaker.New(breaker.CauHinhESSearch(), svc.log, mb)
	svc.fts = newStoreFTS(d.Pool)
	svc.ghiLog = ghiLog
	return &Module{h: newHandler(svc), guards: d.Guards, ghiLog: ghiLog}
}

// NewDongBo dựng phía ghi ES của worker search-sync / search-category-moved
// (dongbo.go) trên client ES dùng chung, bộ đọc view của module chủ
// catalog/productview (cạnh search → catalog/productview của ADR-004, như
// SearchSyncService của Nest tiêm ProductViewRepository) và breaker
// es-bulk-index. Bên gọi dựng MỘT breaker cho cả process: breaker của Nest
// dính theo tên trong CircuitBreakerService, chung cho search-sync,
// category-moved và backfill. log nil ⇒ slog.Default().
func NewDongBo(c *es.Client, views *productview.Reader, ngat *breaker.Breaker, log *slog.Logger) *DongBo {
	return moiDongBo(c, views, ngat, log)
}

// Mount gắn route bằng ĐƯỜNG DẪN ĐẦY ĐỦ bên dưới /api/v1 (ADR-004 §3 ý 4).
// SearchController là @Public() CẤP LỚP (search.controller.ts:38-39) và mỗi
// route có @TokenBucket({ name }) riêng ⇒ PublicTB(tên): DecodePathParams →
// RateLimit theo IP → TokenBucket(tên) → handler (spec SP1 §13.2 "Guard").
// search: :47-55; suggest: :57-62; popular: :64-69.
func (m *Module) Mount(r chi.Router) {
	r.With(m.guards.PublicTB("search")).Get("/search", m.h.search)
	r.With(m.guards.PublicTB("suggest")).Get("/search/suggest", m.h.suggest)
	r.With(m.guards.PublicTB("popular")).Get("/search/popular", m.h.popular)
}

// ChoGhiLog chờ mọi lần ghi search_log đang chạy xong, kể cả lần bắt đầu
// trong lúc đang chờ, hoặc tới khi ctx xong. cmd/api đăng ký nó ở pha 2
// (drain) của lifecycle, trước khi pool Postgres đóng ở pha 3 (spec SP1
// §13.B "search_log").
func (m *Module) ChoGhiLog(ctx context.Context) error { return m.ghiLog.cho(ctx) }
