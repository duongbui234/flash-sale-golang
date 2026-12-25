// internal/trading/checkout/dathang.go
//
// Port CheckoutService.checkout (checkout.service.ts:59-339, Nest 3ed244e).
package checkout

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/stock"
	"github.com/ddevtk/flash-sale-golang/internal/marketing/voucher"
	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/outbox"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/trading/cart"
	"github.com/ddevtk/flash-sale-golang/internal/trading/internal/tradingdb"
	"github.com/ddevtk/flash-sale-golang/internal/trading/order"
	"github.com/ddevtk/flash-sale-golang/internal/trading/saga"
)

const tienTe = "VND"

// nhomShop là các dòng của một shop: một đơn.
type nhomShop struct {
	voucher.DonTinh
	TenShop string
	Dong    []cart.Dong
}

// gomShop port groupItemsByShop: shop theo thứ tự gặp đầu tiên, tên shop của
// dòng đầu.
func gomShop(ds []cart.Dong) []nhomShop {
	chon := make([]dongChon, len(ds))
	for i, d := range ds {
		chon[i] = dongChon{ShopID: d.ShopID, Price: d.Price, Quantity: d.Quantity}
	}
	don := donTheoShop(chon)
	ra := make([]nhomShop, len(don))
	for i, d := range don {
		ra[i].DonTinh = d
		for _, x := range ds {
			if x.ShopID != d.ShopID {
				continue
			}
			if len(ra[i].Dong) == 0 && x.ShopName != nil {
				ra[i].TenShop = *x.ShopName
			}
			ra[i].Dong = append(ra[i].Dong, x)
		}
	}
	return ra
}

// DatHang đặt mọi dòng đã chọn của giỏ, mỗi shop một đơn. Giữ kho, ghi đơn, trừ
// voucher và xoá dòng khỏi giỏ nằm trong một transaction: hỏng ở đâu thì không
// còn dấu vết nào. khoa đã có đơn của chính người này thì trả lại nhóm đơn cũ,
// không ghi gì.
//
// Không tạo job reservation-expiry như Nest (ID-043): cron order-expiry huỷ đơn
// quá hạn.
func (s *service) DatHang(ctx context.Context, uid uuid.UUID, y yeuCauDatHang, khoa string, ng audit.Nguon) (*KetQuaDatHang, error) {
	tienTo := uid.String() + ":" + khoa + "_"
	if cu, err := s.donCu(ctx, tienTo); err != nil || cu != nil {
		return cu, err
	}
	gioID, ds, err := s.gio.LayDong(ctx, uid)
	if err != nil {
		return nil, err
	}
	if len(ds) == 0 {
		return nil, loiKhongChon()
	}
	kiem, err := s.gio.Kiem(ctx, ds)
	if err != nil {
		return nil, err
	}
	if !kiem.OK {
		return nil, loiKiemGio(kiem)
	}

	l := luotDat{s: s, uid: uid, y: y, gioID: gioID, tienTo: tienTo, nhomID: s.uuid(), nhom: gomShop(ds), ma: y.moiMa()}
	for _, n := range l.nhom {
		l.tinh = append(l.tinh, n.DonTinh)
		l.giam = append(l.giam, voucher.GiamDon{ShopID: n.ShopID, PhiShip: n.PhiShip})
	}
	if len(l.ma) > 0 {
		// Kiểm trước khi giữ kho để hỏng sớm; chưa nhận mã nào vào ví (ID-044).
		kq, err := s.gg.Tinh(ctx, s.pool, uid, l.tinh, l.ma, voucher.CoiNhuDaNhan)
		if err != nil {
			return nil, err
		}
		if len(kq.Chan) > 0 {
			return nil, loiVoucher(kq.Chan)
		}
		l.giam = kq.Don
	}

	kq := &KetQuaDatHang{GroupID: l.nhomID}
	if err := s.trongTx(ctx, func(ctx context.Context, tx pgx.Tx) error { return l.ghi(ctx, tx, kq) }); err != nil {
		return nil, err
	}
	s.sauDatHang(ctx, uid, kq, ng)
	return kq, tongTien(kq)
}

// luotDat là một lượt đặt hàng đã qua mọi bước kiểm.
type luotDat struct {
	s             *service
	uid           uuid.UUID
	y             yeuCauDatHang
	gioID, nhomID uuid.UUID
	tienTo        string // của orders.idempotency_key
	nhom          []nhomShop
	tinh          []voucher.DonTinh
	giam          []voucher.GiamDon // cùng thứ tự với nhom
	ma            []string
}

func (l *luotDat) ghi(ctx context.Context, tx pgx.Tx, kq *KetQuaDatHang) error {
	q := tradingdb.New(tx)
	for i, n := range l.nhom {
		d, err := l.ghiDon(ctx, tx, q, n, l.giam[i])
		if err != nil {
			return err
		}
		kq.Orders = append(kq.Orders, d)
	}
	if len(l.ma) > 0 {
		if _, err := l.s.gg.TieuThu(ctx, tx, l.uid, l.nhomID, l.tinh, l.ma); err != nil {
			return err
		}
	}
	return q.XoaDongDaDat(ctx, l.gioID)
}

// ghiDon giữ kho cho một shop rồi ghi đơn, dòng hàng và sự kiện order.placed.
func (l *luotDat) ghiDon(ctx context.Context, tx pgx.Tx, q *tradingdb.Queries, n nhomShop, g voucher.GiamDon) (Don, error) {
	id := l.s.v7.Moi1()
	// SKU tăng dần để hai đơn cùng hàng không khoá chéo nhau. Chỉ sắp trong từng
	// shop như Nest: hai giỏ nhiều shop ngược thứ tự vẫn có thể deadlock (NB-133).
	sap := slices.Clone(n.Dong)
	slices.SortStableFunc(sap, func(a, b cart.Dong) int { return strings.Compare(a.SkuID.String(), b.SkuID.String()) })
	for _, d := range sap {
		err := stock.Giu(ctx, tx, d.SkuID, d.Quantity, id, l.uid.String(), "checkout")
		if errors.Is(err, stock.ErrHetHang) {
			return Don{}, loiHetHang(d.SkuID)
		}
		if err != nil {
			return Don{}, err
		}
	}
	if l.y.DiaChi.Kieu() == jsbody.KieuUndefined {
		return Don{}, errThieuDiaChi
	}
	tong, luc := n.TienHang.Add(g.PhiShip).Sub(g.Giam), l.s.luc()
	r, err := q.ThemDon(ctx, tradingdb.ThemDonParams{ID: id, OrderNumber: l.s.soDon(luc), GroupID: l.nhomID, UserID: l.uid, ShopID: n.ShopID,
		ShopName: n.TenShop, SubTotal: n.TienHang, ShippingFee: g.PhiShip, Discount: g.Giam, TotalPrice: tong, ShippingAddress: l.y.DiaChi.JSON(),
		AppliedCoupon: l.y.Ma, IdempotencyKey: l.tienTo + n.ShopID.String(), Luc: luc})
	if err != nil {
		return Don{}, err
	}
	hang, err := themDong(ctx, q, id, n.Dong)
	if err != nil {
		return Don{}, err
	}
	than, err := l.suKien(id, n, tong)
	if err != nil {
		return Don{}, err
	}
	if err := outbox.Ghi(ctx, tx, outbox.SuKien{AggregateType: "Order", AggregateID: id.String(), EventType: "order.placed", Payload: than}, luc); err != nil {
		return Don{}, err
	}
	return order.DungDon(order.DonTho(r), hang)
}

func themDong(ctx context.Context, q *tradingdb.Queries, don uuid.UUID, ds []cart.Dong) ([]order.DongTho, error) {
	p := tradingdb.ThemDongDonParams{OrderID: don}
	for _, d := range ds {
		info := json.RawMessage("null")
		if d.SkuInfo != nil {
			var err error
			// Prisma ghi lại giá trị đã qua JSON.parse/stringify.
			if info, err = jsjson.Normalize(d.SkuInfo); err != nil {
				return nil, fmt.Errorf("checkout: sku_info của dòng %s: %w", d.ID, err)
			}
		}
		anh := []byte("null")
		if d.ProductImg != nil {
			anh = jsjson.AppendChuoi(nil, *d.ProductImg)
		}
		p.SkuIds, p.SkuInfos, p.ProductImgs = append(p.SkuIds, d.SkuID), append(p.SkuInfos, string(info)), append(p.ProductImgs, string(anh))
		p.Prices, p.Quantities = append(p.Prices, d.Price), append(p.Quantities, d.Quantity)
	}
	rows, err := q.ThemDongDon(ctx, p)
	if err != nil {
		return nil, err
	}
	ra := make([]order.DongTho, len(rows))
	for i, r := range rows {
		ra[i] = order.DongTho(r)
	}
	return ra, nil
}

func (l *luotDat) suKien(id uuid.UUID, n nhomShop, tong decimal.Decimal) ([]byte, error) {
	type mon struct {
		SkuID uuid.UUID `json:"skuId"`
		Qty   int32     `json:"qty"`
		Price string    `json:"price"`
	}
	items := make([]mon, len(n.Dong))
	for i, d := range n.Dong {
		items[i] = mon{d.SkuID, d.Quantity, d.Price.StringFixed(4)}
	}
	b, err := json.Marshal(struct {
		OrderID      uuid.UUID `json:"orderId"`
		UserID       uuid.UUID `json:"userId"`
		ShopID       uuid.UUID `json:"shopId"`
		ShopName     string    `json:"shopName"`
		TotalPrice   string    `json:"totalPrice"`
		CurrencyCode string    `json:"currencyCode"`
		Items        []mon     `json:"items"`
	}{id, l.uid, n.ShopID, n.TenShop, tong.StringFixed(4), tienTe, items})
	if err != nil {
		return nil, fmt.Errorf("checkout: payload outbox: %w", err)
	}
	return b, nil
}

// sauDatHang ghi saga và audit của từng đơn, sau COMMIT: hỏng thì chỉ log, đơn
// đã đặt xong. Saga chạy ngay trong request (Nest bắn sự kiện rồi quên) nên
// không mất khi tắt máy.
func (s *service) sauDatHang(ctx context.Context, uid uuid.UUID, kq *KetQuaDatHang, ng audit.Nguon) {
	for _, o := range kq.Orders {
		tong, _ := decimal.NewFromString(o.TotalPrice) // văn bản do decimal in ra
		if err := saga.Bat(ctx, s.pool, s.now(), saga.Don{ID: o.ID, NhomID: kq.GroupID, UserID: uid, ShopID: o.ShopID, SoDon: o.OrderNumber,
			TenShop: o.ShopName, TongTien: tong.StringFixed(4), TienTe: o.CurrencyCode, SoDong: len(o.Items), TaoLuc: o.CreatedAt.Time()}); err != nil {
			s.log.ErrorContext(ctx, "Saga handler orderPlaced failed", slog.String("orderId", o.ID.String()), slog.Any("err", err))
		}
		s.au.Ghi(ctx, audit.Muc{UserID: uid.String(), Action: "order.placed", EntityType: "Order", EntityID: o.ID.String(), Nguon: ng,
			NewValue: json.RawMessage(`{"orderNumber":"` + o.OrderNumber + `","totalPrice":"` + tong.StringFixed(4) + `"}`)})
	}
}

// donCu tìm nhóm đơn đã đặt bằng cùng khoá; nil khi chưa có, hay khi đơn cũ
// không có nhóm.
func (s *service) donCu(ctx context.Context, tienTo string) (*KetQuaDatHang, error) {
	rows, err := s.q.DonTheoTienToKhoa(ctx, tienTo+"%")
	if err != nil {
		return nil, err
	}
	rows = slices.DeleteFunc(rows, func(r tradingdb.DonTheoTienToKhoaRow) bool {
		return r.IdempotencyKey == nil || *r.IdempotencyKey != tienTo+r.ShopID.String()
	})
	if len(rows) == 0 {
		return nil, nil //nolint:nilnil // chưa đặt là một kết quả
	}
	if rows[0].GroupID == nil {
		s.log.WarnContext(ctx, "Idempotent orders missing groupId", slog.String("orderId", rows[0].ID.String()))
		return nil, nil //nolint:nilnil // như Nest: coi như chưa đặt
	}
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	dong, err := s.q.DongCuaCacDon(ctx, ids)
	if err != nil {
		return nil, err
	}
	kq := &KetQuaDatHang{GroupID: *rows[0].GroupID}
	for _, r := range rows {
		var hang []order.DongTho
		for _, d := range dong {
			if d.OrderID == r.ID {
				hang = append(hang, order.DongTho(d))
			}
		}
		o, err := order.DungDon(order.DonTho(r), hang)
		if err != nil {
			return nil, err
		}
		kq.Orders = append(kq.Orders, o)
	}
	return kq, tongTien(kq)
}

// tongTien đặt TotalAmount bằng tổng totalPrice, bốn chữ số thập phân.
func tongTien(kq *KetQuaDatHang) error {
	var tong decimal.Decimal
	for _, o := range kq.Orders {
		d, err := decimal.NewFromString(o.TotalPrice)
		if err != nil {
			return err
		}
		tong = tong.Add(d)
	}
	kq.TotalAmount = tong.StringFixed(4)
	return nil
}

func (s *service) luc() time.Time { return s.now().UTC().Truncate(time.Millisecond) }

// soDon port generateOrderNumber: ngày UTC và 6 ký tự hex ngẫu nhiên.
func (s *service) soDon(luc time.Time) string {
	return fmt.Sprintf("ORD-%s-%X", luc.Format("20060102"), s.ngau3())
}

func (s *service) trongTx(ctx context.Context, f func(context.Context, pgx.Tx) error) error {
	tx, err := pg.BatDauTxHan(ctx, s.pool, s.han, s.log)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := tx.Chay(ctx, f); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
