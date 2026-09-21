// internal/catalog/product/handler.go
//
// Chỉ làm việc HTTP (ADR-004 §5 luật 5): không chạm DB, không import pgx hay
// catalogdb — test/arch (L5-handler, L5-kieu) ép điều đó.
package product

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// msgDetail khớp @ResponseMessage của product.controller.ts:88.
const msgDetail = "Lấy thông tin sản phẩm thành công"

// detailService là phần service mà handler cần.
type detailService interface {
	Detail(ctx context.Context, idOrSlug string) (*Detail, error)
}

type handler struct{ svc detailService }

func newHandler(svc detailService) *handler { return &handler{svc: svc} }

// detail: GET /api/v1/products/{idOrSlug} (product.controller.ts:86-114,
// KHÔNG @Public() ⇒ cần JWT; không pipe, không DTO query nên query lạ bị bỏ
// qua). idOrSlug đã được DecodePathParams (đầu guard.Set.Protected) decode
// đúng một lần và không rỗng; handler chuyển NGUYÊN cho service — service tự
// chọn nhánh id hay slug (spec §11.B).
func (h *handler) detail(w http.ResponseWriter, r *http.Request) {
	d, err := h.svc.Detail(r.Context(), chi.URLParam(r, "idOrSlug"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, d, msgDetail)
}
