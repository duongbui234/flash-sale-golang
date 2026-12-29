// internal/iam/rbac/module.go
package rbac

import (
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

// Deps nằm ở module.go vì nó mang kiểu pgx (ADR-004 §5 luật 5).
type Deps struct {
	// Pool: đọc iam.role_permissions JOIN iam.permissions khi dựng lại cache;
	// ghi hai bảng đó lúc boot (DongBo).
	// Module tự dựng iamdb.Queries trên kết nối lấy từ nó (khoCoHan): cmd/api
	// không import được internal/iam/internal/iamdb (luật internal/ của
	// compiler).
	Pool *pgxpool.Pool
	// Redis: cache perms:<role>, CÙNG DB với Nest (Nest đọc, dựng lại và warm
	// cùng key).
	Redis *goredis.Client
	// Logger: nil ⇒ slog.Default().
	Logger *slog.Logger
	// Now: created_at của dòng DongBo thêm; nil ⇒ clock.NowUTC.
	Now func() time.Time
}

// Module là dữ liệu phân quyền của iam/rbac: đọc quyền và đồng bộ lúc boot;
// không có route. iam/auth giữ nó qua
// interface nhỏ ở phía dùng (spec SP2 §11.3).
type Module struct {
	rdb  *goredis.Client
	kho  khoQuyen
	log  *slog.Logger
	pool *pgxpool.Pool
	now  func() time.Time
}

// New dựng Module trên d.Pool (khoCoHan: chờ lấy kết nối tối đa
// pg.HanLayKetNoi) và d.Redis; d.Logger nil ⇒ slog.Default(). Không đọc Redis
// hay DB lúc dựng: đồng bộ quyền và làm nóng cache là DongBo, cmd/api gọi lúc boot.
func New(d Deps) *Module {
	log := d.Logger
	if log == nil {
		log = slog.Default()
	}
	now := d.Now
	if now == nil {
		now = clock.NowUTC
	}
	return &Module{rdb: d.Redis, kho: khoCoHan{pool: d.Pool, han: pg.HanLayKetNoi}, log: log, pool: d.Pool, now: now}
}
