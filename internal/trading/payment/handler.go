// internal/trading/payment/handler.go
//
// Chỉ làm việc HTTP (ADR-004 §5 luật 5): không chạm DB.
package payment

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/idempotency"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

type paymentService interface {
	CuaNguoi(ctx context.Context, id string, uid uuid.UUID) (*ThanhToan, error)
	DanhSachAdmin(ctx context.Context, b boLoc) ([]ThanhToanAdmin, error)
	GiaoDich(ctx context.Context, id string) ([]GiaoDich, error)
}

type xuLyIPN interface {
	XuLy(ctx context.Context, cong string, than jsbody.Value) (TraLoi, error)
}

type taoService interface {
	Tao(ctx context.Context, uid uuid.UUID, y yeuCauTao, khoa string, kh khach) (*PaymentMoi, error)
}

type hoanService interface {
	HoanChoAdmin(ctx context.Context, l LenhHoan, ng audit.Nguon) (*KetQuaHoan, error)
	Chot(ctx context.Context, l LenhChot) (*KetQuaChot, error)
}

type handler struct {
	svc  paymentService
	tao  taoService
	hoan hoanService
	idem *idempotency.Service
	wh   xuLyIPN
	cong []Cong
	log  *slog.Logger
}

// errThieuUser: route có guard JWT mà không có user trong ctx — lỗi nối dây.
var errThieuUser = errors.New("payment: thiếu user sau guard JWT")

// tra ghi kết quả 200 với msg mặc định: không route nào của lát này có
// @ResponseMessage.
func tra[T any](w http.ResponseWriter, r *http.Request, v T, err error) {
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, v, "")
}

// pathID là ParseUUIDPipe trên {id}: trả chuỗi nguyên văn (Nest in lại nó).
func pathID(r *http.Request) (string, error) { return pathUUID(r, "id") }

func pathUUID(r *http.Request, ten string) (string, error) {
	s := chi.URLParam(r, ten)
	if !jsquery.PathUUID(s) {
		return "", loiHTTP{loai: httpx.ErrBadRequest, msg: jsquery.MsgPathUUID}
	}
	return s, nil
}

func (h *handler) cacCong(w http.ResponseWriter, r *http.Request) { tra(w, r, h.cong, nil) }

func (h *handler) chiTiet(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	uid, err := nguoiGoi(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	t, err := h.svc.CuaNguoi(r.Context(), id, uid)
	tra(w, r, t, err)
}

func nguoiGoi(r *http.Request) (uuid.UUID, error) {
	u, ok := authn.UserFrom(r.Context())
	if !ok || u == nil {
		return uuid.UUID{}, errThieuUser
	}
	return uuid.Parse(u.ID)
}

// khoaToiThieu: controller đòi Idempotency-Key ít nhất 10 ký tự.
const khoaToiThieu = 10

// taoPayment: POST /payments (201, @UseIdempotency bắt buộc). Khoá được giữ
// trước khi kiểm thân, rồi mới kiểm độ dài khoá, như Nest.
func (h *handler) taoPayment(w http.ResponseWriter, r *http.Request) {
	uid, err := nguoiGoi(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	h.idem.Chay(w, r, uid.String(), "/api/v1/payments", true, http.StatusCreated, "", func() (any, error) {
		t, err := schemaTao.Validate(jsbody.From(r.Context()))
		if err != nil {
			return nil, err
		}
		khoa, _ := httpx.HeaderNode(r, "Idempotency-Key")
		if utf8.RuneCountInString(khoa) < khoaToiThieu {
			return nil, loiMa{loiHTTP: loiHTTP{loai: httpx.ErrBadRequest, msg: "Header Idempotency-Key required (min 10 chars)"}, ma: "MISSING_IDEMPOTENCY_KEY"}
		}
		kh := khach{IP: httpx.ChuoiHeaderNode(httpx.ClientIP(r))}
		if ua, co := httpx.HeaderNode(r, "User-Agent"); co {
			kh.UserAgent = &ua
		}
		return h.tao.Tao(r.Context(), uid, yeuCauTaoTu(t), khoa, kh)
	})
}

// hoanTien: POST /admin/payments/{id}/refund (201). Thân sai báo trước id sai, như
// các pipe của Nest.
func (h *handler) hoanTien(w http.ResponseWriter, r *http.Request) {
	uid, err := nguoiGoi(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	t, err := schemaHoan.Validate(jsbody.From(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	id, err := pathID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	kq, err := h.hoan.HoanChoAdmin(r.Context(), LenhHoan{PaymentID: id, NguoiGoi: uid.String(), IP: httpx.ChuoiHeaderNode(httpx.ClientIP(r)), LyDo: t.Lay("reason")},
		audit.NguonTu(r))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteCreated(w, kq, "")
}

// chotHoan: PATCH /admin/payments/{id}/refund-transactions/{txnId}/resolve.
func (h *handler) chotHoan(w http.ResponseWriter, r *http.Request) {
	uid, err := nguoiGoi(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	t, err := schemaChot.Validate(jsbody.From(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	l := LenhChot{KetQua: t.Lay("result").ChuoiUTF8(), GhiChu: t.Lay("note"), NguoiGoi: uid.String(), Nguon: audit.NguonTu(r)}
	if l.PaymentID, err = pathID(r); err == nil {
		l.TxnID, err = pathUUID(r, "txnId")
	}
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	kq, err := h.hoan.Chot(r.Context(), l)
	tra(w, r, kq, err)
}

func (h *handler) danhSachAdmin(w http.ResponseWriter, r *http.Request) {
	v, err := schemaAdmin.Validate(jsquery.Parse(r.URL.RawQuery))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	ds, err := h.svc.DanhSachAdmin(r.Context(), boLocTu(v))
	tra(w, r, ds, err)
}

func (h *handler) giaoDich(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	ds, err := h.svc.GiaoDich(r.Context(), id)
	tra(w, r, ds, err)
}

// vnpayReturn: @SkipResponseTransform ⇒ JSON trần.
func (h *handler) vnpayReturn(w http.ResponseWriter, r *http.Request) {
	httpx.WriteRaw(w, http.StatusOK, traVNPay(jsquery.Parse(r.URL.RawQuery)), "application/json; charset=utf-8")
}

// ── Webhook: cổng gọi server, không qua envelope ────────────────────────────

// errThanVang: controller của Nest đọc thuộc tính của body undefined.
var errThanVang = errors.New("payment: IPN không có thân JSON")

// vnpayIPN: VNPay chỉ hiểu 200 với RspCode, nên mọi lỗi cũng là 200.
func (h *handler) vnpayIPN(w http.ResponseWriter, r *http.Request) {
	t, err := h.wh.XuLy(r.Context(), "VNPAY", thanTuQuery(jsquery.Parse(r.URL.RawQuery)))
	if err != nil {
		h.log.ErrorContext(r.Context(), "IPN handler crashed", slog.Any("err", err))
		t = traLoiTrong
	}
	traIPN(w, t)
}

// momoIPN: 204 là ACK, kể cả khi chữ ký sai; lỗi để MoMo gửi lại.
func (h *handler) momoIPN(w http.ResponseWriter, r *http.Request) {
	if _, err := h.ipnThan(r, "MOMO"); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) mockIPN(w http.ResponseWriter, r *http.Request) {
	t, err := h.ipnThan(r, "MOCK")
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	traIPN(w, t)
}

func (h *handler) ipnThan(r *http.Request, cong string) (TraLoi, error) {
	than := jsbody.From(r.Context())
	if than.Kieu() == jsbody.KieuUndefined {
		return TraLoi{}, errThanVang
	}
	return h.wh.XuLy(r.Context(), cong, than)
}

func traIPN(w http.ResponseWriter, t TraLoi) {
	b, _ := json.Marshal(struct{ RspCode, Message string }{t.Ma, t.ThongDiep}) // hai chuỗi: không lỗi được
	httpx.WriteRaw(w, http.StatusOK, b, "application/json; charset=utf-8")
}

// thanTuQuery là req.query: khoá lặp thành mảng.
func thanTuQuery(q jsquery.Query) jsbody.Value {
	ds := q.Entries()
	khoa, gt := make([]string, len(ds)), make([]jsbody.Value, len(ds))
	for i, e := range ds {
		khoa[i], gt[i] = e.Key, jsbody.Chuoi(e.Vals[0])
		if e.IsArray() {
			vs := make([]jsbody.Value, len(e.Vals))
			for j, v := range e.Vals {
				vs[j] = jsbody.Chuoi(v)
			}
			gt[i] = jsbody.TaoMang(vs)
		}
	}
	return jsbody.TaoObject(khoa, gt)
}
