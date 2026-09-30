package pg

import (
	"context"
	"fmt"

	pgxdecimal "github.com/jackc/pgx-shopspring-decimal"
	"github.com/jackc/pgx/v5"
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

func buildPoolConfig(databaseURL string) (*pgxpool.Config, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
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

// New tạo pgxpool.Pool từ config.Config (DatabaseURL trỏ vào PgBouncer :6432).
func New(ctx context.Context, c *config.Config) (*pgxpool.Pool, error) {
	cfg, err := buildPoolConfig(c.DatabaseURL)
	if err != nil {
		return nil, err
	}
	return pgxpool.NewWithConfig(ctx, cfg)
}
