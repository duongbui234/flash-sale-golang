// internal/catalog/review/handler.go
//
// Chỉ làm việc HTTP (ADR-004 §5 luật 5): không chạm DB, không import pgx hay
// internal/platform/pg — test/arch (L5-handler, L5-kieu) ép điều đó. Vì vậy
// hạn truy vấn động (pg.TimeoutTruyVanDong) do module.go truyền vào.
package review

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// reviewService là phần service mà handler cần.
type reviewService interface {
	List(ctx context.Context, productID string, b BoLoc) (*Trang, error)
}

type handler struct {
	svc reviewService
	// han là hạn của truy vấn động quanh lời gọi service (spec SP1 §12.2,
	// S30): module.go truyền pg.TimeoutTruyVanDong.
	han time.Duration
}

func newHandler(svc reviewService, han time.Duration) *handler { return &handler{svc: svc, han: han} }

// loiPathUUID là BadRequestException của ParseUUIDPipe({version: undefined})
// trên productId: Is cho StatusFor ra 400, UserMessage là msg nguyên văn (mẫu
// validationErr của httpx/decode.go).
type loiPathUUID struct{}

func (loiPathUUID) Error() string        { return jsquery.MsgPathUUID }
func (loiPathUUID) Is(target error) bool { return target == httpx.ErrBadRequest }
func (loiPathUUID) UserMessage() string  { return jsquery.MsgPathUUID }

// list: GET /api/v1/products/{productId}/reviews (review.controller.ts:113-127,
// @Public(), không @ResponseMessage). Thứ tự của Nest (KS1c mảng reviews §1,
// C3): guard (Public() ở module.go: DecodePathParams rồi RateLimit theo IP)
// chạy trước handler; trong handler, ValidationPipe của query chạy TRƯỚC
// ParseUUIDPipe của path, nên lỗi query thắng lỗi path:
//
//  1. jsquery.Parse(r.URL.RawQuery) — query NGUYÊN VĂN, không url.ParseQuery —
//     rồi schemaBoLoc ⇒ 400 msg[0];
//  2. productId (đã decode một lần) theo regex lỏng của ParseUUIDPipe ⇒ 400
//     `Validation failed (uuid is expected)`; chuỗi vẫn đi NGUYÊN cho service
//     (chữ HOA hợp lệ, Postgres parse);
//  3. service dưới context có hạn h.han; hết hạn ⇒ 500 (ID-015).
func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	b, err := docBoLoc(jsquery.Parse(r.URL.RawQuery))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	productID := chi.URLParam(r, "productId")
	if !jsquery.PathUUID(productID) {
		httpx.Fail(w, r, loiPathUUID{})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.han)
	defer cancel()
	trang, err := h.svc.List(ctx, productID, b)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, trang, httpx.DefaultOKMessage)
}
