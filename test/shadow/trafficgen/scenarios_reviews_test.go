package main

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// kieuBienTheReviews: 16 kiểu biến thể của products-reviews (spec SP1 §12.A,
// HOP-DONG 1c.1 §2 "trafficgen").
var kieuBienTheReviews = []string{
	"trang1", "sort", "head", "noi-recent", "noi-helpful", "noi-highest", "noi-lowest", "noi-loc",
	"loc", "rong", "cursor-bien", "gach-cuoi", "hoa", "loi-400", "cursor-id-rac", "ff",
}

// idCuaCursor giải cursor do trafficgen dựng bằng thư viện chuẩn, độc lập với
// cursorTuDung: base64url không padding của {"id","createdAt"}.
func idCuaCursor(t *testing.T, c string) string {
	t.Helper()
	raw, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		t.Fatalf("cursor %q không phải base64url không padding: %v", c, err)
	}
	var p struct {
		ID        string `json:"id"`
		CreatedAt string `json:"createdAt"`
	}
	if err := json.Unmarshal(raw, &p); err != nil || p.CreatedAt != "2026-01-01T00:00:00.000Z" {
		t.Fatalf("cursor %q giải ra %s (%v)", c, raw, err)
	}
	return p.ID
}

// products-reviews: chu kỳ đầu (20 biến thể) phủ đủ 16 kiểu; mỗi kiểu đúng
// dạng path/query/method; 5 biến thể nối trang nằm trên product nhiều review
// nhất và khoá của chúng (path + query gốc) không trùng biến thể nào khác;
// cursor biên trỏ đúng các id của -data; 500 đúng 1/20; mọi product rỗng, mọi
// filter, mọi ca 400 và mọi cursor biên đều được dùng; không biến thể nào cần
// token.
func TestKichBanReviews_PhuDuBienThe(t *testing.T) {
	d := docDuLieuMau(t)
	sc, err := timKichBan("products-reviews", d)
	if err != nil {
		t.Fatal(err)
	}
	// 3 product rỗng / 2 slot, 8 filter × 2 product / 2 slot, 4 sort × 2
	// product / 3 slot, 7 ca 400, 6 cursor biên ⇒ 8 chu kỳ.
	if sc.Name != "products-reviews" || len(sc.Variants) != 160 {
		t.Fatalf("Name=%q, %d biến thể; muốn products-reviews, 160", sc.Name, len(sc.Variants))
	}
	thay := map[string]bool{}
	for _, v := range sc.Variants[:20] {
		thay[v.Name] = true
	}
	for _, k := range kieuBienTheReviews {
		if !thay[k] {
			t.Errorf("chu kỳ đầu (20 biến thể) thiếu kiểu %q", k)
		}
	}
	if len(thay) != len(kieuBienTheReviews) {
		t.Errorf("chu kỳ đầu có %d kiểu, muốn %d", len(thay), len(kieuBienTheReviews))
	}

	sp, rong := d.Seed.Reviews.Products, d.Reviews.Products
	laSP, laRong := map[string]bool{}, map[string]bool{}
	for _, id := range sp {
		laSP[id] = true
	}
	for _, id := range rong {
		laRong[id] = true
	}
	cursorHopLe := map[string]bool{idReviewKhongCo: true}
	for _, id := range d.Seed.Reviews.Cursors {
		cursorHopLe[id] = true
	}
	khoaNoi := map[string]string{} // path?query ⇒ tên biến thể nối trang
	khoaKhac := map[string]bool{}
	dem := map[string]int{}
	dung := map[string]bool{}
	for i, v := range sc.Variants {
		dem[v.Name]++
		if v.Auth || len(v.Header) != 0 {
			t.Errorf("%d %s: route public, không được có token/header: %+v", i, v.Name, v)
		}
		if muon := map[bool]string{true: http.MethodHead, false: http.MethodGet}[v.Name == "head"]; v.Method != muon {
			t.Errorf("%d %s: method %s, muốn %s", i, v.Name, v.Method, muon)
		}
		if v.docThan() != (v.Name != "head") || v.NoiTrang != strings.HasPrefix(v.Name, "noi-") {
			t.Errorf("%d %s: DocThan=%v NoiTrang=%v", i, v.Name, v.DocThan, v.NoiTrang)
		}
		seg, duoi, ok := strings.Cut(strings.TrimPrefix(v.Path, "/api/v1/products/"), "/reviews")
		if !ok || !strings.HasPrefix(v.Path, "/api/v1/products/") || (duoi != "" && duoi != "/") {
			t.Fatalf("%d %s: path %q sai dạng", i, v.Name, v.Path)
		}
		if (duoi == "/") != (v.Name == "gach-cuoi") {
			t.Errorf("%d %s: path %q, chỉ gach-cuoi có / cuối", i, v.Name, v.Path)
		}
		dung[v.Name+" "+seg+" "+v.Query] = true
		switch v.Name {
		case "trang1", "head", "gach-cuoi":
			if !laSP[seg] || v.Query != "" {
				t.Errorf("%d %s: %s?%s", i, v.Name, seg, v.Query)
			}
		case "hoa":
			if seg != strings.ToUpper(seg) || !laSP[strings.ToLower(seg)] || v.Query != "" {
				t.Errorf("%d hoa: %s?%s", i, seg, v.Query)
			}
		case "sort":
			if !laSP[seg] || !strings.HasPrefix(v.Query, "sort=") || strings.Contains(v.Query, "&") {
				t.Errorf("%d sort: %s?%s", i, seg, v.Query)
			}
		case "noi-recent", "noi-helpful", "noi-highest", "noi-lowest", "noi-loc":
			if seg != sp[0] || v.Query != queryNoiTrang[v.Name] || strings.Contains(v.Query, "cursor") {
				t.Errorf("%d %s: %s?%s, muốn %s?%s", i, v.Name, seg, v.Query, sp[0], queryNoiTrang[v.Name])
			}
			if ten, co := khoaNoi[v.Path+"?"+v.Query]; co && ten != v.Name {
				t.Errorf("%s và %s chung khoá nối trang %s?%s", ten, v.Name, v.Path, v.Query)
			}
			khoaNoi[v.Path+"?"+v.Query] = v.Name
		case "loc":
			if !laSP[seg] || v.Query == "" || strings.Contains(v.Query, "cursor") {
				t.Errorf("%d loc: %s?%s", i, seg, v.Query)
			}
		case "rong":
			if !laRong[seg] || v.Query != "" {
				t.Errorf("%d rong: %s?%s", i, seg, v.Query)
			}
		case "cursor-bien":
			s, c, co := strings.Cut(v.Query, "&cursor=")
			if seg != sp[0] || !co || !strings.HasPrefix(s, "sort=") {
				t.Fatalf("%d cursor-bien: %s?%s", i, seg, v.Query)
			}
			if c != cursorRac && !cursorHopLe[idCuaCursor(t, c)] {
				t.Errorf("%d cursor-bien: cursor %q trỏ id lạ", i, c)
			}
		case "cursor-id-rac":
			c, co := strings.CutPrefix(v.Query, "cursor=")
			if seg != sp[0] || !co || idCuaCursor(t, c) != "khong-phai-uuid" {
				t.Errorf("%d cursor-id-rac: %s?%s", i, seg, v.Query)
			}
		case "loi-400":
			if !laSP[seg] && seg != "khong-phai-uuid" {
				t.Errorf("%d loi-400: segment %q", i, seg)
			}
		case "ff":
			if seg != "%FF" || v.Query != "" {
				t.Errorf("%d ff: %s?%s", i, seg, v.Query)
			}
		default:
			t.Fatalf("%d: kiểu lạ %q", i, v.Name)
		}
		if !v.NoiTrang {
			khoaKhac[v.Path+"?"+v.Query] = true
		}
	}
	for k, ten := range khoaNoi {
		if khoaKhac[k] {
			t.Errorf("khoá nối trang %s của %s trùng một biến thể không nối trang", k, ten)
		}
	}
	if len(khoaNoi) != 5 {
		t.Errorf("%d khoá nối trang, muốn 5", len(khoaNoi))
	}
	soChuKy := len(sc.Variants) / 20
	for _, k := range []string{"cursor-id-rac", "ff", "loi-400"} {
		if dem[k] != soChuKy {
			t.Errorf("%s %d/%d biến thể, muốn đúng 1/20", k, dem[k], len(sc.Variants))
		}
	}
	// Mọi giá trị của các danh sách xoay vòng đều có mặt.
	for _, id := range rong {
		if !dung["rong "+id+" "] {
			t.Errorf("product rỗng %s không được dùng", id)
		}
	}
	for _, q := range locReviews {
		for _, id := range sp {
			if !dung["loc "+id+" "+q] {
				t.Errorf("filter %q không được dùng trên %s", q, id)
			}
		}
	}
	for _, s := range sortReviews {
		for _, id := range sp {
			if !dung["sort "+id+" sort="+s] {
				t.Errorf("sort=%s không được dùng trên %s", s, id)
			}
		}
	}
	for _, ca := range loi400Reviews {
		co := false
		for k := range dung {
			ten, sau, _ := strings.Cut(k, " ")
			seg, q, _ := strings.Cut(sau, " ")
			if ten == "loi-400" && q == ca.query && (ca.seg == seg || ca.seg == "" && laSP[seg]) {
				co = true
			}
		}
		if !co {
			t.Errorf("ca 400 %+v không được dùng", ca)
		}
	}
	cursorDung := map[string]bool{}
	for _, v := range sc.Variants {
		if v.Name == "cursor-bien" {
			_, c, _ := strings.Cut(v.Query, "&cursor=")
			if c == cursorRac {
				cursorDung[cursorRac] = true
			} else {
				cursorDung[idCuaCursor(t, c)] = true
			}
		}
	}
	for id := range cursorHopLe {
		if !cursorDung[id] {
			t.Errorf("cursor biên trỏ %s không được dùng", id)
		}
	}
	if !cursorDung[cursorRac] {
		t.Error("cursor rác không được dùng")
	}
	if nguoi := nguoiCanToken(sc, 300, 20); len(nguoi) != 0 {
		t.Errorf("route public mà %d người dùng ảo cần login", len(nguoi))
	}
}

// products-reviews từ chối chạy khi file -data thiếu nhóm nào: seed lát 1c
// chưa nạp thì mọi request là trang rỗng == trang rỗng, phiên shadow "đạt"
// mà không so được item nào (HOP-DONG 1c.1 §2 "trafficgen").
func TestKichBanReviews_ThieuDuLieuBaoLoi(t *testing.T) {
	if _, err := timKichBan("products-reviews", nil); err == nil || !strings.Contains(err.Error(), "-data") {
		t.Errorf("thiếu -data: err = %v, muốn nêu cờ -data", err)
	}
	d := docDuLieuMau(t)
	for _, tc := range []struct {
		name string
		sua  func(*DuLieu)
		loi  string
	}{
		{"seed chưa nạp", func(d *DuLieu) { d.Seed.Reviews = NhomSeedReviews{} }, "seed-sp1b.sql"},
		{"không product có review", func(d *DuLieu) { d.Seed.Reviews.Products = nil }, "seed-sp1b.sql"},
		{"không cursor biên", func(d *DuLieu) { d.Seed.Reviews.Cursors = nil }, "seed-sp1b.sql"},
		{"không product rỗng", func(d *DuLieu) { d.Reviews.Products = nil }, "reviews.products"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ban := *d
			tc.sua(&ban)
			if _, err := timKichBan("products-reviews", &ban); err == nil || !strings.Contains(err.Error(), tc.loi) {
				t.Errorf("err = %v, muốn chứa %q", err, tc.loi)
			}
		})
	}
	// Các kịch bản khác không đọc nhóm reviews: thiếu nó vẫn chạy.
	ban := *d
	ban.Reviews, ban.Seed.Reviews = NhomReviews{}, NhomSeedReviews{}
	for _, ten := range []string{"shops-id", "products-detail"} {
		if _, err := timKichBan(ten, &ban); err != nil {
			t.Errorf("%s không cần nhóm reviews: %v", ten, err)
		}
	}
}
