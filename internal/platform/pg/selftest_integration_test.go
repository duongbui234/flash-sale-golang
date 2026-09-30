package pg

// Integration test của bước enum trong SelfTest, trên Postgres THẬT: database
// trắng riêng (test/testdb) dựng từ db/schema.sql, pool dựng bằng chính New
// (CacheDescribe, AfterConnect nạp 21 enum). `make test-int` phủ
// ./internal/...; skip khi -short. SelfTest trên DB dev qua PgBouncer có
// test/integration/pg_bouncer_test.go (TestPgBouncer_SelfTestPass).

import (
	"context"
	"errors"
	"net/url"
	"strings"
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

// SelfTest kiểm TimeZone của phiên (spec SP1 §13.2; NB-019): cửa sổ 7 ngày
// của /search/popular so cột timestamp với NOW() - INTERVAL (timestamptz), nên
// TimeZone khác UTC làm cửa sổ lệch đúng bằng offset mà không có lỗi nào báo.
// Tham số lạ trong URL (ở đây `timezone`) được pgx gửi làm tham số khởi động
// của phiên, như biến môi trường PGTZ: pool như vậy phải làm SelfTest đỏ.
// Không tham số thì là TimeZone mặc định của server (dev: UTC; CI: Etc/UTC).
func TestSelfTest_TimeZone(t *testing.T) {
	db := testdb.TaoDatabaseCoSchema(t)
	ctx := context.Background()
	for _, ca := range []struct {
		tz     string
		muonTZ string // "" ⇒ SelfTest xanh
	}{
		{"", ""},
		{"UTC", ""},
		{"utc", ""},
		{"Etc/UTC", ""},
		{"Asia/Ho_Chi_Minh", "Asia/Ho_Chi_Minh"},
		{"Europe/London", "Europe/London"},
	} {
		u := db.URL
		if ca.tz != "" {
			pu, err := url.Parse(u)
			if err != nil {
				t.Fatalf("parse DIRECT_URL: %v", err)
			}
			q := pu.Query()
			q.Set("timezone", ca.tz)
			pu.RawQuery = q.Encode()
			u = pu.String()
		}
		pool, err := New(ctx, &config.Config{DatabaseURL: u})
		if err != nil {
			t.Fatalf("New(timezone=%q): %v", ca.tz, err)
		}
		err = SelfTest(ctx, pool)
		pool.Close()
		switch {
		case ca.muonTZ == "" && err != nil:
			t.Errorf("timezone=%q: SelfTest = %v, muốn nil", ca.tz, err)
		case ca.muonTZ != "" && (err == nil || !strings.Contains(err.Error(), `TimeZone = "`+ca.muonTZ+`"`)):
			t.Errorf("timezone=%q: SelfTest = %v, muốn lỗi TimeZone = %q", ca.tz, err, ca.muonTZ)
		}
	}
}
