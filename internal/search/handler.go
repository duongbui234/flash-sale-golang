// internal/search/handler.go
//
// Chỉ làm việc HTTP (ADR-004 §5 luật 5): đọc query bằng jsquery, gọi service,
// ghi envelope. Không chạm Redis, ES hay DB trực tiếp.
package search

import (
	"context"
	"net/http"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// search: GET /api/v1/search (search.controller.ts:38-39 @Public() cấp lớp;
// :47-55 @Get() @TokenBucket({ name: 'search' }) doSearch, không
// @ResponseMessage; spec SP1 §13.B "Luồng"). Guard (PublicTB("search") ở module.go: DecodePathParams →
// RateLimit → TokenBucket) chạy trước; trong handler:
//
//  1. docTimKiem(jsquery.Parse(r.URL.RawQuery)) — query NGUYÊN VĂN — ⇒ 400
//     msg[0] như ValidationPipe. Lỗi validation vẫn đã tiêu token và có
//     header X-RateLimit-* (guard chạy trước pipe, như Nest).
//  2. Service dưới context.WithoutCancel (S53): client ngắt giữa chừng không
//     đổi tác dụng phụ (failure của breaker, cache, khoá, search_log), như
//     Node không theo dõi client ngắt. Giá trị của ctx (cờ mirror,
//     correlation id) giữ nguyên.
//  3. `{"success":true,"data":…,"msg":"Thao tác thành công"}`; data là byte
//     JSON service trả (cache hit trả nguyên byte).
//
// HEAD đi cùng handler (chimw.GetHead): chạy đủ bước — tiêu token, gọi ES,
// ghi cache và search_log như Nest (NB-013) — rồi net/http bỏ thân.
func (h *handler) search(w http.ResponseWriter, r *http.Request) {
	d, err := docTimKiem(jsquery.Parse(r.URL.RawQuery))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	data, err := h.svc.TimKiem(context.WithoutCancel(r.Context()), d)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, data, httpx.DefaultOKMessage)
}
