package pg

import (
	"context"
	"fmt"

	pgxdecimal "github.com/jackc/pgx-shopspring-decimal"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	pgxuuid "github.com/vgarvardt/pgx-google-uuid/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
)

// EnumTypes — 21 enum schema-qualified của schema flashsale, lấy bằng truy vấn:
//
//	docker exec flashsale_postgres psql -U root -d flashsale -At -c "
//	SELECT n.nspname || '.' || t.typname
//	FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace
//	WHERE t.typtype = 'e' AND n.nspname IN ('iam','catalog','trading','marketing','platform','search')
//	ORDER BY 1;"
//
// Đăng ký theo TÊN để OID được tra trên từng connection (OID khác nhau giữa
// environment — spec §7.3).
var EnumTypes = []string{
	"catalog.LedgerChangeType",
	"catalog.ReviewStatus",
	"iam.ApplicationStatus",
	"iam.Role",
	"marketing.CouponKind",
	"marketing.DiscountType",
	"marketing.FlashSaleCampaignStatus",
	"platform.FileStatus",
	"platform.IdempotencyStatus",
	"platform.NotificationChannel",
	"platform.NotificationType",
	"platform.OutboxStatus",
	"trading.CartStatus",
	"trading.OrderStatus",
	"trading.PaymentProvider",
	"trading.PaymentStatus",
	"trading.PaymentTransactionStatus",
	"trading.PaymentTransactionType",
	"trading.RefundReasonCode",
	"trading.RefundRequestStatus",
	"trading.SagaStatus",
}

// SoKetNoiToiDa là cỡ pool khi DATABASE_URL không đặt pool_max_conns: `max: 30`
// của pg.Pool mà Nest dựng cho @prisma/adapter-pg
// (backend/src/core/database/prisma.service.ts:14-19). Mặc định của pgxpool là
// max(4, NumCPU) (pgxpool/pool.go:384-387 của pgx v5.11.0), quá nhỏ khi FTS
// của /search, mọi route mode go và các goroutine ghi search_log dùng chung
// một pool (docs/cutover-log.md, việc phải chốt trước khi cắt /search).
const SoKetNoiToiDa = 30

func buildPoolConfig(databaseURL string) (*pgxpool.Config, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}

	// pgxpool.ParseConfig đọc pool_max_conns từ RuntimeParams rồi XOÁ nó, và
	// khi vắng thì tự đặt max(4, NumCPU) (pgxpool/pool.go:373-388 của pgx
	// v5.11.0): sau đó không còn phân biệt được "vắng" với "đặt bằng NumCPU".
	// Nên đọc lại chuỗi bằng chính bộ parse bên dưới pgxpool (pgxpool.ParseConfig
	// gọi pgx.ParseConfig ở pgxpool/pool.go:363, hàm đó gọi
	// pgconn.ParseConfigWithOptions ở conn.go:167), cho mọi dạng chuỗi (URL,
	// keyword/value, service file): khoá không phải tham số kết nối, như
	// pool_max_conns, nằm trong RuntimeParams (pgconn/config.go:532-537).
	co, err := coPoolMaxConns(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	if !co {
		cfg.MaxConns = SoKetNoiToiDa
	}

	// PgBouncer transaction mode: connection bị trả về pool sau mỗi tx, nên
	// prepared statement không sống qua tx. CacheDescribe cache metadata mô tả
	// kiểu chứ không cache statement phía server ⇒ an toàn qua bouncer.
	cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeCacheDescribe

	// Hạn mở MỌI kết nối mới của pool (dial, TLS, startup, xác thực):
	// HanLayKetNoi như connectionTimeoutMillis của Nest. pgconn đọc
	// ConnectTimeout lúc nối (connectPreferred bọc ctx của connectOne), nên đặt
	// sau ParseConfig vẫn có hiệu lực. URL không có connect_timeout ⇒ pgx để 0
	// và pgxpool tự đặt 2 phút; URL có connect_timeout > 0 thì giữ giá trị của
	// URL (connect_timeout=0 cũng thành HanLayKetNoi: sau ParseConfig không phân
	// biệt được với vắng, và pgxpool vốn đã ép 0 thành 2 phút). Hạn KHÔNG bọc tra
	// DNS (trước connectPreferred) và AfterConnect (nạp enum) bên dưới.
	if cfg.ConnConfig.ConnectTimeout == 0 {
		cfg.ConnConfig.ConnectTimeout = HanLayKetNoi
	}
	// Và hạn chờ lấy một kết nối từ pool, cho mọi nơi dùng pool.
	cfg.ConnConfig.Tracer = hanLay{HanLayKetNoi}

	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		pgxdecimal.Register(conn.TypeMap())
		pgxuuid.Register(conn.TypeMap())
		for _, name := range EnumTypes {
			// LoadType resolve tên qua $1::text::regtype::oid — Postgres fold
			// identifier KHÔNG quote về lowercase, nhưng Prisma tạo các enum
			// này với tên quoted, giữ nguyên hoa/thường (vd. "LedgerChangeType").
			// Không quote ⇒ tra "ledgerchangetype" ⇒ luôn luôn "does not exist".
			t, err := conn.LoadType(ctx, quoteQualified(name))
			if err != nil {
				return fmt.Errorf("nạp enum %s: %w", name, err)
			}
			conn.TypeMap().RegisterType(t)
		}
		return nil
	}
	return cfg, nil
}

// coPoolMaxConns: chuỗi kết nối (kể cả service file nó trỏ tới) có đặt
// pool_max_conns hay không.
func coPoolMaxConns(databaseURL string) (bool, error) {
	c, err := pgconn.ParseConfig(databaseURL)
	if err != nil {
		return false, err
	}
	_, co := c.RuntimeParams["pool_max_conns"]
	return co, nil
}

// New tạo pgxpool.Pool từ config.Config (DatabaseURL trỏ vào PgBouncer :6432).
func New(ctx context.Context, c *config.Config) (*pgxpool.Pool, error) {
	cfg, err := buildPoolConfig(c.DatabaseURL)
	if err != nil {
		return nil, err
	}
	return pgxpool.NewWithConfig(ctx, cfg)
}
