// internal/catalog/shop/service_ghi.go
//
// SP3 lát 3c: phần seller (me) và admin của ShopService (shop.service.ts:23-
// 72, 133-178) trên ShopRepository (shop.repository.ts): cùng thứ tự kiểm,
// cùng message, cùng câu SQL. Hai route logo (MinIO) ở logo.go (lát 3d.2).
package shop

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// Trạng thái shop (shop.service.ts:11).
const (
	trangThaiActive int32 = 1
	trangThaiBanned int32 = -1
)

// Message nguyên văn của shop.service.ts.
const (
	errChuaCoShop      = loiKhongTimThay("Bạn chưa có cửa hàng")
	errShopKhongCo     = loiKhongTimThay("Shop không tồn tại")
	errShopKhoaSua     = loiCam("Shop của bạn đang bị tạm khoá, không thể cập nhật")
	errShopKhoa        = loiCam("Shop của bạn đang bị tạm khoá")
	errDaBan           = loiYeuCauSai("Shop đã bị ban từ trước")
	errKhongBiBan      = loiYeuCauSai("Shop hiện không ở trạng thái bị ban")
	errKhongCoDongShop = loiNoiBo("shop: update không thấy dòng (P2025)")
)

type loiCam string

func (e loiCam) Error() string        { return string(e) }
func (e loiCam) Is(target error) bool { return target == httpx.ErrForbidden }
func (e loiCam) UserMessage() string  { return string(e) }

type loiYeuCauSai string

func (e loiYeuCauSai) Error() string        { return string(e) }
func (e loiYeuCauSai) Is(target error) bool { return target == httpx.ErrBadRequest }
func (e loiYeuCauSai) UserMessage() string  { return string(e) }

// loiNoiBo: lỗi Prisma không map (P2025 ở update, skip ngoài int64) ⇒ 500.
type loiNoiBo string

func (e loiNoiBo) Error() string { return string(e) }

// ghi là phụ thuộc của phần seller/admin: Queries trên pool, bộ ghi audit,
// đồng hồ của @updatedAt, MinioService.
type ghi struct {
	q   *catalogdb.Queries
	au  *audit.Bo
	now func() time.Time
	kho khoFile // MinioService (route logo, lát 3d.2)
}

func (g *ghi) luc() time.Time { return g.now().UTC().Truncate(time.Millisecond) }

func shopTu(r catalogdb.CatalogShop) *Shop {
	return &Shop{
		ID: r.ID, OwnerID: r.OwnerID, Name: r.Name, Description: r.Description, LogoURL: r.LogoUrl,
		Status: r.Status, Deleted: r.Deleted,
		CreatedAt: httpx.NewTime(r.CreatedAt), UpdatedAt: httpx.NewTime(r.UpdatedAt),
	}
}

// cuaToi: findByOwnerId — không có ⇒ 404 "Bạn chưa có cửa hàng".
func (g *ghi) cuaToi(ctx context.Context, uid string) (catalogdb.CatalogShop, error) {
	r, err := g.q.GetShopByOwner(ctx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, errChuaCoShop
	}
	return r, err
}

func khongDong(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return errKhongCoDongShop
	}
	return err
}

// Me port getMyShop.
func (g *ghi) Me(ctx context.Context, uid string) (*Shop, error) {
	r, err := g.cuaToi(ctx, uid)
	if err != nil {
		return nil, err
	}
	return shopTu(r), nil
}

// UpdateMe port updateMyShop: `dto.x ?? undefined` ⇒ chỉ field khác null đổi;
// không field nào ⇒ Prisma không chạy UPDATE (KS3 u-rong), trả dòng hiện tại;
// audit luôn ghi (kể cả khi không đổi gì), như Nest.
func (g *ghi) UpdateMe(ctx context.Context, uid string, in SuaShop, ng audit.Nguon) (*Shop, error) {
	cu, err := g.cuaToi(ctx, uid)
	if err != nil {
		return nil, err
	}
	if cu.Status == trangThaiBanned {
		return nil, errShopKhoaSua
	}
	moi := cu
	setName := in.Name.Co && !in.Name.Null
	setDesc := in.Description.Co && !in.Description.Null
	if setName || setDesc {
		p := catalogdb.UpdateShopInfoParams{SetName: setName, SetDescription: setDesc, Luc: g.luc(), ID: cu.ID}
		if setName {
			p.Name = &in.Name.V
		}
		if setDesc {
			p.Description = &in.Description.V
		}
		if moi, err = g.q.UpdateShopInfo(ctx, p); err != nil {
			return nil, khongDong(err)
		}
	}
	type tenMoTa struct {
		Name        string  `json:"name"`
		Description *string `json:"description"`
	}
	g.au.Ghi(ctx, audit.Muc{UserID: uid, Action: "shop.updated", EntityType: "Shop", EntityID: cu.ID.String(),
		OldValue: jsonTu(tenMoTa{cu.Name, cu.Description}), NewValue: jsonTu(tenMoTa{moi.Name, moi.Description}), Nguon: ng})
	return shopTu(moi), nil
}

type chiTrangThai struct {
	Status int32 `json:"status"`
}

// StatusMe port updateMyStatus: trùng trạng thái ⇒ trả shop, không update,
// không audit.
func (g *ghi) StatusMe(ctx context.Context, uid string, status int32, ng audit.Nguon) (*Shop, error) {
	cu, err := g.cuaToi(ctx, uid)
	if err != nil {
		return nil, err
	}
	if cu.Status == trangThaiBanned {
		return nil, errShopKhoa
	}
	if cu.Status == status {
		return shopTu(cu), nil
	}
	moi, err := g.q.UpdateShopStatus(ctx, catalogdb.UpdateShopStatusParams{Status: status, Luc: g.luc(), ID: cu.ID})
	if err != nil {
		return nil, khongDong(err)
	}
	g.au.Ghi(ctx, audit.Muc{UserID: uid, Action: "shop.status_changed", EntityType: "Shop", EntityID: cu.ID.String(),
		OldValue: jsonTu(chiTrangThai{cu.Status}), NewValue: jsonTu(chiTrangThai{moi.Status}), Nguon: ng})
	return shopTu(moi), nil
}

// ListAdmin port listShopsAdmin/listForAdmin: skip = (page-1)*limit tính
// bằng số JS; ngoài int64 ⇒ 500 (Prisma từ chối skip không phải Int).
func (g *ghi) ListAdmin(ctx context.Context, b BoLocAdmin) (*Trang, error) {
	skip := (b.Page - 1) * b.Limit
	if skip >= math.MaxInt64 || skip < 0 {
		return nil, errSkipNgoaiInt
	}
	var owner *string
	if b.OwnerID != "" {
		owner = &b.OwnerID
	}
	rs, err := g.q.ListShopsAdmin(ctx, catalogdb.ListShopsAdminParams{CoStatus: b.CoStatus, Status: b.Status,
		OwnerID: owner, Lim: int64(b.Limit), Off: int64(skip)})
	if err != nil {
		return nil, err
	}
	n, err := g.q.CountShopsAdmin(ctx, catalogdb.CountShopsAdminParams{CoStatus: b.CoStatus, Status: b.Status, OwnerID: owner})
	if err != nil {
		return nil, err
	}
	t := &Trang{Data: make([]Shop, 0, len(rs)), Total: n}
	for _, r := range rs {
		t.Data = append(t.Data, *shopTu(r))
	}
	return t, nil
}

const errSkipNgoaiInt = loiNoiBo("shop: skip ngoài Int của Prisma")

// timTheoID: findById — không có ⇒ 404 "Shop không tồn tại".
func (g *ghi) timTheoID(ctx context.Context, id string) (catalogdb.CatalogShop, error) {
	r, err := g.q.GetShopByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, errShopKhongCo
	}
	return r, err
}

// Ban port banShop.
func (g *ghi) Ban(ctx context.Context, id, adminID, reason string, ng audit.Nguon) (*Shop, error) {
	cu, err := g.timTheoID(ctx, id)
	if err != nil {
		return nil, err
	}
	if cu.Status == trangThaiBanned {
		return nil, errDaBan
	}
	moi, err := g.q.UpdateShopStatus(ctx, catalogdb.UpdateShopStatusParams{Status: trangThaiBanned, Luc: g.luc(), ID: cu.ID})
	if err != nil {
		return nil, khongDong(err)
	}
	g.au.Ghi(ctx, audit.Muc{UserID: adminID, Action: "shop.banned", EntityType: "Shop", EntityID: id,
		OldValue: jsonTu(chiTrangThai{cu.Status}), NewValue: jsonTu(struct {
			Status int32  `json:"status"`
			Reason string `json:"reason"`
		}{trangThaiBanned, reason}), Nguon: ng})
	return shopTu(moi), nil
}

// Unban port unbanShop.
func (g *ghi) Unban(ctx context.Context, id, adminID string, ng audit.Nguon) (*Shop, error) {
	cu, err := g.timTheoID(ctx, id)
	if err != nil {
		return nil, err
	}
	if cu.Status != trangThaiBanned {
		return nil, errKhongBiBan
	}
	moi, err := g.q.UpdateShopStatus(ctx, catalogdb.UpdateShopStatusParams{Status: trangThaiActive, Luc: g.luc(), ID: cu.ID})
	if err != nil {
		return nil, khongDong(err)
	}
	g.au.Ghi(ctx, audit.Muc{UserID: adminID, Action: "shop.unbanned", EntityType: "Shop", EntityID: id,
		OldValue: jsonTu(chiTrangThai{trangThaiBanned}), NewValue: jsonTu(chiTrangThai{trangThaiActive}), Nguon: ng})
	return shopTu(moi), nil
}

func jsonTu(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}
