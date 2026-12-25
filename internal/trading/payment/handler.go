// internal/trading/payment/handler.go
//
// Chỉ làm việc HTTP (ADR-004 §5 luật 5): không chạm DB.
package payment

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

type paymentService interface {
	CuaNguoi(ctx context.Context, id string, uid uuid.UUID) (*ThanhToan, error)
	DanhSachAdmin(ctx context.Context, b boLoc) ([]ThanhToanAdmin, error)
	GiaoDich(ctx context.Context, id string) ([]GiaoDich, error)
}

type handler struct {
	svc  paymentService
	cong []Cong
}

// errThieuUser: route có guard JWT mà không có user trong ctx — lỗi nối dây.
var errThieuUser = errors.New("payment: thiếu user sau guard JWT")

// tra ghi kết quả 200 với msg mặc định: không route nào của lát này có
// @ResponseMessage.
func tra[T any](w http.ResponseWriter, r *http.Request, v T, err error) {
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, v, "")
}

// pathID là ParseUUIDPipe trên {id}: trả chuỗi nguyên văn (Nest in lại nó).
func pathID(r *http.Request) (string, error) {
	s := chi.URLParam(r, "id")
	if !jsquery.PathUUID(s) {
		return "", loiHTTP{loai: httpx.ErrBadRequest, msg: jsquery.MsgPathUUID}
	}
	return s, nil
}

func (h *handler) cacCong(w http.ResponseWriter, r *http.Request) { tra(w, r, h.cong, nil) }

func (h *handler) chiTiet(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	u, ok := authn.UserFrom(r.Context())
	if !ok || u == nil {
		httpx.Fail(w, r, errThieuUser)
		return
	}
	uid, err := uuid.Parse(u.ID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	t, err := h.svc.CuaNguoi(r.Context(), id, uid)
	tra(w, r, t, err)
}

func (h *handler) danhSachAdmin(w http.ResponseWriter, r *http.Request) {
	v, err := schemaAdmin.Validate(jsquery.Parse(r.URL.RawQuery))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	ds, err := h.svc.DanhSachAdmin(r.Context(), boLocTu(v))
	tra(w, r, ds, err)
}

func (h *handler) giaoDich(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	ds, err := h.svc.GiaoDich(r.Context(), id)
	tra(w, r, ds, err)
}

// vnpayReturn: @SkipResponseTransform ⇒ JSON trần.
func (h *handler) vnpayReturn(w http.ResponseWriter, r *http.Request) {
	httpx.WriteRaw(w, http.StatusOK, traVNPay(jsquery.Parse(r.URL.RawQuery)), "application/json; charset=utf-8")
}
