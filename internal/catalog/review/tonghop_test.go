package review

// Unit test phép gộp review.aggregation (tonghop.go): toán tử JS và
// toFixed(2). Giá trị kỳ vọng chụp từ Node 22 THẬT (node -e, ghi ở từng ca),
// cùng bản V8 của oracle Nest 475ac71.

import (
	"math"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
)

func giaTri(t *testing.T, raw string) jsbody.Value {
	t.Helper()
	v, err := jsbody.Parse([]byte(raw))
	if err != nil {
		t.Fatalf("Parse(%s): %v", raw, err)
	}
	return v
}

// node -e 'for (const x of [...]) console.log(x.toFixed(2))'.
func TestToFixed2_NhuJS(t *testing.T) {
	for _, c := range []struct {
		x    float64
		muon string
	}{
		{4.125, "4.13"}, // hoà: lấy n lớn hơn (strconv 'f' ra 4.12)
		{0.125, "0.13"},
		{1.005, "1.00"}, // nhị phân 1.00499…
		{2.675, "2.67"},
		{0.005, "0.01"},
		{0.045, "0.04"},
		{9.495000000000001, "9.50"},
		{123.456, "123.46"},
		{5, "5.00"},
		{-2.5, "-2.50"},
		{-0.001, "-0.00"},
		{math.Copysign(0, -1), "0.00"},
		{1e20 + 0.5, "100000000000000000000.00"},
		{1e21, "1e+21"},
		{-1e21, "-1e+21"},
		{math.NaN(), "NaN"},
		{math.Inf(1), "Infinity"},
		{math.Inf(-1), "-Infinity"},
	} {
		if got := toFixed2(c.x); got != c.muon {
			t.Errorf("toFixed2(%v) = %q, muốn %q", c.x, got, c.muon)
		}
	}
}

// node -e 'console.log(Number(a + v))'.
func TestCongJS_NhuToanTuCong(t *testing.T) {
	for _, c := range []struct {
		a    float64
		v    string
		muon float64
	}{
		{0, `"5"`, 5},  // "05"
		{9, `"5"`, 95}, // "95"
		{0, `[5]`, 5},
		{0, `[]`, 0},
		{0, `[[4],null,[]]`, math.NaN()}, // "04,,"
		{0, `{}`, math.NaN()},
		{2, `true`, 3},
		{2, `null`, 2},
		{1.5, `"x"`, math.NaN()},
		{0, `"0x4"`, math.NaN()}, // "00x4"
		{1, `2`, 3},
	} {
		got := congJS(c.a, giaTri(t, c.v))
		if got != c.muon && !(math.IsNaN(got) && math.IsNaN(c.muon)) {
			t.Errorf("congJS(%v, %s) = %v, muốn %v", c.a, c.v, got, c.muon)
		}
	}
	if got := congJS(0, jsbody.Value{}); !math.IsNaN(got) { // undefined
		t.Errorf("congJS(0, undefined) = %v, muốn NaN", got)
	}
}

// String(v) — khoá của dist.
func TestChuoiJS_NhuString(t *testing.T) {
	for v, muon := range map[string]string{
		`5`: "5", `-0`: "0", `3.5`: "3.5", `1e21`: "1e+21", `null`: "null", `true`: "true",
		`"a b"`: "a b", `[5]`: "5", `[[4],null,[]]`: "4,,", `[1,2]`: "1,2", `{}`: "[object Object]",
		`1e400`: "Infinity", `-0.001`: "-0.001",
	} {
		if got := chuoiJS(giaTri(t, v)); got != muon {
			t.Errorf("String(%s) = %q, muốn %q", v, got, muon)
		}
	}
	if got := chuoiJS(jsbody.Value{}); got != "undefined" {
		t.Errorf("String(undefined) = %q", got)
	}
}

func TestBangNhauJS_SoNghiem(t *testing.T) {
	for _, c := range []struct {
		a, b string
		muon bool
	}{
		{`5`, `5`, true}, {`5`, `"5"`, false}, {`0`, `-0`, true}, {`null`, `null`, true},
		{`"a"`, `"a"`, true}, {`{}`, `{}`, false}, {`[1]`, `[1]`, false}, {`true`, `true`, true},
	} {
		if got := bangNhauJS(giaTri(t, c.a), giaTri(t, c.b)); got != c.muon {
			t.Errorf("%s === %s = %v, muốn %v", c.a, c.b, got, c.muon)
		}
	}
	if !bangNhauJS(jsbody.Value{}, jsbody.Value{}) {
		t.Error("undefined === undefined phải đúng")
	}
}

// distFrom + += / Math.max (đối chiếu dòng star_distribution Nest ghi trong
// replay worker-review-aggregation).
func TestPhanBo_DistFromVaPhepTinh(t *testing.T) {
	for _, c := range []struct {
		ten, raw string
		lam      func(d *phanBo)
		muon     string
	}{
		{"mặc định +5", `{"1": 0, "2": 0, "3": 0, "4": 0, "5": 0}`, func(d *phanBo) { d.tang("5") },
			`{"1":0,"2":0,"3":0,"4":0,"5":1}`},
		{"khoá lạ ⇒ NaN ⇒ null", `{"1": 0, "2": 0, "3": 0, "4": 0, "5": 0}`, func(d *phanBo) { d.tang("6"); d.giam("null") },
			`{"1":0,"2":0,"3":0,"4":0,"5":0,"6":null,"null":null}`},
		{"giá trị lạ, khoá thiếu, khoá thừa bị bỏ", `{"1": "2", "3": null, "5": 1.5, "x": 9}`, func(d *phanBo) { d.tang("5") },
			`{"1":2,"2":0,"3":0,"4":0,"5":2.5}`},
		{"jsonb null", `null`, func(d *phanBo) { d.giam("1") }, `{"1":0,"2":0,"3":0,"4":0,"5":0}`},
		{"chuỗi jsonb", `"abc"`, func(d *phanBo) {}, `{"1":0,"2":0,"3":0,"4":0,"5":0}`},
		{"mảng: d['1'] là phần tử 1", `[10, 11, 12, 13, 14, 15]`, func(d *phanBo) { d.tang("5") },
			`{"1":11,"2":12,"3":13,"4":14,"5":16}`},
		{"Object.prototype", `{}`, func(d *phanBo) { d.tang("constructor"); d.tang("__proto__"); d.giam("valueOf") },
			`{"1":0,"2":0,"3":0,"4":0,"5":0,"constructor":"function Object() { [native code] }1","valueOf":null}`},
		{"hàm + 1 rồi + 1 nữa", `{}`, func(d *phanBo) { d.tang("toString"); d.tang("toString") },
			`{"1":0,"2":0,"3":0,"4":0,"5":0,"toString":"function toString() { [native code] }11"}`},
	} {
		d := phanBoTu([]byte(c.raw))
		c.lam(d)
		if got := string(d.json()); got != c.muon {
			t.Errorf("%s: %s, muốn %s", c.ten, got, c.muon)
		}
	}
}

// RatingAggregatedPayload theo thứ tự khoá object literal của Nest
// (review-aggregation.consumer.ts) qua JSON.stringify.
func TestPayloadTongHop_NhuJSONStringify(t *testing.T) {
	id := "01900000-0000-7000-8000-000000400001"
	for _, c := range []struct {
		avg  float64
		n    int32
		muon string
	}{
		{5, 1, `{"productId":"` + id + `","avgRating":5,"reviewCount":1}`},
		{4.7524999999999995, 4, `{"productId":"` + id + `","avgRating":4.7524999999999995,"reviewCount":4}`},
		{math.NaN(), 1, `{"productId":"` + id + `","avgRating":null,"reviewCount":1}`},
	} {
		if got := string(payloadTongHop(id, c.avg, c.n)); got != c.muon {
			t.Errorf("payloadTongHop(%v) = %s, muốn %s", c.avg, got, c.muon)
		}
	}
}

// @RabbitSubscribe của review-aggregation.consumer.ts: 4 queue, exchange
// review.events, queueOptions { durable: true, deadLetterExchange } ⇒ đúng
// một argument x-dead-letter-exchange.
func TestConsumerTongHop_KhaiBaoNhuNest(t *testing.T) {
	cs := ConsumerTongHop(New(Deps{}))
	muon := [][2]string{
		{"review.aggregation.created.q", "review.created"},
		{"review.aggregation.edited.q", "review.edited"},
		{"review.aggregation.removed.q", "review.removed"},
		{"review.aggregation.status.q", "review.status_changed"},
	}
	if len(cs) != len(muon) {
		t.Fatalf("%d consumer, muốn %d", len(cs), len(muon))
	}
	for i, c := range cs {
		if c.Queue != muon[i][0] || c.RoutingKey != muon[i][1] || c.Exchange != "review.events" ||
			c.TenNest != "review.aggregation" || !c.Durable || c.Handler == nil {
			t.Errorf("consumer %d = %+v", i, c)
		}
		if len(c.QueueArgs) != 1 || c.QueueArgs["x-dead-letter-exchange"] != "review.events.dlx" {
			t.Errorf("%s: QueueArgs = %v, muốn {x-dead-letter-exchange: review.events.dlx}", c.Queue, c.QueueArgs)
		}
	}
}
