package notification

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// loi là HttpException của Nest không kèm mã riêng.
type loi struct {
	loai error // sentinel httpx quyết status
	msg  string
}

func (e loi) Error() string       { return e.msg }
func (e loi) Is(t error) bool     { return t == e.loai }
func (e loi) UserMessage() string { return e.msg }

var (
	errKhongThay = loi{httpx.ErrNotFound, "Notification not found"}
	errPathUUID  = loi{httpx.ErrBadRequest, jsquery.MsgPathUUID}
	// errMangLong: phần tử của items là mảng, qua được DTO nhưng Prisma từ chối ⇒ 500.
	errMangLong  = errors.New("notification: phần tử tuỳ chọn là mảng")
	errThieuUser = errors.New("notification: thiếu user sau guard JWT")
)

type handler struct{ svc *dichVu }

// chay lấy người gọi rồi ghi kết quả của f: lỗi, hoặc 200 với thân f trả.
func chay(f func(r *http.Request, uid uuid.UUID) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, err := func() (any, error) {
			u, ok := authn.UserFrom(r.Context())
			if !ok || u == nil {
				return nil, errThieuUser
			}
			uid, err := uuid.Parse(u.ID)
			if err != nil {
				return nil, err
			}
			return f(r, uid)
		}()
		switch {
		case err != nil:
			httpx.Fail(w, r, err)
		case v == nil:
			w.WriteHeader(http.StatusNoContent)
		default:
			httpx.WriteOK(w, v, "")
		}
	}
}

func (h *handler) danhSach(r *http.Request, uid uuid.UUID) (any, error) {
	v, err := schemaDanhSach.Validate(jsquery.Parse(r.URL.RawQuery))
	if err != nil {
		return nil, err
	}
	return h.svc.DanhSach(r.Context(), uid, docLoc(v))
}

func (h *handler) soChuaDoc(r *http.Request, uid uuid.UUID) (any, error) {
	n, err := h.svc.SoChuaDoc(r.Context(), uid)
	return soDem{n}, err
}

func (h *handler) docMot(r *http.Request, uid uuid.UUID) (any, error) {
	chu := chi.URLParam(r, "id")
	if !jsquery.PathUUID(chu) {
		return nil, errPathUUID
	}
	id, err := uuid.Parse(chu)
	if err != nil {
		return nil, err
	}
	return nil, h.svc.DocMot(r.Context(), uid, id, chu)
}

func (h *handler) docHet(r *http.Request, uid uuid.UUID) (any, error) {
	n, err := h.svc.DocHet(r.Context(), uid)
	return soDem{n}, err
}

func (h *handler) xemTuyChon(r *http.Request, uid uuid.UUID) (any, error) {
	ds, err := h.svc.TuyChonCua(r.Context(), uid)
	return bangTuyChon{ds}, err
}

func (h *handler) suaTuyChon(r *http.Request, uid uuid.UUID) (any, error) {
	t, err := schemaSua.Validate(jsbody.From(r.Context()))
	if err != nil {
		return nil, err
	}
	ds, ok := docTuyChon(t)
	if !ok {
		return nil, errMangLong
	}
	if err := h.svc.SuaTuyChon(r.Context(), uid, ds); err != nil {
		return nil, err
	}
	return h.xemTuyChon(r, uid)
}
