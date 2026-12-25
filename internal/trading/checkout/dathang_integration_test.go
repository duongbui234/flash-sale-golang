package checkout

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

const diaChiThu = `{"recipientName":"Nguyễn Văn A","recipientPhone":"0901234567","provinceCode":"01","wardCode":"00001","addressLine":"15 <b>Lê</b> Thánh Tông"}`

// hang là một SKU đang bán của một shop.
type hang struct{ sku, shop uuid.UUID }

func (k *kho) shop() uuid.UUID {
	id := uuid.New()
	k.chay(`INSERT INTO catalog.shops (id, owner_id, name, updated_at) VALUES ($1, $2, 'S', now())`, id, k.nguoi())
	return id
}

func (k *kho) hang(shop uuid.UUID, gia string, ton int) hang {
	k.t.Helper()
	sp, sku := uuid.New(), uuid.New()
	k.chay(`INSERT INTO catalog.products (id, shop_id, name, slug, updated_at) VALUES ($1, $2, 'SP', $3, now())`, sp, shop, sp.String())
	k.chay(`INSERT INTO catalog.product_skus (id, product_id, sku, price, original_price, attributes) VALUES ($1, $2, $3, $4::text::numeric, 1, '{}')`, sku, sp, sku.String(), gia)
	k.chay(`INSERT INTO catalog.inventories (sku_id, total_stock, updated_at) VALUES ($1, $2, now())`, sku, ton)
	return hang{sku, shop}
}

// bo bỏ hàng vào giỏ ACTIVE của uid (tạo nếu chưa có), giá chụp bằng giá SKU.
func (k *kho) bo(uid uuid.UUID, h hang, so int, chon bool) {
	k.t.Helper()
	k.chay(`INSERT INTO trading.carts (user_id, status, updated_at) SELECT $1, 'ACTIVE', now()
		WHERE NOT EXISTS (SELECT 1 FROM trading.carts WHERE user_id = $1 AND status = 'ACTIVE')`, uid)
	k.chay(`INSERT INTO trading.cart_items (cart_id, shop_id, shop_name, sku_id, sku_info, product_img, price, quantity, is_selected, updated_at)
		SELECT c.id, $2, 'Shop <1>', $3, '{"Size": "M", "A": 1}', 'http://anh', s.price, $4, $5, now() FROM trading.carts c, catalog.product_skus s
		WHERE c.user_id = $1 AND c.status = 'ACTIVE' AND s.id = $3`, uid, h.shop, h.sku, so, chon)
}

func (k *kho) voucher(code string, luot int) {
	k.t.Helper()
	camp := uuid.New()
	k.chay(`INSERT INTO marketing.campaigns (id, name, start_date, end_date) VALUES ($1, 'c', '2026-01-01', '2027-01-01')`, camp)
	k.chay(`INSERT INTO marketing.coupons (campaign_id, code, type, discount_value, usage_limit) VALUES ($1, $2, 'FIXED_AMOUNT', 1001, $3)`, camp, code, luot)
}

func (k *kho) doc(sql string, args ...any) (s string) {
	k.t.Helper()
	if err := k.pool.QueryRow(context.Background(), sql, args...).Scan(&s); err != nil {
		k.t.Fatalf("%s: %v", sql, err)
	}
	return s
}

func yeuCauThu(ma ...string) yeuCauDatHang {
	v, err := jsbody.Parse([]byte(diaChiThu))
	if err != nil {
		panic(err)
	}
	return yeuCauDatHang{DiaChi: v, CacMa: ma}
}

func (k *kho) dat(uid uuid.UUID, khoa string, ma ...string) (*KetQuaDatHang, error) {
	return k.s.DatHang(context.Background(), uid, yeuCauThu(ma...), khoa, audit.Nguon{IP: "10.0.0.9", UserAgent: "UA", CorrelationID: "cid"})
}

// dauVet là số dòng và số lượng ở mọi bảng mà đặt hàng ghi.
func (k *kho) dauVet() string {
	k.t.Helper()
	return k.doc(`SELECT concat_ws(' ', 'đơn', (SELECT count(*) FROM trading.orders), 'dòng', (SELECT count(*) FROM trading.order_items),
		'giữ', (SELECT coalesce(sum(reserved_stock), 0) FROM catalog.inventories), 'sổ', (SELECT count(*) FROM catalog.inventory_ledger),
		'giỏ', (SELECT count(*) FROM trading.cart_items), 'outbox', (SELECT count(*) FROM platform.outbox_events),
		'lượt', (SELECT coalesce(sum(usage_count), 0) FROM marketing.coupons), 'ví', (SELECT count(*) FROM marketing.voucher_wallets),
		'giảm', (SELECT count(*) FROM marketing.payment_discounts), 'saga', (SELECT count(*) FROM trading.saga_states))`)
}

func TestDatHang_HaiShop(t *testing.T) {
	k := moKho(t)
	uid, s1, s2 := k.nguoi(), k.shop(), k.shop()
	a, b, c, d := k.hang(s1, "100000", 5), k.hang(s2, "250000.5", 5), k.hang(s1, "7", 5), k.hang(s2, "9", 5)
	k.bo(uid, a, 2, true)
	k.bo(uid, b, 1, true)
	k.bo(uid, c, 3, true)
	k.bo(uid, d, 1, false)
	k.voucher("GIAM", 5)
	y := yeuCauThu("GIAM")
	y.Ma = new(string)
	kq, err := k.s.DatHang(context.Background(), uid, y, "khoa-1", audit.Nguon{IP: "10.0.0.9", UserAgent: "UA", CorrelationID: "cid"})
	if err != nil {
		t.Fatal(err)
	}
	// Mã 1001 chia theo tiền hàng 200021 : 250000.5 ⇒ 445 và 556.
	if kq.TotalAmount != "509020.5000" || len(kq.Orders) != 2 {
		t.Fatalf("tổng %s, %d đơn", kq.TotalAmount, len(kq.Orders))
	}
	var tien []string
	for i, o := range kq.Orders {
		tien = append(tien, strings.Join([]string{o.SubTotal, o.ShippingFee, o.Discount, o.TotalPrice, fmt.Sprint(len(o.Items))}, " "))
		if o.ShopID != []uuid.UUID{s1, s2}[i] || *o.GroupID != kq.GroupID || *o.UserID != uid || o.Status != "PENDING" || o.Version != 0 || o.ShopName != "Shop <1>" ||
			*o.AppliedCoupon != "" || *o.IdempotencyKey != uid.String()+":khoa-1_"+o.ShopID.String() || o.DeliveredAt != nil || !o.CreatedAt.Time().Equal(dongHoThu()) {
			t.Errorf("đơn %d: %+v", i, o)
		}
		if !regexp.MustCompile(`^ORD-20261114-[0-9A-F]{6}$`).MatchString(o.OrderNumber) || o.ID.Version() != 7 {
			t.Errorf("đơn %d: số %s, id %s", i, o.OrderNumber, o.ID)
		}
		// Địa chỉ trả về theo thứ tự khoá của jsonb, như Prisma đọc lại.
		if string(o.ShippingAddress) != `{"wardCode":"00001","addressLine":"15 <b>Lê</b> Thánh Tông","provinceCode":"01","recipientName":"Nguyễn Văn A","recipientPhone":"0901234567"}` {
			t.Errorf("địa chỉ %s", o.ShippingAddress)
		}
	}
	if muon := []string{"200021 30000 445 229576 2", "250000.5 30000 556 279444.5 1"}; !slices.Equal(tien, muon) {
		t.Errorf("tiền %q, muốn %q", tien, muon)
	}
	if h := kq.Orders[0].Items[1]; h.SkuID != c.sku || h.Quantity != 3 || h.Price != "7" || *h.ProductImg != "http://anh" || string(h.SkuInfo) != `{"A":1,"Size":"M"}` || h.OrderID != kq.Orders[0].ID {
		t.Errorf("dòng hàng %+v", h)
	}
	if err := k.au.Cho(context.Background()); err != nil {
		t.Fatal(err)
	}
	if co := k.dauVet(); co != "đơn 2 dòng 3 giữ 6 sổ 3 giỏ 1 outbox 2 lượt 1 ví 1 giảm 1 saga 2" {
		t.Errorf("dấu vết: %s", co)
	}
	o := kq.Orders[1]
	if n := k.doc(`SELECT count(*)::text FROM platform.outbox_events WHERE aggregate_type = 'Order' AND aggregate_id = $1 AND event_type = 'order.placed' AND payload =
		jsonb_build_object('orderId', $1, 'userId', $2::text, 'shopId', $3::text, 'shopName', 'Shop <1>', 'totalPrice', '279444.5000', 'currencyCode', 'VND',
		'items', jsonb_build_array(jsonb_build_object('skuId', $4::text, 'qty', 1, 'price', '250000.5000')))`, o.ID.String(), uid.String(), s2.String(), b.sku.String()); n != "1" {
		t.Error("outbox order.placed của đơn hai sai")
	}
	if n := k.doc(`SELECT count(*)::text FROM trading.saga_states WHERE aggregate_id = $1 AND payload->>'orderNumber' = $2 AND payload->>'totalPrice' = '279444.5000'
		AND payload->>'itemCount' = '1' AND payload->>'groupId' = $3`, o.ID, o.OrderNumber, kq.GroupID.String()); n != "1" {
		t.Error("saga của đơn hai sai")
	}
	if n := k.doc(`SELECT count(*)::text FROM platform.audit_logs WHERE action = 'order.placed' AND entity_type = 'Order' AND entity_id = $1 AND user_id = $2 AND ip_address = '10.0.0.9'
		AND new_value = jsonb_build_object('orderNumber', $3::text, 'totalPrice', '279444.5000')`, o.ID.String(), uid, o.OrderNumber); n != "1" {
		t.Error("audit của đơn hai sai")
	}
	if n := k.doc(`SELECT count(*)::text FROM catalog.inventory_ledger WHERE actor_id = $1 AND reason = 'checkout' AND order_id = $2`, uid.String(), o.ID); n != "1" {
		t.Error("sổ kho của đơn hai sai")
	}
	if co := k.doc(`SELECT sku_id::text FROM trading.cart_items`); co != d.sku.String() {
		t.Errorf("giỏ còn %s, muốn dòng không chọn", co)
	}
}

// Kho khoá theo SKU tăng dần dù giỏ xếp thứ tự nào; dòng hàng giữ thứ tự giỏ.
func TestDatHang_GiuKhoTheoSKU(t *testing.T) {
	k := moKho(t)
	uid, s := k.nguoi(), k.shop()
	var gio []string
	for range 7 {
		h := k.hang(s, "1", 5)
		k.bo(uid, h, 1, true)
		gio = append(gio, h.sku.String())
	}
	kq, err := k.dat(uid, "k")
	if err != nil {
		t.Fatal(err)
	}
	var dong []string
	for _, i := range kq.Orders[0].Items {
		dong = append(dong, i.SkuID.String())
	}
	if !slices.Equal(dong, gio) {
		t.Errorf("dòng hàng %v, muốn thứ tự giỏ %v", dong, gio)
	}
	slices.Sort(gio)
	if co := k.doc(`SELECT string_agg(sku_id::text, ',' ORDER BY id) FROM catalog.inventory_ledger`); co != strings.Join(gio, ",") {
		t.Errorf("giữ kho theo thứ tự %s, muốn %v", co, gio)
	}
}

func TestDatHang_GuiLai(t *testing.T) {
	k := moKho(t)
	uid, s := k.nguoi(), k.shop()
	k.bo(uid, k.hang(s, "100", 9), 1, true)
	k.voucher("GIAM", 5)
	dau, err := k.dat(uid, "khoa_1%", "GIAM")
	if err != nil {
		t.Fatal(err)
	}
	truoc := k.dauVet()
	k.bo(uid, k.hang(s, "200", 9), 1, true) // giỏ đã có hàng mới
	sau, err := k.dat(uid, "khoa_1%", "GIAM")
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(dau)
	b, _ := json.Marshal(sau)
	if string(a) != string(b) {
		t.Errorf("gửi lại trả\n %s\nlần đầu\n %s", b, a)
	}
	if co := k.dauVet(); co != strings.Replace(truoc, "giỏ 0", "giỏ 1", 1) {
		t.Errorf("gửi lại mà ghi thêm: %s\ntrước %s", co, truoc)
	}
	// "%" và "_" của khoá khác khớp LIKE nhưng không phải cùng khoá.
	for _, khoa := range []string{"khoa%", "%", "khoa_1", "khoa_1_"} {
		if _, err := k.dat(uid, khoa); err != nil {
			t.Fatalf("khoá %q: %v", khoa, err)
		}
		k.bo(uid, k.hang(s, "200", 9), 1, true)
	}
	if co := k.doc(`SELECT count(DISTINCT group_id)::text FROM trading.orders`); co != "5" {
		t.Errorf("%s nhóm đơn, muốn 5", co)
	}
	// Nhóm NULL: coi như chưa đặt, rồi vướng unique của idempotency_key.
	k.chay(`UPDATE trading.orders SET group_id = NULL WHERE idempotency_key LIKE '%:khoa%%_%' ESCAPE '!'`)
	if _, err := k.dat(uid, "khoa%"); httpx.ThanLoiTu(err).Status != 500 {
		t.Errorf("nhóm NULL: %v", err)
	}
}

func TestDatHang_HaiNguoiCungKey(t *testing.T) {
	k := moKho(t)
	h := k.hang(k.shop(), "100", 9)
	nhom := map[uuid.UUID]bool{}
	for range 2 {
		uid := k.nguoi()
		k.bo(uid, h, 1, true)
		kq, err := k.dat(uid, "cung-khoa")
		if err != nil {
			t.Fatal(err)
		}
		nhom[kq.GroupID] = true
	}
	if co := k.doc(`SELECT concat_ws(' ', count(*), count(DISTINCT user_id)) FROM trading.orders`); co != "2 2" || len(nhom) != 2 {
		t.Errorf("đơn, người = %s, %d nhóm", co, len(nhom))
	}
}

// Bấm hai lần: đúng một nhóm đơn, kho trừ một lần, lượt kia không bao giờ thêm
// đơn dù ra kết quả nào (NB-132).
func TestDatHang_CungKeySongSong(t *testing.T) {
	k := moKho(t)
	h := k.hang(k.shop(), "100", 1000)
	for vong := range 20 {
		uid := k.nguoi()
		k.bo(uid, h, 1, true)
		st := make([]int, 2)
		var wg sync.WaitGroup
		for i := range st {
			wg.Go(func() {
				if _, err := k.dat(uid, "khoa"); err != nil {
					st[i] = httpx.ThanLoiTu(err).Status
				} else {
					st[i] = 201
				}
			})
		}
		wg.Wait()
		for _, s := range st {
			if !slices.Contains([]int{201, 400, 422, 500}, s) {
				t.Fatalf("vòng %d: %v", vong, st)
			}
		}
		if !slices.Contains(st, 201) {
			t.Fatalf("vòng %d: không lượt nào thành công: %v", vong, st)
		}
		if co := k.dauVet(); co != fmt.Sprintf("đơn %d dòng %d giữ %d sổ %d giỏ 0 outbox %d lượt 0 ví 0 giảm 0 saga %d", vong+1, vong+1, vong+1, vong+1, vong+1, vong+1) {
			t.Fatalf("vòng %d: %v, %s", vong, st, co)
		}
	}
}

func TestDatHang_ThuaKho_KhongMatGi(t *testing.T) {
	k := moKho(t)
	uid := k.nguoi()
	k.bo(uid, k.hang(k.shop(), "100", 9), 2, true)
	het := k.hang(k.shop(), "100", 5)
	k.bo(uid, het, 5, true)
	k.voucher("GIAM", 5) // chưa có trong ví: đặt hỏng thì cũng không nhận (ID-044)
	truoc := k.dauVet()

	// Người khác giữ mất hàng của shop hai ngay sau bước kiểm giỏ: chặn câu giữ
	// kho của shop một cho tới khi họ xong.
	ctx := context.Background()
	tx, err := k.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT 1 FROM catalog.inventories FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	xong := make(chan error, 1)
	go func() { _, err := k.dat(uid, "khoa", "GIAM"); xong <- err }()
	for han := time.Now().Add(10 * time.Second); k.doc(`SELECT count(*)::text FROM pg_stat_activity
		WHERE datname = current_database() AND wait_event_type = 'Lock'`) == "0"; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(han) {
			t.Fatal("đặt hàng không chờ khoá kho")
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE catalog.inventories SET total_stock = 4 WHERE sku_id = $1`, het.sku); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	muon := httpx.ThanLoi{Status: 409, Code: "OUT_OF_STOCK_AT_RESERVE", Msg: "Có sản phẩm hết hàng tại bước reserve",
		Details: []httpx.CapKV{{Key: "skuId", GiaTri: json.RawMessage(`"` + het.sku.String() + `"`)}}}
	if co := httpx.ThanLoiTu(<-xong); fmt.Sprintf("%+v", co) != fmt.Sprintf("%+v", muon) {
		t.Errorf("%+v, muốn %+v", co, muon)
	}
	if co := k.dauVet(); co != truoc {
		t.Errorf("hết hàng mà để lại dấu vết\n sau   %s\n trước %s", co, truoc)
	}
}

func TestDatHang_LoiTheoThuTu(t *testing.T) {
	k := moKho(t)
	uid, s := k.nguoi(), k.shop()
	h := k.hang(s, "100", 5)
	muonLoi := func(ten string, err error, st int, ma, msg, chiTiet string) {
		t.Helper()
		co := httpx.ThanLoiTu(err)
		ct := ""
		for _, d := range co.Details {
			ct += d.Key + "=" + string(d.GiaTri)
		}
		if co.Status != st || co.Code != ma || co.Msg != msg || !strings.Contains(ct, chiTiet) {
			t.Errorf("%s: %+v (%s)\n %v", ten, co, ct, err)
		}
	}
	_, err := k.dat(uid, "k", "VANG")
	muonLoi("chưa có giỏ", err, 400, "NO_SELECTED_ITEMS", "Không có sản phẩm nào được chọn", "")
	if co := k.doc(`SELECT count(*)::text FROM trading.carts WHERE user_id = $1`, uid); co != "1" {
		t.Errorf("%s giỏ, muốn 1 (Nest tạo giỏ ngoài tx)", co)
	}
	k.bo(uid, h, 1, false)
	_, err = k.dat(uid, "k")
	muonLoi("không chọn dòng nào", err, 400, "NO_SELECTED_ITEMS", "Không có sản phẩm nào được chọn", "")

	k.bo(uid, k.hang(s, "100", 2), 3, true)
	_, err = k.dat(uid, "k", "VANG")
	muonLoi("quá tồn kho", err, 422, "CART_VALIDATION_FAILED", "Cart validation failed — see issues", `validation={"ok":false,"blocking":[{"itemId":`)
	k.chay(`UPDATE catalog.inventories SET total_stock = 99`)
	truoc := k.dauVet()
	_, err = k.dat(uid, "k", "VANG", "LA")
	muonLoi("mã không dùng được", err, 422, "CART_VALIDATION_FAILED", "Voucher không áp dụng được", `voucherErrors=["Voucher VANG không tồn tại","Voucher LA không tồn tại"]`)

	// Thiếu địa chỉ qua được DTO rồi hỏng khi ghi đơn: 500, không để lại gì.
	y := yeuCauThu()
	y.DiaChi = jsbody.Undefined
	if _, err := k.s.DatHang(context.Background(), uid, y, "k", audit.Nguon{}); httpx.ThanLoiTu(err).Status != 500 {
		t.Errorf("thiếu địa chỉ: %v", err)
	}
	if co := k.dauVet(); co != truoc {
		t.Errorf("lượt hỏng để lại dấu vết\n sau   %s\n trước %s", co, truoc)
	}
}

// Mã ở cả couponCodes lẫn couponCode (NB-131).
func TestDatHang_MaHaiNoi(t *testing.T) {
	k := moKho(t)
	uid := k.nguoi()
	k.bo(uid, k.hang(k.shop(), "5000", 5), 1, true)
	k.voucher("GIAM", 5)
	k.voucher("KHAC", 5)
	truoc := k.dauVet()
	y, ma := yeuCauThu("GIAM"), "GIAM"
	y.Ma = &ma
	_, err := k.s.DatHang(context.Background(), uid, y, "k", audit.Nguon{})
	if co := httpx.ThanLoiTu(err); co.Status != 409 || co.Code != "VOUCHER_EXHAUSTED" || k.dauVet() != truoc {
		t.Errorf("mã lặp: %+v, %s", co, k.dauVet())
	}
	y.CacMa = nil
	kq, err := k.s.DatHang(context.Background(), uid, y, "k", audit.Nguon{})
	if err != nil || *kq.Orders[0].AppliedCoupon != "GIAM" || kq.Orders[0].Discount != "1001" {
		t.Errorf("chỉ couponCode: %+v, %v", kq, err)
	}
}

func TestDatHang_GiaLeCu(t *testing.T) {
	k := moKho(t)
	uid := k.nguoi()
	k.bo(uid, k.hang(k.shop(), "120000.5", 5), 3, true)
	kq, err := k.dat(uid, "k")
	if err != nil || kq.TotalAmount != "390001.5000" || kq.Orders[0].SubTotal != "360001.5" || kq.Orders[0].Items[0].Price != "120000.5" || kq.Orders[0].AppliedCoupon != nil {
		t.Errorf("%+v, %v", kq, err)
	}
}

func TestDatHang_SagaLoi_VanXong(t *testing.T) {
	k := moKho(t)
	uid := k.nguoi()
	k.bo(uid, k.hang(k.shop(), "100", 5), 1, true)
	k.chay(`ALTER TABLE trading.saga_states ADD CONSTRAINT hong CHECK (saga_type = '')`)
	if _, err := k.dat(uid, "k"); err != nil {
		t.Fatal(err)
	}
	if co := k.dauVet(); co != "đơn 1 dòng 1 giữ 1 sổ 1 giỏ 0 outbox 1 lượt 0 ví 0 giảm 0 saga 0" {
		t.Error(co)
	}
}

// ── HTTP ────────────────────────────────────────────────────────────────────

type quyenHet struct{}

func (quyenHet) CoQuyen(context.Context, string, authz.Permission) (bool, error) { return true, nil }

func TestDatHang_HTTP(t *testing.T) {
	k, ctx, rdb := moKho(t), context.Background(), testredis.DB15(t)
	uid := k.nguoi()
	const secret, sid = "checkout-handler-test-secret-0123456789", "checkout-sid"
	if err := testauth.SeedSession(ctx, rdb, sid, uid.String(), "USER", dongHoThu(), time.Minute); err != nil {
		t.Fatal(err)
	}
	tok, err := testauth.MintAccess(secret, uid.String(), "USER", sid, dongHoThu(), 300*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	d := k.deps()
	d.Guards = guard.Set{Verifier: authn.NewVerifier(&config.Config{JWTSecret: secret}, rdb, dongHoThu), Limiter: ratelimit.New(rdb, 1000, time.Minute, logRong, dongHoThu),
		TB: ratelimit.NewTokenBucket(rdb, ratelimit.CauHinhTokenBucket(&config.Config{ThrottlerCheckoutCap: 7, ThrottlerCheckoutRate: 0.166}), logRong, dongHoThu), Quyen: quyenHet{}}
	r := chi.NewRouter()
	r.Use(jsbody.Middleware(logRong))
	r.Route("/api/v1", New(d).Mount)
	goi := func(ctx context.Context, khoa, than string) (int, string, string) {
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/checkout", strings.NewReader(than))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Cookie", "XSRF-TOKEN=abc")
		req.Header.Set("X-XSRF-TOKEN", "abc")
		if khoa != "-" {
			req.Header["Idempotency-Key"] = []string{khoa}
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		var tv struct{ Code, Msg string }
		_ = json.Unmarshal(rec.Body.Bytes(), &tv)
		return rec.Code, tv.Code, tv.Msg
	}
	than := `{"shippingAddress":` + diaChiThu + `}`
	for _, c := range []struct {
		ten, khoa, than string
		st              int
		ma, msg         string
	}{
		{"DTO trước khoá", "-", `{"couponCode":5,"shippingAddress":` + diaChiThu + `}`, 400, "VALIDATION_FAILED", "couponCode must be shorter than or equal to 50 characters"},
		{"thiếu khoá", "-", than, 400, "IDEMPOTENCY_KEY_MISSING", "Idempotency-Key header is required"},
		{"khoá toàn khoảng trắng (NBSP)", " \xa0 ", than, 400, "IDEMPOTENCY_KEY_MISSING", "Idempotency-Key header is required"},
		{"256 ký tự, đếm trước khi cắt", strings.Repeat("a", 255) + "\xa0", than, 400, "IDEMPOTENCY_KEY_MISSING", "Idempotency-Key tối đa 255 ký tự"},
		{"255 ký tự", strings.Repeat("\xe9", 255), than, 400, "NO_SELECTED_ITEMS", "Không có sản phẩm nào được chọn"},
	} {
		if st, ma, msg := goi(ctx, c.khoa, c.than); st != c.st || ma != c.ma || msg != c.msg {
			t.Errorf("%s: %d %s %q", c.ten, st, ma, msg)
		}
	}
	// Client ngắt giữa chừng: vẫn đặt trọn; khoá được cắt khoảng trắng hai đầu.
	k.bo(uid, k.hang(k.shop(), "100", 5), 1, true)
	huy, cancel := context.WithCancel(ctx)
	cancel()
	if st, _, msg := goi(huy, "\xa0khoa\xa0", than); st != 201 || msg != "Đặt hàng thành công" {
		t.Errorf("client ngắt: %d %q", st, msg)
	}
	if co := k.doc(`SELECT (split_part(idempotency_key, ':', 2) = 'khoa_' || shop_id)::text FROM trading.orders`); co != "true" {
		t.Errorf("đơn sau khi client ngắt: %s", co)
	}
	if st, _, _ := goi(ctx, "khoa", than); st != 201 {
		t.Errorf("gửi lại: %d", st)
	}
	if st, _, msg := goi(ctx, "khoa", than); st != 429 || msg != "Rate limit exceeded for 'checkout'. Retry after 7s." {
		t.Errorf("lượt 8 với bucket 7: %d %q", st, msg)
	}
}
