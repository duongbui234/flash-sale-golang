package testdb

import (
	"context"
	"testing"
)

// GhimNow ghim NOW() của database db ở thoiDiem (literal timestamptz, vd
// "2026-11-14 12:00:00+00") cho mọi connection MỞ SAU lệnh gọi này: tạo
// dong_ho_thu.now() STABLE trả thoiDiem và đặt search_path mặc định của
// database thành dong_ho_thu, pg_catalog, "$user", public — pg_catalog ghi rõ
// sau dong_ho_thu nên lời gọi now() không chỉ schema (câu sqlc viết NOW())
// tìm thấy bản ghim trước (tài liệu Postgres, search_path). CURRENT_TIMESTAMP
// và cột DEFAULT now() (đã gắn OID lúc tạo bảng) không bị ghim.
//
// Dùng cho test mốc thời gian (vd ± 1 s quanh NOW()): dòng chèn bằng
// NOW() + interval và câu DELETE … < NOW() cùng thấy một NOW(), nên kết quả
// không phụ thuộc thời gian thật trôi giữa hai câu. Gọi TRƯỚC khi dựng pool.
func GhimNow(t testing.TB, db *DB, thoiDiem string) {
	t.Helper()
	ctx := context.Background()
	for _, cau := range []string{
		`CREATE SCHEMA dong_ho_thu`,
		`CREATE FUNCTION dong_ho_thu.now() RETURNS timestamptz LANGUAGE sql STABLE
			AS $$ SELECT '` + thoiDiem + `'::timestamptz $$`,
		`ALTER DATABASE ` + db.Ten + ` SET search_path = dong_ho_thu, pg_catalog, "$user", public`,
	} {
		if _, err := db.Conn.Exec(ctx, cau); err != nil {
			t.Fatalf("ghim NOW() của %s: %v", db.Ten, err)
		}
	}
}
