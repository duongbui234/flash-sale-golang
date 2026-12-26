package flashsale

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	amqp "github.com/rabbitmq/amqp091-go"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/stock"
	"github.com/ddevtk/flash-sale-golang/internal/flashsale/internal/flashsaledb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/inbox"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

// ConsumerTraKho là worker stock-reservation: đơn bị huỷ thì trả hàng, cho MỌI đơn. Đơn
// thường trả về kho thường; đơn flash sale trả suất về kệ flash sale. Port
// messaging/consumers/stock-reservation.consumer.ts của Nest b3212fc; khử trùng chung
// platform.processed_events với Nest nên hai bên chạy chồng được.
func ConsumerTraKho(d DepsNgam) inbox.Consumer {
	d = d.macDinh()
	t := &traKho{kho: newKhoFlash(d), rdb: d.Redis}
	return inbox.Consumer{
		TenNest: "stock-reservation", Queue: "orders.stock-reservation.q", Exchange: "orders.events", RoutingKey: "order.cancelled",
		QueueArgs: amqp.Table{"x-dead-letter-exchange": "orders.dlx"}, Durable: true, HandlerSau: t.xuLy,
	}
}

// hanCongRedis là hạn của cả phần Redis sau COMMIT của một đơn.
const hanCongRedis = 5 * time.Second

type traKho struct {
	kho *khoFlash
	rdb *goredis.Client
}

// suatTra là phần phải cộng lại vào Redis sau khi COMMIT.
type suatTra struct {
	cd, nguoi, sku string
	soLuong        int32
}

var (
	errTinHuyHong = errors.New("stock-reservation: Invalid order.cancelled payload: missing orderId or items")
	errDongHong   = errors.New("stock-reservation: dòng hàng không hợp lệ")
)

func (t *traKho) xuLy(ctx context.Context, tx pgx.Tx, body []byte) (func(context.Context), error) {
	tin, err := docTinHuy(body)
	if err != nil {
		return nil, err
	}
	q := flashsaledb.New(tx)
	// Tin không nói đơn thuộc nguồn nào nên đọc snapshot của dòng hàng trong DB.
	nguoi, err := q.NguoiMuaCuaDon(ctx, tin.don)
	if err != nil {
		return nil, err
	}
	flash := map[string]string{} // SKU → chiến dịch
	if len(nguoi) > 0 {
		dong, err := q.DongCuaDon(ctx, tin.don)
		if err != nil {
			return nil, err
		}
		for _, d := range dong {
			if cd := chienDichCua(d.SkuInfo); cd != "" {
				flash[d.SkuID.String()] = cd
			}
		}
	}

	var tra []suatTra
	for _, h := range tin.hang {
		if h.sku == "" || !h.hong && h.soLuong <= 0 {
			t.kho.log.WarnContext(ctx, "stock-reservation: bỏ qua dòng hàng", "orderId", tin.don, "skuId", h.sku, "qty", h.soLuong)
			continue
		}
		sku, err := uuid.Parse(h.sku)
		if err != nil {
			return nil, fmt.Errorf("%w: skuId %q", errDongHong, h.sku)
		}
		cd := flash[h.sku]
		if cd == "" {
			don, err := uuid.Parse(tin.don)
			if err != nil {
				return nil, fmt.Errorf("%w: orderId %q", errDongHong, tin.don)
			}
			co, err := stock.Tra(ctx, tx, sku, h.soLuong, don, tin.nguoiHuy, tin.lyDo)
			if err != nil {
				return nil, err
			}
			if !co {
				t.kho.log.WarnContext(ctx, "stock-reservation: SKU không có dòng kho, bỏ qua", "orderId", tin.don, "skuId", h.sku)
			}
			continue
		}
		idCD, err := uuid.Parse(cd)
		if err != nil {
			return nil, fmt.Errorf("%w: campaignId %q", errDongHong, cd)
		}
		// Khoá FOR SHARE: chạy trước hẳn hay sau hẳn lượt kết thúc chiến dịch.
		tt, err := q.KhoaChienDichChiaSe(ctx, cd)
		if err != nil {
			return nil, err
		}
		dangBan := len(tt) > 0 && tt[0] == trangThaiDangBan
		ve := veNganSach
		if dangBan {
			ve = veChienDich
		}
		if _, _, err := t.kho.dongBoItem(ctx, tx, idCD, sku, ve); err != nil {
			return nil, err
		}
		if h.hong { // kho đã đếm lại từ đơn; Redis không biết cộng bao nhiêu, như Nest
			t.kho.log.ErrorContext(ctx, "stock-reservation: qty không hợp lệ, không cộng suất vào Redis", "orderId", tin.don, "skuId", h.sku)
			continue
		}
		if dangBan && nguoi[0] != nil { // người đã ẩn danh hoá không còn khoá hạn mức
			tra = append(tra, suatTra{cd: cd, nguoi: nguoi[0].String(), sku: h.sku, soLuong: h.soLuong})
		}
	}
	if len(tra) == 0 {
		return nil, nil
	}
	return func(ctx context.Context) {
		ctx, huy := context.WithTimeout(ctx, hanCongRedis)
		defer huy()
		for _, s := range tra {
			if err := t.congRedis(ctx, s); err != nil {
				t.kho.log.ErrorContext(ctx, "stock-reservation: không cộng lại được suất vào Redis", "campaignId", s.cd, "skuId", s.sku,
					"qty", s.soLuong, "error", err)
			}
		}
	}, nil
}

// congRedis cộng lại suất và hạn mức của người mua nếu Redis còn ghi chiến dịch đang bán.
// Không làm lại khi hỏng: thiếu một lần cộng thì bán hụt vài suất, thừa một lần thì bán quá.
func (t *traKho) congRedis(ctx context.Context, s suatTra) error {
	raw, err := t.rdb.Get(ctx, appredis.Keys.FlashCampaign(s.cd)).Result()
	if errors.Is(err, goredis.Nil) {
		return nil
	}
	if err != nil {
		return err
	}
	var ch struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal([]byte(raw), &ch); err != nil {
		return err
	}
	if ch.Status != trangThaiDangBan {
		return nil
	}
	return luaHoan.Run(ctx, t.rdb, []string{appredis.Keys.FlashStock(s.cd, s.sku), appredis.Keys.FlashUserLimit(s.cd, s.nguoi, s.sku)}, s.soLuong).Err()
}

// chienDichCua là flashSaleCampaignIdOf: snapshot do route mua flash sale ghi.
func chienDichCua(skuInfo []byte) string {
	if len(skuInfo) == 0 {
		return ""
	}
	v, err := jsbody.Parse(skuInfo)
	if err != nil {
		return ""
	}
	nguon, _ := v.Lay("source")
	cd, _ := v.Lay("campaignId")
	if nguon.Kieu() != jsbody.KieuChuoi || nguon.ChuoiUTF8() != "flash-sale" || cd.Kieu() != jsbody.KieuChuoi {
		return ""
	}
	return cd.ChuoiUTF8()
}

type tinHuyDon struct {
	don, nguoiHuy, lyDo string
	hang                []dongHang
}

type dongHang struct {
	sku     string
	soLuong int32
	hong    bool // qty không phải số lượng (soLuong là 0): đơn thường thì stock.Tra từ chối
}

// docTinHuy đọc thân order.cancelled và xếp dòng hàng theo SKU tăng dần, để hai đơn có
// chung SKU khoá kho cùng một thứ tự.
func docTinHuy(body []byte) (tinHuyDon, error) {
	v, err := jsbody.Parse(body)
	if err != nil {
		return tinHuyDon{}, err
	}
	don, _ := v.Lay("orderId")
	items, _ := v.Lay("items")
	if don.Kieu() != jsbody.KieuChuoi || don.ChuoiUTF8() == "" || items.Kieu() != jsbody.KieuMang || len(items.Mang()) == 0 {
		return tinHuyDon{}, errTinHuyHong
	}
	tin := tinHuyDon{don: don.ChuoiUTF8(), nguoiHuy: chuoiHay(v, "actorId", "SYSTEM"), lyDo: chuoiHay(v, "reason", "order.cancelled")}
	for _, it := range items.Mang() {
		if it.Kieu() == jsbody.KieuNull { // null.skuId ⇒ TypeError
			return tinHuyDon{}, errDongHong
		}
		sku, _ := it.Lay("skuId")
		qty, _ := it.Lay("qty")
		var h dongHang // sku rỗng ⇒ xuLy bỏ qua dòng này, không xét qty
		switch sku.Kieu() {
		case jsbody.KieuUndefined, jsbody.KieuNull:
		case jsbody.KieuChuoi:
			h.sku = sku.ChuoiUTF8()
		default:
			return tinHuyDon{}, errDongHong
		}
		if h.sku != "" {
			var ok bool
			h.soLuong, ok = soLuongCua(qty)
			h.hong = !ok
		}
		tin.hang = append(tin.hang, h)
	}
	slices.SortStableFunc(tin.hang, func(a, b dongHang) int { return strings.Compare(a.sku, b.sku) })
	return tin, nil
}

// soLuongCua đọc qty như Nest: `qty <= 0` thì bỏ dòng (null là 0), còn lại đi vào cột
// int4 của Postgres nên chuỗi số nguyên cũng được; số lẻ, quá cỡ hay kiểu khác thì lỗi.
func soLuongCua(v jsbody.Value) (int32, bool) {
	var f float64
	switch v.Kieu() {
	case jsbody.KieuNull:
		return 0, true
	case jsbody.KieuSo:
		f = v.So()
	case jsbody.KieuChuoi:
		f = jsquery.ToNumber(v.ChuoiUTF8())
	default:
		return 0, false
	}
	if f <= 0 {
		return 0, true
	}
	if f != math.Trunc(f) || f > math.MaxInt32 { // NaN cũng vào đây
		return 0, false
	}
	return int32(f), true
}

// chuoiHay là `v[khoa] ?? macDinh` ghi vào cột text.
func chuoiHay(v jsbody.Value, khoa, macDinh string) string {
	switch x, _ := v.Lay(khoa); x.Kieu() {
	case jsbody.KieuUndefined, jsbody.KieuNull:
		return macDinh
	case jsbody.KieuChuoi:
		return x.ChuoiUTF8()
	default:
		return string(x.JSON())
	}
}
