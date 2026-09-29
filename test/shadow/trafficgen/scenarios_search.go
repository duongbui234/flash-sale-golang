package main

import (
	"fmt"
	"net/http"
	"strings"
)

// Kịch bản của hai route search lát 1d.1 (spec SP1 §13.A, §13.A2; KS1d Hd §5).
// Cả hai route công khai: không login, subject của RateLimit và TokenBucket
// là IP. Bộ lập lịch mô phỏng TokenBucket (suggest, popular) song song với
// RateLimit (scheduler.go), nên không request nào bị 429. Nhịp đề xuất:
// -ips 20, -rps 3 cho search-suggest và -rps 2 cho search-popular, tức ≤ 0,15
// request/s mỗi IP, dưới mọi rate.
//
// Query viết sẵn dạng percent-encode (chỉ byte ASCII): đó là request-line mà
// NestJS và Go thấy, và giữ nguyên các ký tự Unicode lạ (NBSP, BOM, U+2028…)
// mà mắt không đọc được. Không query nào làm ES lỗi (S36, S48): q qua được
// DTO thì dài ≤ 50 ký tự, còn q trượt DTO thì dừng ở 400, không tới ES.
const (
	kichBanSuggest = "search-suggest"
	kichBanPopular = "search-popular"
	pathSuggest    = "/api/v1/search/suggest"
	pathPopular    = "/api/v1/search/popular"
)

// headerBearerRac: route công khai bỏ qua token rác (subject vẫn là IP).
func headerBearerRac() http.Header {
	return http.Header{"Authorization": []string{"Bearer rac"}}
}

// chuKySuggest: một chu kỳ 20 slot của search-suggest (spec §13.A
// "trafficgen"). Status và products ghi theo NestJS trên dev ngày 2026-09-29
// (ES chỉ đọc, `suggestions` luôn [] vì search_log rỗng):
//   - co-kq (5 slot)    : q có sản phẩm, lần lượt qCoKetQua ⇒ 200, products
//     khác rỗng.
//   - tien-to (2 slot)  : tiền tố tên sản phẩm thật của -data (search.prefixes)
//     ⇒ 200, products khác rỗng.
//   - gach-cuoi, bearer-rac: "/" cuối, Bearer rác, q lấy từ qCoKetQua ⇒ 200,
//     products khác rỗng.
//   - head              : HEAD, q lấy từ qCoKetQua ⇒ 200, thân rỗng.
//   - rong (3 slot)     : lần lượt qRong ⇒ 200, products rỗng.
//   - loi-400 (6 slot)  : lần lượt qLoi400 ⇒ 400 (whitelist, Matches,
//     MaxLength hay MinLength).
//   - ff                : "%FF" ở path ⇒ 400 "Failed to decode param", trước
//     mọi guard (không tiêu token). Path 5 segment không khớp rule shadow của
//     suggest (4 segment) nên proxy chỉ gửi NestJS.
//
// Mỗi chu kỳ: 13 slot 2xx (65 %), 9 slot có products khác rỗng (45 %), 7
// slot 400. Với -ips 20 người dùng ảo k luôn nhận slot k.
var chuKySuggest = []string{
	"co-kq", "loi-400", "rong", "tien-to", "head",
	"co-kq", "loi-400", "gach-cuoi", "rong", "loi-400",
	"co-kq", "bearer-rac", "loi-400", "tien-to", "rong",
	"co-kq", "loi-400", "ff", "co-kq", "loi-400",
}

// qCoKetQua: query có sản phẩm trên dev (ES chỉ đọc 2026-09-29: so 3 860 hit,
// el 3 705, se 6, bronze 3 208, "soft bronze" 120, sản 5, "đủ biến" 1).
var qCoKetQua = []string{
	"q=so", "q=el", "q=se", // tiền tố 2 ký tự
	"q=bronze", "q=soft+bronze", // từ trọn vẹn; "+" là khoảng trắng như URLSearchParams của FE
	"q=Bronze",                       // viết hoa: ES và key cache (ToLowerJS) đều hạ chữ
	"q=s%E1%BA%A3n",                  // "sản"
	"q=%C4%91%E1%BB%A7+bi%E1%BA%BFn", // "đủ biến"
	"prototype=1&q=so",               // key "prototype" bị bỏ im lặng
	"&q=el&",                         // "&" thừa hai đầu
}

// qRong: q hợp lệ mà ES không có sản phẩm nào ⇒ 200, products rỗng. Phần lớn
// là ca Unicode mà V8 và Go lệch nhau nếu không dùng bảng sinh từ V8 (S37):
// khoảng trắng của JS và chữ ngoài Unicode 15.
var qRong = []string{
	"q=zzqxv",
	"q=%20%20",                   // hai dấu cách
	"q=a%C2%A0b",                 // NBSP
	"q=%CE%A3%CE%91%CE%A3",       // "ΣΑΣ": key cache σας (sigma cuối)
	"q=a%F0%90%B5%90",            // a + Garay U+10D50 (Unicode 16)
	"q=%F0%B2%8E%B0%F0%B2%8E%B1", // CJK Ext J U+323B0 U+323B1 (Unicode 17)
	"q=%E2%80%A8ab",              // U+2028 + ab
	"q=%E3%80%80ab",              // U+3000 + ab
	"q=%EF%BB%BFab",              // BOM + ab
	"q=%0Bab",                    // \v + ab
	"q=%09%0A",                   // tab + LF
	"q=" + strings.Repeat("%F0%9D%90%80", 26), // 26 × 𝐀: 52 đơn vị UTF-16, isLength đếm 26
}

// qLoi400: query làm DTO suggest trả 400; msg[0] ghi cuối dòng (spec §13.A,
// ma trận KS1d Sg §2). Sáu ca đầu là danh sách trafficgen của spec, phần sau
// là các dòng còn lại của ma trận.
var qLoi400 = []string{
	"",                             // vắng q: Matches
	"q=a",                          // MinLength
	"q=" + strings.Repeat("a", 51), // MaxLength
	"q=a&q=b",                      // mảng: Matches
	"x=1",                          // property x should not exist
	"q=so;x",                       // ";" thuộc giá trị: Matches
	"q=",                           // Matches
	"q=ab&q=",                      // Matches
	"q=a%2Bb",                      // "a+b": Matches
	"q=!",                          // Matches
	"q=a%00b",                      // NUL: Matches
	"q=%FFab",                      // %FF trong query: Matches
	"q=%ZZab",                      // escape hỏng: Matches
	"q=ab%EF%B8%8F",                // ab + U+FE0F: Matches
	"q=die%CC%82%CC%A3n",           // "diện" dạng NFD (dấu tổ hợp \p{M}): Matches
	"q=%E1%A0%8Eab",                // U+180E + ab: Matches
	"q=%E2%80%8Bab",                // U+200B + ab: Matches
	"q=%C4%91",                     // "đ": MinLength
	"q=%F0%9D%90%80",               // một 𝐀: MinLength
	"q=" + strings.Repeat("%F0%9D%90%80", 51), // 51 × 𝐀: MaxLength
	"q=" + strings.Repeat("a", 50) + "!",      // Matches đứng trước MaxLength
	"q=ab&limit=5",                            // property limit should not exist
	"limit=5",                                 // property limit should not exist
	"q%5B%5D=ab",                              // property q[] should not exist
	"Q=ab",                                    // property Q should not exist
}

// dungKichBanSuggest dựng đủ số chu kỳ để mọi giá trị của qCoKetQua, qRong,
// qLoi400 và mọi tiền tố của -data đều có mặt ít nhất một lần (xem ghi chú về
// -n ở dungKichBanTheoID). Mỗi kiểu slot có bộ đếm riêng; head, gach-cuoi và
// bearer-rac xoay qCoKetQua bằng bộ đếm của chính chúng.
//
// Từ chối khi -data không có search.prefixes: catalog.product_view chưa
// rebuild thì không có tên sản phẩm thật nào để lấy tiền tố.
func dungKichBanSuggest(d *DuLieu) (Scenario, error) {
	tienTo := d.Search.Prefixes
	if len(tienTo) == 0 {
		return Scenario{}, fmt.Errorf("kịch bản %q: file -data không có search.prefixes (tiền tố tên sản phẩm thật) — "+
			"catalog.product_view chưa có dòng status=1, deleted=0: chạy scripts/rebuild-product-view.sh (spec §11.1) "+
			"rồi sinh lại file bằng scripts/trafficgen-data.sh", kichBanSuggest)
	}
	slot := map[string]int{}
	for _, k := range chuKySuggest {
		slot[k]++
	}
	chuKyCan := func(soLan int, k string) int { return (soLan + slot[k] - 1) / slot[k] }
	soChuKy := max(chuKyCan(len(qCoKetQua), "co-kq"), chuKyCan(len(qRong), "rong"),
		chuKyCan(len(qLoi400), "loi-400"), chuKyCan(len(tienTo), "tien-to"))

	dem := map[string]int{}
	var vs []Variant
	for range soChuKy {
		for _, k := range chuKySuggest {
			o := dem[k]
			dem[k]++
			v := Variant{Name: k, Method: http.MethodGet, Path: pathSuggest, DocSanPham: true}
			switch k {
			case "co-kq":
				v.Query = qCoKetQua[o%len(qCoKetQua)]
			case "tien-to":
				v.Query = "q=" + tienTo[o%len(tienTo)]
			case "rong":
				v.Query = qRong[o%len(qRong)]
			case "loi-400":
				v.Query = qLoi400[o%len(qLoi400)]
			case "head":
				v.Method, v.DocSanPham = http.MethodHead, false
				v.Query = qCoKetQua[o%len(qCoKetQua)]
			case "gach-cuoi":
				v.Path, v.Query = pathSuggest+"/", qCoKetQua[o%len(qCoKetQua)]
			case "bearer-rac":
				v.Query, v.Header = qCoKetQua[o%len(qCoKetQua)], headerBearerRac()
			case "ff":
				v.Path, v.Query, v.DocSanPham = pathSuggest+"/%FF", "q=so", false
			}
			vs = append(vs, v)
		}
	}
	return Scenario{Name: kichBanSuggest, Variants: vs}, nil
}

// chuKyPopular: một chu kỳ 10 slot của search-popular (spec §13.A2
// "trafficgen"): thường × 5, HEAD, "/" cuối, query lạ, Bearer rác, "%FF" ở
// path. Route không có DTO nên mọi query mà HTTP parser nhận đều ra 200 cùng
// thân; trên dev thân luôn {"items":[]} (search_log rỗng), nên kịch bản không
// đọc thân (spec §13.A2 miễn ngưỡng items). Mỗi chu kỳ 9 slot 200, một 400;
// "%FF" (5 segment) không khớp rule shadow nên proxy chỉ gửi NestJS.
var chuKyPopular = []string{
	"thuong", "head", "thuong", "gach-cuoi", "thuong",
	"query-la", "thuong", "bearer-rac", "thuong", "ff",
}

// queryLaPopular: query lạ lần lượt, đều đã probe trên NestJS thật (KS1d Hd
// P07, P08; Pp §2): 200, cùng thân với request không query. Không có byte ≥
// 0x80 thô (ID-010), không dài quá 16 KiB (ID-016).
var queryLaPopular = []string{
	"x=1",
	"q=ao&q=bo&a[b]=1;c=2",
	"limit=5&window=1d&foo=bar&__proto__=x&q=",
	"%FF=1&a[b]=c",
}

// kichBanPopularScenario: search-popular, len(queryLaPopular) chu kỳ để mọi
// query lạ có mặt một lần. Kịch bản tĩnh: không cần -data.
var kichBanPopularScenario = dungKichBanPopular()

func dungKichBanPopular() Scenario {
	dem := map[string]int{}
	var vs []Variant
	for range len(queryLaPopular) {
		for _, k := range chuKyPopular {
			o := dem[k]
			dem[k]++
			v := Variant{Name: k, Method: http.MethodGet, Path: pathPopular}
			switch k {
			case "head":
				v.Method = http.MethodHead
			case "gach-cuoi":
				v.Path = pathPopular + "/"
			case "query-la":
				v.Query = queryLaPopular[o%len(queryLaPopular)]
			case "bearer-rac":
				v.Header = headerBearerRac()
			case "ff":
				v.Path = pathPopular + "/%FF"
			}
			vs = append(vs, v)
		}
	}
	return Scenario{Name: kichBanPopular, Variants: vs}
}
