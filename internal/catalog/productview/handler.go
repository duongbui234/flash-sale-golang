// internal/catalog/productview/handler.go
package productview

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// loiPathUUID là BadRequestException của ParseUUIDPipe.
type loiPathUUID struct{}

func (loiPathUUID) Error() string        { return jsquery.MsgPathUUID }
func (loiPathUUID) Is(target error) bool { return target == httpx.ErrBadRequest }
func (loiPathUUID) UserMessage() string  { return jsquery.MsgPathUUID }

type handler struct{ svc *dungLai }

// dungLaiMot trả lại id đúng chữ khách gửi.
func (h *handler) dungLaiMot(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if !jsquery.PathUUID(id) {
		httpx.Fail(w, r, loiPathUUID{})
		return
	}
	if err := h.svc.Mot(r.Context(), id); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteCreated(w, struct {
		OK        bool   `json:"ok"`
		ProductID string `json:"productId"`
	}{true, id}, "")
}

func (h *handler) dungLaiTatCa(w http.ResponseWriter, r *http.Request) {
	lo, err := docCoLo(jsbody.From(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	dung, hong, err := h.svc.TatCa(r.Context(), lo)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteCreated(w, struct {
		Rebuilt int `json:"rebuilt"`
		Failed  int `json:"failed"`
	}{dung, hong}, "")
}
