// internal/trading/refund/handler.go
//
// Chỉ làm việc HTTP (ADR-004 §5 luật 5): không chạm DB.
package refund

import (
	"context"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

type hoanService interface {
	CuaToi(ctx context.Context, uid uuid.UUID, b boLoc) (*Trang[YeuCau], error)
	CuaNguoi(ctx context.Context, uid uuid.UUID, id string) (*YeuCau, error)
	DanhSachAdmin(ctx context.Context, b boLoc) (*Trang[YeuCauAdmin], error)
	ChoAdmin(ctx context.Context, id string) (*YeuCauAdmin, error)
}

type handler struct{ svc hoanService }

// errThieuUser: route có guard JWT mà không có user trong ctx — lỗi nối dây.
var errThieuUser = errors.New("refund: thiếu user sau guard JWT")

func userID(r *http.Request) (uuid.UUID, error) {
	u, ok := authn.UserFrom(r.Context())
	if !ok || u == nil {
		return uuid.UUID{}, errThieuUser
	}
	return uuid.Parse(u.ID)
}

// tra ghi kết quả 200 với msg mặc định: không route nào của lát này có
// @ResponseMessage.
func tra[T any](w http.ResponseWriter, r *http.Request, v T, err error) {
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, v, "")
}

// pathID là ParseUUIDPipe trên {id}.
func pathID(r *http.Request) (string, error) {
	s := chi.URLParam(r, "id")
	if !jsquery.PathUUID(s) {
		return "", loiHTTP{loai: httpx.ErrBadRequest, msg: jsquery.MsgPathUUID}
	}
	return s, nil
}

func locTu(r *http.Request) (boLoc, error) {
	v, err := schemaList.Validate(jsquery.Parse(r.URL.RawQuery))
	if err != nil {
		return boLoc{}, err
	}
	return boLocTu(v), nil
}

func (h *handler) cuaToi(w http.ResponseWriter, r *http.Request) {
	b, err := locTu(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	uid, err := userID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	tr, err := h.svc.CuaToi(r.Context(), uid, b)
	tra(w, r, tr, err)
}

func (h *handler) mot(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	uid, err := userID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	y, err := h.svc.CuaNguoi(r.Context(), uid, id)
	tra(w, r, y, err)
}

func (h *handler) admin(w http.ResponseWriter, r *http.Request) {
	b, err := locTu(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	tr, err := h.svc.DanhSachAdmin(r.Context(), b)
	tra(w, r, tr, err)
}

func (h *handler) adminMot(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	y, err := h.svc.ChoAdmin(r.Context(), id)
	tra(w, r, y, err)
}
