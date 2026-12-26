package flashsale

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

type handler struct {
	svc interface {
		DanhSach(ctx context.Context, b boLoc) ([]ChienDich[Item], error)
		ChiTiet(ctx context.Context, idHaySlug string) (any, error)
	}
}

func ketThuc(w http.ResponseWriter, r *http.Request, v any, err error) {
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, v, httpx.DefaultOKMessage)
}

func (h *handler) danhSach(w http.ResponseWriter, r *http.Request) {
	b, err := docBoLoc(jsquery.Parse(r.URL.RawQuery))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	ds, err := h.svc.DanhSach(r.Context(), b)
	ketThuc(w, r, ds, err)
}

// chiTiet không có DTO query: khoá lạ bị bỏ qua.
func (h *handler) chiTiet(w http.ResponseWriter, r *http.Request) {
	ct, err := h.svc.ChiTiet(r.Context(), chi.URLParam(r, "idOrSlug"))
	ketThuc(w, r, ct, err)
}
