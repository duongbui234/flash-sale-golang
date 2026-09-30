// Package main (test/shadow/trafficgen) sinh traffic bắn qua shadowproxy để
// so NestJS với Go trên cùng request thật (spec §10.2, runbook §10.3). Chỉ
// dùng thư viện chuẩn — không phụ thuộc bất kỳ package nào khác trong repo,
// kể cả internal/platform/clock, vì đây là công cụ vận hành đứng NGOÀI cả
// hai backend, không phải một phần của chương trình api/shadowproxy.
package main

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Variant là một request cụ thể trong một kịch bản — dữ liệu THUẦN, không
// hành vi. Bộ lập lịch (scheduler.go) chỉ đọc PathKey và Auth của Variant:
// biến thể Auth đếm nhịp theo sub của người dùng ảo, biến thể còn lại theo IP.
//
// Access token KHÔNG BAO GIỜ nằm trong Variant (Header): biến thể cần token
// đặt Auth = true, và main.go gắn "Authorization: Bearer <token của người dùng
// ảo phụ trách request>" ngay lúc bắn (spec SP1 §11.2, auth.go).
type Variant struct {
	Name   string // mô tả ngắn, dùng để test kiểm phủ đủ biến thể
	Method string
	Path   string      // đường dẫn đầy đủ dưới host; có/không dấu "/" cuối
	Query  string      // không có dấu "?"; rỗng nếu không có query
	Header http.Header // header bổ sung; nil nếu không có
	// Auth: request mang access token của người dùng ảo. AuthDuoi (chỉ có
	// nghĩa khi Auth) nối ngay sau token: " thua" cho ra "Bearer <tok> thua",
	// ca split(' ') của NestJS (KS1b mảng detail §3.1).
	Auth     bool
	AuthDuoi string
	// DocThan: đọc thân response để đếm data.items (route danh sách, spec SP1
	// §12.5). Biến thể của kịch bản cũ để false: không đọc thân, output như cũ.
	DocThan bool
	// NoiTrang: biến thể nối trang — gửi kèm nextCursor thật mà CÙNG người
	// dùng ảo nhận ở lượt trước của CÙNG biến thể (path + Query gốc); chưa có
	// thì đi như trang 1 và không được đếm (boTrang, trang.go). Luôn đọc thân.
	NoiTrang bool
	// DocSanPham: đọc thân response để đếm data.products (route suggest, spec
	// SP1 §13.A; docSanPham, trang.go). Không đặt cùng DocThan hay NoiTrang:
	// thân chỉ đọc được một lần.
	DocSanPham bool
}

// docThan: biến thể có đọc thân response không (NoiTrang cần nextCursor).
func (v Variant) docThan() bool { return v.DocThan || v.NoiTrang }

// PathKey trả path dùng làm khoá rate limit: KHÔNG kèm query, và dấu "/"
// cuối tạo path khác — khớp key phía server (spec §7.3:
// `redis.Keys.RateLimit(subject, r.URL.EscapedPath())`, tương ứng
// `req.path` thô của Express, không đổi khi có query hay khi
// middleware.RoutePath đặt RoutePath). Path của kịch bản theo id viết sẵn ở
// dạng escape (`%7B`, `%FF`), nên trùng đúng EscapedPath mà server thấy.
func (v Variant) PathKey() string { return v.Path }

// Scenario là dữ liệu Go thuần cho một route — tên kịch bản (tham số -route)
// cộng danh sách biến thể của nó.
type Scenario struct {
	Name     string
	Variants []Variant
	// RPSToiDa: trần -rps của kịch bản; 0 là không trần. Run từ chối -rps lớn
	// hơn (lỗi cấu hình) trước khi gửi request nào.
	RPSToiDa int
	// ChiNang: lịch chỉ gồm request nặng, thay Variants khi chạy với cờ
	// -chi-nang (đo tải, spec SP1 §12.B); khi đó trần -rps là rpsToiDaChiNang
	// (main.go) thay cho RPSToiDa. nil nếu kịch bản không có request nặng.
	ChiNang []Variant
}

// docThan: kịch bản có biến thể nào đọc thân response không. Có thì Run in
// thêm dòng hai con số của route danh sách (spec SP1 §12.5).
func (sc Scenario) docThan() bool {
	for _, v := range sc.Variants {
		if v.docThan() {
			return true
		}
	}
	return false
}

// docSanPham: kịch bản có biến thể nào đếm data.products không. Có thì Run in
// thêm dòng "có products" của route suggest (spec SP1 §13.A).
func (sc Scenario) docSanPham() bool {
	for _, v := range sc.Variants {
		if v.DocSanPham {
			return true
		}
	}
	return false
}

// categoriesTreePath là path của route duy nhất ở mode shadow tại lát 1a
// (routes.yaml, spec §9.5).
const categoriesTreePath = "/api/v1/categories/tree"

// categoriesTreeScenario liệt kê các biến thể của GET /api/v1/categories/tree
// theo đúng danh sách task 18: thường, HEAD, dấu "/" cuối, query lạ,
// Authorization rác, If-None-Match giả. Route có @Public() (spec §9.1) nên
// đây là traffic ẩn danh — mọi danh tính chỉ đến từ XFF do trafficgen gán
// (main.go), không phải từ các header này.
var categoriesTreeScenario = Scenario{
	Name: "categories-tree",
	Variants: []Variant{
		{Name: "get-thuong", Method: http.MethodGet, Path: categoriesTreePath},
		{Name: "head", Method: http.MethodHead, Path: categoriesTreePath},
		{Name: "dau-cham-cuoi", Method: http.MethodGet, Path: categoriesTreePath + "/"},
		{Name: "query-la", Method: http.MethodGet, Path: categoriesTreePath, Query: "x=1"},
		{
			Name:   "auth-rac",
			Method: http.MethodGet,
			Path:   categoriesTreePath,
			Header: http.Header{"Authorization": []string{"Bearer rac"}},
		},
		{
			Name:   "if-none-match",
			Method: http.MethodGet,
			Path:   categoriesTreePath,
			Header: http.Header{"If-None-Match": []string{`W/"gia"`}},
		},
	},
}

// catalog liệt kê các kịch bản TĨNH (không cần -data) có thể truyền qua
// -route: categories-tree và search-popular (scenarios_search.go). Kịch bản
// đọc id nằm ở kichBanTheoIDs, kịch bản detail (cần login) ở
// dungKichBanDetail, kịch bản reviews ở dungKichBanReviews, kịch bản listing
// (cần login) ở dungKichBanListing, kịch bản search-suggest ở
// dungKichBanSuggest, kịch bản search ở dungKichBanSearch; timKichBan tra cả
// bảy.
var catalog = map[string]Scenario{
	"categories-tree": categoriesTreeScenario,
	kichBanPopular:    kichBanPopularScenario,
}

// kichBanTheoID: kịch bản của một route có đúng một tham số id (spec SP1
// §11.A), dựng từ file -data (DuLieu) lúc chạy.
type kichBanTheoID struct {
	mau  string                // path; "{id}" là chỗ đặt segment id
	nhom func(NhomID) []string // nhóm id route này đọc
}

// kichBanTheoIDs: bốn route của lát 1b.1.
var kichBanTheoIDs = map[string]kichBanTheoID{
	"categories-breadcrumb":  {"/api/v1/categories/{id}/breadcrumb", func(n NhomID) []string { return n.Categories }},
	"categories-descendants": {"/api/v1/categories/{id}/descendants", func(n NhomID) []string { return n.Categories }},
	"shops-id":               {"/api/v1/shops/{id}", func(n NhomID) []string { return n.Shops }},
	"products-images":        {"/api/v1/products/{id}/images", func(n NhomID) []string { return n.Products }},
}

// chuKyBienThe: một chu kỳ 20 biến thể của kịch bản theo id. Mỗi chu kỳ phủ
// đủ 8 kiểu, nên -n ≥ 20 là phủ đủ. Id rác đúng 1/20 = 5% (spec §11.A: mỗi
// lần Nest trả 500 lại ghi một stack trace vào log); 16/20 slot dùng id thật,
// phần lớn trả 2xx, đủ cho ngưỡng "≥150 match có status Nest 2xx".
//   - get, head   : id thật; HEAD theo rule GET (P5).
//   - gach-cuoi   : id thật + "/" cuối.
//   - hoa         : UUID thật viết hoa (PG uuid_in nhận).
//   - ngoac       : "{uuid}" (PG uuid_in nhận), viết sẵn dạng escape %7B…%7D.
//   - seed        : id seed biên (seed-sp1b.sql), lần lượt từng id.
//   - rac         : "khong-phai-uuid" — 500 ở cả hai phía.
//   - ff          : segment "%FF" — 400 "Failed to decode param" (§11.4).
var chuKyBienThe = []string{
	"get", "head", "get", "gach-cuoi", "get", "hoa", "get", "ngoac", "get", "seed",
	"get", "head", "get", "rac", "get", "seed", "get", "hoa", "get", "ff",
}

// idRac là segment id không phải UUID của biến thể "rac".
const idRac = "khong-phai-uuid"

// timKichBan trả kịch bản theo tên -route: kịch bản tĩnh (catalog) không cần
// dữ liệu; kịch bản theo id (kichBanTheoIDs), kịch bản detail, kịch bản
// reviews (scenarios_reviews.go), kịch bản listing (scenarios_listing.go) và
// kịch bản search-suggest, search (scenarios_search.go) dựng từ d.
func timKichBan(ten string, d *DuLieu) (Scenario, error) {
	if sc, ok := catalog[ten]; ok {
		return sc, nil
	}
	kb, ok := kichBanTheoIDs[ten]
	if !ok && ten != kichBanDetail && ten != kichBanReviews && ten != kichBanListing && ten != kichBanSuggest &&
		ten != kichBanSearch {
		return Scenario{}, fmt.Errorf("không có kịch bản %q trong catalog (xem scenarios_catalog.go)", ten)
	}
	if d == nil {
		return Scenario{}, fmt.Errorf("kịch bản %q đọc id từ file -data: sinh bằng scripts/trafficgen-data.sh rồi truyền -data <file>", ten)
	}
	switch ten {
	case kichBanDetail:
		return dungKichBanDetail(d)
	case kichBanReviews:
		return dungKichBanReviews(d)
	case kichBanListing:
		return dungKichBanListing(d)
	case kichBanSuggest:
		return dungKichBanSuggest(d)
	case kichBanSearch:
		return dungKichBanSearch(d)
	}
	return dungKichBanTheoID(ten, kb, d.NhomID, d.Seed.NhomID)
}

// dungKichBanTheoID dựng đủ số chu kỳ để mọi id thật và mọi id seed đều có
// mặt trong Variants ít nhất một lần; id thật xoay vòng qua mọi slot dùng id
// thật, id seed xoay vòng qua các slot "seed". Schedule chỉ bắn Variants[i %
// len] với i < -n, nên mọi id chỉ thực sự được GỬI khi -n ≥ len(Variants)
// (vd 300 product id ⇒ 19 chu kỳ = 380 biến thể: -n 300 chỉ gửi 240 id thật
// đầu). Id seed nằm ở các chu kỳ đầu nên luôn được gửi khi -n ≥ 20·ceil(số
// seed/slot seed).
func dungKichBanTheoID(ten string, kb kichBanTheoID, nhomThuc, nhomSeed NhomID) (Scenario, error) {
	thuc, seed := kb.nhom(nhomThuc), kb.nhom(nhomSeed)
	if len(thuc) == 0 {
		return Scenario{}, fmt.Errorf("kịch bản %q: file -data không có id thật cho route này", ten)
	}
	if len(seed) == 0 {
		return Scenario{}, fmt.Errorf("kịch bản %q: file -data không có id seed %s… — chạy scripts/seed-sp1b.sql "+
			"(spec §11.1) rồi sinh lại file bằng scripts/trafficgen-data.sh", ten, tienToSeed)
	}
	slotThuc, slotSeed := 0, 0
	for _, k := range chuKyBienThe {
		switch k {
		case "seed":
			slotSeed++
		case "rac", "ff":
		default:
			slotThuc++
		}
	}
	soChuKy := max((len(thuc)+slotThuc-1)/slotThuc, (len(seed)+slotSeed-1)/slotSeed)

	path := func(seg string) string { return strings.Replace(kb.mau, "{id}", seg, 1) }
	var vs []Variant
	iThuc, iSeed := 0, 0
	for range soChuKy {
		for _, k := range chuKyBienThe {
			v := Variant{Name: k, Method: http.MethodGet}
			switch k {
			case "seed":
				v.Path = path(seed[iSeed%len(seed)])
				iSeed++
			case "rac":
				v.Path = path(idRac)
			case "ff":
				v.Path = path("%FF")
			default:
				id := thuc[iThuc%len(thuc)]
				iThuc++
				switch k {
				case "head":
					v.Method = http.MethodHead
					v.Path = path(id)
				case "gach-cuoi":
					v.Path = path(id) + "/"
				case "hoa":
					v.Path = path(strings.ToUpper(id))
				case "ngoac":
					v.Path = path("%7B" + id + "%7D")
				default: // get
					v.Path = path(id)
				}
			}
			vs = append(vs, v)
		}
	}
	return Scenario{Name: ten, Variants: vs}, nil
}

// kichBanDetail: kịch bản của GET /api/v1/products/{idOrSlug} (spec SP1 §11.B)
// — route JWT đầu tiên, nên là kịch bản đầu tiên có biến thể Auth (auth.go).
const (
	kichBanDetail = "products-detail"
	pathDetail    = "/api/v1/products/"
)

// chuKyDetail: một chu kỳ 20 biến thể của products-detail, phủ đủ 12 kiểu nên
// -n ≥ 20 là phủ đủ. Status ghi dưới đây là của NestJS khi view đã rebuild
// (KS1b mảng detail §3.1):
//   - get, head   : id thật, có token ⇒ 200; HEAD theo rule GET (P5).
//   - slug        : slug thật ⇒ 200 (không khớp regex UUID ⇒ tra theo slug).
//   - gach-cuoi   : id thật + "/" cuối ⇒ 200.
//   - hoa         : UUID thật viết HOA ⇒ 200 (regex /i, PG uuid_in nhận).
//   - bearer-thua : "Bearer <tok> thua" ⇒ 200: NestJS lấy split(' ')[1].
//   - seed        : id seed …0201–…0208 lần lượt; 404 với view deleted=1
//     (…0201) và status=0 (…0202), còn lại 200.
//   - slug-hoa    : slug viết HOA ⇒ 404 (slug so đúng hoa/thường).
//   - khong-token : id thật, KHÔNG token ⇒ 401, server không ZADD.
//   - rac         : "khong-phai-uuid", có token ⇒ 404: đi nhánh slug, KHÔNG
//     phải 500 như bốn route 1b.1 — NestJS không ghi stack trace.
//   - pct00       : "%00", CÓ token ⇒ 500: guard chạy xong, Postgres từ chối
//     byte NUL trong text (22021). Ca DUY NHẤT ra 500 ở route này, nên là
//     cách duy nhất để phiên shadow so được đường lỗi 500 của một route
//     Protected() qua proxy thật (review cuối 1b.2). Mỗi 500 làm NestJS ghi
//     một stack trace ⇒ giữ đúng 1/20, như id rác của bốn route 1b.1.
//   - ff          : "%FF", KHÔNG token ⇒ 400 "Failed to decode param", xảy ra
//     trước mọi guard (§11.4).
//
// 14/20 slot là id/slug thật có token, chắc chắn 2xx; slot seed 2xx với 6/8
// id. 5 slot còn lại không bao giờ 2xx; id rác và "%00" mỗi thứ đúng 1/20.
// -n 300 cho ≥210 request 2xx, trên ngưỡng -min-2xx 150 của DoD (§11.B).
// "pct00" đứng ở slot 16 (thay một "get"): người dùng ảo 16 vẫn cần token,
// nên với -ips 20 vẫn đúng 18 người login (13 "khong-token", 19 "ff" thì không).
var chuKyDetail = []string{
	"get", "slug", "get", "head", "get", "gach-cuoi", "slug", "hoa", "get", "seed",
	"get", "bearer-thua", "slug", "khong-token", "get", "slug-hoa", "pct00", "rac", "head", "ff",
}

// dungKichBanDetail dựng đủ số chu kỳ để mọi id, mọi slug và mọi id seed của
// nhóm detail đều có mặt ít nhất một lần (xem ghi chú về -n ở
// dungKichBanTheoID). Id xoay vòng qua các slot get/head/gach-cuoi/hoa/
// bearer-thua, slug qua các slot slug, id seed qua slot seed. "khong-token" và
// "slug-hoa" mượn id/slug kế tiếp mà không tiêu nó: hai slot này không bao giờ
// 2xx, không nên ăn mất một id của slot 2xx.
//
// Từ chối khi thiếu nhóm nào: detail.ids rỗng nghĩa là catalog.product_view
// chưa rebuild, mọi request sẽ là 404 == 404 và phiên shadow "đạt" mà không so
// được gì.
func dungKichBanDetail(d *DuLieu) (Scenario, error) {
	ids, slugs, seed := d.Detail.IDs, d.Detail.Slugs, d.Seed.Detail
	switch {
	case len(ids) == 0:
		return Scenario{}, fmt.Errorf("kịch bản %q: file -data không có detail.ids — catalog.product_view chưa có dòng "+
			"status=1, deleted=0: chạy scripts/rebuild-product-view.sh (spec §11.1) rồi sinh lại file bằng "+
			"scripts/trafficgen-data.sh", kichBanDetail)
	case len(slugs) == 0:
		return Scenario{}, fmt.Errorf("kịch bản %q: file -data không có detail.slugs — sinh lại file bằng "+
			"scripts/trafficgen-data.sh", kichBanDetail)
	case len(seed) == 0:
		return Scenario{}, fmt.Errorf("kịch bản %q: file -data không có seed.detail (id seed %s…0201–…0208) — chạy "+
			"scripts/seed-sp1b.sql (spec §11.1) rồi sinh lại file bằng scripts/trafficgen-data.sh", kichBanDetail, tienToSeed)
	}
	slotID, slotSlug, slotSeed := 0, 0, 0
	for _, k := range chuKyDetail {
		switch k {
		case "get", "head", "gach-cuoi", "hoa", "bearer-thua":
			slotID++
		case "slug":
			slotSlug++
		case "seed":
			slotSeed++
		}
	}
	soChuKy := max((len(ids)+slotID-1)/slotID, (len(slugs)+slotSlug-1)/slotSlug, (len(seed)+slotSeed-1)/slotSeed)

	var vs []Variant
	iID, iSlug, iSeed := 0, 0, 0
	for range soChuKy {
		for _, k := range chuKyDetail {
			v := Variant{Name: k, Method: http.MethodGet, Auth: true}
			id, slug := ids[iID%len(ids)], slugs[iSlug%len(slugs)]
			switch k {
			case "get":
				v.Path = pathDetail + id
				iID++
			case "head":
				v.Method = http.MethodHead
				v.Path = pathDetail + id
				iID++
			case "gach-cuoi":
				v.Path = pathDetail + id + "/"
				iID++
			case "hoa":
				v.Path = pathDetail + strings.ToUpper(id)
				iID++
			case "bearer-thua":
				v.Path = pathDetail + id
				v.AuthDuoi = " thua"
				iID++
			case "slug":
				v.Path = pathDetail + url.PathEscape(slug)
				iSlug++
			case "seed":
				v.Path = pathDetail + seed[iSeed%len(seed)]
				iSeed++
			case "slug-hoa":
				v.Path = pathDetail + url.PathEscape(strings.ToUpper(slug))
			case "khong-token":
				v.Path = pathDetail + id
				v.Auth = false
			case "rac":
				v.Path = pathDetail + idRac
			case "pct00":
				v.Path = pathDetail + "%00"
			case "ff":
				v.Path = pathDetail + "%FF"
				v.Auth = false
			}
			vs = append(vs, v)
		}
	}
	return Scenario{Name: kichBanDetail, Variants: vs}, nil
}
