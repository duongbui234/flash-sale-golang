package productview

// Unit test (chạy với -short) của phần consumer product-view không cần DB:
// khai báo 9 queue như @RabbitSubscribe của Nest, và hai phép ép kiểu payload
// mà applyRatingUpdate dựa vào (new Prisma.Decimal, Int của Prisma). Giá trị
// kỳ vọng đo trên Nest 475ac71 (Prisma 7.10.1, decimal.js 10.6): node với
// Prisma.Decimal của dist/generated/prisma/client.js và replay
// worker-product-view (biến thể diem-*).

import (
	"testing"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

// hanTest: hạn tx rộng (mặc định ngoài production) cho test không thử hạn.
var hanTest = pg.HanTxTheoEnv("test")

func TestConsumers_KhaiBaoNhuNest(t *testing.T) {
	// product-view.consumer.ts:107-229, theo thứ tự method.
	muon := []struct{ queue, exchange, rk, dlx string }{
		{"product-view.product-created.q", "product.events", "product.created", "product.events.dlx"},
		{"product-view.product-updated.q", "product.events", "product.updated", "product.events.dlx"},
		{"product-view.product-deleted.q", "product.events", "product.deleted", "product.events.dlx"},
		{"product-view.inventory-changed.q", "inventory.events", "inventory.changed", "inventory.events.dlx"},
		{"product-view.rating-aggregated.q", "review.events", "rating.aggregated", "review.events.dlx"},
		{"product-view.flash-item-added.q", "flash_sale.events", "flash_sale.item.added", "flash_sale.events.dlx"},
		{"product-view.flash-item-removed.q", "flash_sale.events", "flash_sale.item.removed", "flash_sale.events.dlx"},
		{"product-view.flash-campaign-activated.q", "flash_sale.events", "flash_sale.campaign.activated", "flash_sale.events.dlx"},
		{"product-view.flash-campaign-ended.q", "flash_sale.events", "flash_sale.campaign.ended", "flash_sale.events.dlx"},
	}
	cs := Consumers(NewGhi(nil, hanTest, nil, nil))
	if len(cs) != len(muon) {
		t.Fatalf("%d consumer, muốn %d", len(cs), len(muon))
	}
	for i, m := range muon {
		c := cs[i]
		if c.TenNest != "product-view" || c.Queue != m.queue || c.Exchange != m.exchange || c.RoutingKey != m.rk || !c.Durable || c.Handler == nil {
			t.Errorf("consumer %d = {%q %q %q %q durable=%v handler=%v}, muốn {product-view %q %q %q durable=true}",
				i, c.TenNest, c.Queue, c.Exchange, c.RoutingKey, c.Durable, c.Handler != nil, m.queue, m.exchange, m.rk)
		}
		// queueOptions: { deadLetterExchange, durable: true } — không argument nào khác.
		if len(c.QueueArgs) != 1 || c.QueueArgs["x-dead-letter-exchange"] != m.dlx {
			t.Errorf("%s: QueueArgs %v, muốn %v", m.queue, c.QueueArgs, amqp.Table{"x-dead-letter-exchange": m.dlx})
		}
	}
}

func giaTri(t *testing.T, raw string) jsbody.Value {
	t.Helper()
	o, err := jsbody.Parse([]byte(`{"v":` + raw + `}`))
	if err != nil {
		t.Fatalf("parse %s: %v", raw, err)
	}
	v, _ := o.Lay("v")
	return v
}

// TestThapPhanJS: `new Prisma.Decimal(v)` (decimal.js 10.6: số qua
// Number#toString; chuỗi dấu ±, thập phân, Infinity/NaN, gạch dưới giữa hai
// chữ số, hex/bin/oct có phần lẻ và mũ p) đổi ra văn bản thập phân chính xác
// cho Postgres ép numeric(3,2). Ném ⇒ lỗi.
func TestThapPhanJS(t *testing.T) {
	ca := []struct {
		raw, muon string // muon "" ⇒ lỗi
	}{
		{`4.125`, "4.125"},
		{`4.7524999999999995`, "4.7524999999999995"},
		{`"3.456"`, "3.456"},
		{`" 4 "`, ""},
		{`"\t4"`, ""},
		{`""`, ""},
		{`"0x4"`, "4"},
		{`"0X4"`, "4"},
		{`"0x4.8"`, "4.5"},
		{`"0x.8"`, "0.5"},
		{`"0b101"`, "5"},
		{`"0o7"`, "7"},
		{`"-0o7.4"`, "-7.5"},
		{`"0x1p1"`, "2"},
		{`"0b1p-3"`, "0.125"},
		{`"-0x4"`, "-4"},
		{`"+0x4"`, "4"},
		{`"0x"`, ""},
		{`"0xG"`, ""},
		{`"0x_1"`, ""},
		{`"NaN"`, "NaN"},
		{`"-NaN"`, "NaN"},
		{`"nan"`, ""},
		{`"Infinity"`, "Infinity"},
		{`"-Infinity"`, "-Infinity"},
		{`"infinity"`, ""},
		{`"inf"`, ""},
		{`"+4.5"`, "4.5"},
		{`".5"`, "0.5"},
		{`"5."`, "5"},
		{`"4E-1"`, "0.4"},
		{`"1e+5"`, "100000"},
		{`"00012"`, "12"},
		{`"1_0"`, "10"},
		{`"1_2e-1"`, "1.2"},
		{`"1__2"`, ""},
		{`"1e"`, ""},
		{`"e1"`, ""},
		{`"--1"`, ""},
		{`"+-1"`, ""},
		{`"1.2.3"`, ""},
		{`"١"`, ""},
		{`1e400`, "Infinity"},
		{`-1e400`, "-Infinity"},
		{`1e21`, "1000000000000000000000"},
		{`1e-7`, "0.0000001"},
		{`-0`, "0"},
		{`-0.001`, "-0.001"},
		{`0.005`, "0.005"},
		{`"1e-50"`, "0"},                      // nhỏ hơn mọi bước làm tròn numeric(3,2): Postgres ra 0.00
		{`"0e99999999999999999"`, "0"},        // Nest: 0.00
		{`"1e99999999999999999"`, "Infinity"}, // vượt maxE của decimal.js ⇒ Infinity
		{`true`, ""},
		{`[4]`, ""},
		{`{}`, ""},
	}
	for _, c := range ca {
		got, err := thapPhanJS(giaTri(t, c.raw))
		switch {
		case c.muon == "" && err == nil:
			t.Errorf("thapPhanJS(%s) = %v, muốn lỗi (DecimalError)", c.raw, deref(got))
		case c.muon != "" && err != nil:
			t.Errorf("thapPhanJS(%s): %v, muốn %q", c.raw, err, c.muon)
		case c.muon != "" && (got == nil || *got != c.muon):
			t.Errorf("thapPhanJS(%s) = %v, muốn %q", c.raw, deref(got), c.muon)
		}
	}
	for _, raw := range []string{`null`} {
		if got, err := thapPhanJS(giaTri(t, raw)); err != nil || got != nil {
			t.Errorf("thapPhanJS(%s) = %v, %v; muốn NULL", raw, deref(got), err)
		}
	}
	if got, err := thapPhanJS(jsbody.Value{}); err != nil || got != nil { // undefined
		t.Errorf("thapPhanJS(undefined) = %v, %v; muốn NULL", deref(got), err)
	}
}

func deref(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}

// TestPhepDanhGia: reviewCount qua kiểu Int của Prisma 7.10 — số cắt phần lẻ
// về 0 rồi phải nằm trong int4; object đúng MỘT khoá set/increment/decrement/
// multiply/divide với giá trị như trên; undefined ⇒ giữ cột; còn lại (null,
// chuỗi, bool, mảng, object khác) ⇒ lỗi kiểm tra của Prisma. Đo trên Nest:
// replay biến thể diem-dem-*.
func TestPhepDanhGia(t *testing.T) {
	ca := []struct {
		raw  string
		phep string // "" ⇒ lỗi
		n    int32
	}{
		{`3`, "set", 3},
		{`5.9`, "set", 5},
		{`-5.5`, "set", -5},
		{`0.5`, "set", 0},
		{`-0.5`, "set", 0},
		{`1e-7`, "set", 0},
		{`2.5e1`, "set", 25},
		{`2147483647`, "set", 2147483647},
		{`2147483647.5`, "set", 2147483647},
		{`-2147483648`, "set", -2147483648},
		{`2147483648`, "", 0},
		{`-2147483649`, "", 0},
		{`1e21`, "", 0},
		{`1e400`, "", 0},
		{`null`, "", 0},
		{`"5"`, "", 0},
		{`true`, "", 0},
		{`[]`, "", 0},
		{`[3]`, "", 0},
		{`{}`, "", 0},
		{`{"set":2}`, "set", 2},
		{`{"increment":3}`, "increment", 3},
		{`{"decrement":2}`, "decrement", 2},
		{`{"multiply":0.5}`, "multiply", 0},
		{`{"divide":-2}`, "divide", -2},
		{`{"divide":0}`, "divide", 0},
		{`{"increment":1.5}`, "increment", 1},
		{`{"increment":-0}`, "increment", 0},
		{`{"increment":1,"set":2}`, "", 0},
		{`{"increment":"1"}`, "", 0},
		{`{"increment":null}`, "", 0},
		{`{"set":null}`, "", 0},
		{`{"set":[1]}`, "", 0},
		{`{"increment":{}}`, "", 0},
		{`{"increment":3000000000}`, "", 0},
		{`{"foo":1}`, "", 0},
	}
	for _, c := range ca {
		p, err := phepDanhGia(giaTri(t, c.raw))
		if c.phep == "" {
			if err == nil {
				t.Errorf("phepDanhGia(%s) = %+v, muốn lỗi", c.raw, p)
			}
			continue
		}
		if err != nil || p.phep != c.phep || p.n != c.n {
			t.Errorf("phepDanhGia(%s) = %+v, %v; muốn {%s %d}", c.raw, p, err, c.phep, c.n)
		}
	}
	if p, err := phepDanhGia(jsbody.Value{}); err != nil || p.phep != "" {
		t.Errorf("phepDanhGia(undefined) = %+v, %v; muốn giữ cột", p, err)
	}
}

// TestThamSoID: productId đi tới Postgres như Prisma gửi: chuỗi ⇒ nguyên văn
// (uuid_in quyết định); null/undefined ⇒ không có; kiểu khác ⇒ văn bản JSON,
// không bao giờ là uuid hợp lệ nên Postgres từ chối như khi Prisma gửi số,
// bool, mảng, object (tx hỏng — quan trọng cho vòng campaign).
func TestThamSoID(t *testing.T) {
	ca := []struct {
		raw, muon string
		co        bool
	}{
		{`"01900000-0000-7000-8000-000000500001"`, "01900000-0000-7000-8000-000000500001", true},
		{`"{01900000000070008000000000500003}"`, "{01900000000070008000000000500003}", true},
		{`"abc"`, "abc", true},
		{`null`, "", false},
		{`5`, "5", true},
		{`true`, "true", true},
		{`["x"]`, `["x"]`, true},
		{`{}`, "{}", true},
	}
	for _, c := range ca {
		got, co := thamSoID(giaTri(t, c.raw))
		if got != c.muon || co != c.co {
			t.Errorf("thamSoID(%s) = %q, %v; muốn %q, %v", c.raw, got, co, c.muon, c.co)
		}
	}
	if _, co := thamSoID(jsbody.Value{}); co {
		t.Error("thamSoID(undefined) có giá trị, muốn không")
	}
}
