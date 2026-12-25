package provider

import (
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shopspring/decimal"

	"github.com/ddevtk/flash-sale-golang/internal/platform/breaker"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// KetCuc của một lượt gọi cổng hoàn tiền (refund-outcome.ts).
type KetCuc string

const (
	HoanXong KetCuc = "SUCCEEDED"
	// HoanTuChoi: cổng từ chối rõ ràng, hay request chưa gửi. Chỉ kết cục này được
	// nhả số tiền đang giữ.
	HoanTuChoi KetCuc = "DECLINED"
	// HoanKhongRo: cổng có thể đã hoàn. Giữ nguyên, người chốt tay.
	HoanKhongRo KetCuc = "UNKNOWN"
)

// YeuCauHoan là RefundRequest của provider.
type YeuCauHoan struct {
	PaymentID, MaGD, IP, NguoiGoi string
	SoTien                        decimal.Decimal
	HoanDu                        bool      // hoàn trọn payment trong một lượt
	TaoGoc                        time.Time // ngày của lượt thanh toán gốc
	LyDo                          jsbody.Value
}

// KetQuaHoan là RefundResult. Loi là errorMessage: undefined khi xong; MoMo có thể
// trả thứ không phải chuỗi. Tho là rawResponse.
type KetQuaHoan struct {
	KetCuc        KetCuc
	MaHoan, MaLoi *string
	Loi           jsbody.Value
	Tho           json.RawMessage
}

// CongHoan hoàn tiền ở một cổng. Không bao giờ trả lỗi: mọi thứ không chắc chắn là
// HoanKhongRo. HanHoan là thời gian lâu nhất một lượt gọi còn có thể đang chạy.
type CongHoan interface {
	Hoan(ctx context.Context, y YeuCauHoan) KetQuaHoan
	HanHoan() time.Duration
}

// HanHTTPHoanMoMo là REFUND_TIMEOUT_MS.
const HanHTTPHoanMoMo = 15 * time.Second

// Danh sách cho phép: mã không có ở đây là không rõ. VNPay 94 ("đang xử lý yêu cầu
// trước"), MoMo 1081 ("có thể đã hoàn") cố ý không có.
var (
	tuChoiVNPay = []string{"02", "03", "91", "95", "97"}
	tuChoiMoMo  = []float64{11, 12, 13, 20, 21, 22, 42, 1080, 1088}
)

func loiHoan(k KetCuc, ma, msg string) KetQuaHoan {
	return KetQuaHoan{KetCuc: k, MaLoi: &ma, Loi: jsbody.Chuoi(msg),
		Tho: jsbody.TaoObject([]string{"error"}, []jsbody.Value{jsbody.Chuoi(msg)}).JSON()}
}

// nemHoan là lỗi provider ném trước khi gửi (thiếu cấu hình). sendProviderRefund
// coi mọi lỗi ném là "không rõ" dù chưa gửi gì (NB-153).
func nemHoan(msg string) KetQuaHoan { return loiHoan(HoanKhongRo, "PROVIDER_THREW", msg) }

// goiHoan gọi API hoàn qua breaker. Breaker hết giờ thì kết cục là không rõ, nhưng
// request không bị cắt: nó chạy nốt tới hạn HTTP như ở Nest, để cổng nhận trọn.
func goiHoan(ctx context.Context, cb *breaker.Breaker, gui func(context.Context) (jsbody.Value, error)) (jsbody.Value, error) {
	var tra jsbody.Value
	err := cb.Do(ctx, func(ctx context.Context) error {
		v, err := gui(context.WithoutCancel(ctx))
		if err == nil {
			tra = v
		}
		return err
	})
	if err != nil {
		return jsbody.Value{}, err
	}
	return tra, nil
}

func hongMang(ctx context.Context, cong, ma string, err error, han time.Duration) KetQuaHoan {
	if errors.Is(err, breaker.ErrOpen) { // chưa gửi
		slog.WarnContext(ctx, cong+" refund not sent, circuit open")
		return loiHoan(HoanTuChoi, "CIRCUIT_OPEN", err.Error())
	}
	slog.ErrorContext(ctx, cong+" refund API failed", slog.Any("err", err))
	return loiHoan(HoanKhongRo, ma, loiMang(err, han))
}

// catUTF16 là s.slice(0, n) của JS; cắt giữa một cặp surrogate thì còn lại nửa đầu.
func catUTF16(v jsbody.Value, n int) jsbody.Value {
	s, dem := v.ChuoiWTF8(), 0
	for i := 0; i < len(s); {
		if dem == n {
			return jsbody.Chuoi(s[:i])
		}
		r, k := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && k == 1: // surrogate lẻ, 3 byte WTF-8
			i, dem = i+3, dem+1
		case r > 0xFFFF:
			if dem+1 == n {
				cao := 0xD800 + (r-0x10000)>>10
				return jsbody.Chuoi(s[:i] + string([]byte{0xED, byte(0x80 | cao>>6&0x3F), byte(0x80 | cao&0x3F)}))
			}
			i, dem = i+k, dem+2
		default:
			i, dem = i+k, dem+1
		}
	}
	return v
}

func moTaHoan(lyDo jsbody.Value, n int) jsbody.Value {
	return catUTF16(jsbody.Chuoi("Refund: "+lyDo.ChuoiWTF8()), n)
}

func bayGio(f func() time.Time) time.Time {
	if f == nil {
		return clock.NowUTC()
	}
	return f()
}

// ── VNPay ───────────────────────────────────────────────────────────────────

func (c VNPay) HanHoan() time.Duration { return c.HanAPI }

// Hoan gọi API refund. Chữ ký là HMAC-SHA512 của 13 trường nối bằng "|", khác URL
// thanh toán.
func (c VNPay) Hoan(ctx context.Context, y YeuCauHoan) KetQuaHoan {
	switch {
	case c.MaMay == nil:
		return nemHoan(thieuBien("VNPAY_TMN_CODE").Error())
	case c.VangBiMat:
		return nemHoan(thieuBien("VNPAY_HASH_SECRET").Error())
	case c.thieuBiMat() != nil:
		return nemHoan("VNPaySigner requires non-trivial hashSecret")
	}
	loai := "03"
	if y.HoanDu {
		loai = "02"
	}
	chu := jsbody.Chuoi
	khoa := []string{"vnp_RequestId", "vnp_Version", "vnp_Command", "vnp_TmnCode", "vnp_TransactionType", "vnp_TxnRef", "vnp_Amount",
		"vnp_TransactionNo", "vnp_TransactionDate", "vnp_CreateBy", "vnp_CreateDate", "vnp_IpAddr", "vnp_OrderInfo"}
	gt := []jsbody.Value{chu(sinhUUID(c.UUID)), chu("2.1.0"), chu("refund"), chu(*c.MaMay), chu(loai), chu(y.PaymentID), chu(y.SoTien.Shift(2).StringFixed(0)),
		chu(y.MaGD), chu(ngayVN(y.TaoGoc)), chu(y.NguoiGoi), chu(ngayVN(bayGio(c.Now))), chu(y.IP), moTaHoan(y.LyDo, 250)}
	ky := make([]string, len(gt))
	for i, v := range gt {
		ky[i] = v.ChuoiUTF8()
	}
	than := jsbody.TaoObject(append(khoa, "vnp_SecureHash"), append(gt, chu(hmacHex(sha512.New, string(c.BiMat), strings.Join(ky, "|"))))).JSON()

	tra, err := goiHoan(ctx, c.CB, func(ctx context.Context) (jsbody.Value, error) {
		return goiCong(ctx, c.HTTP, c.APIURL, "VNPAY_API_URL", than, c.HanAPI)
	})
	if err != nil {
		return hongMang(ctx, "VNPay", "NETWORK_ERROR", err, c.HanAPI)
	}
	if tra.Kieu() != jsbody.KieuObject {
		tra = jsbody.TaoObject([]string{"body"}, []jsbody.Value{tra})
	}
	chuHaySo := func(k string) string {
		if v, _ := tra.Lay(k); v.Kieu() == jsbody.KieuChuoi || v.Kieu() == jsbody.KieuSo {
			return jsbody.ChuoiJS(v)
		}
		return ""
	}
	ma, maHoan := chuHaySo("vnp_ResponseCode"), chuHaySo("vnp_TransactionNo")
	if ma == "00" {
		return KetQuaHoan{KetCuc: HoanXong, MaHoan: &maHoan, Tho: tra.JSON()}
	}
	k := KetQuaHoan{KetCuc: HoanKhongRo, MaLoi: &ma, Loi: chu("VNPay refund failed: code=" + ma), Tho: tra.JSON()}
	if slices.Contains(tuChoiVNPay, ma) {
		k.KetCuc = HoanTuChoi
	}
	return k
}

// ── MoMo ────────────────────────────────────────────────────────────────────

func (MoMo) HanHoan() time.Duration { return HanHTTPHoanMoMo }

// Hoan gọi POST /v2/gateway/api/refund. MoMo đòi transId là số.
func (c MoMo) Hoan(ctx context.Context, y YeuCauHoan) KetQuaHoan {
	so := jsquery.ToNumber(y.MaGD)
	if math.IsNaN(so) || math.IsInf(so, 0) { // chưa gửi
		ma := "INVALID_TXN_ID"
		return KetQuaHoan{KetCuc: HoanTuChoi, MaLoi: &ma, Loi: jsbody.Chuoi("providerTxnId không phải số hợp lệ: " + y.MaGD),
			Tho: jsbody.TaoObject([]string{"providerTxnId"}, []jsbody.Value{jsbody.Chuoi(y.MaGD)}).JSON()}
	}
	for _, b := range []struct {
		ten string
		gt  *string
	}{{"MOMO_ACCESS_KEY", c.KhoaTruyCap}, {"MOMO_PARTNER_CODE", c.MaDoiTac}, {"MOMO_SECRET_KEY", c.BiMat}} {
		if b.gt == nil {
			return nemHoan(thieuBien(b.ten).Error())
		}
	}
	f, _ := y.SoTien.Float64()
	tien, yc, moTa := math.Floor(f+0.5), sinhUUID(c.UUID), moTaHoan(y.LyDo, 200) // Math.round
	ky := fmt.Sprintf("accessKey=%s&amount=%.0f&description=%s&orderId=%s&partnerCode=%s&requestId=%s&transId=%s",
		*c.KhoaTruyCap, tien, moTa.ChuoiUTF8(), y.PaymentID, *c.MaDoiTac, yc, jsbody.ChuoiJS(jsbody.So(so)))
	chu := jsbody.Chuoi
	than := jsbody.TaoObject([]string{"partnerCode", "orderId", "requestId", "amount", "transId", "lang", "description", "signature"},
		[]jsbody.Value{chu(*c.MaDoiTac), chu(y.PaymentID), chu(yc), jsbody.So(tien), jsbody.So(so), chu("vi"), moTa, chu(hmacHex(sha256.New, *c.BiMat, ky))}).JSON()

	tra, err := goiHoan(ctx, c.CB, func(ctx context.Context) (jsbody.Value, error) {
		return goiCong(ctx, c.HTTP, c.RefundEndpoint, "MOMO_REFUND_ENDPOINT", than, HanHTTPHoanMoMo)
	})
	if err != nil {
		return hongMang(ctx, "MoMo", "HTTP_ERROR", err, HanHTTPHoanMoMo)
	}
	return ketQuaMoMo(tra)
}

func ketQuaMoMo(tra jsbody.Value) KetQuaHoan {
	tho := tra
	if tra.Kieu() != jsbody.KieuObject && tra.Kieu() != jsbody.KieuMang {
		tho = jsbody.TaoObject([]string{"body"}, []jsbody.Value{tra})
	}
	k := KetQuaHoan{KetCuc: HoanKhongRo, Tho: tho.JSON()}
	ma, _ := tra.Lay("resultCode")
	if ma.Kieu() != jsbody.KieuSo {
		rong := ""
		k.MaLoi, k.Loi = &rong, jsbody.Chuoi("MoMo refund: không đọc được resultCode")
		return k
	}
	if ma.So() == 0 {
		k.KetCuc = HoanXong
		if v, co := tra.Lay("transId"); co {
			s := jsbody.ChuoiJS(v)
			k.MaHoan = &s
		}
		return k
	}
	if slices.Contains(tuChoiMoMo, ma.So()) {
		k.KetCuc = HoanTuChoi
	}
	s := jsbody.ChuoiJS(ma)
	k.MaLoi = &s
	if k.Loi, _ = tra.Lay("message"); k.Loi.Kieu() == jsbody.KieuUndefined || k.Loi.Kieu() == jsbody.KieuNull {
		k.Loi = jsbody.Chuoi(thongDiepMoMo(s))
	}
	return k
}

// ── Mock ────────────────────────────────────────────────────────────────────

func (Mock) HanHoan() time.Duration { return 0 }

// Hoan luôn xong, không gọi mạng.
func (c Mock) Hoan(_ context.Context, y YeuCauHoan) KetQuaHoan {
	ma := "MOCK-RFND-" + strings.ToUpper(sinhUUID(c.UUID)[:8])
	return KetQuaHoan{KetCuc: HoanXong, MaHoan: &ma, Tho: jsbody.TaoObject([]string{"simulated", "refundedAt", "amount"},
		[]jsbody.Value{jsbody.Bool(true), jsbody.Chuoi(httpx.ChuoiISO(bayGio(c.Now))), jsbody.Chuoi(y.SoTien.String())}).JSON()}
}
