// internal/catalog/productview/consumer.go
//
// Consumer product-view (SP4a Task 10, spec SP4 §4.4): port
// product-view/consumers/product-view.consumer.ts của Nest 475ac71. Chín
// handler chạy trong tx của platform/inbox (BaseConsumer.dispatch: khử trùng
// processed_events cùng tx, consumerName 'product-view'; lỗi ⇒ rollback, Nack
// sang DLX của exchange nguồn). Mỗi handler sửa view qua ghi.go rồi ghi
// product-view.updated vào outbox trong cùng tx (emitViewUpdated, :94-102).
//
// Payload không qua DTO nào: kiểu sai đi tới Prisma/Postgres như Nest gửi.
// Các phép ép ở đây (thamSoID, thapPhanJS, phepDanhGia) chép đúng chỗ Nest
// quyết định — client Prisma (kiểm tra, Prisma.Decimal, Int) hay Postgres
// (uuid_in, numeric(3,2), int4) — đo bằng replay worker-product-view.
package productview

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/ddevtk/flash-sale-golang/internal/platform/inbox"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

const tenConsumer = "product-view" // consumerName

// Exchange, DLX và routing key: product-events.ts, inventory-events.ts,
// review-events.ts, flash-sale-events.ts.
const (
	exProduct   = "product.events"
	dlxProduct  = "product.events.dlx"
	exInventory = "inventory.events"
	dlxInvent   = "inventory.events.dlx"
	exReview    = "review.events"
	dlxReview   = "review.events.dlx"
	exFlash     = "flash_sale.events"
	dlxFlash    = "flash_sale.events.dlx"
)

// Consumers trả 9 consumer của ProductViewConsumer theo thứ tự method
// (product-view.consumer.ts:107-229). queueOptions của Nest: {
// deadLetterExchange: <DLX của exchange nguồn>, durable: true } — amqplib đổi
// thành argument x-dead-letter-exchange, không thêm argument nào khác.
func Consumers(g *Ghi) []inbox.Consumer {
	x := xuLy{g: g}
	c := func(queue, exchange, dlx, rk string, h func(context.Context, pgx.Tx, jsbody.Value) error) inbox.Consumer {
		return inbox.Consumer{
			TenNest:    tenConsumer,
			Queue:      queue,
			Exchange:   exchange,
			RoutingKey: rk,
			QueueArgs:  amqp.Table{"x-dead-letter-exchange": dlx},
			Durable:    true,
			Handler: func(ctx context.Context, tx pgx.Tx, body []byte) error {
				p, err := jsbody.Parse(body) // inbox đã kiểm thân là JSON
				if err != nil {
					return err
				}
				if p.Kieu() == jsbody.KieuNull { // p.productId trên null ⇒ TypeError
					return errPayloadNull
				}
				return h(ctx, tx, p)
			},
		}
	}
	return []inbox.Consumer{
		c("product-view.product-created.q", exProduct, dlxProduct, "product.created", x.onRebuild),
		c("product-view.product-updated.q", exProduct, dlxProduct, "product.updated", x.onRebuild),
		c("product-view.product-deleted.q", exProduct, dlxProduct, "product.deleted", x.onXoa),
		c("product-view.inventory-changed.q", exInventory, dlxInvent, "inventory.changed", x.onTonKho),
		c("product-view.rating-aggregated.q", exReview, dlxReview, "rating.aggregated", x.onDiem),
		c("product-view.flash-item-added.q", exFlash, dlxFlash, "flash_sale.item.added", x.onRebuild),
		c("product-view.flash-item-removed.q", exFlash, dlxFlash, "flash_sale.item.removed", x.onRebuild),
		c("product-view.flash-campaign-activated.q", exFlash, dlxFlash, "flash_sale.campaign.activated", x.onCampaign),
		c("product-view.flash-campaign-ended.q", exFlash, dlxFlash, "flash_sale.campaign.ended", x.onCampaign),
	}
}

var (
	errPayloadNull = errors.New("product-view: payload null (Cannot read properties of null)")
	// errThieuID: productId null/undefined — rebuild với NULL ra 0 dòng, rồi
	// client Prisma từ chối update/outboxEvent.create (where.id hay
	// aggregateId bắt buộc) trước khi gửi SQL: tx không hỏng.
	errThieuID      = errors.New("product-view: productId null/undefined (Prisma từ chối, không SQL)")
	errKhongLapDuoc = errors.New("product-view: affectedProductIds không lặp được (for…of ném TypeError)")
	errDecimal      = errors.New("product-view: [DecimalError] Invalid argument (new Prisma.Decimal)")
	errSoDanhGiaSai = errors.New("product-view: reviewCount không hợp lệ với kiểu Int của Prisma")
)

// msgRebuildNuotLoi: `rebuild ${productId} failed: ${String(e)}` (log.warn).
const msgRebuildNuotLoi = "product-view: rebuild failed (lỗi bị nuốt như vòng campaign của Nest)"

type xuLy struct{ g *Ghi }

// truong = p[k]: object ⇒ thuộc tính riêng; số, chuỗi, bool, mảng ⇒
// undefined (không tên trường nào ở đây có trên prototype của chúng).
func truong(p jsbody.Value, k string) jsbody.Value {
	v, _ := p.Lay(k)
	return v
}

// thamSoID: productId như Prisma gửi tới Postgres. Chuỗi ⇒ nguyên văn (dạng
// UTF-8 như node-postgres mã hoá); null/undefined ⇒ không có (co false);
// kiểu khác ⇒ văn bản JSON của nó: Prisma gửi số/bool/mảng/object làm tham số
// và Postgres từ chối ép ::uuid — văn bản JSON (chữ số < 32, hay có [ { " t f)
// không bao giờ là uuid hợp lệ nên Postgres cũng từ chối, tx hỏng y như vậy.
func thamSoID(v jsbody.Value) (string, bool) {
	switch v.Kieu() {
	case jsbody.KieuUndefined, jsbody.KieuNull:
		return "", false
	case jsbody.KieuChuoi:
		return v.ChuoiUTF8(), true
	}
	return string(v.JSON()), true
}

// rebuildVaPhat = `await svc.rebuild(id, tx); await emitViewUpdated(tx, id)`.
func (x xuLy) rebuildVaPhat(ctx context.Context, tx pgx.Tx, id string, co bool) error {
	if !co {
		return errThieuID
	}
	if err := x.g.RebuildTx(ctx, tx, id); err != nil {
		return err
	}
	return x.g.GhiSuKienTx(ctx, tx, id)
}

// onRebuild: product.created / product.updated / flash_sale.item.added /
// flash_sale.item.removed.
func (x xuLy) onRebuild(ctx context.Context, tx pgx.Tx, p jsbody.Value) error {
	id, co := thamSoID(truong(p, "productId"))
	return x.rebuildVaPhat(ctx, tx, id, co)
}

// onXoa: product.deleted — markDeleted rồi vẫn phát product-view.updated
// (SearchSync thấy deleted=1 thì xoá khỏi ES).
func (x xuLy) onXoa(ctx context.Context, tx pgx.Tx, p jsbody.Value) error {
	id, co := thamSoID(truong(p, "productId"))
	if !co {
		return errThieuID
	}
	if err := x.g.MarkDeletedTx(ctx, tx, id); err != nil {
		return err
	}
	return x.g.GhiSuKienTx(ctx, tx, id)
}

// onTonKho: inventory.changed — applyStockUpdate NGOÀI tx dispatch (Nest:
// PrismaService toàn cục), rồi phát sự kiện trong tx dispatch.
func (x xuLy) onTonKho(ctx context.Context, tx pgx.Tx, p jsbody.Value) error {
	id, co := thamSoID(truong(p, "productId"))
	if !co {
		return errThieuID
	}
	if err := x.g.ApTonKho(ctx, id); err != nil {
		return err
	}
	return x.g.GhiSuKienTx(ctx, tx, id)
}

// onDiem: rating.aggregated — `avg = avgRating != null ? new
// Prisma.Decimal(avgRating) : null` (ném trước khi chạm DB), rồi
// applyRatingUpdate NGOÀI tx dispatch, rồi phát sự kiện trong tx dispatch.
func (x xuLy) onDiem(ctx context.Context, tx pgx.Tx, p jsbody.Value) error {
	avg, err := thapPhanJS(truong(p, "avgRating"))
	if err != nil {
		return err
	}
	d, err := phepDanhGia(truong(p, "reviewCount"))
	if err != nil {
		return err
	}
	id, co := thamSoID(truong(p, "productId"))
	if !co {
		return errThieuID
	}
	if err := x.g.ApDiem(ctx, id, avg, d); err != nil {
		return err
	}
	return x.g.GhiSuKienTx(ctx, tx, id)
}

// onCampaign: flash_sale.campaign.activated / ended — `for (const productId of
// p.affectedProductIds)` rebuild + phát từng sản phẩm, NUỐT lỗi từng cái
// (log warn). Mảng ⇒ từng phần tử; chuỗi ⇒ từng code point (mỗi ký tự là
// uuid hỏng); kiểu khác ⇒ TypeError ⇒ lỗi, Nack. Lỗi SQL bị nuốt vẫn làm
// hỏng tx: câu sau lỗi 25P02 (cũng bị nuốt), COMMIT thành ROLLBACK và inbox
// Ack như Prisma (inbox.XuLy) — không ghi gì, kể cả dòng khử trùng.
func (x xuLy) onCampaign(ctx context.Context, tx pgx.Tx, p jsbody.Value) error {
	v := truong(p, "affectedProductIds")
	var ids []string
	var co []bool
	switch v.Kieu() {
	case jsbody.KieuMang:
		for _, e := range v.Mang() {
			id, c := thamSoID(e)
			ids, co = append(ids, id), append(co, c)
		}
	case jsbody.KieuChuoi:
		for _, r := range v.ChuoiUTF8() {
			ids, co = append(ids, string(r)), append(co, true)
		}
	default:
		return errKhongLapDuoc
	}
	for i, id := range ids {
		if err := x.rebuildVaPhat(ctx, tx, id, co[i]); err != nil {
			sqlstate, loai := pg.NhanLoi(err)
			x.g.log.WarnContext(ctx, msgRebuildNuotLoi, slog.String("product_id", id),
				slog.String("sqlstate", sqlstate), slog.String("loai", loai))
		}
	}
	return nil
}

// ── new Prisma.Decimal(v) ───────────────────────────────────────────────────

// Ngữ pháp chuỗi của decimal.js 10.6 (isDecimal, isHex, isBinary, isOctal;
// \d của JS là [0-9] như RE2).
var (
	reThapPhan = regexp.MustCompile(`^(\d+(\.\d*)?|\.\d+)([eE][+-]?\d+)?$`)
	reHex      = regexp.MustCompile(`^0[xX]([0-9a-fA-F]+(\.[0-9a-fA-F]*)?|\.[0-9a-fA-F]+)([pP][+-]?\d+)?$`)
	reNhiPhan  = regexp.MustCompile(`^0[bB]([01]+(\.[01]*)?|\.[01]+)([pP][+-]?\d+)?$`)
	reBatPhan  = regexp.MustCompile(`^0[oO]([0-7]+(\.[0-7]*)?|\.[0-7]+)([pP][+-]?\d+)?$`)
)

// Ngưỡng độ lớn: mọi |x| ≥ 1e30 đều tràn numeric(3,2) như Infinity (cùng
// lỗi, Nack), mọi 0 < |x| < 1e-30 đều làm tròn về 0.00 như 0 — nên văn bản
// gửi Postgres gọn mà kết cục y hệt giá trị chính xác của Decimal.
const mu10ToiDa = 30

var (
	ratToiDa = new(big.Rat).SetFrac(new(big.Int).Exp(big.NewInt(10), big.NewInt(mu10ToiDa), nil), big.NewInt(1))
	ratToiTh = new(big.Rat).SetFrac(big.NewInt(1), new(big.Int).Exp(big.NewInt(10), big.NewInt(mu10ToiDa), nil))
)

// thapPhanJS: `v != null ? new Prisma.Decimal(v) : null` đổi ra văn bản thập
// phân CHÍNH XÁC để Postgres ép numeric(3,2) (làm tròn, tràn, NaN) như Prisma
// gửi Decimal. null/undefined ⇒ nil (NULL). Số ⇒ Number#toString rồi đọc như
// chuỗi (±Infinity giữ nguyên); chuỗi ⇒ ngữ pháp decimal.js; bool, mảng,
// object ⇒ DecimalError.
func thapPhanJS(v jsbody.Value) (*string, error) {
	var s string
	switch v.Kieu() {
	case jsbody.KieuUndefined, jsbody.KieuNull:
		return nil, nil
	case jsbody.KieuSo:
		f := v.So()
		if math.IsInf(f, 0) {
			return chuoiVoCuc(f < 0), nil
		}
		s = string(jsjson.AppendSo(nil, f))
	case jsbody.KieuChuoi:
		s = v.ChuoiWTF8()
	default:
		return nil, errDecimal
	}
	r, err := docDecimalJS(s)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func chuoiVoCuc(am bool) *string {
	s := "Infinity"
	if am {
		s = "-Infinity"
	}
	return &s
}

// docDecimalJS theo constructor của decimal.js 10.6: dấu - hay + đầu chuỗi;
// isDecimal ⇒ parseDecimal; không thì parseOther: có '_' ⇒ bỏ mọi `(\d)_(?=\d)`
// rồi thử isDecimal lại; không có '_' mà đúng "Infinity"/"NaN" ⇒ giá trị đặc
// biệt (NaN mất dấu); rồi hex/nhị phân/bát phân; còn lại ném.
func docDecimalJS(s string) (string, error) {
	am := false
	if strings.HasPrefix(s, "-") {
		am, s = true, s[1:]
	} else if strings.HasPrefix(s, "+") {
		s = s[1:]
	}
	if reThapPhan.MatchString(s) {
		return vanBanThapPhan(am, s), nil
	}
	if strings.Contains(s, "_") {
		s = boGachDuoi(s)
		if reThapPhan.MatchString(s) {
			return vanBanThapPhan(am, s), nil
		}
	} else if s == "Infinity" {
		return *chuoiVoCuc(am), nil
	} else if s == "NaN" {
		return "NaN", nil
	}
	switch {
	case reHex.MatchString(s):
		return vanBanCoSo(am, s, 16), nil
	case reNhiPhan.MatchString(s):
		return vanBanCoSo(am, s, 2), nil
	case reBatPhan.MatchString(s):
		return vanBanCoSo(am, s, 8), nil
	}
	return "", errDecimal
}

// boGachDuoi = str.replace(/(\d)_(?=\d)/g, '$1').
func boGachDuoi(s string) string {
	so := func(c byte) bool { return c >= '0' && c <= '9' }
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '_' && i > 0 && so(s[i-1]) && i+1 < len(s) && so(s[i+1]) {
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// vanBanThapPhan: s khớp reThapPhan (không dấu) ⇒ văn bản thập phân thường
// của ±s, với ngưỡng mu10ToiDa.
func vanBanThapPhan(am bool, s string) string {
	mu := int64(0)
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		e := strings.TrimPrefix(s[i+1:], "+")
		s = s[:i]
		if len(strings.TrimLeft(strings.TrimPrefix(e, "-"), "0")) > 9 { // vượt mọi ngưỡng
			if strings.HasPrefix(e, "-") {
				mu = -1 << 40
			} else {
				mu = 1 << 40
			}
		} else {
			mu, _ = strconv.ParseInt(e, 10, 64)
		}
	}
	nguyen, le, _ := strings.Cut(s, ".")
	chuSo := strings.TrimLeft(nguyen+le, "0")
	mu -= int64(len(le))
	if chuSo == "" {
		return "0"
	}
	switch bac := int64(len(chuSo)) - 1 + mu; {
	case bac >= mu10ToiDa:
		return *chuoiVoCuc(am)
	case bac < -mu10ToiDa:
		return "0"
	}
	var r string
	if mu >= 0 {
		r = chuSo + strings.Repeat("0", int(mu))
	} else if diem := len(chuSo) + int(mu); diem > 0 {
		r = chuSo[:diem] + "." + chuSo[diem:]
	} else {
		r = "0." + strings.Repeat("0", -diem) + chuSo
	}
	return coDau(am, catSoKhongThua(r))
}

// vanBanCoSo: s khớp reHex/reNhiPhan/reBatPhan (không dấu) ⇒ giá trị chính
// xác (phần nguyên + lẻ ở cơ số co, nhân 2^p) thành văn bản thập phân.
func vanBanCoSo(am bool, s string, co int) string {
	s = s[2:] // 0x / 0b / 0o
	p := int64(0)
	if i := strings.IndexAny(s, "pP"); i >= 0 {
		e := strings.TrimPrefix(s[i+1:], "+")
		s = s[:i]
		if len(strings.TrimLeft(strings.TrimPrefix(e, "-"), "0")) > 6 {
			if strings.HasPrefix(e, "-") {
				p = -1 << 30
			} else {
				p = 1 << 30
			}
		} else {
			p, _ = strconv.ParseInt(e, 10, 64)
		}
	}
	nguyen, le, _ := strings.Cut(s, ".")
	m, ok := new(big.Int).SetString(nguyen+le, co)
	if !ok || m.Sign() == 0 {
		return "0"
	}
	// Chặn sớm (trước khi dựng 2^p): x ≥ 2^(p − 4·len(le)) và x < 2^(bit(m) + p);
	// 2^100 > 1e30 và 2^−100 < 1e−30.
	switch {
	case p-4*int64(len(le)) > 100:
		return *chuoiVoCuc(am)
	case int64(m.BitLen())+p < -100:
		return "0"
	}
	// x = m / co^len(le) · 2^p; mẫu số là lũy thừa của 2.
	mau := new(big.Int).Exp(big.NewInt(int64(co)), big.NewInt(int64(len(le))), nil)
	x := new(big.Rat).SetFrac(m, mau)
	if p > 0 {
		x.Mul(x, new(big.Rat).SetInt(new(big.Int).Lsh(big.NewInt(1), uint(p))))
	} else if p < 0 {
		x.Quo(x, new(big.Rat).SetInt(new(big.Int).Lsh(big.NewInt(1), uint(-p))))
	}
	switch {
	case x.Cmp(ratToiDa) >= 0:
		return *chuoiVoCuc(am)
	case x.Cmp(ratToiTh) < 0:
		return "0"
	}
	// Mẫu 2^k ⇒ đúng k chữ số lẻ là đủ chính xác (1/2^k = 5^k/10^k).
	k := x.Denom().BitLen() - 1
	return coDau(am, catSoKhongThua(x.FloatString(k)))
}

// catSoKhongThua bỏ số 0 thừa cuối phần lẻ và dấu chấm trơ.
func catSoKhongThua(r string) string {
	if strings.Contains(r, ".") {
		r = strings.TrimRight(strings.TrimRight(r, "0"), ".")
	}
	return r
}

func coDau(am bool, r string) string {
	if am && r != "0" {
		return "-" + r
	}
	return r
}

// ── reviewCount qua kiểu Int của Prisma ─────────────────────────────────────

// Các phép IntFieldUpdateOperationsInput của Prisma.
var phepInt = map[string]bool{"set": true, "increment": true, "decrement": true, "multiply": true, "divide": true}

// phepDanhGia: undefined ⇒ giữ cột; số ⇒ set; object đúng MỘT khoá trong
// phepInt với giá trị số ⇒ phép đó; còn lại (null, chuỗi, bool, mảng, object
// khác) ⇒ lỗi kiểm tra của Prisma (không SQL).
func phepDanhGia(v jsbody.Value) (PhepDanhGia, error) {
	switch v.Kieu() {
	case jsbody.KieuUndefined:
		return PhepDanhGia{}, nil
	case jsbody.KieuSo:
		n, err := soNguyenPrisma(v)
		return PhepDanhGia{phep: "set", n: n}, err
	case jsbody.KieuObject:
		ks := v.Keys()
		if len(ks) != 1 || !phepInt[ks[0]] {
			return PhepDanhGia{}, errSoDanhGiaSai
		}
		gt, _ := v.Lay(ks[0])
		n, err := soNguyenPrisma(gt)
		return PhepDanhGia{phep: ks[0], n: n}, err
	}
	return PhepDanhGia{}, errSoDanhGiaSai
}

// soNguyenPrisma: số JS cho trường Int — cắt phần lẻ về 0 rồi phải nằm trong
// int4 (đo trên Nest: 5.9 ⇒ 5, −5.5 ⇒ −5, 2147483647.5 ⇒ 2147483647,
// 2147483648 ⇒ lỗi); không phải số hay không hữu hạn ⇒ lỗi.
func soNguyenPrisma(v jsbody.Value) (int32, error) {
	if v.Kieu() != jsbody.KieuSo {
		return 0, errSoDanhGiaSai
	}
	t := math.Trunc(v.So())
	if math.IsNaN(t) || t < math.MinInt32 || t > math.MaxInt32 {
		return 0, errSoDanhGiaSai
	}
	return int32(t), nil
}
