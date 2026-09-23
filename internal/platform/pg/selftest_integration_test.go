package pg

// Integration test của bước enum trong SelfTest, trên Postgres THẬT: database
// trắng riêng (test/testdb) dựng từ db/schema.sql, pool dựng bằng chính New
// (CacheDescribe, AfterConnect nạp 21 enum). `make test-int` phủ
// ./internal/...; skip khi -short. SelfTest trên DB dev qua PgBouncer có
// test/integration/pg_bouncer_test.go (TestPgBouncer_SelfTestPass).

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

func poolTrang(t *testing.T) *pgxpool.Pool {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	pool, err := New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatalf("New(%s): %v", db.Ten, err)
	}
	// Đăng ký SAU cleanup DROP của testdb ⇒ chạy TRƯỚC nó: đóng pool rồi mới xoá DB.
	t.Cleanup(pool.Close)
	return pool
}

func TestSelfTest_DBTrangTuSchema(t *testing.T) {
	if err := SelfTest(context.Background(), poolTrang(t)); err != nil {
		t.Fatalf("SelfTest trên DB dựng từ db/schema.sql: %v", err)
	}
}

// Tên kiểu đi bằng bind nên chuỗi lạ chỉ là "không có kiểu đó" (42704), không
// bao giờ là lỗi cú pháp (42601): bản Sprintf của SP0 gặp nháy kép trong tên
// sẽ ra `NULL::"catalog"."Review"Status"` — chữ SQL hỏng.
func TestKiemEnum_TenLaLaKhongCoKieu(t *testing.T) {
	pool := poolTrang(t)
	ctx := context.Background()
	for _, name := range EnumTypes {
		if err := kiemEnum(ctx, pool, name); err != nil {
			t.Errorf("kiemEnum(%q) = %v, muốn nil", name, err)
		}
	}
	for _, name := range []string{
		"catalog.KhongCo",
		"catalog.reviewstatus", // quote giữ hoa thường: không khớp "ReviewStatus"
		`catalog.Review"Status`,
		`catalog.x"; DROP TABLE catalog.products; --`,
	} {
		err := kiemEnum(ctx, pool, name)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "42704" {
			t.Errorf("kiemEnum(%q) = %v, muốn PgError 42704 (undefined_object)", name, err)
		}
	}
}
