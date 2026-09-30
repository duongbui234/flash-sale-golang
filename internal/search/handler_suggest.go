// internal/search/handler_suggest.go
//
// Chỉ làm việc HTTP (ADR-004 §5 luật 5): đọc query bằng jsquery, gọi service,
// ghi envelope. Không chạm Redis, ES hay DB trực tiếp.
package search

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// searchService là phần service mà handler cần.
type searchService interface {
	Suggest(ctx context.Context, q string) (json.RawMessage, error)
	Popular(ctx context.Context) (json.RawMessage, error)
	TimKiem(ctx context.Context, d timKiemDTO) (json.RawMessage, error)
}

type handler struct {
	svc searchService
}

func newHandler(svc searchService) *handler { return &handler{svc: svc} }

// suggest: GET /api/v1/search/suggest (search.controller.ts:57-62: @Public()
// cấp lớp, @TokenBucket({ name: 'suggest' }), không @ResponseMessage). Guard
// (PublicTB("suggest") ở module.go: DecodePathParams → RateLimit →
// TokenBucket) chạy trước; trong handler:
//
//  1. jsquery.Parse(r.URL.RawQuery) — query NGUYÊN VĂN — rồi schemaSuggest ⇒
//     400 msg[0]. Lỗi validation vẫn đã tiêu token và có header X-RateLimit-*
//     (guard chạy trước pipe, như Nest).
//  2. Service dưới context.WithoutCancel (S53): client ngắt giữa chừng không
//     đổi tác dụng phụ (cache, khoá, lượt ES), như Node không theo dõi client
//     ngắt. Giá trị của ctx (cờ mirror, correlation id) giữ nguyên.
//  3. data là byte JSON service trả (cache hit trả nguyên byte) ⇒
//     `{"success":true,"data":…,"msg":"Thao tác thành công"}`.
//
// HEAD đi cùng handler (chimw.GetHead): chạy đủ bước, net/http bỏ thân.
func (h *handler) suggest(w http.ResponseWriter, r *http.Request) {
	q, err := docSuggest(jsquery.Parse(r.URL.RawQuery))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	data, err := h.svc.Suggest(context.WithoutCancel(r.Context()), q)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, data, httpx.DefaultOKMessage)
}
