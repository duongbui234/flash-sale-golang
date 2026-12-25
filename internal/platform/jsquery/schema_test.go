package jsquery

import (
	"errors"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
)

// schemaReviews là ReviewFilterDto (backend/src/modules/review/dto/
// review-filter.dto.ts): field theo thứ tự khai báo; trong field, decorator
// viết DƯỚI báo trước (bỏ @Type, @IsOptional). Bản dùng thật đặt ở dto.go của
// catalog/review; bản này để kiểm jsquery trên corpus của Nest.
var schemaReviews = Schema{Fields: []Field{
	{Name: "rating", Conv: ConvNumber, Checks: []Check{
		Max(5, "rating must not be greater than 5"),
		Min(1, "rating must not be less than 1"),
		IsInt("rating must be an integer number"),
	}},
	{Name: "hasMedia", Conv: ConvToBoolean, Checks: []Check{IsBoolean("hasMedia must be a boolean value")}},
	{Name: "hasReply", Conv: ConvToBoolean, Checks: []Check{IsBoolean("hasReply must be a boolean value")}},
	{Name: "sort", Checks: []Check{IsEnum("sort must be one of the following values: recent, helpful, highest, lowest",
		"recent", "helpful", "highest", "lowest")}},
	{Name: "cursor", Checks: []Check{IsString("cursor must be a string")}},
	{Name: "limit", Conv: ConvNumber, Checks: []Check{
		Max(50, "limit must not be greater than 50"),
		Min(1, "limit must not be less than 1"),
		IsInt("limit must be an integer number"),
	}},
}}

// schemaProducts là ListProductsDto extends CursorPaginationDto
// (backend/src/modules/product/dto/list-products.dto.ts,
// shared/dto/cursor-pagination.dto.ts): field của lớp con trước, field kế
// thừa (cursor, limit) sau. Bản dùng thật là schemaBoLoc ở dto.go của
// catalog/product (lát 1c.2); bản này để kiểm jsquery trên corpus của Nest.
// Test của route (TestDocBoLoc_KhopCorpusNest) chạy bản thật trên cùng corpus,
// nên hai bản không lệch nhau được.
var schemaProducts = Schema{Fields: []Field{
	{Name: "categoryId", EmptyToUndefined: true, Checks: []Check{IsUUIDAll("categoryId phải là UUID hợp lệ")}},
	{Name: "shopId", EmptyToUndefined: true, Checks: []Check{IsUUIDAll("shopId phải là UUID hợp lệ")}},
	{Name: "isFlashSale", Conv: ConvToBoolean, Checks: []Check{IsBoolean("isFlashSale must be a boolean value")}},
	{Name: "minPrice", Conv: ConvNumber, Checks: []Check{IsPositive("minPrice must be a positive number")}},
	{Name: "maxPrice", Conv: ConvNumber, Checks: []Check{IsPositive("maxPrice must be a positive number")}},
	{Name: "sort", Checks: []Check{IsEnum("sort must be one of the following values: recent, popular, price_asc, price_desc",
		"recent", "popular", "price_asc", "price_desc")}},
	{Name: "cursor", Checks: []Check{IsString("Cursor phải là chuỗi")}},
	{Name: "limit", Conv: ConvNumber, Checks: []Check{
		Max(100, "Số records tối đa là 100"),
		Min(1, "Số records tối thiểu là 1"),
		IsInt("Số records phải là số nguyên"),
	}},
}}

// schemaSuggest là SearchSuggestDto (backend/src/modules/search/dto/
// search-suggest.dto.ts): một field `q` KHÔNG @IsOptional (BatBuoc); decorator
// viết dưới báo trước: Matches → MaxLength(50) → MinLength(2) → IsString.
// IsString không bao giờ là msg[0] (mọi giá trị không phải chuỗi đã trượt
// Matches), nhưng vẫn khai cho đủ DTO. Bản dùng thật đặt ở dto.go của
// internal/search (lát 1d.1 Task 8); bản này để kiểm jsquery trên corpus của
// Nest.
var schemaSuggest = Schema{Fields: []Field{
	{Name: "q", BatBuoc: true, Checks: []Check{
		Matches(QueryAnToan, `q must match /^[\p{L}\p{N}\s\-_.,]+$/u regular expression`),
		MaxLength(50, "q must be shorter than or equal to 50 characters"),
		MinLength(2, "q must be longer than or equal to 2 characters"),
		IsString("q must be a string"),
	}},
}}

// schemaSearch là SearchQueryDto (backend/src/modules/search/dto/
// search-query.dto.ts): mười field theo thứ tự khai báo; `q` KHÔNG
// @IsOptional (BatBuoc); trong field, decorator viết dưới báo trước. IsString
// của q, category, shopId và cursor không bao giờ là msg[0]: mảng đã trượt
// Matches hay MaxLength đứng trước. Không có @Max nào (NB-010). Bản dùng thật
// đặt ở dto_search.go của internal/search (lát 1d.2); bản này để kiểm jsquery
// trên corpus của Nest.
var schemaSearch = Schema{Fields: []Field{
	{Name: "q", BatBuoc: true, Checks: []Check{
		Matches(QueryAnToan, "Query contains unsupported characters"),
		MaxLength(100, "q must be shorter than or equal to 100 characters"),
		IsString("q must be a string"),
	}},
	{Name: "category", Checks: []Check{
		MaxLength(64, "category must be shorter than or equal to 64 characters"),
		IsString("category must be a string"),
	}},
	{Name: "minPrice", Conv: ConvNumber, Checks: []Check{
		Min(0, "minPrice must not be less than 0"),
		IsInt("minPrice must be an integer number"),
	}},
	{Name: "maxPrice", Conv: ConvNumber, Checks: []Check{
		Min(0, "maxPrice must not be less than 0"),
		IsInt("maxPrice must be an integer number"),
	}},
	{Name: "rating", Conv: ConvNumber, Checks: []Check{
		Min(1, "rating must not be less than 1"),
		IsInt("rating must be an integer number"),
	}},
	{Name: "shopId", Checks: []Check{
		MaxLength(64, "shopId must be shorter than or equal to 64 characters"),
		IsString("shopId must be a string"),
	}},
	{Name: "isFlashSale", Conv: ConvToBoolean, Checks: []Check{IsBoolean("isFlashSale must be a boolean value")}},
	{Name: "sort", Checks: []Check{IsEnum(
		"sort must be one of the following values: relevance, sold, price_asc, price_desc, newest, rating",
		"relevance", "sold", "price_asc", "price_desc", "newest", "rating")}},
	{Name: "cursor", Checks: []Check{
		MaxLength(500, "cursor must be shorter than or equal to 500 characters"),
		IsString("cursor must be a string"),
	}},
	{Name: "limit", Conv: ConvNumber, Checks: []Check{
		Min(1, "limit must not be less than 1"),
		IsInt("limit must be an integer number"),
	}},
}}

// macDinhLop: giá trị khởi tạo của lớp DTO (sort = 'recent', limit = 20 ở cả
// hai DTO). jsquery không đặt mặc định; handler đặt khi Has trả false.
var macDinhLop = map[string]string{"sort": "s:recent", "limit": nhanSo(20)}

// macDinhSearch: giá trị khởi tạo của SearchQueryDto (sort = 'relevance',
// limit = 24).
var macDinhSearch = map[string]string{"sort": "s:relevance", "limit": nhanSo(24)}

func TestValidate_Loi_400DungEnvelope(t *testing.T) {
	_, err := schemaReviews.Validate(Parse("limit=abc&zzz=1"))
	if err == nil {
		t.Fatal("muốn lỗi")
	}
	if !errors.Is(err, httpx.ErrBadRequest) {
		t.Errorf("errors.Is(err, ErrBadRequest) = false")
	}
	var um httpx.UserMessager
	if !errors.As(err, &um) || um.UserMessage() != "property zzz should not exist" {
		t.Errorf("UserMessager: %v", err)
	}
	if err.Error() != "property zzz should not exist" {
		t.Errorf("Error() = %q", err.Error())
	}
	w := httptest.NewRecorder()
	httpx.WriteError(w, nil, err)
	if w.Code != 400 || w.Body.String() != `{"success":false,"data":null,"msg":"property zzz should not exist","message":"property zzz should not exist","code":"VALIDATION_FAILED","statusCode":400,"errors":["property zzz should not exist","limit must not be greater than 50","limit must not be less than 1","limit must be an integer number"],"correlationId":"unknown"}` {
		t.Errorf("envelope = %d %s", w.Code, w.Body.String())
	}
}

func TestValues_TruyCap(t *testing.T) {
	v, err := schemaReviews.Validate(Parse("rating=5&hasMedia=FALSE&sort=helpful&cursor=&toString=1"))
	if err != nil {
		t.Fatal(err)
	}
	if !v.Has("rating") || v.Number("rating") != 5 {
		t.Errorf("rating: Has %v", v.Has("rating"))
	}
	if !v.Has("hasMedia") || v.Bool("hasMedia") {
		t.Errorf("hasMedia=FALSE phải có mặt và là false")
	}
	if v.Has("hasReply") || v.Has("limit") || v.Has("toString") || v.Has("khongCo") {
		t.Errorf("field vắng hoặc ngoài schema phải Has = false")
	}
	if v.String("sort") != "helpful" || !v.Has("cursor") || v.String("cursor") != "" {
		t.Errorf("sort %q, cursor %q", v.String("sort"), v.String("cursor"))
	}
}

func TestValues_VangHoacSaiKieu_Panic(t *testing.T) {
	v, err := schemaReviews.Validate(Parse("sort=recent"))
	if err != nil {
		t.Fatal(err)
	}
	for ten, goi := range map[string]func(){
		"vang":      func() { v.Number("limit") },
		"sai-kieu":  func() { v.Number("sort") },
		"sai-kieu2": func() { v.Bool("sort") },
		"ngoai":     func() { v.String("khongCo") },
	} {
		t.Run(ten, func(t *testing.T) {
			defer func() {
				if r := recover(); r == nil || !strings.Contains(r.(string), "jsquery: ") {
					t.Errorf("muốn panic của jsquery, được %v", r)
				}
			}()
			goi()
		})
	}
}

// Field BatBuoc (không @IsOptional): vắng, hay chuỗi rỗng qua
// EmptyToUndefined, thì class-validator vẫn chạy check trên undefined ⇒ lỗi
// là check ĐẦU. Field thường vắng thì bỏ qua mọi check.
func TestValidate_BatBuoc_VangVanChayCheck(t *testing.T) {
	s := Schema{Fields: []Field{
		{Name: "q", BatBuoc: true, Checks: []Check{MaxLength(3, "q dai"), IsString("q chuoi")}},
		{Name: "c", BatBuoc: true, EmptyToUndefined: true, Checks: []Check{IsString("c chuoi")}},
		{Name: "o", EmptyToUndefined: true, Checks: []Check{IsString("o chuoi")}},
	}}
	for _, ca := range []struct{ raw, msg string }{
		{"", "q dai"},
		{"c=x", "q dai"},
		{"q=ab", "c chuoi"},
		{"q=ab&c=", "c chuoi"},
		{"q=ab&q=cd&c=x", "q dai"},
		{"o=1&o=2&q=ab&c=x", "o chuoi"},
	} {
		_, err := s.Validate(Parse(ca.raw))
		if _, msg := httpx.StatusFor(err); err == nil || msg != ca.msg {
			t.Errorf("%q: lỗi %v, muốn %q", ca.raw, err, ca.msg)
		}
	}
	v, err := s.Validate(Parse("q=ab&c=x&o="))
	if err != nil {
		t.Fatal(err)
	}
	if !v.Has("q") || v.String("q") != "ab" || !v.Has("c") || v.String("c") != "x" || v.Has("o") {
		t.Errorf("Has q=%v c=%v o=%v", v.Has("q"), v.Has("c"), v.Has("o"))
	}
}

// MinLength, MaxLength, Matches chỉ nhận chuỗi: mảng (key lặp), số
// (@Type(() => Number)) và undefined đều trượt, kể cả khi độ dài/khớp sẽ đạt.
func TestCheckChuoi_ChiNhanChuoi(t *testing.T) {
	luonDat := func(string) bool { return true }
	for ten, c := range map[string]Check{
		"MinLength": MinLength(0, ""), "MaxLength": MaxLength(100, ""), "Matches": Matches(luonDat, ""),
	} {
		for _, g := range []giaTri{{}, {kieu: kieuMang}, {kieu: kieuSo, so: 1}, {kieu: kieuBool, bool: true}} {
			if c.dat(g) {
				t.Errorf("%s nhận %+v, muốn trượt", ten, g)
			}
		}
		if !c.dat(giaTri{kieu: kieuChuoi, chuoi: "ab"}) {
			t.Errorf("%s trượt chuỗi \"ab\"", ten)
		}
	}
	a := string(rune(0x1D400))
	if !MaxLength(50, "").dat(giaTri{kieu: kieuChuoi, chuoi: strings.Repeat(a, 26)}) {
		t.Errorf("MaxLength(50) trượt 26 × U+1D400 (52 đơn vị UTF-16, 26 code point)")
	}
	if MinLength(2, "").dat(giaTri{kieu: kieuChuoi, chuoi: a}) {
		t.Errorf("MinLength(2) nhận một U+1D400")
	}
}

func TestMatches_HamNil_Panic(t *testing.T) {
	defer func() {
		if r := recover(); r == nil || !strings.Contains(fmt.Sprint(r), "jsquery: Matches") {
			t.Errorf("muốn panic của jsquery, được %v", r)
		}
	}()
	_ = Matches(nil, "x")
}

func TestSchema_FieldKhongCheck_Panic(t *testing.T) {
	defer func() {
		if r := recover(); r == nil || !strings.Contains(r.(string), `"x"`) {
			t.Errorf("muốn panic nêu tên field, được %v", r)
		}
	}()
	_, _ = Schema{Fields: []Field{{Name: "x"}}}.Validate(Parse("x=1"))
}

// Byte ≥ 0x80 thô trong query (client không percent-encode): Node trả 400
// thân rỗng ở tầng HTTP parser, còn Go xử lý như mọi ký tự khác — sai khác có
// chủ đích ID-010 (docs/intentional-diffs.md). Test khoá hành vi phía Go.
func TestParse_ByteThoKhongASCII_ID010(t *testing.T) {
	q := Parse("sort=\xc3\xa9&z\xff=1")
	if got := q.Entries(); len(got) != 2 || got[0].Vals[0] != "\xc3\xa9" || got[1].Key != "z\xff" {
		t.Fatalf("Entries = %q", got)
	}
	_, err := schemaReviews.Validate(q)
	if _, msg := httpx.StatusFor(err); msg != "property z\xff should not exist" {
		t.Errorf("msg = %q", msg)
	}
}

// FuzzParseValidate: Parse và Validate không bao giờ panic trên đầu vào bất
// kỳ; kết quả Parse giữ bất biến của Object.keys.
func FuzzParseValidate(f *testing.F) {
	for _, v := range docCorpus(f) {
		if v.Loai == "parse" && len(v.Vao) < 200 {
			f.Add(v.Vao)
		}
	}
	f.Fuzz(func(t *testing.T, raw string) {
		ds := Parse(raw).Entries()
		daThay := map[string]bool{}
		het := false // đã qua nhóm key chỉ số mảng
		var truoc uint64
		soGiaTri := 0
		for i, e := range ds {
			if daThay[e.Key] || len(e.Vals) == 0 {
				t.Fatalf("Entries[%d] = %q: key lặp hoặc không giá trị", i, e)
			}
			daThay[e.Key] = true
			soGiaTri += len(e.Vals)
			if n, la := jsjson.ChiSoMang(e.Key); la {
				if het || (i > 0 && uint64(n) <= truoc) {
					t.Fatalf("key chỉ số mảng %q sai chỗ trong %q", e.Key, ds)
				}
				truoc = uint64(n)
			} else {
				het = true
			}
		}
		if soGiaTri > soDoanToiDa {
			t.Fatalf("%d giá trị, quá %d đoạn", soGiaTri, soDoanToiDa)
		}
		for _, s := range []Schema{schemaReviews, schemaProducts, schemaSuggest} {
			_, _ = s.Validate(Parse(raw))
		}
		for _, e := range ds {
			for _, s := range e.Vals {
				_ = ToNumber(s)
			}
		}
	})
}

// Ba trường của Field cho DTO lát SP4b 2: @Transform trên chuỗi, @Transform
// tách CSV thành mảng, và field chỉ có @IsOptional.

func schemaTrangThai() Schema {
	return Schema{Fields: []Field{
		{Name: "status", BienDoi: strings.ToUpper, Checks: []Check{IsEnum("status sai", "PAID", "SHIPPED")}},
		{Name: "statuses", TachCSV: true, BienDoi: strings.ToUpper, Checks: []Check{
			EachIsEnum("statuses sai", "PAID", "SHIPPED"), IsArray("statuses phải là mảng"),
		}},
		{Name: "minAmount", KhongKiem: true},
		{Name: "tu", Checks: []Check{IsDateString("tu sai")}},
	}}
}

func TestSchema_TachCSV(t *testing.T) {
	for _, c := range []struct {
		q    string
		muon []string // nil ⇒ 400 "statuses sai"
	}{
		{"statuses=paid,%20shipped", []string{"PAID", "SHIPPED"}},
		{"statuses=paid&statuses=SHIPPED", []string{"PAID", "SHIPPED"}},
		{"statuses=%20paid%20", []string{"PAID"}},
		{"statuses=paid&statuses=%20paid", nil}, // key lặp: không trim
		{"statuses=", nil},
		{"statuses=PAID,", nil},
		{"statuses=PAID,xyz", nil},
	} {
		v, err := schemaTrangThai().Validate(Parse(c.q))
		if c.muon == nil {
			var um httpx.UserMessager
			if !errors.As(err, &um) || um.UserMessage() != "statuses sai" {
				t.Errorf("%s: lỗi %v, muốn \"statuses sai\"", c.q, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", c.q, err)
			continue
		}
		if got := v.Mang("statuses"); !slices.Equal(got, c.muon) {
			t.Errorf("%s: %q, muốn %q", c.q, got, c.muon)
		}
	}
	v, err := schemaTrangThai().Validate(Parse(""))
	if err != nil || v.Has("statuses") {
		t.Errorf("vắng: Has %v, lỗi %v", v.Has("statuses"), err)
	}
}

func TestSchema_KhongKiem(t *testing.T) {
	for q, muon := range map[string][]string{
		"minAmount=abc":             {"abc"},
		"minAmount=1&minAmount=2":   {"1", "2"},
		"minAmount=":                {""},
		"minAmount=&minAmount=%20x": {"", " x"},
	} {
		v, err := schemaTrangThai().Validate(Parse(q))
		if err != nil {
			t.Errorf("%s: %v", q, err)
			continue
		}
		if got := v.Mang("minAmount"); !slices.Equal(got, muon) {
			t.Errorf("%s: %q, muốn %q", q, got, muon)
		}
	}
	defer func() {
		if recover() == nil {
			t.Error("KhongKiem kèm Checks phải panic")
		}
	}()
	_, _ = Schema{Fields: []Field{{Name: "a", KhongKiem: true, Checks: []Check{IsString("x")}}}}.Validate(Parse("a=1"))
}

func TestSchema_BienDoi(t *testing.T) {
	v, err := schemaTrangThai().Validate(Parse("status=paid"))
	if err != nil || v.String("status") != "PAID" {
		t.Errorf("status=paid: %v, lỗi %v", v, err)
	}
	if _, err := schemaTrangThai().Validate(Parse("status=paid&status=paid")); err == nil {
		t.Error("key lặp phải trượt IsEnum")
	}
}

func TestSchema_IsDateString(t *testing.T) {
	for q, dat := range map[string]bool{
		"tu=2026-12-01": true, "tu=2026-W51": true, "tu=2026-12-12T10:00%2B07": true,
		"tu=12/12/2026": false, "tu=": false, "tu=2026-12-01&tu=2026-12-01": false,
	} {
		if _, err := schemaTrangThai().Validate(Parse(q)); (err == nil) != dat {
			t.Errorf("%s: lỗi %v, muốn đạt = %v", q, err, dat)
		}
	}
}
