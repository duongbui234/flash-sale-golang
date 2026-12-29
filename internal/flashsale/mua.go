package flashsale

// Đường mua: port FlashSaleOrderService.placeOrder. Lua trừ suất và hạn mức trong
// Redis trước, transaction tạo đơn sau; transaction hỏng thì trả suất.
//
// Sau khi Lua chạy, không gì được cắt ngang: route bọc guard.KhongHuyCtx. Process
// chết ở khoảng giữa thì suất bị giữ tới khi đối soát, như Nest.

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/ddevtk/flash-sale-golang/internal/flashsale/internal/flashsaledb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/outbox"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/realtime"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/internal/trading/order"
)

const (
	coNgatMua = "flash_sale_kill_switch"

	cauNgat      = "Flash sale tạm thời không khả dụng — vui lòng thử lại sau ít phút."
	cauHetHang   = "Rất tiếc, sản phẩm đã hết hàng"
	cauThieuVe   = "Bạn chưa được gọi vào checkout hoặc thời gian đã hết. Vui lòng quay lại hàng chờ."
	cauTaoDonLoi = "Đã xảy ra lỗi khi tạo đơn hàng. Số lượng tồn kho đã được hoàn lại."
)

// errTaoDon không nằm trong bảng của httpx: ra 500, kèm code và câu của loi.
var errTaoDon = errors.New("flashsale: tạo đơn hỏng")

// errDaDong: transaction thấy chiến dịch không còn bán. Suất đã trừ không trả:
// đối soát tính theo đơn thật.
type errDaDong struct{ error }

func (e errDaDong) Unwrap() error { return e.error }

func errHetHang() error { return loi409("FLASH_SALE_OUT_OF_STOCK", cauHetHang) }

// Mua đặt một đơn cho người đang cầm vé. Thứ tự kiểm (lỗi đầu tiên thắng): công
// tắc → cấu hình → trạng thái, giờ → vé → Lua → transaction.
func (s *muaHang) Mua(ctx context.Context, cd string, uid uuid.UUID, in Mua) (*order.Don[order.Dong], error) {
	ai := uid.String()
	if !s.co.Bat(ctx, coNgatMua, ai) {
		return nil, loi{loai: httpx.ErrUnavailable, msg: cauNgat}
	}
	// Cả đường mua đi client không gửi lại: DECRBY hai lần là mất suất.
	ch, err := docCauHinh(ctx, s.rdbMua, cd)
	if err != nil {
		return nil, err
	}
	if ch == nil {
		return nil, errKhongThay(cd)
	}
	if err := s.dangMoBan(ch); err != nil {
		return nil, err
	}
	khoaVe := appredis.Keys.FlashCheckout(cd, ai)
	ve, _, err := daCo(s.rdbMua.Get(ctx, khoaVe).Result())
	if err != nil {
		return nil, err
	}
	if ve == "" {
		return nil, loi400("FLASH_SALE_CHECKOUT_TOKEN_MISSING", cauThieuVe)
	}

	khoa := []string{appredis.Keys.FlashStock(cd, in.SkuID), appredis.Keys.FlashUserLimit(cd, ai, in.SkuID)}
	kq, err := luaMua.Run(ctx, s.rdbMua, append(khoa, appredis.Keys.FlashCampaign(cd)), in.SoLuong, ch.MaxUserPerSku).Int64()
	if err != nil {
		return nil, err
	}
	switch kq {
	case -3: // câu lỗi mang trạng thái đọc ở trên, thường là "ACTIVE" (NB)
		return nil, errKhongBan(ch.Status)
	case -2:
		return nil, loi409("FLASH_SALE_USER_LIMIT_EXCEEDED",
			"Bạn đã đạt giới hạn mua (tối đa "+strconv.Itoa(int(ch.MaxUserPerSku))+" sản phẩm/người)",
			kvSo("maxUserPerSku", int64(ch.MaxUserPerSku)))
	case -1:
		return nil, errHetHang()
	}

	d, err := s.taoDon(ctx, cd, uid, in)
	var dong errDaDong
	switch {
	case errors.As(err, &dong):
		s.baoKetQua(ctx, ai, cd, "failed", "", "Chiến dịch đã kết thúc")
		return nil, dong.error
	case err != nil:
		s.log.ErrorContext(ctx, "flash sale: transaction tạo đơn hỏng, trả suất", "campaignId", cd, "skuId", in.SkuID, "quantity", in.SoLuong, "error", err)
		if errHoan := s.traSuat(ctx, cd, khoa, in.SoLuong); errHoan != nil {
			s.log.ErrorContext(ctx, "flash sale: COMPENSATION FAILED, Redis lệch tới khi đối soát",
				"campaignId", cd, "skuId", in.SkuID, "userId", ai, "quantity", in.SoLuong, "error", errHoan)
		}
		s.baoKetQua(ctx, ai, cd, "failed", "", "Đặt hàng thất bại — vui lòng thử lại")
		return nil, loi{loai: errTaoDon, ma: "FLASH_SALE_ORDER_DB_FAIL", msg: cauTaoDonLoi}
	}

	_ = s.rdbMua.Del(ctx, khoaVe).Err() // vé còn sót thì hạn mức vẫn chặn
	s.baoKetQua(ctx, ai, cd, "success", d.ID.String(), "Đặt hàng thành công")
	return d, nil
}

// traSuat hoàn suất và hạn mức. Không còn cấu hình nghĩa là chiến dịch đã dọn:
// cộng vào đó chỉ sinh khoá mồ côi.
func (s *muaHang) traSuat(ctx context.Context, cd string, khoa []string, soLuong int32) error {
	con, err := s.rdbMua.Exists(ctx, appredis.Keys.FlashCampaign(cd)).Result()
	if err != nil || con == 0 {
		return err
	}
	return luaHoan.Run(ctx, s.rdbMua, khoa, soLuong).Err()
}

// baoKetQua gửi order_result cho người mua; orderID rỗng thì không có khoá đó.
func (s *muaHang) baoKetQua(ctx context.Context, ai, cd, trangThai, orderID, cau string) {
	than := realtime.Doi{{Khoa: "campaignId", GiaTri: cd}, {Khoa: "status", GiaTri: trangThai}}
	if orderID != "" {
		than = append(than, realtime.Cap{Khoa: "orderId", GiaTri: orderID})
	}
	than = append(than, realtime.Cap{Khoa: "message", GiaTri: cau})
	s.phat.Phat(ctx, nspFlashSale, realtime.SuKien{Phong: "user:" + ai, Ten: "order_result", DuLieu: than})
}

func (s *muaHang) taoDon(ctx context.Context, cd string, uid uuid.UUID, in Mua) (*order.Don[order.Dong], error) {
	tx, err := pg.BatDauTxHan(ctx, s.db, s.han, s.log)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var d order.Don[order.Dong]
	if err := tx.Chay(ctx, func(ctx context.Context, t pgx.Tx) (err error) {
		d, err = s.ghiDon(ctx, t, cd, uid, in)
		return err
	}); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &d, nil
}

// ghiDon là phần trong transaction. Thứ tự khoá: chiến dịch (FOR SHARE) → item →
// kho, cùng thứ tự với đối soát và kết thúc chiến dịch.
func (s *muaHang) ghiDon(ctx context.Context, tx pgx.Tx, cd string, uid uuid.UUID, in Mua) (order.Don[order.Dong], error) {
	var rong order.Don[order.Dong]
	q := flashsaledb.New(tx)
	tt, err := q.KhoaChienDichChiaSe(ctx, cd)
	if err != nil {
		return rong, err
	}
	if len(tt) == 0 {
		return rong, errKhongThay(cd)
	}
	if tt[0] != ttBan {
		return rong, errDaDong{errKhongBan(tt[0])}
	}
	item, err := q.ItemDeMua(ctx, flashsaledb.ItemDeMuaParams{CampaignID: cd, SkuID: in.SkuID})
	if errors.Is(err, pgx.ErrNoRows) {
		return rong, errHetHang()
	}
	if err != nil {
		return rong, err
	}
	tong := item.FlashSalePrice.Mul(decimal.NewFromInt32(in.SoLuong))
	ba := s.ngau3()
	soDon := "FS-" + s.now().UTC().Format("20060102") + "-" + strings.ToUpper(hex.EncodeToString(ba[:]))
	nhom, khoaDon := s.nhom(), s.nhom()
	luc := s.now().UTC().Truncate(time.Millisecond)
	don, err := q.TaoDonFlash(ctx, flashsaledb.TaoDonFlashParams{OrderNumber: soDon, GroupID: nhom, UserID: uid,
		ShopID: item.ShopID, ShopName: item.TenShop, Tong: tong, IdempotencyKey: khoaDon.String(), Luc: luc})
	if err != nil {
		return rong, err
	}
	thongTin, err := skuInfoFlash(cd, item)
	if err != nil {
		return rong, err
	}
	dong, err := q.ThemDongFlash(ctx, flashsaledb.ThemDongFlashParams{OrderID: don.ID, SkuID: in.SkuID, SkuInfo: thongTin,
		Price: item.FlashSalePrice, Quantity: in.SoLuong})
	if err != nil {
		return rong, err
	}
	if err := q.CongDaBan(ctx, flashsaledb.CongDaBanParams{So: in.SoLuong, Luc: luc, ID: item.ID}); err != nil {
		return rong, err
	}
	n, err := q.BanSuat(ctx, flashsaledb.BanSuatParams{So: in.SoLuong, Luc: luc, SkuID: in.SkuID})
	if err != nil {
		return rong, err
	}
	if n == 0 {
		return rong, fmt.Errorf("flash sale: SKU %s không có dòng kho", in.SkuID)
	}
	ghi := func(loai, id, suKien string, than any) error {
		b, err := json.Marshal(than)
		if err != nil {
			return err
		}
		return outbox.Ghi(ctx, tx, outbox.SuKien{AggregateType: loai, AggregateID: id, EventType: suKien, Payload: b}, luc)
	}
	if err := ghi("Inventory", in.SkuID, "inventory.changed", struct {
		SkuID     string    `json:"skuId"`
		ProductID uuid.UUID `json:"productId"`
	}{in.SkuID, item.ProductID}); err != nil {
		return rong, err
	}
	if err := ghi("FlashSaleOrder", don.ID.String(), "flash-sale.order.placed", struct {
		OrderID        uuid.UUID `json:"orderId"`
		OrderNumber    string    `json:"orderNumber"`
		UserID         uuid.UUID `json:"userId"`
		CampaignID     string    `json:"campaignId"`
		SkuID          string    `json:"skuId"`
		Quantity       int32     `json:"quantity"`
		FlashSalePrice string    `json:"flashSalePrice"`
		TotalPrice     string    `json:"totalPrice"`
		CurrencyCode   string    `json:"currencyCode"`
	}{don.ID, don.OrderNumber, uid, cd, in.SkuID, in.SoLuong, item.FlashSalePrice.String(), tong.String(), don.CurrencyCode}); err != nil {
		return rong, err
	}
	return order.DungDon(order.DonTho(don), []order.DongTho{order.DongTho(dong)})
}

// skuInfoFlash là skuInfo của dòng hàng flash sale. attributes qua JSON.parse và
// stringify như Prisma ghi lại.
func skuInfoFlash(cd string, item flashsaledb.ItemDeMuaRow) ([]byte, error) {
	thuocTinh := json.RawMessage("null")
	if item.Attributes != nil {
		var err error
		if thuocTinh, err = jsjson.Normalize(item.Attributes); err != nil {
			return nil, fmt.Errorf("flash sale: attributes của item %s: %w", item.ID, err)
		}
	}
	return json.Marshal(struct {
		Source         string          `json:"source"`
		CampaignID     string          `json:"campaignId"`
		ProductName    string          `json:"productName"`
		Attributes     json.RawMessage `json:"attributes"`
		OriginalPrice  string          `json:"originalPrice"`
		FlashSalePrice string          `json:"flashSalePrice"`
	}{"flash-sale", cd, item.TenSanPham, thuocTinh, item.GiaGoc.String(), item.FlashSalePrice.String()})
}
