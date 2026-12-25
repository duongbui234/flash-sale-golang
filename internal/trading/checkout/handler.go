// internal/trading/checkout/handler.go
//
// Chỉ làm việc HTTP (ADR-004 §5 luật 5): không chạm DB.
package checkout

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
)

type checkoutService interface {
	XemTruoc(ctx context.Context, uid uuid.UUID, ma []string) (*XemTruoc, error)
}

type handler struct{ svc checkoutService }

// errThieuUser: route có guard JWT mà không có user trong ctx — lỗi nối dây.
var errThieuUser = errors.New("checkout: thiếu user sau guard JWT")

func userID(r *http.Request) (uuid.UUID, error) {
	u, ok := authn.UserFrom(r.Context())
	if !ok || u == nil {
		return uuid.UUID{}, errThieuUser
	}
	return uuid.Parse(u.ID)
}

// xemTruoc: POST /checkout/preview-discount ⇒ 201 (mặc định của @Post).
func (h *handler) xemTruoc(w http.ResponseWriter, r *http.Request) {
	than, err := schemaXemTruoc.Validate(jsbody.From(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	uid, err := userID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var ma []string
	for _, v := range than.Lay("couponCodes").Mang() {
		ma = append(ma, v.ChuoiUTF8())
	}
	x, err := h.svc.XemTruoc(r.Context(), uid, ma)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteCreated(w, x, httpx.DefaultOKMessage)
}
