// internal/iam/sellerapp/handler.go
//
// Chỉ làm việc HTTP (ADR-004 §5 luật 5): không chạm DB, không import pgx hay
// iamdb.
package sellerapp

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
)

// seller-application.controller.ts không có @ResponseMessage nào: mọi route
// dùng msg mặc định của TransformInterceptor (msg rỗng ⇒ httpx mặc định).
const msgMacDinh = ""

type donService interface {
	Apply(ctx context.Context, userID string, in NopDon) (*Don, error)
	Approve(ctx context.Context, id, adminID string, ng audit.Nguon) (*KetQuaDuyet, error)
	Reject(ctx context.Context, id, adminID, reason string, ng audit.Nguon) (*Don, error)
	Mine(ctx context.Context, userID string) (*Don, error)
	Pending(ctx context.Context) ([]*Don, error)
}

type handler struct{ svc donService }

// userID: req.user.id — guard JWT đã gắn user; thiếu là lỗi nối dây ⇒ 500.
func userID(r *http.Request) (string, bool) {
	u, ok := authn.UserFrom(r.Context())
	if !ok || u == nil {
		return "", false
	}
	return u.ID, true
}

// apply: POST /api/v1/seller-application/apply ⇒ 201.
func (h *handler) apply(w http.ResponseWriter, r *http.Request) {
	than, err := schemaApply.Validate(jsbody.From(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	uid, ok := userID(r)
	if !ok {
		httpx.Fail(w, r, errThieuUser)
		return
	}
	d, err := h.svc.Apply(r.Context(), uid, nopTuThan(than))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteCreated(w, d, msgMacDinh)
}

// mine: GET /api/v1/seller-application/me — không có đơn ⇒ data null.
func (h *handler) mine(w http.ResponseWriter, r *http.Request) {
	uid, ok := userID(r)
	if !ok {
		httpx.Fail(w, r, errThieuUser)
		return
	}
	d, err := h.svc.Mine(r.Context(), uid)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if d == nil {
		httpx.WriteOK(w, nil, msgMacDinh)
		return
	}
	httpx.WriteOK(w, d, msgMacDinh)
}

// pending: GET /api/v1/seller-application/pending.
func (h *handler) pending(w http.ResponseWriter, r *http.Request) {
	ds, err := h.svc.Pending(r.Context())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, ds, msgMacDinh)
}

// approve: PATCH /api/v1/seller-application/{id}/approve — không DTO, thân
// bị bỏ qua. id đã DecodePathParams; chuyển NGUYÊN cho service.
func (h *handler) approve(w http.ResponseWriter, r *http.Request) {
	uid, ok := userID(r)
	if !ok {
		httpx.Fail(w, r, errThieuUser)
		return
	}
	ng := audit.NguonTu(r)
	kq, err := h.svc.Approve(r.Context(), chi.URLParam(r, "id"), uid, ng)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, kq, msgMacDinh)
}

// reject: PATCH /api/v1/seller-application/{id}/reject.
func (h *handler) reject(w http.ResponseWriter, r *http.Request) {
	than, err := schemaReject.Validate(jsbody.From(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	uid, ok := userID(r)
	if !ok {
		httpx.Fail(w, r, errThieuUser)
		return
	}
	ng := audit.NguonTu(r)
	d, err := h.svc.Reject(r.Context(), chi.URLParam(r, "id"), uid, than.Lay("reason").ChuoiUTF8(), ng)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, d, msgMacDinh)
}
