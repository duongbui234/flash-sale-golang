package main

import (
	"fmt"
	"net/http"
	"strings"
)

// kichBanListing: kịch bản của GET /api/v1/products (spec SP1 §12.B) — route
// danh sách thứ hai và route JWT thứ hai. Mọi biến thể trừ nhóm "khong-token"
// mang access token của người dùng ảo (auth.go); mọi biến thể GET đọc thân
// response; năm biến thể nối trang bằng nextCursor thật (spec §12.5, trang.go).
const (
	kichBanListing = "products-list"
	pathListing    = "/api/v1/products"
	// rpsToiDaListing: trần -rps của kịch bản (spec §12.B). Mỗi request nặng
	// làm NestJS kéo cả ~50 000 dòng về Node (~300 ms, KS1c mảng listing §5);
	// đo tải nhiều hơn thì dùng -chi-nang (trần riêng 10 rps, main.go).
	rpsToiDaListing = 5
	// idKhongCo: UUID hợp lệ không phải id sản phẩm nào: subselect keyset ra
	// NULL ⇒ 200 {items: [], nextCursor: null}.
	idKhongCo = "00000000-0000-7000-8000-000000000000"
)

// sortListing: bốn giá trị sort (list-products.dto.ts), theo thứ tự enum.
var sortListing = []string{"recent", "popular", "price_asc", "price_desc"}

// sortNang: ba sort mà Prisma cắt trong bộ nhớ khi có cursor (KS1c mảng
// listing §2): câu có cursor không LIMIT, cả tập đã lọc về Node. Trên tập
// KHÔNG lọc shop đó là request NẶNG (spec §12.B).
var sortNang = []string{"popular", "price_asc", "price_desc"}

// limitListing: bốn mức limit của ma trận cặp; "" là mặc định 20 (không gửi).
var limitListing = []string{"1", "5", "", "100"}

// locCap: bốn loại lọc của ma trận cặp. "shop-seed" là shop …0104: dòng hiện,
// dòng bị lọc, giá NULL, rating khác NULL (spec §12.1, §12.B).
var locCap = []string{"khong-loc", "shop-seed", "shop", "category"}

// chuKyListing: một chu kỳ 20 slot của products-list. Với -ips 20 người dùng
// ảo k luôn nhận slot k (như products-reviews), nên mỗi biến thể nối trang là
// một chuỗi của cùng một người trên cùng một khoá. 48 mẫu biến thể, chọn theo
// cặp chứ không nhân đủ mọi tổ hợp (spec §12.B):
//   - trang1 (16 mẫu, 5 slot): ma trận cặp (loc, sort, limit) của capTrang1.
//   - noi-*  (5 mẫu, 5 slot)  : nối trang, xem noiListing.
//   - loc    (9 mẫu, 3 slot)  : lọc lẻ, xem locListing.
//   - head   (1)              : HEAD có token ⇒ 200, thân rỗng.
//   - cursor-bien (6 mẫu, 1)  : cursor tự dựng trên shop seed, xem
//     dungCursorBien.
//   - loi-400 (4 mẫu, 1)      : xem loi400Listing.
//   - khong-token (2 mẫu, 1)  : không token, hoặc token hỏng, KÈM query sai
//     ⇒ 401: guard chạy trước pipe. Slot duy nhất không cần login.
//   - nang (3 mẫu, 1)         : request nặng, xem bienTheNang. 1/20 = 5 %.
//   - gach-cuoi (1)           : "/" cuối ⇒ 200.
//   - cursor-id-rac (1)       : cursor có id "khong-phai-uuid" ⇒ 500 (22P02),
//     để phiên shadow so được đường 500; giữ đúng 1/20 như các route trước.
//
// Mỗi chu kỳ 17 slot 2xx, một 400, một 401, một 500.
var chuKyListing = []string{
	"trang1", "noi-recent", "loc", "head", "trang1",
	"noi-popular-shop", "cursor-bien", "loi-400", "trang1", "noi-price-asc-seed",
	"loc", "khong-token", "trang1", "noi-price-desc-shop", "nang",
	"gach-cuoi", "trang1", "noi-recent-category", "loc", "cursor-id-rac",
}

// capTrang1: 16 bộ (loc, sort, limit) của trang1, dựng bằng hình vuông
// Latin: bộ thứ 4·l + m có loc l, limit m, sort (l + m) mod 4. Mỗi cặp (loc,
// sort), (loc, limit), (sort, limit) xuất hiện đúng một lần.
func capTrang1() [][3]string {
	var out [][3]string
	for l := range locCap {
		for m := range limitListing {
			out = append(out, [3]string{locCap[l], sortListing[(l+m)%len(sortListing)], limitListing[m]})
		}
	}
	return out
}

// loi400Listing: ca 400 lần lượt; msg[0] của NestJS ở cuối dòng (KS1c mảng
// listing §1).
var loi400Listing = []string{
	"limit=0",        // Số records tối thiểu là 1
	"sort=x",         // sort must be one of the following values: recent, popular, price_asc, price_desc
	"categoryId=abc", // categoryId phải là UUID hợp lệ
	"minPrice=0",     // minPrice must be a positive number
}

// noiQuery nối các đoạn "k=v" khác rỗng bằng "&".
func noiQuery(doan ...string) string {
	var giu []string
	for _, d := range doan {
		if d != "" {
			giu = append(giu, d)
		}
	}
	return strings.Join(giu, "&")
}

// mauQuery: một mẫu biến thể có query cố định.
type mauQuery struct{ ten, query string }

// noiListing: năm biến thể nối trang. Mỗi biến thể một (sort, lọc) và một
// limit KHÔNG có trong ma trận cặp (ma trận dùng 1, 5, 100, mặc định), nên khoá
// nối trang không trùng biến thể nào khác. popular/price_* chỉ nối trên tập
// lọc shop: nối trên tập không lọc là request nặng. Shop seed có 6 dòng hiện:
// limit 2 ⇒ 3 trang, trang cuối đầy mà nextCursor null.
func noiListing(d *DuLieu) []mauQuery {
	shops := d.Listing.Shops
	return []mauQuery{
		{"noi-recent", "limit=20"},
		{"noi-recent-category", noiQuery("categoryId="+d.Listing.Categories[0], "limit=3")},
		{"noi-popular-shop", noiQuery("shopId="+shops[0], "sort=popular", "limit=7")},
		{"noi-price-asc-seed", noiQuery("shopId="+d.Seed.Listing.Shops[0], "sort=price_asc", "limit=2")},
		{"noi-price-desc-shop", noiQuery("shopId="+shops[1%len(shops)], "sort=price_desc", "limit=6")},
	}
}

// locListing: chín biến thể lọc lẻ, lần lượt (spec §12.B; KS1c mảng listing
// §1). Kết quả ghi theo dữ liệu dev (0 dòng flash sale):
//   - isFlashSale= : Boolean("") = false, VẪN lọc = false ⇒ có dòng.
//   - isFlashSale=false: Boolean("false") = true ⇒ lọc = true ⇒ [].
//   - khoang-gia   : maxPrice cũng so min_price ⇒ có dòng.
//   - minPrice=Infinity ⇒ []; maxPrice=1e400 là Infinity ⇒ mọi giá khác NULL;
//     minPrice=1e21 bind "1000000000000000000000" ⇒ [].
//   - shop-seed-hoa: UUID viết HOA qua IsUUID('all'), Postgres so uuid ⇒ như
//     chữ thường.
//   - category-nil, category-max: UUID nil và max hợp lệ với IsUUID('all') ⇒ [].
func locListing(d *DuLieu) []mauQuery {
	return []mauQuery{
		{"loc:isFlashSale=", "isFlashSale="},
		{"loc:isFlashSale=false", "isFlashSale=false"},
		{"loc:khoang-gia", "minPrice=100000&maxPrice=500000"},
		{"loc:minPrice=Infinity", "minPrice=Infinity"},
		{"loc:maxPrice=1e400", "maxPrice=1e400"},
		{"loc:minPrice=1e21", "minPrice=1e21"},
		{"loc:shop-seed-hoa", "shopId=" + strings.ToUpper(d.Seed.Listing.Shops[0])},
		{"loc:category-nil", "categoryId=00000000-0000-0000-0000-000000000000"},
		{"loc:category-max", "categoryId=FFFFFFFF-FFFF-FFFF-FFFF-FFFFFFFFFFFF"},
	}
}

// dungCursorBien: giá trị lần lượt của slot cursor-bien, mọi mẫu lọc shop
// seed (tập nhỏ, không bao giờ nặng). Mỗi id của seed.listing.cursors (dòng
// hiện và dòng bị lọc …0201, …0202, …0208) được dùng đúng một lần, xoay qua bốn
// mẫu: recent (keyset trong DB; dòng bị lọc ⇒ nuốt một dòng), popular
// (findIndex trong bộ nhớ; dòng bị lọc ⇒ []), price_asc với id viết HOA và
// price_desc với "{uuid}" (so chuỗi === ⇒ []). Thêm hai mẫu không cần id:
// id không tồn tại ⇒ [], cursor rác ⇒ trang 1.
func dungCursorBien(d *DuLieu) []mauQuery {
	seed := "shopId=" + d.Seed.Listing.Shops[0]
	var out []mauQuery
	for i, id := range d.Seed.Listing.Cursors {
		switch i % 4 {
		case 0:
			out = append(out, mauQuery{"cursor-bien:recent", noiQuery(seed, "cursor="+cursorTuDung(id))})
		case 1:
			out = append(out, mauQuery{"cursor-bien:popular", noiQuery(seed, "sort=popular", "cursor="+cursorTuDung(id))})
		case 2:
			out = append(out, mauQuery{"cursor-bien:price_asc-hoa",
				noiQuery(seed, "sort=price_asc", "cursor="+cursorTuDung(strings.ToUpper(id)))})
		case 3:
			out = append(out, mauQuery{"cursor-bien:price_desc-ngoac",
				noiQuery(seed, "sort=price_desc", "cursor="+cursorTuDung("{"+id+"}"))})
		}
	}
	return append(out,
		mauQuery{"cursor-bien:khong-co", noiQuery(seed, "sort=recent", "cursor="+cursorTuDung(idKhongCo))},
		mauQuery{"cursor-bien:rac", noiQuery(seed, "sort=popular", "cursor="+cursorRac)})
}

// bienTheNang: request nặng thứ o — popular/price_* lần lượt, cursor tự dựng
// từ id thật của một dòng view còn sống (detail.ids), KHÔNG lọc gì: NestJS
// đọc cả tập về Node rồi findIndex; Go chạy CTE MATERIALIZED trên cả tập
// (spec §12.B, S27). cursor chỉ dùng id, nên cursor tự dựng nặng y như
// nextCursor thật.
func bienTheNang(ids []string, o int) Variant {
	s := sortNang[o%len(sortNang)]
	id := ids[(o/len(sortNang))%len(ids)]
	return Variant{Name: "nang:" + s, Method: http.MethodGet, Path: pathListing,
		Query: noiQuery("sort="+s, "cursor="+cursorTuDung(id)), Auth: true, DocThan: true}
}

// dungKichBanListing dựng đủ số chu kỳ để mọi mẫu, mọi giá trị cursor-bien
// và mọi bộ của ma trận cặp có mặt ít nhất một lần (xem ghi chú về -n ở
// dungKichBanTheoID). Mỗi kiểu có bộ đếm riêng. Scenario.ChiNang (cờ
// -chi-nang) gồm 3 × len(detail.ids) request nặng: mỗi id với cả ba sort.
//
// Từ chối khi thiếu nhóm nào: view chưa rebuild thì mọi trang rỗng hoặc chỉ
// có dòng seed; seed chưa nạp thì không có shop seed để nối trang tới trang
// cuối và không có cursor biên.
func dungKichBanListing(d *DuLieu) (Scenario, error) {
	switch {
	case len(d.Listing.Categories) == 0 || len(d.Listing.Shops) == 0 || len(d.Detail.IDs) == 0:
		return Scenario{}, fmt.Errorf("kịch bản %q: file -data thiếu listing.categories, listing.shops hoặc detail.ids — "+
			"catalog.product_view chưa có dòng status=1, deleted=0: chạy scripts/rebuild-product-view.sh (spec §11.1) "+
			"rồi sinh lại file bằng scripts/trafficgen-data.sh", kichBanListing)
	case len(d.Seed.Listing.Shops) == 0 || len(d.Seed.Listing.Cursors) == 0:
		return Scenario{}, fmt.Errorf("kịch bản %q: file -data không có seed.listing (shop seed %s…0104 và id seed "+
			"của nó) — chạy scripts/seed-sp1b.sql rồi scripts/rebuild-product-view.sh (spec §11.1, §12.1) và sinh "+
			"lại file bằng scripts/trafficgen-data.sh", kichBanListing, tienToSeed)
	}
	trang1, noi, locLe, cursorBien := capTrang1(), noiListing(d), locListing(d), dungCursorBien(d)
	// gia: số giá trị lần lượt của từng kiểu; "khong-token" có hai mẫu.
	gia := map[string]int{
		"trang1": len(trang1), "loc": len(locLe), "cursor-bien": len(cursorBien), "loi-400": len(loi400Listing),
		"khong-token": 2, "nang": len(sortNang),
	}
	slot := map[string]int{}
	for _, k := range chuKyListing {
		slot[k]++
	}
	soChuKy := 1
	for k, n := range gia {
		soChuKy = max(soChuKy, (n+slot[k]-1)/slot[k])
	}

	chiSoNoi := map[string]int{}
	for i, m := range noi {
		chiSoNoi[m.ten] = i
	}
	dem := map[string]int{}
	var vs []Variant
	for range soChuKy {
		for _, k := range chuKyListing {
			o := dem[k]
			dem[k]++
			v := Variant{Name: k, Method: http.MethodGet, Path: pathListing, Auth: true, DocThan: true}
			switch k {
			case "trang1":
				bo := trang1[o%len(trang1)]
				lim := bo[2]
				if lim == "" {
					lim = "20"
				}
				v.Name = "trang1:" + bo[0] + ":" + bo[1] + ":" + lim
				loc := ""
				switch bo[0] {
				case "shop-seed":
					loc = "shopId=" + d.Seed.Listing.Shops[0]
				case "shop":
					loc = "shopId=" + d.Listing.Shops[o%len(d.Listing.Shops)]
				case "category":
					loc = "categoryId=" + d.Listing.Categories[o%len(d.Listing.Categories)]
				}
				limit := ""
				if bo[2] != "" {
					limit = "limit=" + bo[2]
				}
				v.Query = noiQuery(loc, "sort="+bo[1], limit)
			case "noi-recent", "noi-recent-category", "noi-popular-shop", "noi-price-asc-seed", "noi-price-desc-shop":
				v.Query, v.NoiTrang = noi[chiSoNoi[k]].query, true
			case "loc":
				m := locLe[o%len(locLe)]
				v.Name, v.Query = m.ten, m.query
			case "head":
				v.Method, v.DocThan = http.MethodHead, false
			case "cursor-bien":
				m := cursorBien[o%len(cursorBien)]
				v.Name, v.Query = m.ten, m.query
			case "loi-400":
				q := loi400Listing[o%len(loi400Listing)]
				v.Name, v.Query = "loi-400:"+q, q
			case "khong-token":
				v.Auth = false
				if o%2 == 0 {
					v.Name, v.Query = "khong-token:khong-co", "sort=x&limit=0"
				} else {
					v.Name, v.Query = "khong-token:hong", "categoryId=abc"
					v.Header = http.Header{"Authorization": []string{"Bearer abc.def.ghi"}}
				}
			case "nang":
				v = bienTheNang(d.Detail.IDs, o)
			case "gach-cuoi":
				v.Path, v.Query = pathListing+"/", "limit=5"
			case "cursor-id-rac":
				v.Query = "cursor=" + cursorTuDung(idRac)
			}
			vs = append(vs, v)
		}
	}
	chiNang := make([]Variant, 0, len(sortNang)*len(d.Detail.IDs))
	for o := range len(sortNang) * len(d.Detail.IDs) {
		chiNang = append(chiNang, bienTheNang(d.Detail.IDs, o))
	}
	return Scenario{Name: kichBanListing, Variants: vs, RPSToiDa: rpsToiDaListing, ChiNang: chiNang}, nil
}
