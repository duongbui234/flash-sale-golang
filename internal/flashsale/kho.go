package flashsale

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/flashsale/internal/flashsaledb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/outbox"
	"github.com/ddevtk/flash-sale-golang/internal/platform/realtime"
)

// DepsNgam là hạ tầng của ba việc chạy ngầm (SP5 lát 2).
type DepsNgam struct {
	DB *pgxpool.Pool
	// Redis phải là client không gửi lại lệnh (appredis.NewNgam).
	Redis *goredis.Client
	// Phat gửi sự kiện tới người đang xem (realtime.BoPhat).
	Phat interface {
		Phat(ctx context.Context, nsp string, ds ...realtime.SuKien)
	}
	Env      string           // chọn hạn transaction (pg.HanTxTheoEnv)
	Now      func() time.Time // nil ⇒ clock.NowUTC
	Logger   *slog.Logger     // nil ⇒ slog.Default()
	Registry prometheus.Registerer
}

func (d DepsNgam) macDinh() DepsNgam {
	if d.Now == nil {
		d.Now = clock.NowUTC
	}
	if d.Logger == nil {
		d.Logger = slog.Default()
	}
	return d
}

// traVe là ngăn nhận lại suất của đơn đã huỷ.
type traVe int

const (
	veChienDich traVe = iota // flash_sale_reserved: chiến dịch còn chạy, suất bán lại được
	veNganSach               // flash_sale_stock: chiến dịch đã hết
)

// khoFlash giữ ba ngăn kho flash sale (ngân sách, giữ chỗ, đã bán) khớp với đơn thật.
type khoFlash struct {
	now func() time.Time
	log *slog.Logger
}

func newKhoFlash(d DepsNgam) *khoFlash {
	d = d.macDinh()
	return &khoFlash{now: d.Now, log: d.Logger}
}

// luc là đồng hồ của @updatedAt và của outbox: mili giây như Date của JS.
func (k *khoFlash) luc() time.Time { return k.now().UTC().Truncate(time.Millisecond) }

// dongBoItem khớp sold_count của item và flash_sale_sold của kho với số đơn chưa huỷ,
// chuyển phần lệch về ngăn ve, và báo inventory.changed. Port syncItemWithOrders. Bên gọi
// đã khoá dòng chiến dịch trong cùng tx.
func (k *khoFlash) dongBoItem(ctx context.Context, tx pgx.Tx, cd, sku uuid.UUID, ve traVe) (truoc, sau int32, err error) {
	q := flashsaledb.New(tx)
	co, err := q.KhoaItem(ctx, flashsaledb.KhoaItemParams{CampaignID: cd, SkuID: sku})
	if err != nil {
		return 0, 0, err
	}
	if len(co) == 0 {
		k.log.WarnContext(ctx, "flash sale: không có item để khớp với đơn", "campaignId", cd, "skuId", sku)
		return 0, 0, nil
	}
	truoc = co[0]
	if sau, err = q.DemBanTuDon(ctx, flashsaledb.DemBanTuDonParams{SkuID: sku, CampaignID: cd.String()}); err != nil || sau == truoc {
		return truoc, sau, err
	}
	luc, tra := k.luc(), truoc-sau
	if err := q.DatDaBan(ctx, flashsaledb.DatDaBanParams{SoldCount: sau, Luc: luc, CampaignID: cd, SkuID: sku}); err != nil {
		return 0, 0, err
	}
	p := flashsaledb.ChuyenSuatParams{SkuID: sku, Ban: -tra, Luc: luc}
	if ve == veChienDich {
		p.Giu = tra
	} else {
		p.NganSach = tra
	}
	if err := k.chuyen(ctx, q, p); err != nil {
		return 0, 0, err
	}
	return truoc, sau, k.baoKhoDoi(ctx, tx, sku)
}

func (k *khoFlash) chuyen(ctx context.Context, q *flashsaledb.Queries, p flashsaledb.ChuyenSuatParams) error {
	n, err := q.ChuyenSuat(ctx, p)
	if err == nil && n == 0 {
		err = fmt.Errorf("flash sale: SKU %s không có dòng kho", p.SkuID)
	}
	return err
}

// baoKhoDoi ghi inventory.changed vào outbox: product-view đọc số suất còn lại.
func (k *khoFlash) baoKhoDoi(ctx context.Context, tx pgx.Tx, sku uuid.UUID) error {
	sp, err := flashsaledb.New(tx).SanPhamCuaSku(ctx, sku)
	if err != nil || len(sp) == 0 {
		return err
	}
	return k.outbox(ctx, tx, "Inventory", sku.String(), "inventory.changed", struct {
		SkuID     uuid.UUID `json:"skuId"`
		ProductID uuid.UUID `json:"productId"`
	}{sku, sp[0]})
}

func (k *khoFlash) outbox(ctx context.Context, tx pgx.Tx, loai, id, suKien string, than any) error {
	b, err := json.Marshal(than)
	if err != nil {
		return err
	}
	return outbox.Ghi(ctx, tx, outbox.SuKien{AggregateType: loai, AggregateID: id, EventType: suKien, Payload: b}, k.luc())
}
