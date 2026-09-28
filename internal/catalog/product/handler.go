// internal/catalog/product/handler.go
//
// Chỉ làm việc HTTP (ADR-004 §5 luật 5): không chạm DB, không import pgx,
// catalogdb hay internal/platform/pg — test/arch (L5-handler, L5-kieu) ép điều
// đó. Vì vậy hạn truy vấn động của listing (pg.TimeoutTruyVanDong) do
// module.go truyền vào.
package product

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// msgDetail khớp @ResponseMessage của product.controller.ts:88.
const msgDetail = "Lấy thông tin sản phẩm thành công"

// msgList khớp @ResponseMessage của product.controller.ts:59.
const msgList = "Lấy danh sách sản phẩm thành công"

// productService là phần service mà handler cần.
type productService interface {
	Detail(ctx context.Context, idOrSlug string) (*Detail, error)
	List(ctx context.Context, b BoLoc) (*TrangSanPham, error)
}

type handler struct {
	svc productService
	// han là hạn của truy vấn động quanh lời gọi List (spec SP1 §12.2, S30):
	// module.go truyền pg.TimeoutTruyVanDong. Detail chỉ chạy câu sqlc hằng,
	// không đặt hạn.
	han time.Duration
}

func newHandler(svc productService, han time.Duration) *handler { return &handler{svc: svc, han: han} }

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

// list: GET /api/v1/products (product.controller.ts:57-74, KHÔNG @Public()
// ⇒ cần JWT; không kiểm permission). Guard toàn cục JwtAuthGuard →
// RateLimitGuard của Nest (Protected() ở module.go: authn rồi RateLimit theo
// userId) chạy TRƯỚC ValidationPipe, nên thiếu token hay token hỏng mà query
// sai vẫn là 401, và request 400 đã ghi key rate limit (KS1c mảng listing §1,
// §6). Trong handler:
//
//  1. jsquery.Parse(r.URL.RawQuery) — query NGUYÊN VĂN, không url.ParseQuery —
//     rồi schemaBoLoc ⇒ 400 msg[0];
//  2. service dưới context có hạn h.han; hết hạn ⇒ 500 (ID-015).
func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	b, err := docBoLoc(jsquery.Parse(r.URL.RawQuery))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.han)
	defer cancel()
	trang, err := h.svc.List(ctx, b)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, trang, msgList)
}
