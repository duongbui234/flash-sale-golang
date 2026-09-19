// Package main (test/shadow/trafficgen) sinh traffic bắn qua shadowproxy để
// so NestJS với Go trên cùng request thật (spec §10.2, runbook §10.3). Chỉ
// dùng thư viện chuẩn — không phụ thuộc bất kỳ package nào khác trong repo,
// kể cả internal/platform/clock, vì đây là công cụ vận hành đứng NGOÀI cả
// hai backend, không phải một phần của chương trình api/shadowproxy.
package main

import "net/http"

// Variant là một request cụ thể trong một kịch bản — dữ liệu THUẦN, không
// hành vi. Bộ lập lịch (scheduler.go) chỉ đọc Method/Path/Query/PathKey của
// Variant, không đọc gì khác, nên lát 1b thêm biến thể có id/login (ví dụ
// Path chứa UUID viết hoa, hoặc Header mang Authorization thật của một tài
// khoản seed — spec §11 "trafficgen có login") chỉ cần thêm giá trị Variant
// mới vào catalog bên dưới, KHÔNG cần đổi Schedule hay chữ ký của nó.
type Variant struct {
	Name   string // mô tả ngắn, dùng để test kiểm phủ đủ biến thể
	Method string
	Path   string      // đường dẫn đầy đủ dưới host; có/không dấu "/" cuối
	Query  string      // không có dấu "?"; rỗng nếu không có query
	Header http.Header // header bổ sung; nil nếu không có
}

// PathKey trả path dùng làm khoá rate limit: KHÔNG kèm query, và dấu "/"
// cuối tạo path khác — khớp key phía server (spec §7.3:
// `redis.Keys.RateLimit(subject, r.URL.EscapedPath())`, tương ứng
// `req.path` thô của Express, không đổi khi có query hay khi StripSlashes
// đổi RoutePath).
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

// catalog liệt kê mọi kịch bản có thể truyền qua -route. Lát 1a chỉ có
// categories-tree; lát sau thêm kịch bản khác (context khác, hoặc biến thể
// có login) bằng cách thêm một mục Scenario mới vào đây.
var catalog = map[string]Scenario{
	"categories-tree": categoriesTreeScenario,
}
