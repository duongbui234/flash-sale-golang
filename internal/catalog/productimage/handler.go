// internal/catalog/productimage/handler.go
//
// Chỉ làm việc HTTP (ADR-004 §5 luật 5): không chạm DB, không import pgx hay
// catalogdb — test/arch (L5-handler, L5-kieu) ép điều đó.
package productimage

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// msgList khớp @ResponseMessage của product-image.controller.ts:32.
const msgList = "Lấy danh sách ảnh sản phẩm thành công"

// imageService là phần service mà handler cần.
type imageService interface {
	List(ctx context.Context, productID string) ([]Image, error)
}

type handler struct{ svc imageService }

func newHandler(svc imageService) *handler { return &handler{svc: svc} }

// list: GET /api/v1/products/{productId}/images
// (product-image.controller.ts:29-37, @Public(), không pipe, không DTO query
// nên query lạ bị bỏ qua). productId đã được DecodePathParams (đầu
// guard.Set.Public) decode đúng một lần và không rỗng; handler chuyển NGUYÊN
// cho service — PG quyết định hợp lệ (spec §11.A).
func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	imgs, err := h.svc.List(r.Context(), chi.URLParam(r, "productId"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, imgs, msgList)
}
