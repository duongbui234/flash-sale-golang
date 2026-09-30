package pg

import (
	"context"
	"fmt"
	"strings"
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

	// 3. Mỗi enum đã đăng ký phải có trên server và có ít nhất một nhãn.
	for _, name := range EnumTypes {
		if err := kiemEnum(ctx, pool, name); err != nil {
			return fmt.Errorf("self-test enum %s: %w", name, err)
		}
	}

	// 4. TimeZone của phiên phải là UTC (spec SP1 §13.2; NB-019). Cửa sổ 7
	// ngày của /search/popular so cột timestamp KHÔNG múi giờ (Prisma ghi giờ
	// UTC) với NOW() - INTERVAL '7 days' (timestamptz): Postgres đổi cột theo
	// TimeZone của phiên, nên khác UTC là cửa sổ lệch đúng bằng offset mà
	// không có lỗi nào báo. Nest và Go dùng chung server và đều không đặt
	// TimeZone; kiểm ở đây chặn pool Go bị đặt khác (PGTZ, tham số URL).
	var tz string
	if err := pool.QueryRow(ctx, `SELECT current_setting('TimeZone')`).Scan(&tz); err != nil {
		return fmt.Errorf("self-test TimeZone: %w", err)
	}
	if !laTimeZoneUTC(tz) {
		return fmt.Errorf("self-test TimeZone: phiên có TimeZone = %q, muốn UTC hoặc Etc/UTC — "+
			"cửa sổ 7 ngày của /search/popular sẽ lệch theo offset (NB-019)", tz)
	}
	return nil
}

// laTimeZoneUTC: tz (current_setting('TimeZone'), Postgres đã chuẩn hoá hoa
// thường) là một trong hai tên initdb đặt cho server chạy ở UTC — "UTC"
// (image Alpine của Postgres dev) và "Etc/UTC" (image Debian của CI, nơi
// /etc/localtime trỏ tới zoneinfo/Etc/UTC). Tên khác, kể cả múi giờ có offset
// 0 lúc này, đều bị từ chối: nhận nhầm thì cửa sổ lệch không báo, từ chối nhầm
// chỉ làm boot dừng với thông điệp rõ.
func laTimeZoneUTC(tz string) bool {
	return tz == "UTC" || tz == "Etc/UTC"
}

// cauEnumDau lấy nhãn đầu tiên (theo thứ tự khai báo) của một kiểu enum. Câu
// HẰNG; tên kiểu đi bằng tham số bind và được Postgres phân giải qua
// $1::text::regtype, cùng cách pgx.Conn.LoadType tra tên ở pool.go. Kiểu không
// có ⇒ lỗi 42704 "type … does not exist"; enum không có nhãn ⇒ pgx.ErrNoRows.
//
// Bản SP0 dựng câu bằng fmt.Sprintf(`SELECT (enum_range(NULL::%s))[1]::text`,
// …): tên kiểu nằm TRONG chữ SQL. Luật L6-sql (test/arch, spec SP1 §12.2) đòi
// đối số chữ SQL của mọi sink DB ngoài store_dynamic.go là hằng biên dịch;
// danh sách ngoại lệ của test/arch vẫn rỗng.
const cauEnumDau = `SELECT enumlabel FROM pg_catalog.pg_enum
WHERE enumtypid = $1::text::regtype ORDER BY enumsortorder LIMIT 1`

// kiemEnum: enum name (dạng "schema.Tên" như EnumTypes) có trên server và có
// ít nhất một nhãn.
func kiemEnum(ctx context.Context, pool *pgxpool.Pool, name string) error {
	var nhan string
	return pool.QueryRow(ctx, cauEnumDau, quoteQualified(name)).Scan(&nhan)
}

// quoteQualified đổi `catalog.LedgerChangeType` → `"catalog"."LedgerChangeType"`
// bằng IdentQuote (cách quote định danh duy nhất, ident.go): tách tại dấu chấm
// ĐẦU TIÊN thành schema và tên; không có dấu chấm thì quote cả chuỗi làm một
// định danh. Nhánh không dấu chấm không được EnumTypes dùng tới (mọi enum ở đây
// đều có schema) nhưng vẫn giữ để hàm đúng với input tổng quát; cả hai nhánh có
// test trong selftest_test.go (TestQuoteQualified).
func quoteQualified(name string) string {
	return IdentQuote(strings.SplitN(name, ".", 2)...)
}
