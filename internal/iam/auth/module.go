// internal/iam/auth/module.go
package auth

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/iam/rbac"
	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

// Deps nằm ở module.go vì nó mang kiểu pgx (ADR-004 §5 luật 5). cmd/api
// (wire_iam.go) dựng từ routerDeps.
type Deps struct {
	// Pool: đọc iam.users (UserTheoID). Module tự dựng iamdb.Queries trên
	// kết nối lấy từ nó: cmd/api không import được internal/iam/internal/iamdb.
	Pool *pgxpool.Pool
	// Redis: phiên, refresh_token, blocklist, user_sessions, login_attempts
	// (lát 2b) — CÙNG DB với Nest.
	Redis  *goredis.Client
	Guards guard.Set
	// Audit: bộ ghi platform.audit_logs dùng chung (cmd/api chờ nó ở pha 2).
	Audit *audit.Bo
	// Quyen: mảng permissions của refresh. Service giữ qua interface quyen
	// (cạnh iam/auth → iam/rbac trong allowlistADR004).
	Quyen *rbac.Module
	Cfg   *config.Config
	// Now, SinhSID, SinhHex32: đồng hồ và bộ sinh tiêm được (spec SP2 A34);
	// nil ⇒ clock.NowUTC, authn.SIDNgauNhien (2a không dùng: refresh giữ sid),
	// authn.Hex32NgauNhien (XSRF-TOKEN).
	Now       func() time.Time
	SinhSID   func() string
	SinhHex32 func() string
	// Logger: nil ⇒ slog.Default().
	Logger *slog.Logger
}

// Module là route POST /auth/refresh và POST /auth/logout của AuthController.
type Module struct {
	g guard.Set
	h *handler
}

// New dựng service trên authn.NewBoPhien(d.Redis, d.Cfg, now, d.SinhSID),
// store (UserTheoID trên d.Pool, chờ lấy kết nối tối đa pg.HanLayKetNoi),
// d.Audit và d.Quyen. Một đồng hồ chung cho mọi lần đọc của route (DocRefresh,
// ba lần của PhatHanh, Expires của hai cookie). Không đọc Redis hay DB lúc
// dựng.
func New(d Deps) *Module {
	now := d.Now
	if now == nil {
		now = clock.NowUTC
	}
	sinhHex32 := d.SinhHex32
	if sinhHex32 == nil {
		sinhHex32 = authn.Hex32NgauNhien
	}
	log := d.Logger
	if log == nil {
		log = slog.Default()
	}
	svc := &service{
		phien:         authn.NewBoPhien(d.Redis, d.Cfg, now, d.SinhSID),
		rdb:           d.Redis,
		kho:           &store{pool: d.Pool, han: pg.HanLayKetNoi},
		audit:         d.Audit,
		quyen:         d.Quyen,
		secretRefresh: d.Cfg.JWTRefreshSecret,
		now:           now,
		log:           log,
	}
	return &Module{g: d.Guards, h: &handler{svc: svc, now: now, sinhHex32: sinhHex32, secure: d.Cfg.Env == "production"}}
}

// Mount gắn route bằng ĐƯỜNG DẪN ĐẦY ĐỦ bên dưới /api/v1 (ADR-004 §3 ý 4):
//   - refresh (auth.controller.ts:76-79 @Public() @CsrfExempt() @RateLimit({
//     max: 20, windowMs: 60_000 })): PublicRL(20, 1 phút) — RateLimit theo IP,
//     không JWT, không CSRF (spec SP2 §5.4, §6.4);
//   - logout (:95-96 @UseGuards(JwtAuthGuard), không @Public): JWT → RateLimit
//     mặc định theo uid → CSRF → JWT lượt hai (guard.JWTLai; spec SP2 §5.5,
//     A35).
//
// Cả hai route bọc khongHuyCtx NGOÀI chuỗi guard (A37 mức guard, spec SP2
// §18 mục 10).
func (m *Module) Mount(r chi.Router) {
	r.With(khongHuyCtx, m.g.PublicRL(20, time.Minute)).Post("/auth/refresh", m.h.refresh)
	r.With(khongHuyCtx, m.g.ProtectedCSRF(guard.JWTLai())).Post("/auth/logout", m.h.logout)
}

// khongHuyCtx thay ctx của request bằng context.WithoutCancel(r.Context())
// TRƯỚC chuỗi guard (A37 phủ cả chuỗi guard của route auth; spec SP2 §11.3,
// §18 mục 10). Nest không huỷ guard hay handler khi client ngắt: RateLimit
// vẫn ZADD, JwtAuthGuard vẫn đọc phiên, logout vẫn thu hồi. Nếu Verifier,
// RateLimit hay JWTLai chạy dưới ctx bị huỷ, go-redis trả ctx.Err() ⇒ logout
// 500 mà session:<sid> còn nguyên. Giá trị của ctx (correlation id, user,
// logger) giữ nguyên; chỉ bỏ tín hiệu huỷ và deadline.
func khongHuyCtx(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithoutCancel(r.Context())))
	})
}
