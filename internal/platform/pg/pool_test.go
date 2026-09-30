package pg

import (
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// Enum phải đăng ký theo TÊN schema-qualified, không nướng cứng OID:
// OID khác nhau giữa các environment (spec §7.3).
//
// Test này còn phải phân biệt được danh sách THẬT (21 enum lấy từ DB, xem
// task-10-brief.md Step 3) với danh sách placeholder 2 phần tử trong brief —
// một test chỉ kiểm tra "không rỗng" + "có dấu chấm" sẽ pass cả với
// placeholder, nên ở đây còn khoá số lượng chính xác và spot-check vài tên
// enum thật trải trên nhiều schema khác nhau.
func TestEnumTypes_DeuSchemaQualified(t *testing.T) {
	const wantCount = 21
	if len(EnumTypes) != wantCount {
		t.Fatalf("EnumTypes có %d phần tử, muốn đúng %d (xem Step 3 trong task-10-brief.md)", len(EnumTypes), wantCount)
	}

	seen := make(map[string]bool, len(EnumTypes))
	for _, name := range EnumTypes {
		if !strings.Contains(name, ".") {
			t.Errorf("enum %q thiếu tiền tố schema", name)
		}
		if seen[name] {
			t.Errorf("enum %q bị liệt kê trùng lặp", name)
		}
		seen[name] = true
	}

	// Spot-check vài enum thật trải trên nhiều schema (iam, trading, marketing,
	// catalog) — danh sách placeholder của brief chỉ có catalog.LedgerChangeType
	// và platform.OutboxStatus nên sẽ không chứa các tên dưới đây.
	for _, want := range []string{
		"iam.Role",
		"trading.OrderStatus",
		"marketing.CouponKind",
		"catalog.ReviewStatus",
	} {
		if !seen[want] {
			t.Errorf("EnumTypes thiếu %q — danh sách có vẻ chưa được điền từ DB thật", want)
		}
	}
}

func TestBuildPoolConfig_EpExecModeChoPgBouncer(t *testing.T) {
	// PgBouncer transaction mode không giữ prepared statement giữa các tx.
	cfg, err := buildPoolConfig("postgresql://root:password@localhost:6432/flashsale")
	if err != nil {
		t.Fatalf("buildPoolConfig lỗi: %v", err)
	}
	// So với hằng số pgx.QueryExecModeCacheDescribe chứ không so với chuỗi
	// hiển thị "cache describe": chuỗi đó là text mô tả của thư viện, có thể
	// đổi ở bản sau mà không đổi ý nghĩa — so hằng số mới thực sự kiểm tra
	// đúng thuộc tính exec mode.
	if cfg.ConnConfig.DefaultQueryExecMode != pgx.QueryExecModeCacheDescribe {
		t.Errorf("exec mode = %v, muốn %v (QueryExecModeCacheDescribe)",
			cfg.ConnConfig.DefaultQueryExecMode, pgx.QueryExecModeCacheDescribe)
	}
}

// Hạn mở kết nối (dial + TLS + startup) của mọi kết nối trong pool: URL không
// có connect_timeout ⇒ HanLayKetNoi như connectionTimeoutMillis của Nest (pgx
// để 0, pgxpool tự đặt 2 phút); URL có connect_timeout ⇒ giữ giá trị của URL.
func TestBuildPoolConfig_HanMoKetNoi(t *testing.T) {
	// pgconn nhận PGCONNECT_TIMEOUT làm connect_timeout mặc định: xoá để test
	// không phụ thuộc môi trường máy chạy.
	t.Setenv("PGCONNECT_TIMEOUT", "")
	for _, ca := range []struct {
		url  string
		muon time.Duration
	}{
		{"postgresql://root:password@localhost:6432/flashsale", HanLayKetNoi},
		{"postgresql://root:password@localhost:6432/flashsale?connect_timeout=3", 3 * time.Second},
	} {
		cfg, err := buildPoolConfig(ca.url)
		if err != nil {
			t.Fatalf("buildPoolConfig(%s) lỗi: %v", ca.url, err)
		}
		if got := cfg.ConnConfig.ConnectTimeout; got != ca.muon {
			t.Errorf("%s: ConnectTimeout = %v, muốn %v", ca.url, got, ca.muon)
		}
	}
}
