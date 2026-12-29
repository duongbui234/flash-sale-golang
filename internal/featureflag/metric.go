package featureflag

import (
	"context"
	"errors"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/ddevtk/flash-sale-golang/internal/featureflag/internal/featureflagdb"
)

// boDem là hai counter mà rule Prometheus của repo Nest đọc (feature-flags.metrics.ts):
// FlashSaleKillSwitchToggled và FeatureFlagEvalErrors. nil thì không đếm.
type boDem struct{ congTac, loiDoc *prometheus.CounterVec }

func dangKyMetric(reg prometheus.Registerer) *boDem {
	if reg == nil {
		return nil
	}
	return &boDem{
		congTac: dungChung(reg, prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "feature_flag_kill_switch_toggles_total", Help: "Kill switch flag toggle events"}, []string{"flag", "new_state"})),
		loiDoc: dungChung(reg, prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "feature_flag_eval_errors_total", Help: "Feature flag evaluation errors"}, []string{"source"})),
	}
}

// dungChung: route sửa cờ, bộ đánh giá cờ và MoMetric cùng đăng ký vào một registry, lần sau
// dùng lại counter của lần đầu.
func dungChung(reg prometheus.Registerer, c *prometheus.CounterVec) *prometheus.CounterVec {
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

// moCongTac mở hai chuỗi của một công tắc ở 0 (ID-052). Không có nó thì chuỗi chỉ hiện ra cùng
// lần đổi đầu tiên với giá trị 1, increase() bằng 0 và cảnh báo bỏ lỡ đúng lần đó.
func (b *boDem) moCongTac(flag string) {
	if b != nil {
		b.congTac.WithLabelValues(flag, "enabled")
		b.congTac.WithLabelValues(flag, "disabled")
	}
}

func (b *boDem) doiCongTac(flag string, bat bool) {
	if b == nil {
		return
	}
	trangThai := "disabled"
	if bat {
		trangThai = "enabled"
	}
	b.congTac.WithLabelValues(flag, trangThai).Inc()
}

// docLoi: chỉ có source "pg", vì Go không đọc cờ từ Redis (ID-039, ID-051).
func (b *boDem) docLoi() {
	if b != nil {
		b.loiDoc.WithLabelValues("pg").Inc()
	}
}

// MoMetric mở sẵn chuỗi của mọi công tắc đang có và của lỗi đọc, gọi một lần lúc boot. Không
// đọc được danh sách cờ thì chỉ ghi log.
func MoMetric(ctx context.Context, pool *pgxpool.Pool, reg prometheus.Registerer, log *slog.Logger) {
	b := dangKyMetric(reg)
	b.loiDoc.WithLabelValues("pg")
	ds, err := featureflagdb.New(pool).ListFlags(ctx)
	if err != nil {
		log.WarnContext(ctx, "không mở sẵn được chuỗi metric của công tắc", "err", err)
		return
	}
	for _, d := range ds {
		if d.KillSwitch {
			b.moCongTac(d.Name)
		}
	}
}
