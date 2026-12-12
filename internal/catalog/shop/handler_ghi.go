// internal/catalog/shop/handler_ghi.go
//
// SP3 lát 3c: route seller (me) và admin của shop.controller.ts. Chỉ làm
// việc HTTP (ADR-004 §5 luật 5).
package shop

import (
	"context"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// msg khớp @ResponseMessage của shop.controller.ts; admin/list không có ⇒
// msg mặc định.
const (
	msgMe        = "Lấy cửa hàng thành công"
	msgSuaMe     = "Cập nhật shop thành công"
	msgTrangThai = "Đổi trạng thái shop thành công"
	msgListAdmin = ""
	msgBan       = "Đã ban shop"
	msgUnban     = "Đã gỡ ban shop"
)

var errThieuUser = errors.New("shop: thiếu user sau guard JWT")

type shopGhiService interface {
	Me(ctx context.Context, uid string) (*Shop, error)
	UpdateMe(ctx context.Context, uid string, in SuaShop, ng audit.Nguon) (*Shop, error)
	StatusMe(ctx context.Context, uid string, status int32, ng audit.Nguon) (*Shop, error)
	ListAdmin(ctx context.Context, b BoLocAdmin) (*Trang, error)
	Ban(ctx context.Context, id, adminID, reason string, ng audit.Nguon) (*Shop, error)
	Unban(ctx context.Context, id, adminID string, ng audit.Nguon) (*Shop, error)
}

type logoService interface {
	LogoURL(ctx context.Context, uid string, than jsquery.Than) (any, error)
	LogoXacNhan(ctx context.Context, uid, fileObjectID string, ng audit.Nguon) (*Shop, error)
}

type handlerGhi struct {
	svc  shopGhiService
	logo logoService
}

func userID(r *http.Request) (string, error) {
	u, ok := authn.UserFrom(r.Context())
	if !ok || u == nil {
		return "", errThieuUser
	}
	return u.ID, nil
}

func ketThuc(w http.ResponseWriter, r *http.Request, s any, err error, msg string) {
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, s, msg)
}

// me: GET /api/v1/shops/me.
func (h *handlerGhi) me(w http.ResponseWriter, r *http.Request) {
	uid, err := userID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	s, err := h.svc.Me(r.Context(), uid)
	ketThuc(w, r, s, err, msgMe)
}

// suaMe: PATCH /api/v1/shops/me.
func (h *handlerGhi) suaMe(w http.ResponseWriter, r *http.Request) {
	than, err := schemaSua.Validate(jsbody.From(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	uid, err := userID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	s, err := h.svc.UpdateMe(r.Context(), uid, suaTuThan(than), audit.NguonTu(r))
	ketThuc(w, r, s, err, msgSuaMe)
}

// trangThaiMe: PATCH /api/v1/shops/me/status.
func (h *handlerGhi) trangThaiMe(w http.ResponseWriter, r *http.Request) {
	than, err := schemaTrangThai.Validate(jsbody.From(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	uid, err := userID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	s, err := h.svc.StatusMe(r.Context(), uid, int32(than.Lay("status").So()), audit.NguonTu(r))
	ketThuc(w, r, s, err, msgTrangThai)
}

// listAdmin: GET /api/v1/shops/admin/list — query NGUYÊN VĂN qua DTO.
func (h *handlerGhi) listAdmin(w http.ResponseWriter, r *http.Request) {
	v, err := schemaListAdmin.Validate(jsquery.Parse(r.URL.RawQuery))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	t, err := h.svc.ListAdmin(r.Context(), boLocTu(v))
	ketThuc(w, r, t, err, msgListAdmin)
}

// ban: PATCH /api/v1/shops/admin/{id}/ban.
func (h *handlerGhi) ban(w http.ResponseWriter, r *http.Request) {
	than, err := schemaBan.Validate(jsbody.From(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	uid, err := userID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	s, err := h.svc.Ban(r.Context(), chi.URLParam(r, "id"), uid, than.Lay("reason").ChuoiUTF8(), audit.NguonTu(r))
	ketThuc(w, r, s, err, msgBan)
}

// unban: PATCH /api/v1/shops/admin/{id}/unban — không DTO, thân bị bỏ qua.
func (h *handlerGhi) unban(w http.ResponseWriter, r *http.Request) {
	uid, err := userID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	s, err := h.svc.Unban(r.Context(), chi.URLParam(r, "id"), uid, audit.NguonTu(r))
	ketThuc(w, r, s, err, msgUnban)
}
