// internal/trading/order/handler.go
//
// Chỉ làm việc HTTP (ADR-004 §5 luật 5): không chạm DB.
package order

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

type donService interface {
	DanhSach(ctx context.Context, uid uuid.UUID, b boLoc) (*TrangDon, error)
	ThongKe(ctx context.Context, u nguoi) (json.RawMessage, error)
	ChiTiet(ctx context.Context, id string, u nguoi) (*Don[DongChiTiet], error)
	DongThoiGian(ctx context.Context, id string, u nguoi) ([]LichSu, error)
}

type handler struct{ svc donService }

func nguoiTu(r *http.Request) (nguoi, error) {
	u, ok := authn.UserFrom(r.Context())
	if !ok || u == nil {
		return nguoi{}, errThieuUser
	}
	id, err := uuid.Parse(u.ID)
	if err != nil {
		return nguoi{}, err
	}
	return nguoi{ID: id, Role: u.Role}, nil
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

func (h *handler) danhSach(w http.ResponseWriter, r *http.Request) {
	v, err := schemaList.Validate(jsquery.Parse(r.URL.RawQuery))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	u, err := nguoiTu(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	tr, err := h.svc.DanhSach(r.Context(), u.ID, boLocTu(v))
	tra(w, r, tr, err)
}

func (h *handler) thongKe(w http.ResponseWriter, r *http.Request) {
	u, err := nguoiTu(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	kq, err := h.svc.ThongKe(r.Context(), u)
	tra(w, r, kq, err)
}

// idVaNguoi là ParseUUIDPipe trên {id} (giữ nguyên văn) rồi req.user.
func idVaNguoi(r *http.Request) (string, nguoi, error) {
	id := chi.URLParam(r, "id")
	if !jsquery.PathUUID(id) {
		return "", nguoi{}, loiPathUUID()
	}
	u, err := nguoiTu(r)
	return id, u, err
}

func (h *handler) chiTiet(w http.ResponseWriter, r *http.Request) {
	id, u, err := idVaNguoi(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	d, err := h.svc.ChiTiet(r.Context(), id, u)
	tra(w, r, d, err)
}

func (h *handler) dongThoiGian(w http.ResponseWriter, r *http.Request) {
	id, u, err := idVaNguoi(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	ls, err := h.svc.DongThoiGian(r.Context(), id, u)
	tra(w, r, ls, err)
}
