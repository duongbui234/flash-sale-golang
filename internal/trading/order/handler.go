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

	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/idempotency"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

type donService interface {
	DanhSach(ctx context.Context, uid uuid.UUID, b boLoc) (*TrangDon, error)
	ThongKe(ctx context.Context, u nguoi) (json.RawMessage, error)
	ChiTiet(ctx context.Context, id string, u nguoi) (*Don[DongChiTiet], error)
	DongThoiGian(ctx context.Context, id string, u nguoi) ([]LichSu, error)
}

type thaoTacService interface {
	Huy(ctx context.Context, id string, u nguoi, lyDo jsbody.Value, ng audit.Nguon) (KetQuaChuyen, error)
	XacNhan(ctx context.Context, id string, u nguoi) (KetQuaChuyen, error)
	Giao(ctx context.Context, id string, u nguoi, vanDon json.RawMessage) (KetQuaChuyen, error)
	DaNhan(ctx context.Context, id string, u nguoi) (*KetQuaNhan, error)
}

type handler struct {
	svc  donService
	tt   thaoTacService
	idem *idempotency.Service
}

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

// tra ghi kết quả 200 với msg mặc định: không route đọc nào có @ResponseMessage.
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

// khongThan là DTO của route không khai @Body: nhận mọi thân.
var khongThan *jsquery.SchemaThan

// thaoTac bọc một route /orders/{id}/<duoi> có @UseIdempotency. Khoá được giữ
// trước, rồi thân, rồi id: cùng thứ tự báo lỗi với interceptor và các pipe của Nest.
func (h *handler) thaoTac(w http.ResponseWriter, r *http.Request, duoi string, status int, msg string, sc *jsquery.SchemaThan,
	chay func(ctx context.Context, id string, u nguoi, than jsquery.Than) (any, error)) {
	u, err := nguoiTu(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	h.idem.Chay(w, r, u.ID.String(), "/api/v1/orders/:id/"+duoi, true, status, msg, func() (any, error) {
		var than jsquery.Than
		if sc != nil {
			var err error
			if than, err = sc.Validate(jsbody.From(r.Context())); err != nil {
				return nil, err
			}
		}
		id, u, err := idVaNguoi(r)
		if err != nil {
			return nil, err
		}
		return chay(r.Context(), id, u, than)
	})
}

func (h *handler) huy(w http.ResponseWriter, r *http.Request) {
	h.thaoTac(w, r, "cancel", http.StatusCreated, "Đã hủy đơn hàng", &schemaHuy, func(ctx context.Context, id string, u nguoi, than jsquery.Than) (any, error) {
		return h.tt.Huy(ctx, id, u, lyDoHuy(than), audit.NguonTu(r))
	})
}

func (h *handler) xacNhan(w http.ResponseWriter, r *http.Request) {
	h.thaoTac(w, r, "confirm", http.StatusOK, "Đã xác nhận đơn hàng", khongThan, func(ctx context.Context, id string, u nguoi, _ jsquery.Than) (any, error) {
		return h.tt.XacNhan(ctx, id, u)
	})
}

func (h *handler) giao(w http.ResponseWriter, r *http.Request) {
	h.thaoTac(w, r, "ship", http.StatusOK, "Đã giao đơn cho vận chuyển", &schemaGiao, func(ctx context.Context, id string, u nguoi, than jsquery.Than) (any, error) {
		return h.tt.Giao(ctx, id, u, metadataGiao(than))
	})
}

func (h *handler) daNhan(w http.ResponseWriter, r *http.Request) {
	h.thaoTac(w, r, "confirm-delivered", http.StatusCreated, "Đã xác nhận nhận hàng", khongThan, func(ctx context.Context, id string, u nguoi, _ jsquery.Than) (any, error) {
		return h.tt.DaNhan(ctx, id, u)
	})
}
