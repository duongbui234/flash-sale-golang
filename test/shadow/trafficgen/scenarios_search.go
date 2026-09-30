package main

import (
	"fmt"
	"net/http"
	"strings"
)

// Kịch bản của ba route search: suggest và popular (lát 1d.1; spec SP1 §13.A,
// §13.A2), search (lát 1d.2; spec §13.B); KS1d Hd §5. Cả ba route công khai:
// không login, subject của RateLimit và TokenBucket là IP. Bộ lập lịch mô
// phỏng TokenBucket (suggest, popular, search) song song với RateLimit
// (scheduler.go), nên không request nào bị 429. Nhịp đề xuất: -ips 20, -rps 3
// cho search-suggest, -rps 2 cho search-popular và search, tức ≤ 0,15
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

// kichBanSearch: kịch bản của GET /api/v1/search (spec SP1 §13.B
// "trafficgen"; KS1d Hd §5, bỏ nhóm "Lỗi ES ⇒ FTS"). Route danh sách có
// cursor: mọi biến thể GET đọc thân response — data.items và data.nextCursor
// trùng tên field với route danh sách, nên docTrang dùng lại nguyên —, năm
// biến thể nối trang bằng nextCursor thật (spec §12.5, trang.go).
//
// Không biến thể nào làm ES lỗi (S36, S48; NB-010): limit ≤ 100, giá < 2^63,
// cursor tự dựng không bao giờ giải ra mảng (rac là byte rác, eyJhIjoxfQ là
// {"a":1}); cursor đi vào search_after chỉ là nextCursor thật mà cùng người
// dùng ảo vừa nhận cho CÙNG query (boTrang). Mọi request tới được ES đều chạy
// nhánh ES ở cả hai phía, nên không có ngưỡng FTS (QĐ4).
const (
	kichBanSearch = "search"
	pathSearch    = "/api/v1/search"
)

// chuKySearch: một chu kỳ 20 slot của search. Với -ips 20 người dùng ảo k luôn
// nhận slot k, nên mỗi biến thể nối trang là một chuỗi của cùng một người
// trên cùng một khoá. Kết quả ghi theo NestJS trên dev (ES chỉ đọc; KS1d Sr §9):
//   - trang1 (2 slot)   : q là từ của -data (search.words), relevance ⇒ 200,
//     trang đầy.
//   - noi-* (5 slot)    : nối trang, xem noiSearch ⇒ 200, mọi trang đầy.
//   - sort (2 slot)     : q là từ của -data, lần lượt năm sort khác relevance
//     ⇒ 200, trang đầy.
//   - loc (2 slot)      : lọc lần lượt, xem locSearch ⇒ 200.
//   - bien-the (3 slot) : biến thể lần lượt, xem bienTheSearch ⇒ 200.
//   - head, gach-cuoi, bearer-rac: HEAD (thân rỗng), "/" cuối, Bearer rác; q
//     là từ của -data ⇒ 200.
//   - loi-400 (2 slot)  : lần lượt loi400Search ⇒ 400 validation (sau
//     TokenBucket, nên vẫn tiêu token).
//   - ff                : "%FF" ở path ⇒ 400 "Failed to decode param", trước
//     mọi guard (không tiêu token). Path 4 segment không khớp rule shadow 3
//     segment của search nên proxy chỉ gửi NestJS.
//
// Mỗi chu kỳ 17 slot 2xx, 3 slot 400; 16 slot đọc thân 2xx (trừ HEAD).
var chuKySearch = []string{
	"trang1", "noi-relevance", "loc", "head", "sort",
	"noi-price-asc", "bien-the", "loi-400", "trang1", "noi-newest",
	"gach-cuoi", "bien-the", "noi-rating", "loc", "bearer-rac",
	"sort", "noi-sold", "bien-the", "loi-400", "ff",
}

// noiSearch: năm chuỗi nối trang (spec §13.B), mỗi chuỗi một sort và một
// limit riêng; chuỗi thứ i dùng từ thứ i của -data (xoay vòng). Biến thể khác
// không gửi limit kèm một từ của -data, nên khoá nối trang (path + query gốc)
// không trùng biến thể nào khác. Mỗi từ là đầu tên của hàng nghìn sản phẩm
// hiện (dev: 1 744–1 944), nên 15 lượt của một chuỗi (-n 300) luôn gặp trang
// đầy: limit 13 × 15 = 195.
var noiSearch = []mauQuery{
	{"noi-relevance", "limit=7"},
	{"noi-price-asc", "sort=price_asc&limit=9"},
	{"noi-newest", "sort=newest&limit=11"},
	{"noi-rating", "sort=rating&limit=13"},
	{"noi-sold", "sort=sold&limit=5"},
}

// sortSearch: năm sort khác relevance (search-query.dto.ts), theo thứ tự enum.
var sortSearch = []string{"sold", "price_asc", "price_desc", "newest", "rating"}

// locSearch: lọc lần lượt (spec §13.B: category tổ tiên, shopId, min/max,
// rating=4), cộng các ca ép kiểu số và boolean của DTO (KS1d Sr §2,
// vmatrix). Số item ghi theo ES dev (KS1d Sr §9; seed §13.1: sáu dòng seed
// hiện ở shop …0104, ES ghi 0 cho giá NULL của …0204, …0207):
//   - category-to-tien: ES khớp categoryPath gồm cả tổ tiên ⇒ …0205 (1).
//   - shop-seed (6); khoang-gia (24); shop-seed-rating: …0205 4,5 (1).
//   - minPrice= : Number("") = 0, lọc gte 0 VẪN áp (6).
//   - maxPrice=120000: …0205 giá 120000,5 cắt về long nên vẫn khớp; maxPrice
//     so minPrice (NB-006, NB-009) (5).
//   - minPrice=1e3 ⇒ 1000 (4); maxPrice=0x10 ⇒ 16 (2); minPrice=%205 ⇒ 5 (4).
//   - isFlashSale=0: Boolean("0") = true, dev không có hàng flash sale (0;
//     NB-001).
func locSearch(d *DuLieu) []mauQuery {
	cat, shop := d.Seed.Search.Categories[0], d.Seed.Search.Shops[0]
	return []mauQuery{
		{"loc:category-to-tien", "q=seed&category=" + cat},
		{"loc:shop-seed", "q=seed&shopId=" + shop},
		{"loc:khoang-gia", "q=soap&minPrice=100000&maxPrice=500000"},
		{"loc:shop-seed-rating", "q=seed&shopId=" + shop + "&rating=4"},
		{"loc:minPrice=", "q=seed&minPrice="},
		{"loc:maxPrice=120000", "q=seed&maxPrice=120000"},
		{"loc:minPrice=1e3", "q=seed&minPrice=1e3"},
		{"loc:maxPrice=0x10", "q=seed&maxPrice=0x10"},
		{"loc:minPrice=%205", "q=seed&minPrice=%205"},
		{"loc:isFlashSale=0", "q=seed&isFlashSale=0"},
	}
}

// bienTheSearch: biến thể lần lượt (spec §13.B), cộng vài ca của golden và
// của ma trận DTO. Số item ghi theo ES dev (KS1d Sr §9):
//   - brnze&limit=2: gõ sai, fuzzy khớp bronze; dưới 3 item nên xét
//     didYouMean (NB-011).
//   - isFlashSale=false: Boolean("false") = true (0; NB-001); isFlashSale= ⇒
//     false, VẪN lọc (24).
//   - seed: sáu dòng seed, điểm khác 0 ở …0205, …0209 (6); sản phẩm (24).
//   - cursor=rac: base64url ra byte rác ⇒ không search_after, trang 1 (6;
//     NB-002).
//   - zero-hit (0); limit=100 (100); 1b (5); Seed 1b&limit=5: trang vừa đủ
//     vẫn có nextCursor (5).
//   - U+3000: khoảng trắng của JS ⇒ qua DTO, ES không có token nào (0, facet
//     rỗng).
//   - hai dấu cách mỗi đầu: q không trim, khoá cache riêng (24).
//   - cursor eyJhIjoxfQ = {"a":1}: không phải mảng ⇒ trang 1 (2; NB-002).
//   - __proto__ bị bỏ im lặng (24); limit=1e2 ⇒ 100 (100).
//   - đủ biến thể: 1 item, didYouMean "bike".
var bienTheSearch = []mauQuery{
	{"bien-the:brnze", "q=brnze&limit=2"},
	{"bien-the:isFlashSale=false", "q=soap&isFlashSale=false"},
	{"bien-the:isFlashSale=", "q=soap&isFlashSale="},
	{"bien-the:seed", "q=seed"},
	{"bien-the:san-pham", "q=s%E1%BA%A3n+ph%E1%BA%A9m"},
	{"bien-the:cursor-rac", "q=seed&cursor=rac"},
	{"bien-the:zero-hit", "q=zzzzqqq"},
	{"bien-the:limit=100", "q=table&limit=100"},
	{"bien-the:1b", "q=1b"},
	{"bien-the:vua-du", "q=Seed+1b&limit=5"},
	{"bien-the:u3000", "q=%E3%80%80"},
	{"bien-the:hai-dau-cach", "q=%20%20soap%20%20"},
	{"bien-the:cursor-object", "q=soap&limit=2&cursor=eyJhIjoxfQ"},
	{"bien-the:__proto__", "__proto__=x&q=soap"},
	{"bien-the:limit=1e2", "q=soap&limit=1e2"},
	{"bien-the:du-bien-the", "q=%C4%91%E1%BB%A7+bi%E1%BA%BFn+th%E1%BB%83"},
}

// loi400Search: ca 400 lần lượt; msg[0] của NestJS ở cuối dòng (spec §13.B
// "DTO"; KS1d Hd §1.4, Sr §2). Sáu ca đầu là danh sách trafficgen của spec.
var loi400Search = []string{
	"",                         // vắng q: Query contains unsupported characters
	"q=soap&q=table",           // q lặp: Query contains unsupported characters
	"q=soap&x=1",               // property x should not exist
	"q=soap&limit=abc",         // limit must not be less than 1
	"q=soap&sort=x",            // sort must be one of the following values: relevance, sold, price_asc, …
	"q[a]=soap",                // property q[a] should not exist
	"q=soap&minPrice=Infinity", // minPrice must be an integer number
	"q=soap&rating=",           // Number("") = 0: rating must not be less than 1
	"q=sa%CC%89n",              // "sản" dạng NFD (dấu tổ hợp \p{M}): Query contains unsupported characters (NB-024)
	"q=soap&limit=0",           // limit must not be less than 1
}

// dungKichBanSearch dựng đủ số chu kỳ để mọi từ của -data, mọi sort, mọi mẫu
// của locSearch, bienTheSearch và loi400Search đều có mặt ít nhất một lần
// (xem ghi chú về -n ở dungKichBanTheoID). Mỗi kiểu slot có bộ đếm riêng;
// trang1, sort, head, gach-cuoi và bearer-rac xoay các từ của -data bằng bộ
// đếm của chính chúng.
//
// Từ chối khi thiếu nhóm nào: view chưa rebuild thì không có từ nào để tìm;
// seed chưa nạp thì các lọc seed ra rỗng.
func dungKichBanSearch(d *DuLieu) (Scenario, error) {
	switch {
	case len(d.Search.Words) == 0:
		return Scenario{}, fmt.Errorf("kịch bản %q: file -data không có search.words (từ đầu tên sản phẩm thật) — "+
			"catalog.product_view chưa có dòng status=1, deleted=0: chạy scripts/rebuild-product-view.sh (spec §11.1) "+
			"rồi sinh lại file bằng scripts/trafficgen-data.sh", kichBanSearch)
	case len(d.Seed.Search.Categories) == 0 || len(d.Seed.Search.Shops) == 0:
		return Scenario{}, fmt.Errorf("kịch bản %q: file -data không có seed.search (category tổ tiên %s…0403 và shop "+
			"seed …0104) — chạy scripts/seed-sp1b.sql rồi scripts/rebuild-product-view.sh (spec §11.1) và sinh lại "+
			"file bằng scripts/trafficgen-data.sh", kichBanSearch, tienToSeed)
	}
	tu, loc := d.Search.Words, locSearch(d)
	gia := map[string]int{"trang1": len(tu), "sort": len(sortSearch), "loc": len(loc),
		"bien-the": len(bienTheSearch), "loi-400": len(loi400Search)}
	slot := map[string]int{}
	for _, k := range chuKySearch {
		slot[k]++
	}
	soChuKy := 1
	for k, n := range gia {
		soChuKy = max(soChuKy, (n+slot[k]-1)/slot[k])
	}

	dem := map[string]int{}
	var vs []Variant
	for range soChuKy {
		for _, k := range chuKySearch {
			o := dem[k]
			dem[k]++
			v := Variant{Name: k, Method: http.MethodGet, Path: pathSearch, Query: "q=" + tu[o%len(tu)], DocThan: true}
			switch k {
			case "noi-relevance", "noi-price-asc", "noi-newest", "noi-rating", "noi-sold":
				for i, m := range noiSearch {
					if m.ten == k {
						v.Query, v.NoiTrang = "q="+tu[i%len(tu)]+"&"+m.query, true
					}
				}
			case "sort":
				s := sortSearch[o%len(sortSearch)]
				v.Name, v.Query = "sort:"+s, v.Query+"&sort="+s
			case "loc":
				m := loc[o%len(loc)]
				v.Name, v.Query = m.ten, m.query
			case "bien-the":
				m := bienTheSearch[o%len(bienTheSearch)]
				v.Name, v.Query = m.ten, m.query
			case "head":
				v.Method, v.DocThan = http.MethodHead, false
			case "gach-cuoi":
				v.Path = pathSearch + "/"
			case "bearer-rac":
				v.Header = headerBearerRac()
			case "loi-400":
				q := loi400Search[o%len(loi400Search)]
				v.Name, v.Query = "loi-400:"+q, q
			case "ff":
				v.Path, v.Query, v.DocThan = pathSearch+"/%FF", "q=soap", false
			}
			vs = append(vs, v)
		}
	}
	return Scenario{Name: kichBanSearch, Variants: vs}, nil
}
