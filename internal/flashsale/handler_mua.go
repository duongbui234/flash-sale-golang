package flashsale

// Ba route người mua. ParseUUIDPipe chỉ kiểm dạng: khoá Redis, thân outbox và
// thông điệp dùng đúng chữ id khách gửi.

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// mauRouteMua là endpoint trong bảng idempotency_keys, chung với Nest: không có id
// chiến dịch, nên cùng khoá cùng thân ở chiến dịch khác nhận lại đơn cũ (NB).
const mauRouteMua = "/api/v1/flash-sale/campaigns/:id/purchase"

func nguoiMua(r *http.Request) (uuid.UUID, error) {
	u, ok := authn.UserFrom(r.Context())
	if !ok || u == nil {
		return uuid.UUID{}, errThieuUser
	}
	return uuid.Parse(u.ID)
}

// chienDichVaNguoi: id trên đường dẫn và người gọi của hai route phòng chờ.
func chienDichVaNguoi(r *http.Request) (string, uuid.UUID, error) {
	_, cd, err := uuidPath(r, "id")
	if err != nil {
		return "", uuid.UUID{}, err
	}
	uid, err := nguoiMua(r)
	return cd, uid, err
}

func (h *handler) vaoHang(w http.ResponseWriter, r *http.Request) {
	cd, uid, err := chienDichVaNguoi(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	v, err := h.mua.VaoHang(r.Context(), cd, uid)
	tra(w, r, http.StatusCreated, v, err)
}

func (h *handler) viTri(w http.ResponseWriter, r *http.Request) {
	cd, uid, err := chienDichVaNguoi(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	v, err := h.mua.ViTri(r.Context(), cd, uid)
	tra(w, r, http.StatusOK, v, err)
}

// datMua là POST purchase: idempotency trước, rồi thân, rồi id (lỗi đầu tiên thắng).
// Phát lại một khoá đã xong thì không chạy lại gì.
func (h *handler) datMua(w http.ResponseWriter, r *http.Request) {
	uid, err := nguoiMua(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	h.idem.Chay(w, r, uid.String(), mauRouteMua, true, http.StatusCreated, "", func() (any, error) {
		t, err := than(r, schemaMua)
		if err != nil {
			return nil, err
		}
		_, cd, err := uuidPath(r, "id")
		if err != nil {
			return nil, err
		}
		return h.mua.Mua(r.Context(), cd, uid, docMua(t))
	})
}
