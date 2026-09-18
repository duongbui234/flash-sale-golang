package pg

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
)

// SelfTest chạy lúc boot và service KHÔNG nhận traffic nếu nó fail.
//
// Lý do tồn tại: sai codec (decimal, uuid, enum) chỉ biểu hiện trên MỘT SỐ
// connection trong pool, ngẫu nhiên, giữa lúc đang chạy. Fail-fast lúc boot
// biến lớp lỗi tệ nhất thành lỗi dễ thấy nhất (spec §7.3).
func SelfTest(ctx context.Context, pool *pgxpool.Pool) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	// 1. NUMERIC(19,4) phải round-trip chính xác, không qua float.
	var money decimal.Decimal
	if err := pool.QueryRow(ctx, `SELECT 12345.6789::numeric(19,4)`).Scan(&money); err != nil {
		return fmt.Errorf("self-test decimal: %w", err)
	}
	if got := money.StringFixed(4); got != "12345.6789" {
		return fmt.Errorf("self-test decimal: đọc ra %q, muốn %q", got, "12345.6789")
	}

	// 2. TIMESTAMP(3) WITHOUT TIME ZONE phải về Go ở UTC, không phải giờ local.
	var ts time.Time
	if err := pool.QueryRow(ctx,
		`SELECT '2026-01-01 10:20:30.000'::timestamp(3)`).Scan(&ts); err != nil {
		return fmt.Errorf("self-test timestamp: %w", err)
	}
	if ts.Location() != time.UTC {
		return fmt.Errorf("self-test timestamp: location = %v, muốn UTC — "+
			"ghi sai múi giờ sẽ hỏng dữ liệu dùng chung với NestJS", ts.Location())
	}
	if ts.Hour() != 10 {
		return fmt.Errorf("self-test timestamp: giờ = %d, muốn 10", ts.Hour())
	}

	// 3. Mỗi enum đã đăng ký phải decode được.
	for _, name := range EnumTypes {
		var v string
		q := fmt.Sprintf(`SELECT (enum_range(NULL::%s))[1]::text`, quoteQualified(name))
		if err := pool.QueryRow(ctx, q).Scan(&v); err != nil {
			return fmt.Errorf("self-test enum %s: %w", name, err)
		}
	}
	return nil
}

// quoteQualified đổi `catalog.LedgerChangeType` → `"catalog"."LedgerChangeType"`.
// Nếu name không có dấu chấm (không có tiền tố schema), quote cả chuỗi làm một
// identifier — nhánh này không được EnumTypes/SelfTest dùng tới (mọi enum ở
// đây đều schema-qualified) nhưng vẫn được giữ để hàm đúng với input tổng quát
// và được test trực tiếp trong selftest_test.go (TestQuoteQualified).
func quoteQualified(name string) string {
	for i := 0; i < len(name); i++ {
		if name[i] == '.' {
			return `"` + name[:i] + `"."` + name[i+1:] + `"`
		}
	}
	return `"` + name + `"`
}
