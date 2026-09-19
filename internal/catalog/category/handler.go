// internal/catalog/category/handler.go
//
// Chỉ làm việc HTTP (ADR-004 §5 luật 5): không chạm DB, không import pgx hay
// catalogdb — test/arch (L5-handler, L5-kieu) ép điều đó.
package category

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// msg khớp @ResponseMessage của category.controller.ts:22 (tree), :30
// (descendants) và :38 (breadcrumb).
const (
	msgTree        = "Lấy cây category thành công"
	msgDescendants = "Lấy descendants thành công"
	msgBreadcrumb  = "Lấy breadcrumb thành công"
)

// categoryService là phần service mà handler cần.
type categoryService interface {
	Tree(ctx context.Context) ([]*Node, error)
	Breadcrumb(ctx context.Context, id string) ([]*Category, error)
	Descendants(ctx context.Context, id string) ([]Descendant, error)
}

type handler struct{ svc categoryService }

func newHandler(svc categoryService) *handler { return &handler{svc: svc} }

// tree: GET /api/v1/categories/tree. Route không có DTO query nên query lạ bị
// bỏ qua; @Public() nên Authorization bị bỏ qua hoàn toàn (spec §9.1).
func (h *handler) tree(w http.ResponseWriter, r *http.Request) {
	nodes, err := h.svc.Tree(r.Context())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, nodes, msgTree)
}

// breadcrumb: GET /api/v1/categories/{id}/breadcrumb (category.controller.ts:
// 35-41, @Public(), không pipe). id đã được DecodePathParams (đầu
// guard.Set.Public) decode đúng một lần và không rỗng; handler chuyển NGUYÊN
// cho service — PG quyết định hợp lệ (spec §11.A).
func (h *handler) breadcrumb(w http.ResponseWriter, r *http.Request) {
	nodes, err := h.svc.Breadcrumb(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, nodes, msgBreadcrumb)
}

// descendants: GET /api/v1/categories/{id}/descendants (category.controller.
// ts:27-33, @Public(), không pipe). Như breadcrumb: id đã decode đúng một lần
// và không rỗng, chuyển NGUYÊN cho service.
func (h *handler) descendants(w http.ResponseWriter, r *http.Request) {
	ds, err := h.svc.Descendants(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, ds, msgDescendants)
}
