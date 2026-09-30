// internal/search/handler_popular.go
//
// Chỉ làm việc HTTP (ADR-004 §5 luật 5): gọi service, ghi envelope. Không chạm
// Redis hay DB trực tiếp.
package search

import (
	"context"
	"net/http"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// popular: GET /api/v1/search/popular (search.controller.ts:64-69: @Public()
// cấp lớp, @TokenBucket({ name: 'popular' }), không @ResponseMessage). Guard
// (PublicTB("popular") ở module.go: DecodePathParams → RateLimit →
// TokenBucket) chạy trước; trong handler:
//
//  1. KHÔNG đọc r.URL.RawQuery, không jsquery: getPopular() không khai
//     @Query() nên ValidationPipe không thấy query, mọi query mà HTTP parser
//     nhận đều ra cùng thân (KS1d Pp bản sửa P1). Byte ≥ 0x80 thô trong query
//     thì Node trả 400 thân rỗng trước Express, Go trả 200 (mở rộng ID-010).
//  2. Service dưới context.WithoutCancel (S53): client ngắt giữa chừng không
//     đổi tác dụng phụ (SQL, SET v1).
//  3. `{"success":true,"data":{"items":…},"msg":"Thao tác thành công"}`.
//
// HEAD đi cùng handler (chimw.GetHead): chạy đủ bước — tiêu token, không
// mirror thì chạy SQL và SET như Nest — rồi net/http bỏ thân.
func (h *handler) popular(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.Popular(context.WithoutCancel(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, duLieuPopular{Items: items}, httpx.DefaultOKMessage)
}
