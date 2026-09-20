// Package main (test/shadow/trafficgen) sinh traffic bắn qua shadowproxy để
// so NestJS với Go trên cùng request thật (spec §10.2, runbook §10.3). Chỉ
// dùng thư viện chuẩn — không phụ thuộc bất kỳ package nào khác trong repo,
// kể cả internal/platform/clock, vì đây là công cụ vận hành đứng NGOÀI cả
// hai backend, không phải một phần của chương trình api/shadowproxy.
package main

import (
	"fmt"
	"net/http"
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
}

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
// -route. Kịch bản đọc id nằm ở kichBanTheoIDs; timKichBan tra cả hai.
var catalog = map[string]Scenario{
	"categories-tree": categoriesTreeScenario,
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
// dữ liệu; kịch bản theo id (kichBanTheoIDs) dựng từ d.
func timKichBan(ten string, d *DuLieu) (Scenario, error) {
	if sc, ok := catalog[ten]; ok {
		return sc, nil
	}
	kb, ok := kichBanTheoIDs[ten]
	if !ok {
		return Scenario{}, fmt.Errorf("không có kịch bản %q trong catalog (xem scenarios_catalog.go)", ten)
	}
	if d == nil {
		return Scenario{}, fmt.Errorf("kịch bản %q đọc id từ file -data: sinh bằng scripts/trafficgen-data.sh rồi truyền -data <file>", ten)
	}
	return dungKichBanTheoID(ten, kb, d)
}

// dungKichBanTheoID dựng đủ số chu kỳ để mọi id thật và mọi id seed đều có
// mặt trong Variants ít nhất một lần; id thật xoay vòng qua mọi slot dùng id
// thật, id seed xoay vòng qua các slot "seed". Schedule chỉ bắn Variants[i %
// len] với i < -n, nên mọi id chỉ thực sự được GỬI khi -n ≥ len(Variants)
// (vd 300 product id ⇒ 19 chu kỳ = 380 biến thể: -n 300 chỉ gửi 240 id thật
// đầu). Id seed nằm ở các chu kỳ đầu nên luôn được gửi khi -n ≥ 20·ceil(số
// seed/slot seed).
func dungKichBanTheoID(ten string, kb kichBanTheoID, d *DuLieu) (Scenario, error) {
	thuc, seed := kb.nhom(d.NhomID), kb.nhom(d.Seed)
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
