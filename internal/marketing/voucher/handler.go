// internal/marketing/voucher/handler.go
//
// SP3 lát 3f: 15 route của voucher.controller.ts, shop-voucher.controller.ts,
// seller-voucher.controller.ts, admin-voucher.controller.ts. Chỉ làm việc
// HTTP (ADR-004 §5 luật 5). Không route nào có @ResponseMessage ⇒ msg mặc
// định; POST trả 201.
//
// Thứ tự pipe trong handler (như review, KS1c C3): ValidationPipe của
// body/query trước, ParseUUIDPipe của path sau — lỗi DTO thắng lỗi path.
package voucher

import (
	"context"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

var errThieuUser = errors.New("voucher: thiếu user sau guard JWT")

// loiPathUUID là BadRequestException của ParseUUIDPipe.
type loiPathUUID struct{}

func (loiPathUUID) Error() string        { return jsquery.MsgPathUUID }
func (loiPathUUID) Is(target error) bool { return target == httpx.ErrBadRequest }
func (loiPathUUID) UserMessage() string  { return jsquery.MsgPathUUID }

type voucherService interface {
	ListPublic(ctx context.Context, b BoLoc) (*Trang[Voucher], error)
	ListMy(ctx context.Context, uid string, b BoLoc) (*Trang[ViEntry], error)
	GetByCode(ctx context.Context, code string) (*Voucher, error)
	Claim(ctx context.Context, uid uuid.UUID, code string) (*ViEntry, error)
	ListShop(ctx context.Context, shopID string, b BoLoc) (*Trang[Voucher], error)
	CreateSeller(ctx context.Context, uid uuid.UUID, tv TaoVoucher) (*Voucher, error)
	ListOwner(ctx context.Context, uid uuid.UUID, b BoLoc) (*Trang[Voucher], error)
	UpdateOwner(ctx context.Context, id, uid uuid.UUID, sv SuaVoucher) (*Voucher, error)
	DeleteOwner(ctx context.Context, id, uid uuid.UUID) error
	StatsOwner(ctx context.Context, id, uid uuid.UUID) (*ThongKe, error)
	CreateAdmin(ctx context.Context, tv TaoVoucher) (*Voucher, error)
	ListAdmin(ctx context.Context, b BoLoc) (*Trang[Voucher], error)
	UpdateAdmin(ctx context.Context, id uuid.UUID, sv SuaVoucher) (*Voucher, error)
	DeleteAdmin(ctx context.Context, id uuid.UUID) error
	Audit(ctx context.Context, id uuid.UUID) ([]DongAudit, error)
}

type handler struct{ svc voucherService }

func userID(r *http.Request) (uuid.UUID, error) {
	u, ok := authn.UserFrom(r.Context())
	if !ok || u == nil {
		return uuid.UUID{}, errThieuUser
	}
	return uuid.Parse(u.ID)
}

// pathID là ParseUUIDPipe trên {id}: regex lỏng (chữ HOA hợp lệ).
func pathID(r *http.Request) (uuid.UUID, error) {
	s := chi.URLParam(r, "id")
	if !jsquery.PathUUID(s) {
		return uuid.UUID{}, loiPathUUID{}
	}
	return uuid.Parse(s)
}

func ketThuc(w http.ResponseWriter, r *http.Request, v any, err error) {
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, v, httpx.DefaultOKMessage)
}

func taoXong(w http.ResponseWriter, r *http.Request, v any, err error) {
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteCreated(w, v, httpx.DefaultOKMessage)
}

func docQuery(r *http.Request, sc jsquery.Schema) (BoLoc, error) {
	v, err := sc.Validate(jsquery.Parse(r.URL.RawQuery))
	if err != nil {
		return BoLoc{}, err
	}
	return boLocTu(v), nil
}

// list: GET /vouchers.
func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	b, err := docQuery(r, schemaList)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	t, err := h.svc.ListPublic(r.Context(), b)
	ketThuc(w, r, t, err)
}

// my: GET /vouchers/my.
func (h *handler) my(w http.ResponseWriter, r *http.Request) {
	b, err := docQuery(r, schemaMy)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	u, ok := authn.UserFrom(r.Context())
	if !ok || u == nil {
		httpx.Fail(w, r, errThieuUser)
		return
	}
	t, err := h.svc.ListMy(r.Context(), u.ID, b)
	ketThuc(w, r, t, err)
}

// getOne: GET /vouchers/{code}.
func (h *handler) getOne(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.GetByCode(r.Context(), chi.URLParam(r, "code"))
	ketThuc(w, r, v, err)
}

// claim: POST /vouchers/claim.
func (h *handler) claim(w http.ResponseWriter, r *http.Request) {
	than, err := schemaClaim.Validate(jsbody.From(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	uid, err := userID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	e, err := h.svc.Claim(r.Context(), uid, than.Lay("code").ChuoiUTF8())
	taoXong(w, r, e, err)
}

// listForShop: GET /shops/{id}/vouchers.
func (h *handler) listForShop(w http.ResponseWriter, r *http.Request) {
	b, err := docQuery(r, schemaShop)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	shopID := chi.URLParam(r, "id")
	if !jsquery.PathUUID(shopID) {
		httpx.Fail(w, r, loiPathUUID{})
		return
	}
	t, err := h.svc.ListShop(r.Context(), shopID, b)
	ketThuc(w, r, t, err)
}

// ── /dashboard/vouchers ─────────────────────────────────────────────────────

func (h *handler) sellerCreate(w http.ResponseWriter, r *http.Request) {
	than, err := schemaSeller.Validate(jsbody.From(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	uid, err := userID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	v, err := h.svc.CreateSeller(r.Context(), uid, taoTuThan(than, "DISCOUNT"))
	taoXong(w, r, v, err)
}

func (h *handler) sellerList(w http.ResponseWriter, r *http.Request) {
	b, err := docQuery(r, schemaList)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	uid, err := userID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	t, err := h.svc.ListOwner(r.Context(), uid, b)
	ketThuc(w, r, t, err)
}

// docSua: body UpdateVoucherDto rồi path.
func docSua(r *http.Request) (SuaVoucher, uuid.UUID, error) {
	than, err := schemaSua.Validate(jsbody.From(r.Context()))
	if err != nil {
		return SuaVoucher{}, uuid.UUID{}, err
	}
	id, err := pathID(r)
	return suaTuThan(than), id, err
}

func (h *handler) sellerUpdate(w http.ResponseWriter, r *http.Request) {
	sv, id, err := docSua(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	uid, err := userID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	v, err := h.svc.UpdateOwner(r.Context(), id, uid, sv)
	ketThuc(w, r, v, err)
}

func (h *handler) sellerDelete(w http.ResponseWriter, r *http.Request) {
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
	err = h.svc.DeleteOwner(r.Context(), id, uid)
	ketThuc(w, r, OK{OK: true}, err)
}

func (h *handler) sellerStats(w http.ResponseWriter, r *http.Request) {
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
	t, err := h.svc.StatsOwner(r.Context(), id, uid)
	ketThuc(w, r, t, err)
}

// ── /admin/vouchers ─────────────────────────────────────────────────────────

func (h *handler) adminCreate(w http.ResponseWriter, r *http.Request) {
	than, err := schemaAdmin.Validate(jsbody.From(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	v, err := h.svc.CreateAdmin(r.Context(), taoTuThan(than, ""))
	taoXong(w, r, v, err)
}

func (h *handler) adminList(w http.ResponseWriter, r *http.Request) {
	b, err := docQuery(r, schemaList)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	t, err := h.svc.ListAdmin(r.Context(), b)
	ketThuc(w, r, t, err)
}

func (h *handler) adminUpdate(w http.ResponseWriter, r *http.Request) {
	sv, id, err := docSua(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	v, err := h.svc.UpdateAdmin(r.Context(), id, sv)
	ketThuc(w, r, v, err)
}

func (h *handler) adminDelete(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	err = h.svc.DeleteAdmin(r.Context(), id)
	ketThuc(w, r, OK{OK: true}, err)
}

func (h *handler) adminAudit(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	rows, err := h.svc.Audit(r.Context(), id)
	ketThuc(w, r, rows, err)
}
