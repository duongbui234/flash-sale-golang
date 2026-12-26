package flashsale

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/inbox"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

type dongHuy struct {
	SkuID uuid.UUID `json:"skuId"`
	Qty   int       `json:"qty"`
}

func tinHuy(don uuid.UUID, ds ...dongHuy) map[string]any {
	return map[string]any{"orderId": don, "actorId": "khach", "reason": "đổi ý", "items": ds}
}

func (b *bo) ledger(don uuid.UUID) string {
	b.t.Helper()
	var s string
	b.quet(`SELECT coalesce(string_agg(change_type::text || ' ' || delta || ' ' || balance_after || ' ' || actor_id || ' ' || reason, ', ' ORDER BY id), '') FROM catalog.inventory_ledger WHERE order_id = $1`, []any{don}, &s)
	return s
}

func TestTraKho_DonThuong(t *testing.T) {
	b := moBo(t)
	c := ConsumerTraKho(b.deps(nil))
	s1, s2 := b.sku(0), b.sku(0)
	nguoi := b.nguoi()
	don := b.don("CANCELLED", &nguoi, s1, 3, `{"name":"Áo"}`)
	if kq := b.tin(c, "e1", tinHuy(don, dongHuy{s1, 3}, dongHuy{s2, 4}, dongHuy{s1, 0}, dongHuy{s2, -1})); kq != inbox.Ack {
		t.Fatalf("%v\n%s", kq, b.nhat)
	}
	if b.khoThuong(s1) != "100/7" || b.khoThuong(s2) != "100/6" || b.kho(s1) != "0/0/0" {
		t.Errorf("kho = %s, %s, flash %s", b.khoThuong(s1), b.khoThuong(s2), b.kho(s1))
	}
	// Ledger theo SKU tăng dần, dù tin liệt kê thứ tự nào.
	want := []string{"RELEASE 3 93 khach đổi ý", "RELEASE 4 94 khach đổi ý"}
	if s2.String() < s1.String() {
		slices.Reverse(want)
	}
	if got := b.ledger(don); got != strings.Join(want, ", ") {
		t.Errorf("ledger = %q, muốn %q", got, want)
	}
	if n := strings.Count(b.nhat.String(), "level=WARN"); n != 2 {
		t.Errorf("hai dòng số lượng ≤ 0 phải có hai cảnh báo, có %d:\n%s", n, b.nhat)
	}
	// Mặc định của Nest khi tin thiếu actorId, reason; trả quá số đang giữ thì về 0.
	don2 := b.don("CANCELLED", &nguoi, s1, 50, `null`)
	if kq := b.tin(c, "e2", map[string]any{"orderId": don2, "items": []dongHuy{{s1, 50}}}); kq != inbox.Ack {
		t.Fatalf("%v", kq)
	}
	if b.khoThuong(s1) != "100/0" || b.ledger(don2) != "RELEASE 50 100 SYSTEM order.cancelled" {
		t.Errorf("kho %s, ledger %q", b.khoThuong(s1), b.ledger(don2))
	}
	// SKU không có dòng kho: bỏ qua, không chặn cả đơn.
	if kq := b.tin(c, "e3", tinHuy(uuid.New(), dongHuy{uuid.New(), 1}, dongHuy{s2, 1})); kq != inbox.Ack || b.khoThuong(s2) != "100/5" {
		t.Errorf("%v, kho %s", kq, b.khoThuong(s2))
	}
}

// Review Focus 1: khử trùng chung processed_events với Nest.
func TestTraKho_TinTrungHaiBen(t *testing.T) {
	b := moBo(t)
	c := ConsumerTraKho(b.deps(nil))
	s, nguoi := b.sku(0), b.nguoi()
	don := b.don("CANCELLED", &nguoi, s, 3, `{}`)
	b.chay(`INSERT INTO platform.processed_events (event_id, consumer) VALUES ('nest-1', 'stock-reservation')`)
	for _, id := range []string{"nest-1", "go-1", "go-1"} {
		if kq := b.tin(c, id, tinHuy(don, dongHuy{s, 3})); kq != inbox.Ack {
			t.Fatalf("%s: %v", id, kq)
		}
	}
	if b.khoThuong(s) != "100/7" {
		t.Errorf("kho = %s, muốn 100/7: chỉ tin go-1 được trả, một lần", b.khoThuong(s))
	}
}

func TestTraKho_DonFlashSale(t *testing.T) {
	gio := time.Now().UTC().Truncate(time.Second)
	for _, tc := range []struct {
		ten, trangThai, trongRedis string
		kho, suat, hanMuc          string
	}{
		// Bán 2 rồi huỷ 2, còn một đơn khác 1 suất. Ngân sách 50, cấp 10.
		{"dang-ban", "ACTIVE", `{"status":"ACTIVE"}`, "40/9/1", "9", "<không có>"},
		{"dang-ban-redis-chua-mo", "ACTIVE", `{"status":"PRE_WARMING"}`, "40/9/1", "7", "2"},
		{"dang-ban-redis-mat", "ACTIVE", "", "40/9/1", "7", "2"},
		{"dang-ban-redis-hong", "ACTIVE", `{hỏng`, "40/9/1", "7", "2"},
		{"da-het", "ENDED", `{"status":"ACTIVE"}`, "42/7/1", "7", "2"},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			b := moBo(t)
			c := ConsumerTraKho(b.deps(func() time.Time { return gio }))
			s, nguoi := b.sku(50), b.nguoi()
			cd := b.chienDich(tc.trangThai, gio.Add(-time.Hour), gio.Add(time.Hour), 10, s)
			b.ban(cd, s, b.nguoi(), 1)
			don := b.ban(cd, s, nguoi, 2)
			b.huy(don)
			b.redisDat(appredis.Keys.FlashStock(cd.String(), s.String()), 7)
			b.redisDat(appredis.Keys.FlashUserLimit(cd.String(), nguoi.String(), s.String()), 2)
			if tc.trongRedis != "" {
				b.redisDat(appredis.Keys.FlashCampaign(cd.String()), tc.trongRedis)
			}
			if kq := b.tin(c, "e1", tinHuy(don, dongHuy{s, 2})); kq != inbox.Ack {
				t.Fatalf("%v\n%s", kq, b.nhat)
			}
			if b.kho(s) != tc.kho || b.daBan(cd, s) != 1 || b.khoThuong(s) != "100/10" {
				t.Errorf("kho flash %s, đã bán %d, kho thường %s; muốn %s, 1, 100/10", b.kho(s), b.daBan(cd, s), b.khoThuong(s), tc.kho)
			}
			if x, y := b.redisLay(appredis.Keys.FlashStock(cd.String(), s.String())), b.redisLay(appredis.Keys.FlashUserLimit(cd.String(), nguoi.String(), s.String())); x != tc.suat || y != tc.hanMuc {
				t.Errorf("Redis: suất %s, hạn mức %s; muốn %s, %s", x, y, tc.suat, tc.hanMuc)
			}
			want := []string{fmt.Sprintf(`Inventory inventory.changed %s {"skuId": "%s", "productId": "%s"}`, s, s, b.sp)}
			if got := b.outbox(); !slices.Equal(got, want) {
				t.Errorf("outbox = %q\nmuốn %q", got, want)
			}
			if b.ledger(don) != "" {
				t.Errorf("đơn flash sale không ghi ledger kho thường: %q", b.ledger(don))
			}
			// Tin thứ hai không cùng id: đếm lại từ đơn thật nên kho không đổi nữa.
			if kq := b.tin(c, "e2", tinHuy(don, dongHuy{s, 2})); kq != inbox.Ack || b.kho(s) != tc.kho || len(b.outbox()) != 1 {
				t.Errorf("tin lặp: %v, kho %s, %d outbox", kq, b.kho(s), len(b.outbox()))
			}
		})
	}
}

// Người mua đã ẩn danh hoá: không có khoá hạn mức để hoàn nên không cộng Redis.
func TestTraKho_KhongCoNguoiMua(t *testing.T) {
	b := moBo(t)
	c := ConsumerTraKho(b.deps(nil))
	s, gio := b.sku(50), time.Now().UTC()
	cd := b.chienDich("ACTIVE", gio.Add(-time.Hour), gio.Add(time.Hour), 10, s)
	don := b.ban(cd, s, b.nguoi(), 2)
	b.chay(`UPDATE trading.orders SET user_id = NULL WHERE id = $1`, don)
	b.huy(don)
	b.redisDat(appredis.Keys.FlashCampaign(cd.String()), `{"status":"ACTIVE"}`)
	b.redisDat(appredis.Keys.FlashStock(cd.String(), s.String()), 8)
	if kq := b.tin(c, "e1", tinHuy(don, dongHuy{s, 2})); kq != inbox.Ack || b.kho(s) != "40/10/0" || b.redisLay(appredis.Keys.FlashStock(cd.String(), s.String())) != "8" {
		t.Errorf("%v, kho %s, suất %s", kq, b.kho(s), b.redisLay(appredis.Keys.FlashStock(cd.String(), s.String())))
	}
}

// Redis chết: DB đã COMMIT nên vẫn Ack; Redis thiếu suất chỉ làm bán hụt.
func TestTraKho_RedisChet(t *testing.T) {
	b := moBo(t)
	d := b.deps(nil)
	d.Redis = redisChet(t)
	s, gio := b.sku(50), time.Now().UTC()
	cd := b.chienDich("ACTIVE", gio.Add(-time.Hour), gio.Add(time.Hour), 10, s)
	don := b.ban(cd, s, b.nguoi(), 2)
	b.huy(don)
	if kq := b.tin(ConsumerTraKho(d), "e1", tinHuy(don, dongHuy{s, 2})); kq != inbox.Ack || b.kho(s) != "40/10/0" {
		t.Errorf("%v, kho %s", kq, b.kho(s))
	}
	if n := strings.Count(b.nhat.String(), "level=ERROR"); n != 1 {
		t.Errorf("%d dòng ERROR, muốn 1:\n%s", n, b.nhat)
	}
}

// Số lượng lạ trên đơn flash sale: Nest không dùng tới nó khi đếm lại từ đơn, nên vẫn Ack.
func TestTraKho_FlashSoLuongLa(t *testing.T) {
	b := moBo(t)
	c := ConsumerTraKho(b.deps(nil))
	s, gio := b.sku(50), time.Now().UTC()
	cd := b.chienDich("ACTIVE", gio.Add(-time.Hour), gio.Add(time.Hour), 10, s)
	for i, qty := range []string{"", `,"qty":1.5`, `,"qty":true`, `,"qty":3000000000`} {
		don := b.ban(cd, s, b.nguoi(), 1)
		b.huy(don)
		if kq := b.tin(c, fmt.Sprint("l", i), fmt.Sprintf(`{"orderId":"%s","items":[{"skuId":"%s"%s}]}`, don, s, qty)); kq != inbox.Ack || b.kho(s) != "40/10/0" {
			t.Errorf("%s: %v, kho %s", qty, kq, b.kho(s))
		}
	}
}

func TestTraKho_TinHong(t *testing.T) {
	b := moBo(t)
	c := ConsumerTraKho(b.deps(nil))
	s := b.sku(0)
	for i, than := range []string{
		`{}`, `{"orderId":"","items":[{"skuId":"` + s.String() + `","qty":1}]}`, `{"orderId":"` + uuid.NewString() + `"}`,
		`{"orderId":"` + uuid.NewString() + `","items":[]}`, `{"orderId":"` + uuid.NewString() + `","items":{"0":1}}`,
		`{"orderId":"rác","items":[{"skuId":"` + s.String() + `","qty":1}]}`,
		`{"orderId":"` + uuid.NewString() + `","items":[{"skuId":"rác","qty":1}]}`,
		`{"orderId":"` + uuid.NewString() + `","items":[null]}`, `null`,
		// qty lạ trên đơn thường: không có đơn thật nào để đếm lại nên không được đoán.
		`{"orderId":"` + uuid.NewString() + `","items":[{"skuId":"` + s.String() + `","qty":1.5}]}`,
		`{"orderId":"` + uuid.NewString() + `","items":[{"skuId":"` + s.String() + `"}]}`,
	} {
		if kq := b.tin(c, fmt.Sprint("h", i), than); kq != inbox.Nack {
			t.Errorf("%s ⇒ %v, muốn Nack", than, kq)
		}
	}
	if b.khoThuong(s) != "100/10" {
		t.Errorf("kho đổi: %s", b.khoThuong(s))
	}
}

// Bảng khớp bộ đếm với đơn thật: nhiều hơn, bằng, ít hơn.
func TestDongBoItem(t *testing.T) {
	gio := time.Now().UTC()
	for _, tc := range []struct {
		demSan, donThat int
		ve              traVe
		kho             string
		outbox          int
	}{
		{5, 3, veChienDich, "40/7/3", 1}, {5, 3, veNganSach, "42/5/3", 1},
		{3, 3, veChienDich, "40/7/3", 0}, {3, 3, veNganSach, "40/7/3", 0},
		{1, 3, veChienDich, "40/7/3", 1}, {1, 3, veNganSach, "38/9/3", 1},
	} {
		b := moBo(t)
		s := b.sku(50)
		cd := b.chienDich("ACTIVE", gio.Add(-time.Hour), gio.Add(time.Hour), 10, s)
		b.ban(cd, s, b.nguoi(), tc.donThat)
		b.huy(b.don("PENDING", nil, s, 4, fmt.Sprintf(`{"source":"flash-sale","campaignId":"%s"}`, cd))) // đã huỷ: không tính
		b.don("PENDING", nil, s, 4, `{"source":"khác","campaignId":"`+cd.String()+`"}`)
		b.chay(`UPDATE marketing.flash_sale_items SET sold_count = $2 WHERE campaign_id = $1`, cd, tc.demSan)
		b.chay(`UPDATE catalog.inventories SET flash_sale_reserved = 10 - $2, flash_sale_sold = $2 WHERE sku_id = $1`, s, tc.demSan)
		tx, err := b.pool.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		truoc, sau, err := newKhoFlash(b.deps(nil)).dongBoItem(t.Context(), tx, cd, s, tc.ve)
		if err != nil || truoc != int32(tc.demSan) || sau != int32(tc.donThat) {
			t.Fatalf("%+v ⇒ %d, %d, %v", tc, truoc, sau, err)
		}
		if err := tx.Commit(t.Context()); err != nil {
			t.Fatal(err)
		}
		if b.kho(s) != tc.kho || b.daBan(cd, s) != tc.donThat || len(b.outbox()) != tc.outbox {
			t.Errorf("%+v ⇒ kho %s, đã bán %d, %d outbox", tc, b.kho(s), b.daBan(cd, s), len(b.outbox()))
		}
	}
}
