package product

import (
	"context"
	"net/http"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

const msgTimSku = "Tìm SKU thành công"

type handlerTimSku struct {
	svc interface {
		Tim(ctx context.Context, tu *string, gioiHan int32) ([]SkuTim, error)
	}
	han time.Duration // module.go truyền pg.TimeoutTruyVanDong (ID-015)
}

// tim: GET /products/skus/search. JwtAuthGuard toàn cục và cục bộ, không quyền nào:
// mọi người đã đăng nhập đều gọi được (NB-164), nên câu quét cả bảng SKU phải có hạn.
func (h *handlerTimSku) tim(w http.ResponseWriter, r *http.Request) {
	tu, gioiHan, err := thamSoTimSku(jsquery.Parse(r.URL.RawQuery))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.han)
	defer cancel()
	ds, err := h.svc.Tim(ctx, tu, gioiHan)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, ds, msgTimSku)
}
