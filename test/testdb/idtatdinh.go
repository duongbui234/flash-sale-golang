package testdb

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// SQLIDTatDinh thay public.uuid_generate_v7() (default của mọi cột id do DB
// sinh) bằng hàm đọc sequence, để hai database chạy cùng kịch bản sinh cùng
// chuỗi id (spec SP3 §4.2, QĐ3-3). scripts/probe/p-offline.mjs giữ một bản chép
// y hệt (TestProbeOffline_SQLIDTatDinh_TrungGo).
const SQLIDTatDinh = `CREATE SEQUENCE public.thu_uuid_seq;
CREATE OR REPLACE FUNCTION public.uuid_generate_v7() RETURNS uuid LANGUAGE sql AS
  $$ SELECT ('01a00000-0000-7000-8000-' || lpad(to_hex(nextval('public.thu_uuid_seq')), 12, '0'))::uuid $$;`

var mauTenDBThu = regexp.MustCompile(`^schema_selftest_[0-9a-f]{12}$`)

// TaoDatabaseIDTatDinh = TaoDatabaseCoSchema rồi SQLIDTatDinh.
func TaoDatabaseIDTatDinh(t testing.TB) *DB {
	t.Helper()
	db := TaoDatabaseCoSchema(t)
	if _, err := db.Conn.Exec(context.Background(), SQLIDTatDinh); err != nil {
		t.Fatalf("id tất định trên %s: %v", db.Ten, err)
	}
	return db
}

// Execer là phần chung của *pgx.Conn, *pgxpool.Pool, pgx.Tx dùng để chạy lệnh.
type Execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// DatLaiIDTatDinh đưa chuỗi id về đầu (ALTER SEQUENCE … RESTART), chỉ trên
// database tên schema_selftest_<12 hex> — kiểm tên trước, sai tên ⇒ lỗi và
// không chạy lệnh nào khác.
func DatLaiIDTatDinh(ctx context.Context, c Execer) error {
	var ten string
	if err := c.QueryRow(ctx, "SELECT current_database()").Scan(&ten); err != nil {
		return err
	}
	if !mauTenDBThu.MatchString(ten) {
		return fmt.Errorf("DatLaiIDTatDinh: database %q không phải database thử", ten)
	}
	_, err := c.Exec(ctx, "ALTER SEQUENCE public.thu_uuid_seq RESTART")
	return err
}
