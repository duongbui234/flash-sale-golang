package upload

import (
	"context"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/internal/platform/storage"
)

var errThieuUser = errors.New("upload: thiếu user sau guard JWT")

// kho là phần của storage.Service mà UploadController dùng.
type kho interface {
	KyPUT(ctx context.Context, y storage.YeuCau) (any, error)
	KyPOST(ctx context.Context, y storage.YeuCau) (any, error)
	XacNhan(ctx context.Context, y storage.YeuCauXacNhan) (*storage.XacNhan, error)
	XoaRef(ctx context.Context, refID, userID string) (*storage.DaXoa, error)
}

// handler là UploadController (upload.controller.ts). Không route nào có
// @ResponseMessage ⇒ message mặc định; POST ⇒ 201, DELETE ⇒ 200.
type handler struct{ kho kho }

func nguoiDung(r *http.Request) (*authn.User, error) {
	u, ok := authn.UserFrom(r.Context())
	if !ok || u == nil {
		return nil, errThieuUser
	}
	return u, nil
}

// than: guard (JWT, quyền) đã chạy; ValidationPipe của @Body() rồi mới tới
// @Req() (req.user!.id).
func than(w http.ResponseWriter, r *http.Request, sc jsquery.SchemaThan) (jsquery.Than, *authn.User, bool) {
	t, err := sc.Validate(jsbody.From(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return t, nil, false
	}
	u, err := nguoiDung(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return t, nil, false
	}
	return t, u, true
}

func traVe(w http.ResponseWriter, r *http.Request, data any, err error, code int) {
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if code == http.StatusCreated {
		httpx.WriteCreated(w, data, "")
		return
	}
	httpx.WriteOK(w, data, "")
}

// presigned: POST /upload/presigned — generatePresignedPutUrl({...dto, userId}).
func (h *handler) presigned(w http.ResponseWriter, r *http.Request) {
	t, _, ok := than(w, r, schemaPresigned)
	if !ok {
		return
	}
	d, err := h.kho.KyPUT(r.Context(), yeuCauTu(t, int(t.Lay("type").So())))
	traVe(w, r, d, err, http.StatusCreated)
}

// confirm: POST /upload/confirm — confirmUpload({...dto, userId}).
func (h *handler) confirm(w http.ResponseWriter, r *http.Request) {
	t, u, ok := than(w, r, schemaConfirm)
	if !ok {
		return
	}
	d, err := h.kho.XacNhan(r.Context(), storage.YeuCauXacNhan{
		FileObjectID: t.Lay("fileObjectId").ChuoiUTF8(),
		Loai:         int(t.Lay("entityType").So()),
		EntityID:     t.Lay("entityId").ChuoiUTF8(),
		UserID:       u.ID,
	})
	traVe(w, r, d, err, http.StatusCreated)
}

// xoa: DELETE /upload/{id} — deleteFileReference(id, userId). Không
// ParseUUIDPipe, không kiểm chủ sở hữu (NB-085).
func (h *handler) xoa(w http.ResponseWriter, r *http.Request) {
	u, err := nguoiDung(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	d, err := h.kho.XoaRef(r.Context(), chi.URLParam(r, "id"), u.ID)
	traVe(w, r, d, err, http.StatusOK)
}

// media trả handler của review-image (8) / review-video (9): loại do route
// tự gắn, ký POST policy.
func (h *handler) media(loai int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		t, _, ok := than(w, r, schemaMedia)
		if !ok {
			return
		}
		d, err := h.kho.KyPOST(r.Context(), yeuCauTu(t, loai))
		traVe(w, r, d, err, http.StatusCreated)
	}
}
