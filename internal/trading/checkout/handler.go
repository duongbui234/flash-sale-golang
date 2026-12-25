// internal/trading/checkout/handler.go
//
// Chỉ làm việc HTTP (ADR-004 §5 luật 5): không chạm DB.
package checkout

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

type checkoutService interface {
	XemTruoc(ctx context.Context, uid uuid.UUID, ma []string) (*XemTruoc, error)
	DatHang(ctx context.Context, uid uuid.UUID, y yeuCauDatHang, khoa string, ng audit.Nguon) (*KetQuaDatHang, error)
}

type handler struct{ svc checkoutService }

// errThieuUser: route có guard JWT mà không có user trong ctx — lỗi nối dây.
var errThieuUser = errors.New("checkout: thiếu user sau guard JWT")

func userID(r *http.Request) (uuid.UUID, error) {
	u, ok := authn.UserFrom(r.Context())
	if !ok || u == nil {
		return uuid.UUID{}, errThieuUser
	}
	return uuid.Parse(u.ID)
}

// xemTruoc: POST /checkout/preview-discount ⇒ 201 (mặc định của @Post).
func (h *handler) xemTruoc(w http.ResponseWriter, r *http.Request) {
	than, err := schemaXemTruoc.Validate(jsbody.From(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	uid, err := userID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	x, err := h.svc.XemTruoc(r.Context(), uid, chuoiCua(than.Lay("couponCodes")))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteCreated(w, x, httpx.DefaultOKMessage)
}

// khoaToiDa: độ dài tối đa của Idempotency-Key, đếm trước khi cắt khoảng trắng.
const khoaToiDa = 255

// khoaDatHang đọc Idempotency-Key. Khoá này lưu thẳng ở orders.idempotency_key,
// không qua platform/idempotency.
func khoaDatHang(r *http.Request) (string, error) {
	tho, _ := httpx.HeaderNode(r, "Idempotency-Key")
	khoa := strings.TrimFunc(tho, jsquery.KhoangTrangJS)
	if khoa == "" {
		return "", loiKhoa("Idempotency-Key header is required")
	}
	if utf8.RuneCountInString(tho) > khoaToiDa {
		return "", loiKhoa("Idempotency-Key tối đa 255 ký tự")
	}
	return khoa, nil
}

// datHang: POST /checkout (201). Thân được kiểm trước khoá, như Nest.
func (h *handler) datHang(w http.ResponseWriter, r *http.Request) {
	than, err := schemaDatHang.Validate(jsbody.From(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	khoa, err := khoaDatHang(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	uid, err := userID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	kq, err := h.svc.DatHang(r.Context(), uid, yeuCauDatHangTu(than), khoa, audit.NguonTu(r))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteCreated(w, kq, "Đặt hàng thành công")
}
