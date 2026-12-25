// internal/trading/order/service.go
//
// Phần đọc của OrderService, OrderStatsService và hai hàm kiểm quyền của
// OrderController (Nest 3ed244e).
package order

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pagination"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/internal/trading/internal/tradingdb"
)

const (
	ttlThongKe     = 60 * time.Second // CACHE_TTL_SECONDS
	khoangThongKe  = 7 * 24 * time.Hour
	vaiTroAdmin    = "ADMIN"
	vaiTroNguoiBan = "SELLER"
)

// nguoi là req.user.
type nguoi struct {
	ID   uuid.UUID
	Role string
}

type service struct {
	q    *tradingdb.Queries
	dong *storeDong
	rdb  *goredis.Client
	now  func() time.Time
	loc  *time.Location

	chuyen *Chuyen
}

// DanhSach port getMyOrders. scope=seller chỉ chuyển con trỏ, limit và status:
// statuses, groupId bị bỏ im lặng.
func (s *service) DanhSach(ctx context.Context, uid uuid.UUID, b boLoc) (*TrangDon, error) {
	l := locDon{chu: uid, lay: b.Limit + 1} // +1 để biết hasMore
	if b.Cursor != "" {
		ct, err := giaiConTro(b.Cursor, s.loc)
		if err != nil {
			return nil, err
		}
		l.conTro = ct
	}
	if b.Status != "" {
		l.statuses = []string{b.Status}
	}
	if b.Scope == scopeSeller {
		shop, err := s.q.ShopCuaChu(ctx, uid)
		if errors.Is(err, pgx.ErrNoRows) {
			return &TrangDon{Items: []Don[Dong]{}}, nil
		}
		if err != nil {
			return nil, err
		}
		l.theoShop, l.chu = true, shop
	} else {
		l.groupID = b.GroupID
		if len(b.Statuses) > 0 {
			l.statuses = b.Statuses
		}
	}
	ds, err := s.dong.danhSach(ctx, l)
	if err != nil {
		return nil, err
	}
	tr := &TrangDon{HasMore: len(ds) > b.Limit}
	if tr.HasMore {
		ds = ds[:b.Limit]
		cuoi := ds[len(ds)-1]
		tiep := pagination.Encode(cuoi.ID.String(), cuoi.CreatedAt)
		tr.NextCursor = &tiep
	}
	tr.Items, err = s.kemDong(ctx, ds)
	if err != nil {
		return nil, err
	}
	return tr, nil
}

// kemDong gắn items vào từng đơn (include: { items: true }).
func (s *service) kemDong(ctx context.Context, ds []dongDon) ([]Don[Dong], error) {
	ra := make([]Don[Dong], 0, len(ds))
	if len(ds) == 0 {
		return ra, nil
	}
	ids := make([]uuid.UUID, len(ds))
	for i, d := range ds {
		ids[i] = d.ID
	}
	rows, err := s.q.DongCuaDon(ctx, ids)
	if err != nil {
		return nil, err
	}
	theoDon := make(map[uuid.UUID][]Dong, len(ds))
	for _, r := range rows {
		h, err := dongTu(dongHang(r))
		if err != nil {
			return nil, err
		}
		theoDon[h.OrderID] = append(theoDon[h.OrderID], h)
	}
	for _, d := range ds {
		items := theoDon[d.ID]
		if items == nil {
			items = []Dong{}
		}
		don, err := dungDon(d, items)
		if err != nil {
			return nil, err
		}
		ra = append(ra, don)
	}
	return ra, nil
}

// docDon đọc đơn theo id của path; không có ⇒ 404 mang đúng chữ id đó.
func (s *service) docDon(ctx context.Context, id string) (dongDon, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return dongDon{}, fmt.Errorf("order: id %q: %w", id, err)
	}
	r, err := s.q.DonTheoID(ctx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return dongDon{}, loiKhongCoDon(id)
	}
	if err != nil {
		return dongDon{}, err
	}
	return dongDon(r), nil
}

// donXemDuoc port getOrder rồi assertCanRead: ADMIN, người mua, hay chủ shop
// của đơn.
func (s *service) donXemDuoc(ctx context.Context, id string, u nguoi) (dongDon, error) {
	d, err := s.docDon(ctx, id)
	if err != nil {
		return dongDon{}, err
	}
	if u.Role == vaiTroAdmin || d.UserID != nil && *d.UserID == u.ID {
		return d, nil
	}
	// `.catch(() => null)`: lỗi DB ở bước này cũng là 403.
	if chu, err := s.q.ChuShop(ctx, d.ShopID); err != nil || chu != u.ID {
		return dongDon{}, loiKhongQuyenXem()
	}
	return d, nil
}

// ChiTiet port GET /orders/:id: đơn và các dòng kèm tên sản phẩm hiện tại.
func (s *service) ChiTiet(ctx context.Context, id string, u nguoi) (*Don[DongChiTiet], error) {
	d, err := s.donXemDuoc(ctx, id, u)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.DongCuaDon(ctx, []uuid.UUID{d.ID})
	if err != nil {
		return nil, err
	}
	theoSKU := map[uuid.UUID]tradingdb.SkuCuaDongRow{}
	if len(rows) > 0 {
		ids := make([]uuid.UUID, len(rows))
		for i, r := range rows {
			ids[i] = r.SkuID
		}
		skus, err := s.q.SkuCuaDong(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, k := range skus {
			theoSKU[k.SkuID] = k
		}
	}
	items := make([]DongChiTiet, len(rows))
	for i, r := range rows {
		h, err := dongTu(dongHang(r))
		if err != nil {
			return nil, err
		}
		ct := DongChiTiet{Dong: h, SkuAttributes: json.RawMessage("null")}
		if k, co := theoSKU[r.SkuID]; co {
			ct.ProductID, ct.ProductName = &k.ProductID, &k.ProductName
			if ct.SkuAttributes, err = cotJSON(k.Attributes); err != nil {
				return nil, fmt.Errorf("order: attributes của SKU %s: %w", k.SkuID, err)
			}
		}
		items[i] = ct
	}
	don, err := dungDon(d, items)
	if err != nil {
		return nil, err
	}
	return &don, nil
}

// DongThoiGian port GET /orders/:id/timeline.
func (s *service) DongThoiGian(ctx context.Context, id string, u nguoi) ([]LichSu, error) {
	d, err := s.donXemDuoc(ctx, id, u)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.LichSuDon(ctx, d.ID)
	if err != nil {
		return nil, err
	}
	ra := make([]LichSu, len(rows))
	for i, r := range rows {
		if ra[i], err = lichSuTu(dongLichSu(r)); err != nil {
			return nil, err
		}
	}
	return ra, nil
}

// ThongKe port getSellerStats: cache chung key với Nest (Nest DEL key khi đơn
// đổi trạng thái), lỗi Redis ném tiếp (500). Không có shop thì không ghi cache.
func (s *service) ThongKe(ctx context.Context, u nguoi) (json.RawMessage, error) {
	if u.Role != vaiTroNguoiBan && u.Role != vaiTroAdmin {
		return nil, loiChiSeller()
	}
	khoa := appredis.Keys.StatsSeller(u.ID.String())
	co, err := s.rdb.Get(ctx, khoa).Bytes()
	if err != nil && !errors.Is(err, goredis.Nil) {
		return nil, fmt.Errorf("order: đọc cache thống kê: %w", err)
	}
	if len(co) > 0 { // `if (cached)`: chuỗi rỗng là falsy
		return jsjson.Normalize(co)
	}
	shop, err := s.q.ShopCuaChu(ctx, u.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return json.Marshal(thongKe{})
	}
	if err != nil {
		return nil, err
	}
	moc := time.UnixMilli(s.now().Add(-khoangThongKe).UnixMilli()).UTC()
	dem, err := s.q.DemDonShop(ctx, tradingdb.DemDonShopParams{ShopID: shop, Moc: moc})
	if err != nil {
		return nil, err
	}
	j, err := json.Marshal(thongKe(dem))
	if err != nil {
		return nil, err
	}
	if err := s.rdb.SetEx(ctx, khoa, j, ttlThongKe).Err(); err != nil {
		return nil, fmt.Errorf("order: ghi cache thống kê: %w", err)
	}
	return j, nil
}
