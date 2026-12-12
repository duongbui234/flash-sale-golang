// internal/upload/module.go
package upload

import (
	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/storage"
)

type Deps struct {
	Storage *storage.Service
	Guards  guard.Set
}

type Module struct {
	h      *handler
	guards guard.Set
}

func New(d Deps) *Module { return &Module{h: &handler{kho: d.Storage}, guards: d.Guards} }

// Mount (SP3 lát 3d.2). Mọi route có @UseGuards(JwtAuthGuard, PoliciesGuard)
// ở method ⇒ JWT chạy lại (JWTLai) rồi quyền; upload:create cho
// presigned/confirm/delete, review:create cho review-image/review-video.
func (m *Module) Mount(r chi.Router) {
	tai := r.With(guard.KhongHuyCtx, m.guards.ProtectedCSRF(guard.JWTLai(), guard.Perm(authz.UploadCreate)))
	tai.Post("/upload/presigned", m.h.presigned)
	tai.Post("/upload/confirm", m.h.confirm)
	tai.Delete("/upload/{id}", m.h.xoa)
	rv := r.With(guard.KhongHuyCtx, m.guards.ProtectedCSRF(guard.JWTLai(), guard.Perm(authz.ReviewCreate)))
	rv.Post("/upload/review-image", m.h.media(storage.LoaiAnhReview))
	rv.Post("/upload/review-video", m.h.media(storage.LoaiVideoReview))
}
