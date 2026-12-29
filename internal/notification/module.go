// Package notification port module notification của Nest 7919b98 (spec SP6 §7): sáu route
// thông báo và tuỳ chọn, worker notification-dispatch và worker notification-email.
package notification

import (
	"log/slog"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

type Deps struct {
	DB     *pgxpool.Pool
	Guards guard.Set
	Phat   phat             // realtime.BoPhat
	Env    string           // chọn hạn transaction (pg.HanTxTheoEnv)
	Now    func() time.Time // nil ⇒ clock.NowUTC
	Logger *slog.Logger
}

type Module struct {
	h      *handler
	guards guard.Set
}

func New(d Deps) *Module {
	d.Now, d.Logger = macDinh(d.Now, d.Logger)
	s := &dichVu{db: d.DB, phat: d.Phat, han: pg.HanTxTheoEnv(d.Env), now: d.Now, log: d.Logger}
	return &Module{h: &handler{svc: s}, guards: d.Guards}
}

// macDinh: nil ⇒ đồng hồ thật và slog.Default(). cmd/api không đặt Now.
func macDinh(now func() time.Time, log *slog.Logger) (func() time.Time, *slog.Logger) {
	if now == nil {
		now = clock.NowUTC
	}
	if log == nil {
		log = slog.Default()
	}
	return now, log
}

// Mount: cả sáu route là @UseGuards(JwtAuthGuard, PoliciesGuard), rate limit mặc định.
func (m *Module) Mount(r chi.Router) {
	doc := func(p authz.Permission) chi.Router {
		return r.With(m.guards.ProtectedCSRF(guard.JWTLai(), guard.Perm(p)))
	}
	ghi := func(p authz.Permission) chi.Router {
		return r.With(guard.KhongHuyCtx, m.guards.ProtectedCSRF(guard.JWTLai(), guard.Perm(p)))
	}
	doc(authz.NotificationRead).Get("/notifications", chay(m.h.danhSach))
	doc(authz.NotificationRead).Get("/notifications/unread-count", chay(m.h.soChuaDoc))
	ghi(authz.NotificationUpdate).Patch("/notifications/read-all", chay(m.h.docHet))
	ghi(authz.NotificationUpdate).Patch("/notifications/{id}/read", chay(m.h.docMot))
	doc(authz.NotificationPreferenceManage).Get("/me/notification-preferences", chay(m.h.xemTuyChon))
	ghi(authz.NotificationPreferenceManage).Patch("/me/notification-preferences", chay(m.h.suaTuyChon))
}
