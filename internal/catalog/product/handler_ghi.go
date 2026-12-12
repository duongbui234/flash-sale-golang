package product

import (
	"context"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// @ResponseMessage của product.controller.ts:43-172. updateSku không có ⇒
// DefaultOKMessage.
const (
	msgTaoSP       = "Tạo sản phẩm mới thành công"
	msgSuaSP       = "Cập nhật thông tin sản phẩm thành công"
	msgXoaSP       = "Xóa sản phẩm thành công"
	msgKhoiPhucSP  = "Khôi phục sản phẩm thành công"
	msgThemThuocTi = "Thêm thuộc tính thành công"
	msgThemSku     = "Thêm SKU thành công"
)

var errThieuUserSP = errors.New("product: thiếu user sau guard JWT")

type spGhiService interface {
	Tao(ctx context.Context, t jsquery.Than, u *authn.User) (*SanPhamTao, error)
	Sua(ctx context.Context, id string, t jsquery.Than) (*SanPhamGoc, error)
	XoaMem(ctx context.Context, id string) (*SanPhamGoc, error)
	KhoiPhuc(ctx context.Context, id string) ([]any, error)
	SuaSku(ctx context.Context, id, skuID string, t jsquery.Than) (*Sku, error)
	ThemThuocTinh(ctx context.Context, id string, t jsquery.Than) (*Attribute, error)
	ThemSkuMoi(ctx context.Context, id string, t jsquery.Than) (*Sku, error)
}

type handlerGhi struct{ svc spGhiService }

// than chạy ValidationPipe của @Body (sau mọi guard, trước handler).
func than(w http.ResponseWriter, r *http.Request, s *jsquery.SchemaThan) (jsquery.Than, bool) {
	t, err := s.Validate(jsbody.From(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return jsquery.Than{}, false
	}
	return t, true
}

func tra[T any](w http.ResponseWriter, r *http.Request, v T, err error, ghi func(http.ResponseWriter, any, string), msg string) {
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	ghi(w, v, msg)
}

func (h *handlerGhi) tao(w http.ResponseWriter, r *http.Request) {
	t, ok := than(w, r, &schemaTaoSP)
	if !ok {
		return
	}
	u, co := authn.UserFrom(r.Context())
	if !co || u == nil {
		httpx.Fail(w, r, errThieuUserSP)
		return
	}
	v, err := h.svc.Tao(r.Context(), t, u)
	tra(w, r, v, err, httpx.WriteCreated, msgTaoSP)
}

func (h *handlerGhi) sua(w http.ResponseWriter, r *http.Request) {
	t, ok := than(w, r, &schemaSuaSP)
	if !ok {
		return
	}
	v, err := h.svc.Sua(r.Context(), chi.URLParam(r, "id"), t)
	tra(w, r, v, err, httpx.WriteOK, msgSuaSP)
}

func (h *handlerGhi) xoa(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.XoaMem(r.Context(), chi.URLParam(r, "id"))
	tra(w, r, v, err, httpx.WriteOK, msgXoaSP)
}

func (h *handlerGhi) khoiPhuc(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.KhoiPhuc(r.Context(), chi.URLParam(r, "id"))
	tra(w, r, v, err, httpx.WriteOK, msgKhoiPhucSP)
}

func (h *handlerGhi) suaSku(w http.ResponseWriter, r *http.Request) {
	t, ok := than(w, r, &schemaSuaSku)
	if !ok {
		return
	}
	v, err := h.svc.SuaSku(r.Context(), chi.URLParam(r, "id"), chi.URLParam(r, "skuId"), t)
	tra(w, r, v, err, httpx.WriteOK, "")
}

func (h *handlerGhi) themThuocTinh(w http.ResponseWriter, r *http.Request) {
	t, ok := than(w, r, &schemaThuocTinh)
	if !ok {
		return
	}
	v, err := h.svc.ThemThuocTinh(r.Context(), chi.URLParam(r, "id"), t)
	tra(w, r, v, err, httpx.WriteCreated, msgThemThuocTi)
}

func (h *handlerGhi) themSku(w http.ResponseWriter, r *http.Request) {
	t, ok := than(w, r, &schemaSkuMoi)
	if !ok {
		return
	}
	v, err := h.svc.ThemSkuMoi(r.Context(), chi.URLParam(r, "id"), t)
	tra(w, r, v, err, httpx.WriteCreated, msgThemSku)
}
