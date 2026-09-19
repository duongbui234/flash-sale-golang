// internal/catalog/category/handler.go
//
// Chỉ làm việc HTTP (ADR-004 §5 luật 5): không chạm DB, không import pgx hay
// catalogdb — test/arch (L5-handler, L5-kieu) ép điều đó.
package category

import (
	"context"
	"net/http"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// msgTree khớp @ResponseMessage của category.controller.ts:22.
const msgTree = "Lấy cây category thành công"

// treeService là phần service mà handler cần.
type treeService interface {
	Tree(ctx context.Context) ([]*Node, error)
}

type handler struct{ svc treeService }

func newHandler(svc treeService) *handler { return &handler{svc: svc} }

// tree: GET /api/v1/categories/tree. Route không có DTO query nên query lạ bị
// bỏ qua; @Public() nên Authorization bị bỏ qua hoàn toàn (spec §9.1).
func (h *handler) tree(w http.ResponseWriter, r *http.Request) {
	nodes, err := h.svc.Tree(r.Context())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteOK(w, nodes, msgTree)
}
