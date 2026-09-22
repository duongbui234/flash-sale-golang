package main

import (
	"fmt"
	"net/http"
	"strings"
)

// kichBanReviews: kịch bản của GET /api/v1/products/{productId}/reviews (spec
// SP1 §12.A). Route public (không login) và là route danh sách đầu tiên: mọi
// biến thể GET đọc thân response, năm biến thể nối trang bằng nextCursor thật
// (spec §12.5, trang.go).
const kichBanReviews = "products-reviews"

func pathReviews(seg string) string { return "/api/v1/products/" + seg + "/reviews" }

const (
	// idReviewKhongCo: UUID hợp lệ không phải id review nào (không mang tiền
	// tố seed): subselect keyset ra NULL ⇒ 200 {items: [], nextCursor: null}.
	idReviewKhongCo = "00000000-0000-7000-8000-000000000000"
	// cursorRac: decodeCursor của NestJS không đọc được (base64url ra byte
	// rác, JSON.parse ném lỗi) ⇒ bỏ cursor, trả trang 1, 200.
	cursorRac = "khong-phai-cursor"
)

// chuKyReviews: một chu kỳ 20 biến thể của products-reviews, phủ đủ 16 kiểu
// nên -n ≥ 20 là phủ đủ. Status là của NestJS khi seed lát 1c đã nạp (spec
// §12.1; KS1c mảng reviews §3–§4):
//   - trang1      : product có review, không query ⇒ 200 (recent, limit 20).
//   - sort        : sort=helpful|highest|lowest|recent lần lượt ⇒ 200.
//   - head        : HEAD ⇒ 200, thân rỗng (không đọc thân).
//   - noi-*       : 5 biến thể NỐI TRANG trên product nhiều review nhất
//     (…0209, 60 review hiện), mỗi biến thể một (sort, filter) và một limit
//     riêng để biên trang rơi ở chỗ khác nhau (queryNoiTrang) ⇒ 200.
//   - loc         : filter rating/hasMedia/hasReply lần lượt (locReviews) ⇒ 200.
//   - rong        : product THẬT không có review ⇒ 200, items rỗng.
//   - cursor-bien : cursor tự dựng trỏ review seed bị lọc (HIDDEN, REMOVED,
//     đã xoá) hoặc của product khác ⇒ 200, nuốt một dòng (KS-R8); trỏ id
//     không tồn tại ⇒ 200 rỗng; cursor rác ⇒ 200 trang 1.
//   - gach-cuoi   : "/" cuối ⇒ 200.
//   - hoa         : UUID viết HOA ⇒ 200 (ParseUUIDPipe không phân biệt hoa
//     thường, Postgres uuid_in nhận).
//   - loi-400     : một ca 400 lần lượt (loi400Reviews), kể cả lỗi query thắng
//     lỗi path.
//   - cursor-id-rac: cursor có id "khong-phai-uuid" ⇒ 500 (Postgres 22P02).
//     Ca DUY NHẤT ra 500, để phiên shadow so được đường 500 của route; mỗi
//     500 làm NestJS ghi một stack trace ⇒ giữ đúng 1/20, như id rác của các
//     route trước.
//   - ff          : segment "%FF" ⇒ 400 "Failed to decode param" (§11.4).
//
// Mỗi chu kỳ: 17 slot 2xx; tối đa 14 slot có items khi seed đã nạp (trừ head
// và 2 rong; cursor-bien trỏ id không tồn tại và vài filter trên …0205 cũng ra
// rỗng). Với -n 300 -ips 20, người dùng ảo k luôn nhận slot k của chu kỳ, nên
// mỗi biến thể nối trang là một chuỗi 15 lượt của cùng một người trên cùng một
// khoá.
var chuKyReviews = []string{
	"trang1", "noi-recent", "sort", "head", "noi-helpful",
	"loc", "sort", "noi-highest", "rong", "cursor-bien",
	"sort", "noi-lowest", "gach-cuoi", "hoa", "noi-loc",
	"loi-400", "cursor-id-rac", "rong", "loc", "ff",
}

// queryNoiTrang: query gốc (không có cursor) của 5 biến thể nối trang. Mỗi
// biến thể có (sort, filter) riêng, nên khoá nối trang (path + query gốc)
// không trùng biến thể nào khác. Với 60 review hiện của …0209: limit 7 ⇒ 9
// trang, 9 ⇒ 7, 11 ⇒ 6, 13 ⇒ 5; rating=5 (24 review) limit 10 ⇒ 3 trang.
var queryNoiTrang = map[string]string{
	"noi-recent":  "limit=7",
	"noi-helpful": "sort=helpful&limit=9",
	"noi-highest": "sort=highest&limit=11",
	"noi-lowest":  "sort=lowest&limit=13",
	"noi-loc":     "rating=5&limit=10",
}

// sortReviews: bốn giá trị sort (review-filter.dto.ts), lần lượt.
var sortReviews = []string{"helpful", "highest", "lowest", "recent"}

// locReviews: filter lần lượt. hasMedia=false là Boolean("false") = true ⇒
// VẪN lọc; hasMedia= và hasReply= ra false ⇒ không lọc (spec §12.A).
var locReviews = []string{
	"rating=5", "hasMedia=true", "hasReply=true", "hasMedia=false", "hasMedia=", "hasReply=",
	"rating=1&sort=helpful", "hasMedia=true&hasReply=true&sort=lowest",
}

// loi400Reviews: ca 400 lần lượt; seg rỗng là product có review. msg[0] của
// NestJS ghi ở cuối dòng (KS1c mảng reviews §4).
var loi400Reviews = []struct{ seg, query string }{
	{"", "limit=51"},          // limit must not be greater than 50
	{"", "sort=bad"},          // sort must be one of the following values: …
	{"", "rating=0"},          // rating must not be less than 1
	{"", "foo=1"},             // property foo should not exist
	{"", "cursor=a&cursor=b"}, // cursor must be a string
	{idRac, ""},               // Validation failed (uuid is expected)
	{idRac, "limit=abc"},      // lỗi query thắng lỗi path: limit must not be greater than 50
}

// dungKichBanReviews dựng đủ số chu kỳ để mọi product rỗng, mọi ca 400, mọi
// cursor biên, và mọi cặp (product có review, filter) cùng (product có
// review, sort) đều có mặt ít nhất một lần (xem ghi chú về -n ở
// dungKichBanTheoID). Mỗi kiểu có bộ đếm riêng; kiểu nào xoay hai danh sách
// thì xoay product chậm hơn giá trị, để mỗi product gặp đủ mọi giá trị.
//
// Từ chối khi thiếu nhóm nào: seed lát 1c chưa nạp thì mọi request là trang
// rỗng == trang rỗng, phiên shadow "đạt" mà không so được item, sort hay
// cursor nào.
func dungKichBanReviews(d *DuLieu) (Scenario, error) {
	sp, cursors, rong := d.Seed.Reviews.Products, d.Seed.Reviews.Cursors, d.Reviews.Products
	switch {
	case len(sp) == 0 || len(cursors) == 0:
		return Scenario{}, fmt.Errorf("kịch bản %q: file -data không có seed.reviews (product có review, id review "+
			"làm cursor biên) — chạy scripts/seed-sp1b.sql (spec §12.1) rồi sinh lại file bằng "+
			"scripts/trafficgen-data.sh", kichBanReviews)
	case len(rong) == 0:
		return Scenario{}, fmt.Errorf("kịch bản %q: file -data không có reviews.products (product thật không có "+
			"review) — sinh lại file bằng scripts/trafficgen-data.sh", kichBanReviews)
	}
	cursorBien := make([]string, 0, len(cursors)+2)
	for _, id := range cursors {
		cursorBien = append(cursorBien, cursorTuDung(id))
	}
	cursorBien = append(cursorBien, cursorTuDung(idReviewKhongCo), cursorRac)

	slot := map[string]int{}
	for _, k := range chuKyReviews {
		slot[k]++
	}
	chuKyCan := func(soLan int, k string) int { return (soLan + slot[k] - 1) / slot[k] }
	soChuKy := max(chuKyCan(len(rong), "rong"), chuKyCan(len(locReviews)*len(sp), "loc"),
		chuKyCan(len(sortReviews)*len(sp), "sort"), chuKyCan(len(loi400Reviews), "loi-400"),
		chuKyCan(len(cursorBien), "cursor-bien"))

	dem := map[string]int{}
	var vs []Variant
	for range soChuKy {
		for _, k := range chuKyReviews {
			i := dem[k]
			dem[k]++
			v := Variant{Name: k, Method: http.MethodGet, DocThan: true}
			switch k {
			case "trang1":
				v.Path = pathReviews(sp[i%len(sp)])
			case "sort":
				v.Path = pathReviews(sp[i/len(sortReviews)%len(sp)])
				v.Query = "sort=" + sortReviews[i%len(sortReviews)]
			case "head":
				v.Method, v.DocThan = http.MethodHead, false
				v.Path = pathReviews(sp[i%len(sp)])
			case "noi-recent", "noi-helpful", "noi-highest", "noi-lowest", "noi-loc":
				v.Path, v.Query = pathReviews(sp[0]), queryNoiTrang[k]
				v.NoiTrang = true
			case "loc":
				v.Path = pathReviews(sp[i/len(locReviews)%len(sp)])
				v.Query = locReviews[i%len(locReviews)]
			case "rong":
				v.Path = pathReviews(rong[i%len(rong)])
			case "cursor-bien":
				v.Path = pathReviews(sp[0])
				v.Query = "sort=" + sortReviews[i%len(sortReviews)] + "&cursor=" + cursorBien[i%len(cursorBien)]
			case "gach-cuoi":
				v.Path = pathReviews(sp[i%len(sp)]) + "/"
			case "hoa":
				v.Path = pathReviews(strings.ToUpper(sp[i%len(sp)]))
			case "loi-400":
				ca := loi400Reviews[i%len(loi400Reviews)]
				seg := ca.seg
				if seg == "" {
					seg = sp[i%len(sp)]
				}
				v.Path, v.Query = pathReviews(seg), ca.query
			case "cursor-id-rac":
				v.Path, v.Query = pathReviews(sp[0]), "cursor="+cursorTuDung(idRac)
			case "ff":
				v.Path = pathReviews("%FF")
			}
			vs = append(vs, v)
		}
	}
	return Scenario{Name: kichBanReviews, Variants: vs}, nil
}
