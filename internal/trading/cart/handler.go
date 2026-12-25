// internal/trading/cart/handler.go
//
// Chỉ làm việc HTTP (ADR-004 §5 luật 5): không chạm DB. Thứ tự pipe như
// voucher (KS1c C3): ValidationPipe của thân trước, ParseUUIDPipe của path sau
// — lỗi DTO thắng lỗi path.
package cart

import (
	"context"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// @ResponseMessage của cart.controller.ts.
const (
	msgXem     = "Lấy giỏ hàng thành công"
	msgKiem    = "Validate giỏ hàng thành công"
	msgThem    = "Thêm vào giỏ hàng thành công"
	msgSua     = "Cập nhật giỏ hàng thành công"
	msgChon    = "Cập nhật lựa chọn thành công"
	msgXoaDong = "Xóa sản phẩm khỏi giỏ thành công"
	msgXoaHet  = "Đã xóa toàn bộ giỏ hàng"
)

type gioService interface {
	XemGio(ctx context.Context, uid uuid.UUID) (*Gio, error)
	KiemGio(ctx context.Context, uid uuid.UUID) (*KetQuaKiem, error)
	ThemDong(ctx context.Context, uid uuid.UUID, skuID string, soLuong int32, ng audit.Nguon) (*Gio, error)
	SuaSoLuong(ctx context.Context, uid uuid.UUID, itemID string, soLuong int32, phienBan float64, ng audit.Nguon) (*Gio, error)
	ChonDong(ctx context.Context, uid uuid.UUID, itemID string, chon bool, phienBan float64) (*Gio, error)
	XoaDong(ctx context.Context, uid uuid.UUID, itemID string, ng audit.Nguon) (*Gio, error)
	XoaHet(ctx context.Context, uid uuid.UUID, ng audit.Nguon) (*Gio, error)
}

type handler struct{ svc gioService }

// errThieuUser: route có guard JWT mà không có user trong ctx — lỗi nối dây.
var errThieuUser = errors.New("cart: thiếu user sau guard JWT")

// loiPathUUID là BadRequestException của ParseUUIDPipe.
type loiPathUUID struct{}

func (loiPathUUID) Error() string        { return jsquery.MsgPathUUID }
func (loiPathUUID) Is(target error) bool { return target == httpx.ErrBadRequest }
func (loiPathUUID) UserMessage() string  { return jsquery.MsgPathUUID }

func userID(r *http.Request) (uuid.UUID, error) {
	u, ok := authn.UserFrom(r.Context())
	if !ok || u == nil {
		return uuid.UUID{}, errThieuUser
	}
	return uuid.Parse(u.ID)
}

// pathID là ParseUUIDPipe trên {id}: trả chuỗi nguyên văn (Nest in lại nó vào
// thông điệp và audit).
func pathID(r *http.Request) (string, error) {
	s := chi.URLParam(r, "id")
	if !jsquery.PathUUID(s) {
		return "", loiPathUUID{}
	}
	return s, nil
}

func (h *handler) xem(w http.ResponseWriter, r *http.Request) {
	uid, err := userID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	g, err := h.svc.XemGio(r.Context(), uid)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, g, msgXem)
}

func (h *handler) kiem(w http.ResponseWriter, r *http.Request) {
	uid, err := userID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	kq, err := h.svc.KiemGio(r.Context(), uid)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, kq, msgKiem)
}

// them: POST /cart/items ⇒ 201.
func (h *handler) them(w http.ResponseWriter, r *http.Request) {
	than, err := schemaThem.Validate(jsbody.From(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	uid, err := userID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	g, err := h.svc.ThemDong(r.Context(), uid, than.Lay("skuId").ChuoiUTF8(), int32(than.Lay("quantity").So()),
		audit.NguonTu(r))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteCreated(w, g, msgThem)
}

func (h *handler) sua(w http.ResponseWriter, r *http.Request) {
	than, err := schemaSua.Validate(jsbody.From(r.Context()))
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
	g, err := h.svc.SuaSoLuong(r.Context(), uid, id, int32(than.Lay("quantity").So()),
		than.Lay("expectedVersion").So(), audit.NguonTu(r))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, g, msgSua)
}

func (h *handler) chon(w http.ResponseWriter, r *http.Request) {
	than, err := schemaChon.Validate(jsbody.From(r.Context()))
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
	g, err := h.svc.ChonDong(r.Context(), uid, id, than.Lay("isSelected").Bool(), than.Lay("expectedVersion").So())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, g, msgChon)
}

// xoaDong: DELETE /cart/items/{id} — không DTO, thân bị bỏ qua.
func (h *handler) xoaDong(w http.ResponseWriter, r *http.Request) {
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
	g, err := h.svc.XoaDong(r.Context(), uid, id, audit.NguonTu(r))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, g, msgXoaDong)
}

func (h *handler) xoaHet(w http.ResponseWriter, r *http.Request) {
	uid, err := userID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	g, err := h.svc.XoaHet(r.Context(), uid, audit.NguonTu(r))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, g, msgXoaHet)
}
