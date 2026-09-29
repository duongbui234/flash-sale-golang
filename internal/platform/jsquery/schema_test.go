package jsquery

import (
	"errors"
	"net/http/httptest"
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
	{Name: "hasMedia", Conv: ConvBool, Checks: []Check{IsBoolean("hasMedia must be a boolean value")}},
	{Name: "hasReply", Conv: ConvBool, Checks: []Check{IsBoolean("hasReply must be a boolean value")}},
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
	{Name: "isFlashSale", Conv: ConvBool, Checks: []Check{IsBoolean("isFlashSale must be a boolean value")}},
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

// macDinhLop: giá trị khởi tạo của lớp DTO (sort = 'recent', limit = 20 ở cả
// hai DTO). jsquery không đặt mặc định; handler đặt khi Has trả false.
var macDinhLop = map[string]string{"sort": "s:recent", "limit": nhanSo(20)}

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
	httpx.WriteError(w, err)
	if w.Code != 400 || w.Body.String() != `{"success":false,"data":null,"msg":"property zzz should not exist"}` {
		t.Errorf("envelope = %d %s", w.Code, w.Body.String())
	}
}

func TestValues_TruyCap(t *testing.T) {
	v, err := schemaReviews.Validate(Parse("rating=5&hasMedia=&sort=helpful&cursor=&toString=1"))
	if err != nil {
		t.Fatal(err)
	}
	if !v.Has("rating") || v.Number("rating") != 5 {
		t.Errorf("rating: Has %v", v.Has("rating"))
	}
	if !v.Has("hasMedia") || v.Bool("hasMedia") {
		t.Errorf("hasMedia= phải có mặt và là false")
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
		for _, s := range []Schema{schemaReviews, schemaProducts} {
			_, _ = s.Validate(Parse(raw))
		}
		for _, e := range ds {
			for _, s := range e.Vals {
				_ = ToNumber(s)
			}
		}
	})
}
