package productimage

import (
	"context"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
)

const (
	msgTao     = "Thêm ảnh sản phẩm thành công"
	msgDatMain = "Đặt ảnh chính thành công"
	msgXoa     = "Xoá ảnh sản phẩm thành công"
)

var errThieuUser = errors.New("productimage: thiếu user sau guard JWT")

type anhGhiService interface {
	Create(ctx context.Context, productID string, in AnhMoi, u *authn.User) (*Image, error)
	SetMain(ctx context.Context, productID, imageID string, u *authn.User) (*Image, error)
	Delete(ctx context.Context, productID, imageID string, u *authn.User) (*XoaAnh, error)
}

type handlerGhi struct{ svc anhGhiService }

func nguoiDung(r *http.Request) (*authn.User, error) {
	u, ok := authn.UserFrom(r.Context())
	if !ok || u == nil {
		return nil, errThieuUser
	}
	return u, nil
}

// tao: POST /products/{productId}/images ⇒ 201. Guard (JWT, quyền) rồi
// ValidationPipe của thân rồi mới tới chủ sở hữu (service).
func (h *handlerGhi) tao(w http.ResponseWriter, r *http.Request) {
	than, err := schemaTao.Validate(jsbody.From(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	u, err := nguoiDung(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	a, err := h.svc.Create(r.Context(), chi.URLParam(r, "productId"), anhMoiTuThan(than), u)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteCreated(w, a, msgTao)
}

func (h *handlerGhi) datMain(w http.ResponseWriter, r *http.Request) {
	u, err := nguoiDung(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	a, err := h.svc.SetMain(r.Context(), chi.URLParam(r, "productId"), chi.URLParam(r, "imageId"), u)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, a, msgDatMain)
}

func (h *handlerGhi) xoa(w http.ResponseWriter, r *http.Request) {
	u, err := nguoiDung(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	a, err := h.svc.Delete(r.Context(), chi.URLParam(r, "productId"), chi.URLParam(r, "imageId"), u)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, a, msgXoa)
}
