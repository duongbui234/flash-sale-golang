package pg

import "github.com/jackc/pgx/v5"

// IdentQuote là cách DUY NHẤT để đưa định danh (schema, bảng, cột) vào chữ SQL
// (spec SP1 §12.2, ADR-004 §5 luật 6). Bọc pgx.Identifier(parts).Sanitize():
// mỗi phần được bọc trong nháy kép, nháy kép bên trong được nhân đôi, ký tự NUL
// bị bỏ, các phần nối bằng ".":
//
//	IdentQuote("catalog", "product_reviews") == `"catalog"."product_reviews"`
//	IdentQuote(`a"b`)                        == `"a""b"`
//	IdentQuote("a.b")                        == `"a.b"` (một định danh, không tách)
//
// Kết quả luôn là định danh hợp lệ về cú pháp, dù đầu vào đến từ đâu: chuỗi lạ
// chỉ thành một tên không tồn tại (lỗi 42703/42P01/42704 của Postgres), không
// bao giờ thành chữ SQL khác. Vì vậy luật L6-sql (test/arch) coi lời gọi
// IdentQuote(…) là chữ SQL hợp lệ trong store_dynamic.go bất kể đối số.
//
// Giá trị (không phải định danh) KHÔNG đi qua đây: giá trị luôn là tham số bind.
func IdentQuote(parts ...string) string {
	return pgx.Identifier(parts).Sanitize()
}
