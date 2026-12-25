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

	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/idempotency"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

type hoanService interface {
	CuaToi(ctx context.Context, uid uuid.UUID, b boLoc) (*Trang[YeuCau], error)
	CuaNguoi(ctx context.Context, uid uuid.UUID, id string) (*YeuCau, error)
	DanhSachAdmin(ctx context.Context, b boLoc) (*Trang[YeuCauAdmin], error)
	ChoAdmin(ctx context.Context, id string) (*YeuCauAdmin, error)
}

type ghiService interface {
	Tao(ctx context.Context, uid uuid.UUID, donID string, y yeuCauMoi, ng audit.Nguon) (*YeuCau, error)
	Huy(ctx context.Context, uid uuid.UUID, ycID string, ng audit.Nguon) (*YeuCau, error)
	Duyet(ctx context.Context, admin uuid.UUID, ycID string, ghiChu *string, ip string, ng audit.Nguon) (*YeuCau, error)
	TuChoi(ctx context.Context, admin uuid.UUID, ycID string, ghiChu jsbody.Value, ng audit.Nguon) (*YeuCau, error)
}

type handler struct {
	svc  hoanService
	ghi  ghiService
	idem *idempotency.Service
}

// errThieuUser: route có guard JWT mà không có user trong ctx — lỗi nối dây.
var errThieuUser = errors.New("refund: thiếu user sau guard JWT")

func userID(r *http.Request) (uuid.UUID, error) {
	u, ok := authn.UserFrom(r.Context())
	if !ok || u == nil {
		return uuid.UUID{}, errThieuUser
	}
	return uuid.Parse(u.ID)
}

// tra ghi kết quả 200 với msg mặc định: không route nào của module có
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

// doc kiểm thân (sc nil ⇒ route không khai @Body) rồi id: cùng thứ tự báo lỗi với các
// pipe của Nest.
func doc(r *http.Request, sc *jsquery.SchemaThan) (id string, t jsquery.Than, err error) {
	if sc != nil {
		if t, err = sc.Validate(jsbody.From(r.Context())); err != nil {
			return "", t, err
		}
	}
	id, err = pathID(r)
	return id, t, err
}

func (h *handler) tao(w http.ResponseWriter, r *http.Request) {
	uid, err := userID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	id, t, err := doc(r, &schemaTao)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	y, err := h.ghi.Tao(r.Context(), uid, id, yeuCauMoiTu(t), audit.NguonTu(r))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteCreated(w, y, "")
}

func (h *handler) huy(w http.ResponseWriter, r *http.Request) {
	uid, err := userID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	id, _, err := doc(r, nil)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	y, err := h.ghi.Huy(r.Context(), uid, id, audit.NguonTu(r))
	tra(w, r, y, err)
}

// duyet: @UseIdempotency bắt buộc; khoá được giữ trước khi kiểm thân.
func (h *handler) duyet(w http.ResponseWriter, r *http.Request) {
	uid, err := userID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	h.idem.Chay(w, r, uid.String(), "/api/v1/admin/refund-requests/:id/approve", true, http.StatusOK, "", func() (any, error) {
		id, t, err := doc(r, &schemaDuyet)
		if err != nil {
			return nil, err
		}
		var ghiChu *string
		if v := t.Lay("adminNote"); v.Kieu() == jsbody.KieuChuoi {
			s := v.ChuoiUTF8()
			ghiChu = &s
		}
		return h.ghi.Duyet(r.Context(), uid, id, ghiChu, httpx.ChuoiHeaderNode(httpx.ClientIP(r)), audit.NguonTu(r))
	})
}

func (h *handler) tuChoi(w http.ResponseWriter, r *http.Request) {
	uid, err := userID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	id, t, err := doc(r, &schemaTuChoi)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	y, err := h.ghi.TuChoi(r.Context(), uid, id, t.Lay("adminNote"), audit.NguonTu(r))
	tra(w, r, y, err)
}
