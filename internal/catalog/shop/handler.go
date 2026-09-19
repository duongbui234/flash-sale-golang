// internal/catalog/shop/handler.go
//
// Chỉ làm việc HTTP (ADR-004 §5 luật 5): không chạm DB, không import pgx hay
// catalogdb — test/arch (L5-handler, L5-kieu) ép điều đó.
package shop

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// msgGetPublic khớp @ResponseMessage của shop.controller.ts:110.
const msgGetPublic = "Lấy thông tin shop thành công"

// shopService là phần service mà handler cần.
type shopService interface {
	GetPublic(ctx context.Context, id string) (*Shop, error)
}

type handler struct{ svc shopService }

func newHandler(svc shopService) *handler { return &handler{svc: svc} }

// getPublic: GET /api/v1/shops/{id} (shop.controller.ts:107-113, @Public(),
// không pipe, không DTO query nên query lạ bị bỏ qua). id đã được
// DecodePathParams (đầu guard.Set.Public) decode đúng một lần và không rỗng;
// handler chuyển NGUYÊN cho service — PG quyết định hợp lệ (spec §11.A).
func (h *handler) getPublic(w http.ResponseWriter, r *http.Request) {
	s, err := h.svc.GetPublic(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, s, msgGetPublic)
}
