package review

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/idempotency"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// Route ghi và route danh sách có auth của review (SP3 lát 3g). Không route
// nào có @ResponseMessage ⇒ DefaultOKMessage.

var errThieuUser = errors.New("review: thiếu user sau guard JWT")

type ghiService interface {
	Tao(ctx context.Context, t jsquery.Than, userID string) (*Review, error)
	Sua(ctx context.Context, id string, t jsquery.Than, userID string) (*Review, error)
	Xoa(ctx context.Context, id, userID string) error
	BaoCao(ctx context.Context, id string, t jsquery.Than, userID string) error
	Vote(ctx context.Context, id, userID string) (*KetQuaVote, error)
	BoVote(ctx context.Context, id, userID string) (*KetQuaBoVote, error)
	PhanHoi(ctx context.Context, id string, t jsquery.Than, sellerID string) (*Review, error)
	KiemDuyet(ctx context.Context, id string, t jsquery.Than) (*Review, error)
}

type docService interface {
	ListUser(ctx context.Context, userID string, b BoLoc) (*Trang, error)
	ListShop(ctx context.Context, ownerID string, b BoLoc) (*Trang, error)
	Queue(ctx context.Context, b BoLoc) (*Trang, error)
}

// idemService là phần IdempotencyInterceptor mà route @UseIdempotency dùng.
type idemService interface {
	Bat(ctx context.Context, r *http.Request, userID, mauRoute string, batBuoc bool) (*idempotency.Phien, *idempotency.Replay, error)
}

type handlerGhi struct {
	svc  ghiService
	doc  docService
	idem idemService
	han  time.Duration
}

func userID(r *http.Request) (string, error) {
	u, co := authn.UserFrom(r.Context())
	if !co || u == nil {
		return "", errThieuUser
	}
	return u.ID, nil
}

// pathID = ParseUUIDPipe({ version: undefined }) trên :id.
func pathID(r *http.Request) (string, error) {
	id := chi.URLParam(r, "id")
	if !jsquery.PathUUID(id) {
		return "", loiPathUUID{}
	}
	return id, nil
}

// ── danh sách ────────────────────────────────────────────────────────────

func (h *handlerGhi) danhSach(w http.ResponseWriter, r *http.Request, f func(context.Context, string, BoLoc) (*Trang, error)) {
	b, err := docBoLoc(jsquery.Parse(r.URL.RawQuery))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	uid, err := userID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.han)
	defer cancel()
	trang, err := f(ctx, uid, b)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, trang, httpx.DefaultOKMessage)
}

// listMine: GET /reviews/me.
func (h *handlerGhi) listMine(w http.ResponseWriter, r *http.Request) {
	h.danhSach(w, r, h.doc.ListUser)
}

// listShop: GET /seller/reviews.
func (h *handlerGhi) listShop(w http.ResponseWriter, r *http.Request) {
	h.danhSach(w, r, h.doc.ListShop)
}

// queue: GET /admin/reviews/queue.
func (h *handlerGhi) queue(w http.ResponseWriter, r *http.Request) {
	h.danhSach(w, r, func(ctx context.Context, _ string, b BoLoc) (*Trang, error) { return h.doc.Queue(ctx, b) })
}

// ── idempotency ──────────────────────────────────────────────────────────

// voiIdem bọc phần sau guard của một route @UseIdempotency: Bat (thiếu khoá
// khi bắt buộc ⇒ 400; đã xong ⇒ replay status + data cũ), rồi chạy (pipe +
// handler); lỗi ⇒ release rồi lỗi; thành công ⇒ complete(status, data) — lỗi
// complete ⇒ release rồi 500.
func (h *handlerGhi) voiIdem(w http.ResponseWriter, r *http.Request, mau string, batBuoc bool, status int,
	chay func(uid string) (any, error)) {
	uid, err := userID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	ph, rep, err := h.idem.Bat(r.Context(), r, uid, mau, batBuoc)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if rep != nil {
		ghiPhatLai(w, rep)
		return
	}
	v, err := chay(uid)
	if err != nil {
		if ph != nil {
			ph.Nha(r.Context())
		}
		httpx.Fail(w, r, err)
		return
	}
	if ph != nil {
		b, err := json.Marshal(v)
		if err == nil {
			err = ph.Xong(r.Context(), status, b)
		}
		if err != nil {
			ph.Nha(r.Context())
			httpx.Fail(w, r, err)
			return
		}
	}
	if status == http.StatusCreated {
		httpx.WriteCreated(w, v, httpx.DefaultOKMessage)
		return
	}
	httpx.WriteOK(w, v, httpx.DefaultOKMessage)
}

// ghiPhatLai: `response.status(cached.statusCode); return of(responseBody)`
// rồi TransformInterceptor bọc ResponseDto.success(data).
func ghiPhatLai(w http.ResponseWriter, rep *idempotency.Replay) {
	var b bytes.Buffer
	b.WriteString(`{"success":true,"data":`)
	if rep.Data == nil {
		b.WriteString("null")
	} else {
		b.Write(rep.Data)
	}
	b.WriteString(`,"msg":`)
	m, _ := json.Marshal(httpx.DefaultOKMessage)
	b.Write(m)
	b.WriteByte('}')
	httpx.WriteRaw(w, rep.Status, b.Bytes(), "application/json; charset=utf-8")
}

// ── route ghi ────────────────────────────────────────────────────────────

// create: POST /reviews (201, @UseIdempotency() bắt buộc).
func (h *handlerGhi) create(w http.ResponseWriter, r *http.Request) {
	h.voiIdem(w, r, "/api/v1/reviews", true, http.StatusCreated, func(uid string) (any, error) {
		t, err := schemaTao.Validate(jsbody.From(r.Context()))
		if err != nil {
			return nil, err
		}
		return h.svc.Tao(r.Context(), t, uid)
	})
}

// update: PATCH /reviews/:id (200, @UseIdempotency({ required: false })).
// Thân trước path (cùng thứ tự với PATCH của lát 3f).
func (h *handlerGhi) update(w http.ResponseWriter, r *http.Request) {
	h.voiIdem(w, r, "/api/v1/reviews/:id", false, http.StatusOK, func(uid string) (any, error) {
		t, err := schemaSua.Validate(jsbody.From(r.Context()))
		if err != nil {
			return nil, err
		}
		id, err := pathID(r)
		if err != nil {
			return nil, err
		}
		return h.svc.Sua(r.Context(), id, t, uid)
	})
}

// remove: DELETE /reviews/:id (204, không thân).
func (h *handlerGhi) remove(w http.ResponseWriter, r *http.Request) {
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
	if err := h.svc.Xoa(r.Context(), id, uid); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// report: POST /reviews/:id/reports (204).
func (h *handlerGhi) report(w http.ResponseWriter, r *http.Request) {
	t, err := schemaBaoCao.Validate(jsbody.From(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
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
	if err := h.svc.BaoCao(r.Context(), id, t, uid); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// vote: POST /reviews/:id/votes (201).
func (h *handlerGhi) vote(w http.ResponseWriter, r *http.Request) {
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
	v, err := h.svc.Vote(r.Context(), id, uid)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteCreated(w, v, httpx.DefaultOKMessage)
}

// unvote: DELETE /reviews/:id/votes (@HttpCode(200)).
func (h *handlerGhi) unvote(w http.ResponseWriter, r *http.Request) {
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
	v, err := h.svc.BoVote(r.Context(), id, uid)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, v, httpx.DefaultOKMessage)
}

// reply: PATCH /seller/reviews/:id/reply.
func (h *handlerGhi) reply(w http.ResponseWriter, r *http.Request) {
	t, err := schemaTraLoi.Validate(jsbody.From(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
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
	v, err := h.svc.PhanHoi(r.Context(), id, t, uid)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, v, httpx.DefaultOKMessage)
}

// moderate: PATCH /admin/reviews/:id/status.
func (h *handlerGhi) moderate(w http.ResponseWriter, r *http.Request) {
	t, err := schemaKiemDuyet.Validate(jsbody.From(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	id, err := pathID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	v, err := h.svc.KiemDuyet(r.Context(), id, t)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, v, httpx.DefaultOKMessage)
}
