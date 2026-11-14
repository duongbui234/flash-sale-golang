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
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
)

// msg khớp @ResponseMessage của category.controller.ts:22 (tree), :30
// (descendants), :38 (breadcrumb), :47 (create), :57 (update), :67 (move),
// :77 (delete).
const (
	msgTree        = "Lấy cây category thành công"
	msgDescendants = "Lấy descendants thành công"
	msgBreadcrumb  = "Lấy breadcrumb thành công"
	msgTao         = "Tạo category thành công"
	msgSua         = "Cập nhật category thành công"
	msgChuyen      = "Chuyển category thành công"
	msgXoa         = "Xoá category thành công"
)

// categoryService là phần service mà handler cần.
type categoryService interface {
	Create(ctx context.Context, in TaoCategory) (*Category, error)
	Update(ctx context.Context, id string, in SuaCategory) (*Category, error)
	Move(ctx context.Context, id string, cha Truong[string]) (*Category, error)
	Delete(ctx context.Context, id string) (string, error)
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

// ── Ghi (SP3 lát 3a, spec SP3 §3.2, §5) ─────────────────────────────────────
// Thân lấy từ jsbody.From (body-parser của Nest, dựng sau chuỗi guard) qua
// schema của DTO (ValidationPipe toàn cục). id đã DecodePathParams; chuyển
// NGUYÊN cho service — PG quyết định hợp lệ.

// create: POST /api/v1/categories (category.controller.ts:43-51) ⇒ 201.
func (h *handler) create(w http.ResponseWriter, r *http.Request) {
	than, err := schemaTao.Validate(jsbody.From(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	c, err := h.svc.Create(r.Context(), taoTuThan(than))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteCreated(w, c, msgTao)
}

// update: PATCH /api/v1/categories/{id} (:53-61) ⇒ 200.
func (h *handler) update(w http.ResponseWriter, r *http.Request) {
	than, err := schemaSua.Validate(jsbody.From(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	c, err := h.svc.Update(r.Context(), chi.URLParam(r, "id"), suaTuThan(than))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, c, msgSua)
}

// move: PATCH /api/v1/categories/{id}/move (:63-71) ⇒ 200.
func (h *handler) move(w http.ResponseWriter, r *http.Request) {
	than, err := schemaChuyen.Validate(jsbody.From(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	c, err := h.svc.Move(r.Context(), chi.URLParam(r, "id"), chuyenTuThan(than))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, c, msgChuyen)
}

// duLieuXoa là `return { id }` của delete: id THÔ từ path.
type duLieuXoa struct {
	ID string `json:"id"`
}

// remove: DELETE /api/v1/categories/{id} (:73-81) ⇒ 200; không DTO nên thân
// bị bỏ qua.
func (h *handler) remove(w http.ResponseWriter, r *http.Request) {
	id, err := h.svc.Delete(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, duLieuXoa{ID: id}, msgXoa)
}
