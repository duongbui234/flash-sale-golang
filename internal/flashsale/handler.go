package flashsale

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/idempotency"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

type handler struct {
	qt  *quanTri
	mua *muaHang
	// idem là IdempotencyInterceptor của route mua.
	idem *idempotency.Service
	svc  interface {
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

// ── Quản trị ────────────────────────────────────────────────────────────────

// uuidPath là ParseUUIDPipe: trả cả giá trị lẫn chữ khách gửi.
func uuidPath(r *http.Request, ten string) (uuid.UUID, string, error) {
	s := chi.URLParam(r, ten)
	if !jsquery.PathUUID(s) {
		return uuid.UUID{}, "", loi{loai: httpx.ErrBadRequest, msg: jsquery.MsgPathUUID}
	}
	id, err := uuid.Parse(s)
	return id, s, err
}

func than(r *http.Request, s jsquery.SchemaThan) (jsquery.Than, error) {
	return s.Validate(jsbody.From(r.Context()))
}

// tra ghi lỗi, 201 (mọi @Post của Nest) hoặc 200.
func tra(w http.ResponseWriter, r *http.Request, status int, v any, err error) {
	switch {
	case err != nil:
		httpx.Fail(w, r, err)
	case status == http.StatusCreated:
		httpx.WriteCreated(w, v, "")
	default:
		httpx.WriteOK(w, v, "")
	}
}

func (h *handler) tao(loc *time.Location) http.HandlerFunc {
	schema := schemaTao(loc)
	return func(w http.ResponseWriter, r *http.Request) {
		t, err := than(r, schema)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		u, ok := authn.UserFrom(r.Context())
		if !ok || u == nil {
			httpx.Fail(w, r, errThieuUser)
			return
		}
		admin, err := uuid.Parse(u.ID)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		c, err := h.qt.Tao(r.Context(), admin, docTao(t), audit.NguonTu(r))
		tra(w, r, http.StatusCreated, c, err)
	}
}

func (h *handler) sua(loc *time.Location) http.HandlerFunc {
	schema := schemaSua(loc)
	return func(w http.ResponseWriter, r *http.Request) {
		// Path và thân cùng sai thì Nest trả lỗi của thân.
		t, err := than(r, schema)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		id, chu, err := uuidPath(r, "id")
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		c, err := h.qt.Sua(r.Context(), id, chu, docSua(t))
		tra(w, r, http.StatusOK, c, err)
	}
}

func (h *handler) themItem(w http.ResponseWriter, r *http.Request) {
	t, err := than(r, schemaThem) // thân trước path, như sua
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	id, chu, err := uuidPath(r, "id")
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	ds, err := docThem(t)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	items, err := h.qt.ThemItem(r.Context(), id, chu, ds)
	tra(w, r, http.StatusCreated, items, err)
}

// xoaItem: service trả void nên thân không có khoá data.
func (h *handler) xoaItem(w http.ResponseWriter, r *http.Request) {
	id, chu, err := uuidPath(r, "id")
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	_, item, err := uuidPath(r, "itemId")
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if err := h.qt.XoaItem(r.Context(), id, chu, item); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOKKhongData(w, "")
}

func (h *handler) lenLich(w http.ResponseWriter, r *http.Request) {
	id, chu, err := uuidPath(r, "id")
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	kq, err := h.qt.LenLich(r.Context(), id, chu, audit.NguonTu(r))
	tra(w, r, http.StatusCreated, kq, err)
}

func (h *handler) huy(w http.ResponseWriter, r *http.Request) {
	id, chu, err := uuidPath(r, "id")
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	kq, err := h.qt.Huy(r.Context(), id, chu, audit.NguonTu(r))
	tra(w, r, http.StatusCreated, kq, err)
}

// errThieuUser: route có guard JWT mà không có user trong ctx — lỗi nối dây.
var errThieuUser = errors.New("flashsale: thiếu user sau guard JWT")
