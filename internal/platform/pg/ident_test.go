package pg

import (
	"strings"
	"testing"
)

// IdentQuote là hàm quote định danh duy nhất của repo (spec SP1 §12.2): mọi
// ca ở đây là hành vi của pgx.Identifier.Sanitize mà store_dynamic.go dựa vào.
func TestIdentQuote(t *testing.T) {
	nul := string(rune(0))
	tests := []struct {
		ten   string
		parts []string
		want  string
	}{
		{"một phần", []string{"product_reviews"}, `"product_reviews"`},
		{"schema và bảng", []string{"catalog", "product_reviews"}, `"catalog"."product_reviews"`},
		{"schema, bảng, cột", []string{"catalog", "product_view", "created_at"}, `"catalog"."product_view"."created_at"`},
		{"giữ hoa thường như Prisma", []string{"catalog", "ReviewStatus"}, `"catalog"."ReviewStatus"`},
		{"dấu chấm trong một phần không bị tách", []string{"a.b"}, `"a.b"`},
		{"nháy kép được nhân đôi", []string{`a"b`}, `"a""b"`},
		{"thử chèn SQL vẫn chỉ là một tên", []string{`x"; DROP TABLE y; --`}, `"x""; DROP TABLE y; --"`},
		{"NUL bị bỏ", []string{"a" + nul + "b"}, `"ab"`},
		{"phần rỗng thành tên rỗng có nháy", []string{""}, `""`},
		{"chữ tiếng Việt giữ nguyên", []string{"đánh_giá"}, `"đánh_giá"`},
		{"không phần nào thì rỗng", nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.ten, func(t *testing.T) {
			if got := IdentQuote(tt.parts...); got != tt.want {
				t.Errorf("IdentQuote(%q) = %q, muốn %q", tt.parts, got, tt.want)
			}
		})
	}
}

// Mọi enum của EnumTypes đi qua quoteQualified (LoadType ở pool.go và câu
// self-test) — sau khi chuyển sang IdentQuote, chuỗi phải y như dạng
// `"schema"."Tên"` cũ để AfterConnect không đổi hành vi.
func TestQuoteQualified_EnumTypesGiuDangCu(t *testing.T) {
	for _, name := range EnumTypes {
		schema, ten, _ := strings.Cut(name, ".")
		if got, want := quoteQualified(name), `"`+schema+`"."`+ten+`"`; got != want {
			t.Errorf("quoteQualified(%q) = %q, muốn %q", name, got, want)
		}
	}
}
