package flashsale

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"

	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/flashsale/internal/flashsaledb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

type store interface {
	ChienDichTheoID(ctx context.Context, id uuid.UUID) ([]flashsaledb.MarketingFlashSaleCampaign, error)
	ChienDichTheoSlug(ctx context.Context, slug string) ([]flashsaledb.MarketingFlashSaleCampaign, error)
	DanhSachChienDich(ctx context.Context, p flashsaledb.DanhSachChienDichParams) ([]flashsaledb.MarketingFlashSaleCampaign, error)
	ItemCuaChienDich(ctx context.Context, campaignID uuid.UUID) ([]flashsaledb.MarketingFlashSaleItem, error)
	ItemCuaNhieuChienDich(ctx context.Context, campaignIds []uuid.UUID) ([]flashsaledb.MarketingFlashSaleItem, error)
}

type service struct {
	q   store
	rdb *goredis.Client
	log *slog.Logger
}

// reUUID là UUID_RE của flash-sale-campaign.service.ts: có xét phiên bản và variant,
// không khớp thì tra theo slug.
var reUUID = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// DanhSach port repo.list: hai câu đọc riêng như Prisma, ghép item theo thứ tự PG trả.
func (s *service) DanhSach(ctx context.Context, b boLoc) ([]ChienDich[Item], error) {
	cds, err := s.q.DanhSachChienDich(ctx, flashsaledb.DanhSachChienDichParams{TrangThai: b.trangThai, GioiHan: b.gioiHan})
	if err != nil {
		return nil, fmt.Errorf("flashsale danh sách: %w", err)
	}
	ra := make([]ChienDich[Item], len(cds))
	if len(cds) == 0 {
		return ra, nil
	}
	ids, viTri := make([]uuid.UUID, len(cds)), make(map[uuid.UUID]int, len(cds))
	for i, c := range cds {
		ra[i], ids[i], viTri[c.ID] = dungChienDich(c, []Item{}), c.ID, i
	}
	items, err := s.q.ItemCuaNhieuChienDich(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("flashsale danh sách: item: %w", err)
	}
	for _, it := range items {
		c := &ra[viTri[it.CampaignID]]
		c.Items = append(c.Items, dungItem(it))
	}
	return ra, nil
}

// ChiTiet port getDetail: trả ChiTiet[ItemDangBan] khi chiến dịch ACTIVE, không thì
// ChiTiet[Item].
func (s *service) ChiTiet(ctx context.Context, idHaySlug string) (any, error) {
	var (
		cds []flashsaledb.MarketingFlashSaleCampaign
		err error
	)
	if reUUID.MatchString(idHaySlug) {
		cds, err = s.q.ChienDichTheoID(ctx, uuid.MustParse(idHaySlug))
	} else {
		cds, err = s.q.ChienDichTheoSlug(ctx, idHaySlug)
	}
	if err != nil {
		return nil, fmt.Errorf("flashsale chi tiết: %w", err)
	}
	if len(cds) == 0 {
		return nil, errKhongThay(idHaySlug)
	}
	c := cds[0]
	rows, err := s.q.ItemCuaChienDich(ctx, c.ID)
	if err != nil {
		return nil, fmt.Errorf("flashsale chi tiết: item: %w", err)
	}
	items := make([]Item, len(rows))
	for i, r := range rows {
		items[i] = dungItem(r)
	}
	if c.Status != trangThaiDangBan {
		return ChiTiet[Item]{ChienDich: dungChienDich(c, items), StockSource: "db"}, nil
	}
	conLai := s.conLai(ctx, c.ID, items)
	ban := make([]ItemDangBan, len(items))
	for i := range items {
		ban[i] = ItemDangBan{Item: items[i], RemainingStock: conLai[i]}
	}
	return ChiTiet[ItemDangBan]{ChienDich: dungChienDich(c, ban), StockSource: "redis"}, nil
}

// conLai đọc số suất còn lại của từng item trong một pipeline. Khoá không có hay
// lệnh lỗi ra 0, như Nest (NB-161); Go cảnh báo thêm một dòng để người vận hành thấy.
func (s *service) conLai(ctx context.Context, id uuid.UUID, items []Item) []soJS {
	ra := make([]soJS, len(items))
	if len(items) == 0 {
		return ra
	}
	pipe := s.rdb.Pipeline()
	lenh := make([]*goredis.StringCmd, len(items))
	for i, it := range items {
		lenh[i] = pipe.Get(ctx, appredis.Keys.FlashStock(id.String(), it.SkuID.String()))
	}
	_, _ = pipe.Exec(ctx) // lỗi nằm ở từng lệnh
	var loiDau error
	for i, l := range lenh {
		v, err := l.Result()
		switch {
		case err == nil:
			ra[i] = soJS(jsquery.ToNumber(v))
		case !errors.Is(err, goredis.Nil) && loiDau == nil:
			loiDau = err
		}
	}
	if loiDau != nil && ctx.Err() == nil { // khách ngắt không phải lỗi Redis
		s.log.WarnContext(ctx, "flash sale: không đọc được số suất còn lại, trả 0", "campaignId", id, "error", loiDau)
	}
	return ra
}

func dungTran(c flashsaledb.MarketingFlashSaleCampaign) ChienDichTran {
	return ChienDichTran{ID: c.ID, Name: c.Name, Slug: c.Slug, StartTime: ngayPrisma{httpx.NewTime(c.StartTime)}, EndTime: ngayPrisma{httpx.NewTime(c.EndTime)},
		Status: string(c.Status), MaxUserPerSku: c.MaxUserPerSku, QueueBatchSize: c.QueueBatchSize, QueueIntervalMs: c.QueueIntervalMs,
		CreatedBy: c.CreatedBy, CreatedAt: httpx.NewTime(c.CreatedAt), UpdatedAt: httpx.NewTime(c.UpdatedAt)}
}

func dungChienDich[I any](c flashsaledb.MarketingFlashSaleCampaign, items []I) ChienDich[I] {
	return ChienDich[I]{ChienDichTran: dungTran(c), Items: items}
}

func dungItem(r flashsaledb.MarketingFlashSaleItem) Item {
	return Item{ID: r.ID, CampaignID: r.CampaignID, SkuID: r.SkuID, FlashSalePrice: r.FlashSalePrice.String(),
		AllocatedStock: r.AllocatedStock, SoldCount: r.SoldCount, CreatedAt: httpx.NewTime(r.CreatedAt), UpdatedAt: httpx.NewTime(r.UpdatedAt)}
}
