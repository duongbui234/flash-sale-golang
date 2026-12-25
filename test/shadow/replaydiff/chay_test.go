package replaydiff

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
	"github.com/ddevtk/flash-sale-golang/test/golden"
)

func TestRouteCua(t *testing.T) {
	for p, muon := range map[string]string{
		"POST /api/v1/categories": "POST /api/v1/categories",
		"PATCH /api/v1/categories/01900000-0000-7000-8000-0000000000a2":      "PATCH /api/v1/categories/{id}",
		"PATCH /api/v1/categories/abc":                                       "PATCH /api/v1/categories/{id}",
		"PATCH /api/v1/categories/01900000-0000-7000-8000-0000000000A1/move": "PATCH /api/v1/categories/{id}/move",
		"DELETE /api/v1/categories/abc":                                      "DELETE /api/v1/categories/{id}",
	} {
		m, path, _ := strings.Cut(p, " ")
		if g := RouteCua(m, path); g != muon {
			t.Errorf("%s ⇒ %s, muốn %s", p, g, muon)
		}
	}
}

func TestBangKetQua_Dat(t *testing.T) {
	cap := func(route, bt string, n int, khop bool) []KetQuaCap {
		var ra []KetQuaCap
		for range n {
			ra = append(ra, KetQuaCap{Route: route, BienThe: bt, Khop: khop})
		}
		return ra
	}
	ok := BangKetQua{Cap: append(cap("R", "a", 50, true), cap("R", "b", 50, true)...)}
	if err := ok.Dat(100, 5); err != nil {
		t.Errorf("100 cặp, 2 biến thể × 50: %v", err)
	}
	if err := (BangKetQua{Cap: append(cap("R", "a", 50, true), cap("R", "b", 49, true)...)}).Dat(100, 5); err == nil {
		t.Error("route 99 cặp phải lỗi")
	}
	if err := (BangKetQua{Cap: append(cap("R", "a", 96, true), cap("R", "b", 4, true)...)}).Dat(100, 5); err == nil {
		t.Error("biến thể 4 cặp phải lỗi")
	}
	if err := (BangKetQua{Cap: append(cap("R", "a", 99, true), cap("R", "a", 1, false)...)}).Dat(100, 5); err == nil {
		t.Error("1 diff phải lỗi")
	}
	var b bytes.Buffer
	ok.In(&b)
	if !strings.Contains(b.String(), "R") || !strings.Contains(b.String(), "100") {
		t.Errorf("bảng in:\n%s", b.String())
	}
}

func TestChuanRedis_RateLimit(t *testing.T) {
	d := []KhoaRedisChuan{{Key: "rate_limit:u", Kieu: "zset", GiaTri: []any{[]any{"1794625445678-0.123", "1794625445678"}}, TTLMs: 59000}}
	g := ChuanRedis(d)
	if v := g[0].GiaTri.([]any)[0].([]any)[0]; v != "1794625445678-*" {
		t.Errorf("member %v", v)
	}
	if g[0].TTLMs != 59000 {
		t.Errorf("ttl %d — giữ nguyên, so có dung sai ±3 s ở SoRedis", g[0].TTLMs)
	}
	a := []KhoaRedisChuan{{Key: "k", Kieu: "string", GiaTri: "v", TTLMs: 86400000}}
	b := []KhoaRedisChuan{{Key: "k", Kieu: "string", GiaTri: "v", TTLMs: 86397500}}
	if d := SoRedis(a, b, 0); d != "" {
		t.Errorf("TTL lệch 2,5 s phải khớp: %s", d)
	}
	b[0].TTLMs = 86390000
	if d := SoRedis(a, b, 9*time.Second); d == "" {
		t.Error("TTL lệch 10 s mà lượt chạy 9 s phải lệch")
	}
	if d := SoRedis(a, b, 11*time.Second); d != "" {
		t.Errorf("TTL lệch 10 s trong lượt chạy 11 s phải khớp: %s", d)
	}
}

func TestKichBan3a_DuBienThe(t *testing.T) {
	ds, err := KichBan3a(golden.OfflineDir() + "/category.muc.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if len(ds) != 65+3 {
		t.Fatalf("%d biến thể, muốn 68", len(ds))
	}
	routes := map[string]int{}
	for _, b := range ds {
		routes[b.Route]++
	}
	if len(routes) != 4 {
		t.Errorf("route %v", routes)
	}
}

// benLech bọc một Ben và đổi msg của một path: replay phải ra đúng các cặp lệch.
type benLech struct {
	Ben
	path string
}

func (b benLech) Gui(ctx context.Context, m golden.MucOffline) (PhanHoi, error) {
	ph, err := b.Ben.Gui(ctx, m)
	if err == nil && m.Path == b.path {
		ph.Than = bytes.Replace(ph.Than, []byte("Category không tồn tại"), []byte("Category khong ton tai"), 1)
	}
	return ph, err
}

// benHTTP là Ben trên một http.Handler giả, không DB — đủ để thử bộ so.
type benHTTP struct{ h http.Handler }

func (b benHTTP) ChoAudit(context.Context) error { return nil }

func (b benHTTP) Xoa(context.Context) error { return nil }
func (b benHTTP) DatDongHo(int64) error     { return nil }
func (b benHTTP) Gui(_ context.Context, m golden.MucOffline) (PhanHoi, error) {
	req, err := DungYeuCau("", m)
	if err != nil {
		return PhanHoi{}, err
	}
	rec := httptest.NewRecorder()
	b.h.ServeHTTP(rec, req)
	return PhanHoi{Status: rec.Code, Header: rec.Header(), Than: rec.Body.Bytes()}, nil
}

func TestSoCap_PhatHienLech(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(404)
		_, _ = w.Write([]byte(httpxtest.Loi(404, "Category không tồn tại")))
	})
	ds := []BienThe{
		{Ten: "u-vang", Route: "PATCH /api/v1/categories/{id}", Buoc: []golden.MucOffline{{Method: "PATCH", Path: "/api/v1/categories/x"}}},
		{Ten: "d-vang", Route: "DELETE /api/v1/categories/{id}", Buoc: []golden.MucOffline{{Method: "DELETE", Path: "/api/v1/categories/y"}}},
	}
	b, err := Chay(context.Background(), benHTTP{h}, benLech{benHTTP{h}, "/api/v1/categories/x"}, NoiTrangThai{}, ds, 2, 2)
	if err != nil {
		t.Fatal(err)
	}
	lech := 0
	for _, c := range b.Cap {
		if !c.Khop {
			lech++
			if c.BienThe != "u-vang" || !strings.Contains(c.Diff, "thân") {
				t.Errorf("cặp lệch %+v", c)
			}
		}
	}
	if lech != 2 || len(b.Cap) != 4 {
		t.Fatalf("%d cặp, %d lệch; muốn 4 cặp, 2 lệch", len(b.Cap), lech)
	}
}

// Review cuối (Minor 3 nâng Important): file mục bị cắt ⇒ KichBan3a lỗi, cổng
// không thể xanh khi thiếu biến thể hay route.
func TestKichBan3a_FileCut_Loi(t *testing.T) {
	raw, err := os.ReadFile(golden.OfflineDir() + "/category.muc.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	dong := strings.SplitAfter(string(raw), "\n")
	f := filepath.Join(t.TempDir(), "cut.jsonl")
	if err := os.WriteFile(f, []byte(strings.Join(dong[:10], "")), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := KichBan3a(f); err == nil {
		t.Fatal("file mục 10 dòng phải lỗi (muốn 65 biến thể một bước, 4 route)")
	}
}

func TestKichBan3b_DuBienThe(t *testing.T) {
	ds, err := KichBan3b(golden.OfflineDir() + "/feature-flags.muc.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	routes := map[string]bool{}
	for _, b := range ds {
		routes[b.Route] = true
	}
	if len(routes) != 6 || len(ds) < 114 {
		t.Fatalf("routes=%v variants=%d", routes, len(ds))
	}
}

func TestSoCap_PhatHienLechPub(t *testing.T) {
	n, g := trangThai{}, trangThai{}
	n.pub = []string{`{"flagName":"ks_a","version":2,"action":"updated"}`}
	if d := soCap1(BienThe{}, nil, nil, n, g); !strings.Contains(d, "Pub/Sub") {
		t.Fatalf("diff=%q", d)
	}
}

func TestSoCap_PhatHienLechAudit(t *testing.T) {
	n, g := trangThai{dump: Dump{"platform.audit_logs": []map[string]*string{{"action": nil}}}}, trangThai{}
	if d := soCap1(BienThe{}, nil, nil, n, g); !strings.Contains(d, "dump") {
		t.Fatalf("diff=%q", d)
	}
}

func TestChuanID009(t *testing.T) {
	ca := map[string]string{
		`{"a":"<b> &amp;"}`: `{"a":"<b> &amp;"}`,
		`{"a":"\\u003c"}`:   `{"a":"\\u003c"}`,
		`{"a":"\\<"}`:       `{"a":"\\<"}`,
		`{"a":"x y"}`:       "{\"a\":\"x y\"}",
		`{"a":"é\n"}`:       `{"a":"é\n"}`,
	}
	for vao, muon := range ca {
		if got := string(ChuanID009([]byte(vao))); got != muon {
			t.Errorf("ChuanID009(%s) = %s, muốn %s", vao, got, muon)
		}
	}
}

func TestChuanRedis_SapSet(t *testing.T) {
	ra := ChuanRedis([]KhoaRedisChuan{{Key: "perms:USER", Kieu: "set", GiaTri: []any{"b", "a", "c"}}})
	if got := fmt.Sprint(ra[0].GiaTri); got != "[a b c]" {
		t.Fatalf("set chưa sắp: %s", got)
	}
}

// SP4b lát 1: dòng giỏ mới không có data.id; "{dong:N:đuôi}" lấy id dòng đầu
// tiên của response bước N có skuId kết thúc bằng đuôi.
func TestThayIDBuoc_DongGio(t *testing.T) {
	phs := []PhanHoi{{Than: []byte(`{"data":{"shops":[{"items":[{"id":"d-1","skuId":"x-f0002"}]},` +
		`{"items":[{"id":"d-2","skuId":"x-f0001"},{"id":"d-3","skuId":"x-f0001"}]}]}}`)}}
	for vao, muon := range map[string]string{
		"/api/v1/cart/items/{dong:0:f0001}":        "/api/v1/cart/items/d-2",
		"/api/v1/cart/items/{dong:0:f0002}/select": "/api/v1/cart/items/d-1/select",
		"/api/v1/cart/items/{dong:0:f0009}":        "/api/v1/cart/items/khong-co-id",
		"/api/v1/cart/items/{dong:5:f0001}":        "/api/v1/cart/items/khong-co-id",
	} {
		if got := ThayIDBuoc(vao, phs); got != muon {
			t.Errorf("ThayIDBuoc(%q) = %q, muốn %q", vao, got, muon)
		}
	}
}

func TestRouteCua_GioHang(t *testing.T) {
	for path, muon := range map[string]string{
		"/api/v1/cart":                      "GET /api/v1/cart",
		"/api/v1/cart/":                     "GET /api/v1/cart",
		"/api/v1/cart?hacker=1":             "GET /api/v1/cart",
		"/api/v1/cart/validation":           "GET /api/v1/cart/validation",
		"/api/v1/cart/items":                "GET /api/v1/cart/items",
		"/api/v1/cart/items/abc":            "GET /api/v1/cart/items/{id}",
		"/api/v1/cart/items/abc/select":     "GET /api/v1/cart/items/{id}/select",
		"/api/v1/cart/items/{dong:0:f0001}": "GET /api/v1/cart/items/{id}",
	} {
		if got := RouteCua("GET", path); got != muon {
			t.Errorf("RouteCua(%q) = %q, muốn %q", path, got, muon)
		}
	}
}

// SP4b lát 2: "{nextCursor:N}" là data.nextCursor của bước N, thoát cho query;
// hết trang (null) hay thân lỗi ⇒ "het-trang", hai bên cùng nhận 400.
func TestThayIDBuoc_NextCursor(t *testing.T) {
	phs := []PhanHoi{
		{Than: []byte(`{"data":{"items":[],"hasMore":true,"nextCursor":"eyJ+/="}}`)},
		{Than: []byte(`{"data":{"items":[],"hasMore":false,"nextCursor":null}}`)},
		{Than: []byte(`{"code":"X"}`)},
	}
	for vao, muon := range map[string]string{
		"/api/v1/orders?limit=3&cursor={nextCursor:0}": "/api/v1/orders?limit=3&cursor=eyJ%2B%2F%3D",
		"/api/v1/orders?cursor={nextCursor:1}":         "/api/v1/orders?cursor=het-trang",
		"/api/v1/orders?cursor={nextCursor:2}":         "/api/v1/orders?cursor=het-trang",
		"/api/v1/orders?cursor={nextCursor:9}":         "/api/v1/orders?cursor=het-trang",
	} {
		if got := ThayIDBuoc(vao, phs); got != muon {
			t.Errorf("ThayIDBuoc(%q) = %q, muốn %q", vao, got, muon)
		}
	}
}

func TestRouteCua_Trading4b2(t *testing.T) {
	for path, muon := range map[string]string{
		"/api/v1/orders":                             "GET /api/v1/orders",
		"/api/v1/orders/":                            "GET /api/v1/orders",
		"/api/v1/orders?limit=3":                     "GET /api/v1/orders",
		"/api/v1/orders/seller/stats":                "GET /api/v1/orders/seller/stats",
		"/api/v1/orders/seller/stats/":               "GET /api/v1/orders/seller/stats",
		"/api/v1/orders/abc":                         "GET /api/v1/orders/{id}",
		"/api/v1/orders/abc/":                        "GET /api/v1/orders/{id}",
		"/api/v1/orders/abc/timeline":                "GET /api/v1/orders/{id}/timeline",
		"/api/v1/payments/providers":                 "GET /api/v1/payments/providers",
		"/api/v1/payments/providers/":                "GET /api/v1/payments/providers",
		"/api/v1/payments/PROVIDERS":                 "GET /api/v1/payments/{id}",
		"/api/v1/admin/payments/":                    "GET /api/v1/admin/payments",
		"/api/v1/admin/payments/abc/transactions":    "GET /api/v1/admin/payments/{id}/transactions",
		"/api/v1/refund-requests/me":                 "GET /api/v1/refund-requests/me",
		"/api/v1/refund-requests/abc":                "GET /api/v1/refund-requests/{id}",
		"/api/v1/admin/refund-requests":              "GET /api/v1/admin/refund-requests",
		"/api/v1/admin/refund-requests/abc":          "GET /api/v1/admin/refund-requests/{id}",
		"/api/v1/webhooks/vnpay/return/?vnp_TxnRef=": "GET /api/v1/webhooks/vnpay/return",
		"/api/v1/webhooks/vnpay/ipn?vnp_TxnRef=":     "GET /api/v1/webhooks/vnpay/ipn",
		"/api/v1/webhooks/momo/ipn/":                 "GET /api/v1/webhooks/momo/ipn",
		"/api/v1/webhooks/mock/ipn":                  "GET /api/v1/webhooks/mock/ipn",
	} {
		if got := RouteCua("GET", path); got != muon {
			t.Errorf("RouteCua(%q) = %q, muốn %q", path, got, muon)
		}
	}
}

func TestKichBan4b2(t *testing.T) {
	ds, err := KichBan4b2(filepath.Join(golden.OfflineDir(), "trading.muc.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	ten := map[string]bool{}
	for _, b := range ds {
		if ten[b.Ten] {
			t.Errorf("biến thể trùng tên %s", b.Ten)
		}
		ten[b.Ten] = true
	}
}

// Bộ so ID-044 chỉ tha đúng một thứ: dòng ví chưa dùng mà N thừa.
func TestKhacID044(t *testing.T) {
	dong := func(uid, coupon string, dung *string) map[string]*string {
		return map[string]*string{"user_id": &uid, "coupon_id": &coupon, "used_at": dung, "order_group_id": nil}
	}
	luc := "2026-11-14 03:04:05"
	bt := BienThe{Ten: "x", KhacDaDuyet: "ID-044", Buoc: []golden.MucOffline{{}}}
	const vi = "marketing.voucher_wallets"
	tt := func(doi []string, ds ...map[string]*string) trangThai {
		return trangThai{dump: Dump{vi: ds, "khac": nil}, doi: doi}
	}
	cu := dong("u", "cu", &luc)
	for _, c := range []struct {
		ten  string
		n, g trangThai
		khop bool
	}{
		{"N thừa một ví chưa dùng", tt([]string{vi}, cu, dong("u", "moi", nil)), tt(nil, cu), true},
		{"hai bên bằng nhau", tt(nil, cu), tt(nil, cu), false},
		{"dòng thừa đã dùng", tt([]string{vi}, cu, dong("u", "moi", &luc)), tt(nil, cu), false},
		{"G thừa", tt(nil, cu), tt([]string{vi}, cu, dong("u", "moi", nil)), false},
		{"N thừa ví và lệch bảng khác", tt([]string{"khac", vi}, cu, dong("u", "moi", nil)), tt(nil, cu), false},
	} {
		ph := []PhanHoi{{Status: 409}}
		if s := soCap1(bt, ph, ph, c.n, c.g); (s == "") != c.khop {
			t.Errorf("%s: diff %q, muốn khớp %v", c.ten, s, c.khop)
		}
	}
}
