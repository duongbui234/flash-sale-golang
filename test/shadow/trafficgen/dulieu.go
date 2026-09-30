package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

// tienToSeed: mọi id của seed lát 1b.1 (scripts/seed-sp1b.sql, spec SP1
// §11.1) có dạng 5b1b0000-0000-7000-8000-<12 hex>.
const tienToSeed = "5b1b0000-0000-7000-8000-"

// mauUUID: id trong file -data phải là UUID chữ thường dạng chuẩn — dạng mà
// Postgres in ra. Biến thể "hoa" và "{uuid}" được trafficgen dựng TỪ dạng này.
var mauUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// NhomID: id theo nhóm đối tượng, mỗi nhóm phục vụ các route đọc nó.
type NhomID struct {
	Categories []string `json:"categories"` // breadcrumb, descendants
	Shops      []string `json:"shops"`      // shops/{id}
	Products   []string `json:"products"`   // products/{id}/images
}

// NhomDetail: id và slug của CÙNG một tập dòng catalog.product_view còn sống
// (status=1, deleted=0), cho route detail products/{idOrSlug} (spec SP1 §11.B).
// Lấy từ view chứ không từ catalog.products: detail tra view, sản phẩm chưa
// có dòng view thì luôn 404.
type NhomDetail struct {
	IDs   []string `json:"ids"`
	Slugs []string `json:"slugs"`
}

// NhomSeed: id seed biên. Detail là id seed của route detail (…0201–…0208),
// có ở catalog.product_view hoặc catalog.products.
type NhomSeed struct {
	NhomID
	Detail  []string        `json:"detail"`
	Reviews NhomSeedReviews `json:"reviews"`
	Listing NhomSeedListing `json:"listing"`
	Search  NhomSeedSearch  `json:"search"`
}

// NhomReviews: product THẬT (không thuộc seed) không có review nào, cho route
// reviews (spec SP1 §12.A): trang luôn rỗng, 200.
type NhomReviews struct {
	Products []string `json:"products"`
}

// NhomSeedReviews: id seed của route reviews (seed lát 1c, spec SP1 §12.1).
// Products: product seed có review hiện (PUBLISHED, chưa xoá), product NHIỀU
// review hiện nhất đứng đầu (…0209 rồi …0205). Cursors: id review seed dùng
// làm cursor biên — …7063 (HIDDEN), …7065 (REMOVED, đã xoá), …7066
// (PUBLISHED, đã xoá) của …0209, và …7101 (review của …0205, tức product khác).
type NhomSeedReviews struct {
	Products []string `json:"products"`
	Cursors  []string `json:"cursors"`
}

// NhomListing: id THẬT cho route listing GET /api/v1/products (spec SP1
// §12.B). Categories: category có sản phẩm hiện (status=1, deleted=0) trong
// catalog.product_view. Shops: vài shop có nhiều sản phẩm hiện nhất, nhiều
// nhất đứng đầu (kịch bản nối trang trên shop đầu và shop thứ hai).
type NhomListing struct {
	Categories []string `json:"categories"`
	Shops      []string `json:"shops"`
}

// NhomSeedListing: id seed của route listing. Shops: shop seed có sản phẩm
// hiện trong view (…0104). Cursors: MỌI id seed có dòng view thuộc các shop
// đó, kể cả dòng bị lọc (…0201 deleted=1, …0202 status=0, …0208 deleted=2),
// dùng làm cursor biên.
type NhomSeedListing struct {
	Shops   []string `json:"shops"`
	Cursors []string `json:"cursors"`
}

// NhomSearch: dữ liệu THẬT cho các kịch bản search (spec SP1 §13.1 "Dữ liệu
// cho trafficgen"). Prefixes: tiền tố 2–5 chữ (chữ thường ASCII) của từ đầu
// tên sản phẩm thật còn hiện trong catalog.product_view — từ vựng faker
// Handcrafted, Elegant, Soft… —, cho slot "tien-to" của search-suggest. Words:
// chính các từ đầu đó (chữ thường ASCII, không trùng), cho q của kịch bản
// search: trang 1, sort, nối trang, HEAD, "/" cuối, Bearer rác. Mỗi từ là đầu
// tên của hàng nghìn sản phẩm hiện, nên mọi trang của các biến thể đó đầy.
type NhomSearch struct {
	Prefixes []string `json:"prefixes"`
	Words    []string `json:"words"`
}

// NhomSeedSearch: id seed của kịch bản search (spec SP1 §13.1, §13.B
// "trafficgen"). Categories: category tổ tiên GỐC của dòng seed còn hiện trong
// catalog.product_view — phần tử đầu của category_path khi path dài hơn một
// (…0403, tổ tiên của …0406 mà …0205 thuộc): ES khớp categoryPath gồm cả tổ
// tiên, FTS thì không (NB-009). Shops: shop seed có dòng còn hiện (…0104).
type NhomSeedSearch struct {
	Categories []string `json:"categories"`
	Shops      []string `json:"shops"`
}

// mauTienTo: một phần tử của search.prefixes. Chỉ chữ thường ASCII và số, dài
// 2–5: qua được regex, MinLength(2) và MaxLength(50) của DTO suggest.
var mauTienTo = regexp.MustCompile(`^[a-z0-9]{2,5}$`)

// mauTu: một phần tử của search.words. Chỉ chữ thường ASCII và số, dài 2–50:
// qua được Matches và MaxLength(100) của DTO search, và đi nguyên byte trên
// request-line (byte ≥ 0x80 thô làm NestJS trả 400, ID-010).
var mauTu = regexp.MustCompile(`^[a-z0-9]{2,50}$`)

// DuLieu là nội dung file -data do scripts/trafficgen-data.sh sinh (spec SP1
// §11.1 "Dữ liệu cho trafficgen"): trafficgen không đọc DB. Nhóm ở cấp ngoài
// là id THẬT (không thuộc seed); Seed là id seed biên (tiền tố tienToSeed).
type DuLieu struct {
	NhomID
	Detail  NhomDetail  `json:"detail"`
	Reviews NhomReviews `json:"reviews"`
	Listing NhomListing `json:"listing"`
	Search  NhomSearch  `json:"search"`
	Seed    NhomSeed    `json:"seed"`
}

// DocFileDuLieu đọc file -data (xem DocDuLieu).
func DocFileDuLieu(path string) (*DuLieu, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("mở file -data: %w", err)
	}
	defer f.Close()
	d, err := DocDuLieu(f)
	if err != nil {
		return nil, fmt.Errorf("file -data %s: %w", path, err)
	}
	return d, nil
}

// DocDuLieu đọc JSON của file -data ở chế độ chặt: trường lạ là lỗi (script
// và trafficgen đã lệch nhau), mỗi id phải là UUID chữ thường, id thật không
// được mang tiền tố seed và id seed phải mang nó. Slug phải khác rỗng, không
// có dạng UUID (NestJS sẽ tra nó theo id) và có ít nhất một chữ thường (biến
// thể "slug-hoa" là bản viết HOA của nó, phải là một chuỗi khác). Tiền tố của
// search.prefixes phải khớp mauTienTo, từ của search.words khớp mauTu. Nhóm
// rỗng thì hợp lệ ở đây; kịch bản cần nhóm nào sẽ tự kiểm lúc dựng
// (timKichBan).
func DocDuLieu(r io.Reader) (*DuLieu, error) {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	var d DuLieu
	if err := dec.Decode(&d); err != nil {
		return nil, err
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, errors.New("còn dữ liệu sau object JSON")
	}
	for _, n := range []struct {
		ten  string
		ids  []string
		seed bool
	}{
		{"categories", d.Categories, false},
		{"shops", d.Shops, false},
		{"products", d.Products, false},
		{"seed.categories", d.Seed.Categories, true},
		{"seed.shops", d.Seed.Shops, true},
		{"seed.products", d.Seed.Products, true},
		{"detail.ids", d.Detail.IDs, false},
		{"seed.detail", d.Seed.Detail, true},
		{"reviews.products", d.Reviews.Products, false},
		{"seed.reviews.products", d.Seed.Reviews.Products, true},
		{"seed.reviews.cursors", d.Seed.Reviews.Cursors, true},
		{"listing.categories", d.Listing.Categories, false},
		{"listing.shops", d.Listing.Shops, false},
		{"seed.listing.shops", d.Seed.Listing.Shops, true},
		{"seed.listing.cursors", d.Seed.Listing.Cursors, true},
		{"seed.search.categories", d.Seed.Search.Categories, true},
		{"seed.search.shops", d.Seed.Search.Shops, true},
	} {
		for _, id := range n.ids {
			switch {
			case !mauUUID.MatchString(id):
				return nil, fmt.Errorf("%s: %q không phải UUID chữ thường", n.ten, id)
			case n.seed && !strings.HasPrefix(id, tienToSeed):
				return nil, fmt.Errorf("%s: %q thiếu tiền tố seed %s", n.ten, id, tienToSeed)
			case !n.seed && strings.HasPrefix(id, tienToSeed):
				return nil, fmt.Errorf("%s: %q là id seed, không thuộc nhóm id thật", n.ten, id)
			}
		}
	}
	for _, slug := range d.Detail.Slugs {
		switch {
		case slug == "":
			return nil, errors.New("detail.slugs: slug rỗng")
		case mauUUID.MatchString(strings.ToLower(slug)):
			return nil, fmt.Errorf("detail.slugs: %q có dạng UUID, NestJS sẽ tra theo id", slug)
		case strings.ToUpper(slug) == slug:
			return nil, fmt.Errorf("detail.slugs: %q không có chữ thường, bản viết HOA trùng chính nó", slug)
		}
	}
	for _, p := range d.Search.Prefixes {
		if !mauTienTo.MatchString(p) {
			return nil, fmt.Errorf("search.prefixes: %q không phải tiền tố 2–5 chữ thường ASCII", p)
		}
	}
	for _, w := range d.Search.Words {
		if !mauTu.MatchString(w) {
			return nil, fmt.Errorf("search.words: %q không phải từ 2–50 chữ thường ASCII", w)
		}
	}
	return &d, nil
}
