package featureflag

import (
	"context"
	"errors"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/ddevtk/flash-sale-golang/internal/featureflag/internal/featureflagdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
)

// DanhGia là FeatureFlagsService.isEnabled cho module khác. Không L1, không L2
// (ID-051): mỗi lượt đọc thẳng PG nên bật tắt công tắc có hiệu lực ngay.
type DanhGia struct {
	q   *featureflagdb.Queries
	log *slog.Logger
	dem *boDem
}

// NewDanhGia: log nil ⇒ slog.Default(); reg nil ⇒ không đếm lỗi đọc.
func NewDanhGia(db *pgxpool.Pool, log *slog.Logger, reg prometheus.Registerer) *DanhGia {
	if log == nil {
		log = slog.Default()
	}
	return &DanhGia{q: featureflagdb.New(db), log: log, dem: dangKyMetric(reg)}
}

// Bat là isEnabled(ten, { userId }). Không có cờ hay PG lỗi ⇒ false, như cache
// của Nest trả null.
func (d *DanhGia) Bat(ctx context.Context, ten, userID string) bool {
	dong, err := d.q.GetFlagByName(ctx, ten)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			d.dem.docLoi()
			d.log.WarnContext(ctx, "đọc feature flag lỗi, coi như tắt", "flag", ten, "error", err)
		}
		return false
	}
	f := flagTu(dong)
	bat, err := danhGia(&f, authn.DanhTinh{UserID: userID, UserIDTruthy: userID != "", UserIDLaChuoi: true})
	return err == nil && bat
}
