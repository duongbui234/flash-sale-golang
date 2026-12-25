package cart

// Port CartService và CartValidationService (cart.service.ts,
// cart-validation.service.ts): cùng thứ tự kiểm, cùng câu SQL. Đọc chạy ngoài
// transaction như Nest.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/trading/internal/tradingdb"
)

// Giới hạn của CART_POLICY (cart.constant.ts).
const (
	soDongToiDa       = 100
	soLuongToiDa      = 99
	trangThaiDangDung = "ACTIVE"
)

type service struct {
	pool *pgxpool.Pool
	q    *tradingdb.Queries
	au   *audit.Bo
	now  func() time.Time
	han  pg.HanTx
	log  *slog.Logger
}

// luc: đồng hồ tiêm, UTC, cắt ms (Date của JS).
func (s *service) luc() time.Time { return s.now().UTC().Truncate(time.Millisecond) }

// layHayTaoGio port getOrCreateCart (cart.service.ts:28-45): giỏ ACTIVE bất kỳ
// (không orderBy), không có thì tạo. q là q của tx khi gọi trong tx.
func (s *service) layHayTaoGio(ctx context.Context, q *tradingdb.Queries, uid uuid.UUID) (gio, error) {
	r, err := q.GioActive(ctx, uid)
	if err == nil {
		return gio{ID: r.ID, UserID: r.UserID, Status: r.Status, UpdatedAt: r.UpdatedAt}, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return gio{}, err
	}
	t, err := q.TaoGio(ctx, tradingdb.TaoGioParams{UserID: uid, Luc: s.luc()})
	if err != nil {
		return gio{}, err
	}
	return gio{ID: t.ID, UserID: t.UserID, Status: t.Status, UpdatedAt: t.UpdatedAt}, nil
}

func dongTu(r tradingdb.DongCuaGioRow) dongGio {
	return dongGio{ID: r.ID, CartID: r.CartID, ShopID: r.ShopID, SkuID: r.SkuID, ShopName: r.ShopName,
		ProductImg: r.ProductImg, SkuInfo: r.SkuInfo, Price: r.Price, Quantity: r.Quantity,
		Version: r.Version, IsSelected: r.IsSelected}
}

func skuBanTu(r tradingdb.SkuDeBanRow) skuBan {
	s := skuBan{ID: r.ID, ShopID: r.ShopID, ShopName: r.ShopName, Price: r.Price, Attributes: r.Attributes,
		Status: r.Status, SPStatus: r.SpStatus, SPDeleted: r.SpDeleted,
		ShopStatus: r.ShopStatus, ShopDeleted: r.ShopDeleted}
	if r.TotalStock != nil && r.ReservedStock != nil {
		s.CoKho, s.TotalStock, s.ReservedStock = true, *r.TotalStock, *r.ReservedStock
	}
	return s
}

// XemGio port getCartSummary: giỏ (tạo nếu chưa có) và mọi dòng theo createdAt.
func (s *service) XemGio(ctx context.Context, uid uuid.UUID) (*Gio, error) {
	g, err := s.layHayTaoGio(ctx, s.q, uid)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.DongCuaGio(ctx, g.ID)
	if err != nil {
		return nil, err
	}
	ds := make([]dongGio, len(rows))
	for i, r := range rows {
		ds[i] = dongTu(r)
	}
	return dungTomTat(g, ds)
}

// KiemGio port validateCart không preload: chỉ dòng đã chọn, SKU đọc một lô.
func (s *service) KiemGio(ctx context.Context, uid uuid.UUID) (*KetQuaKiem, error) {
	_, ds, err := s.dongDaChon(ctx, uid)
	if err != nil {
		return nil, err
	}
	return kiemDong(ctx, s.q, ds)
}

// dongDaChon lấy (hay tạo) giỏ ACTIVE và các dòng đã chọn.
func (s *service) dongDaChon(ctx context.Context, uid uuid.UUID) (uuid.UUID, []dongGio, error) {
	g, err := s.layHayTaoGio(ctx, s.q, uid)
	if err != nil {
		return uuid.UUID{}, nil, err
	}
	rows, err := s.q.DongDaChon(ctx, g.ID)
	if err != nil {
		return uuid.UUID{}, nil, err
	}
	ds := make([]dongGio, len(rows))
	for i, r := range rows {
		ds[i] = dongTu(tradingdb.DongCuaGioRow(r))
	}
	return g.ID, ds, nil
}

// kiemDong đọc SKU của ds một lô rồi kiểm từng dòng.
func kiemDong(ctx context.Context, q *tradingdb.Queries, ds []dongGio) (*KetQuaKiem, error) {
	theoID := map[uuid.UUID]skuBan{}
	var ids []uuid.UUID
	coSKU := map[uuid.UUID]bool{}
	for _, d := range ds {
		if !coSKU[d.SkuID] {
			coSKU[d.SkuID] = true
			ids = append(ids, d.SkuID)
		}
	}
	if len(ids) > 0 {
		skus, err := q.SkuDeBanTheoLo(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, r := range skus {
			theoID[r.ID] = skuBanTu(tradingdb.SkuDeBanRow(r))
		}
	}
	return kiemCacDong(ds, theoID), nil
}

// ── Đường ghi ───────────────────────────────────────────────────────────────

// trongTx chạy f trong một transaction kiểu Prisma (hạn theo NODE_ENV).
func (s *service) trongTx(ctx context.Context, f func(context.Context, *tradingdb.Queries) error) error {
	tx, err := pg.BatDauTxHan(ctx, s.pool, s.han, s.log)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := tx.Chay(ctx, func(ctx context.Context, c pgx.Tx) error {
		return f(ctx, tradingdb.New(c))
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *service) ghiAudit(ctx context.Context, uid uuid.UUID, ng audit.Nguon, action, loai, id string, moi json.RawMessage) {
	s.au.Ghi(ctx, audit.Muc{UserID: uid.String(), Action: action, EntityType: loai, EntityID: id, NewValue: moi, Nguon: ng})
}

// dongCuaMinh port loadOwnedItem + assertCartOwnership + assertCartMutable
// (cart.service.ts:83-98, cart.policy.ts): không thấy ⇒ 404, giỏ người khác
// hay giỏ khách ⇒ 403, giỏ không ACTIVE ⇒ 409.
func dongCuaMinh(ctx context.Context, q *tradingdb.Queries, uid, id uuid.UUID, itemID string) (tradingdb.DongKemGioRow, error) {
	d, err := q.DongKemGio(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return d, loiKhongCoDong(itemID)
	}
	if err != nil {
		return d, err
	}
	if d.UserID == nil || *d.UserID != uid {
		return d, loiGioNguoiKhac()
	}
	if d.Status != trangThaiDangDung {
		return d, loiGioKhoa(d.CartID, d.Status)
	}
	return d, nil
}

// idPath: id của path đã qua ParseUUIDPipe ở handler; lỗi ở đây là lỗi nối dây.
func idPath(s string) (uuid.UUID, error) {
	id, err := uuid.Parse(s)
	if err != nil {
		return uuid.UUID{}, fmt.Errorf("cart: id %q: %w", s, err)
	}
	return id, nil
}

// phienBanInt4 ép expectedVersion (DTO đã đảm bảo số nguyên ≥ 0) về int4 ngay
// trước UPDATE: quá miền thì Prisma ném lỗi (500, NB-117), sau mọi kiểm khác.
func phienBanInt4(v float64) (int32, error) {
	if v > math.MaxInt32 {
		return 0, errQuaInt4
	}
	return int32(v), nil
}

// ThemDong port addItem (cart.service.ts:128-198). skuID là chuỗi nguyên văn
// của client: Nest in lại nó vào thông điệp 404 và audit.
func (s *service) ThemDong(ctx context.Context, uid uuid.UUID, skuID string, soLuong int32, ng audit.Nguon) (*Gio, error) {
	id, err := idPath(skuID) // @IsUUID('all') đã kiểm
	if err != nil {
		return nil, err
	}
	var cartID uuid.UUID
	if err := s.trongTx(ctx, func(ctx context.Context, q *tradingdb.Queries) error {
		// assertCartMutable của Nest không bao giờ trượt ở đây: giỏ lấy theo
		// status ACTIVE.
		g, err := s.layHayTaoGio(ctx, q, uid)
		if err != nil {
			return err
		}
		cartID = g.ID
		r, err := q.SkuDeBan(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return loiKhongSKU(skuID)
		}
		if err != nil {
			return err
		}
		sk := skuBanTu(r)
		if ma, msg := sk.loiBan(); ma != "" {
			return loiSKU(ma, msg)
		}
		con := sk.conBan()

		cu, err := q.DongTheoSku(ctx, tradingdb.DongTheoSkuParams{CartID: g.ID, SkuID: id})
		switch {
		case err == nil:
			moi := int64(cu.Quantity) + int64(soLuong)
			if moi < 1 || moi > soLuongToiDa {
				return loiSoLuong(moi)
			}
			if moi > int64(con) {
				return loiHetHang(con)
			}
			n, err := q.DatSoLuong(ctx, tradingdb.DatSoLuongParams{ID: cu.ID, Quantity: int32(moi), PhienBan: cu.Version, Luc: s.luc()})
			if err != nil {
				return err
			}
			if n == 0 {
				return loiPhienBan()
			}
			return nil
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}

		dangCo, err := q.DemDong(ctx, g.ID)
		if err != nil {
			return err
		}
		if dangCo >= soDongToiDa {
			return loiQuaSoDong(dangCo)
		}
		if soLuong > con {
			return loiHetHang(con)
		}
		// Prisma ghi lại attributes đã qua JSON.parse/stringify.
		skuInfo, err := jsjson.Normalize(sk.Attributes)
		if err != nil {
			return fmt.Errorf("cart: attributes của SKU %s: %w", sk.ID, err)
		}
		return q.ThemDong(ctx, tradingdb.ThemDongParams{CartID: g.ID, ShopID: sk.ShopID, ShopName: sk.ShopName,
			SkuID: sk.ID, SkuInfo: skuInfo, Price: sk.Price, Quantity: soLuong, Luc: s.luc()})
	}); err != nil {
		return nil, err
	}
	moi := jsjson.AppendChuoi([]byte(`{"skuId":`), skuID)
	moi = strconv.AppendInt(append(moi, `,"quantity":`...), int64(soLuong), 10)
	s.ghiAudit(ctx, uid, ng, "cart.item.added", "Cart", cartID.String(), append(moi, '}'))
	return s.XemGio(ctx, uid)
}

// SuaSoLuong port updateItemQuantity (cart.service.ts:204-262): chỉ kiểm tồn
// kho, không kiểm SKU, sản phẩm, shop còn bán (NB-118).
func (s *service) SuaSoLuong(ctx context.Context, uid uuid.UUID, itemID string, soLuong int32, phienBan float64, ng audit.Nguon) (*Gio, error) {
	id, err := idPath(itemID)
	if err != nil {
		return nil, err
	}
	var pb int32
	if err := s.trongTx(ctx, func(ctx context.Context, q *tradingdb.Queries) error {
		d, err := dongCuaMinh(ctx, q, uid, id, itemID)
		if err != nil {
			return err
		}
		t, err := q.TonCuaSku(ctx, d.SkuID)
		if errors.Is(err, pgx.ErrNoRows) {
			return loiKhongSKU(d.SkuID.String())
		}
		if err != nil {
			return err
		}
		ton := skuBan{}
		if t.TotalStock != nil && t.ReservedStock != nil {
			ton.CoKho, ton.TotalStock, ton.ReservedStock = true, *t.TotalStock, *t.ReservedStock
		}
		if con := ton.conBan(); soLuong > con {
			return loiHetHang(con)
		}
		if pb, err = phienBanInt4(phienBan); err != nil {
			return err
		}
		n, err := q.DatSoLuong(ctx, tradingdb.DatSoLuongParams{ID: id, Quantity: soLuong, PhienBan: pb, Luc: s.luc()})
		if err != nil {
			return err
		}
		if n == 0 {
			return loiPhienBan()
		}
		return nil
	}); err != nil {
		return nil, err
	}
	s.ghiAudit(ctx, uid, ng, "cart.item.quantity_updated", "CartItem", itemID,
		json.RawMessage(fmt.Sprintf(`{"quantity":%d,"expectedVersion":%d}`, soLuong, pb)))
	return s.XemGio(ctx, uid)
}

// ChonDong port toggleItemSelection (cart.service.ts:296-325): không kiểm kho,
// không audit.
func (s *service) ChonDong(ctx context.Context, uid uuid.UUID, itemID string, chon bool, phienBan float64) (*Gio, error) {
	id, err := idPath(itemID)
	if err != nil {
		return nil, err
	}
	if err := s.trongTx(ctx, func(ctx context.Context, q *tradingdb.Queries) error {
		if _, err := dongCuaMinh(ctx, q, uid, id, itemID); err != nil {
			return err
		}
		pb, err := phienBanInt4(phienBan)
		if err != nil {
			return err
		}
		n, err := q.DatChon(ctx, tradingdb.DatChonParams{ID: id, IsSelected: chon, PhienBan: pb, Luc: s.luc()})
		if err != nil {
			return err
		}
		if n == 0 {
			return loiPhienBan()
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return s.XemGio(ctx, uid)
}

// XoaDong port removeItem (cart.service.ts:274-290): không version. Hai lượt
// song song ⇒ lượt sau 500 (NB-116).
func (s *service) XoaDong(ctx context.Context, uid uuid.UUID, itemID string, ng audit.Nguon) (*Gio, error) {
	id, err := idPath(itemID)
	if err != nil {
		return nil, err
	}
	if err := s.trongTx(ctx, func(ctx context.Context, q *tradingdb.Queries) error {
		if _, err := dongCuaMinh(ctx, q, uid, id, itemID); err != nil {
			return err
		}
		n, err := q.XoaDong(ctx, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return errDaXoa
		}
		return nil
	}); err != nil {
		return nil, err
	}
	s.ghiAudit(ctx, uid, ng, "cart.item.removed", "CartItem", itemID, nil)
	return s.XemGio(ctx, uid)
}

// XoaHet port clearCart (cart.service.ts:332-352): lấy giỏ ngoài tx, đọc lại
// trạng thái trong tx.
func (s *service) XoaHet(ctx context.Context, uid uuid.UUID, ng audit.Nguon) (*Gio, error) {
	g, err := s.layHayTaoGio(ctx, s.q, uid)
	if err != nil {
		return nil, err
	}
	if err := s.trongTx(ctx, func(ctx context.Context, q *tradingdb.Queries) error {
		moi, err := q.GioTheoID(ctx, g.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // giỏ bị xoá giữa chừng
		}
		if err != nil {
			return err
		}
		if moi.Status != trangThaiDangDung {
			return loiGioKhoa(moi.ID, moi.Status)
		}
		return q.XoaHetDong(ctx, g.ID)
	}); err != nil {
		return nil, err
	}
	s.ghiAudit(ctx, uid, ng, "cart.cleared", "Cart", g.ID.String(), nil)
	return s.XemGio(ctx, uid)
}
