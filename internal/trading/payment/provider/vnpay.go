package provider

import (
	"context"
	"crypto/sha512"
	"net/http"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/ddevtk/flash-sale-golang/internal/platform/breaker"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// VNPay: HMAC-SHA512 trên query (vnpay.signer.ts).
type VNPay struct {
	MaMay       *string // VNPAY_TMN_CODE, nil là vắng
	BiMat       BiMat
	VangBiMat   bool // không có VNPAY_HASH_SECRET, khác với có mà rỗng ở câu lỗi hoàn tiền
	URL, Locale string
	IPNURL      string // rỗng ⇒ không gửi vnp_NotifyUrl

	// Hoàn tiền: API riêng, hạn HTTP VNPAY_API_TIMEOUT_MS, breaker "vnpay-charge".
	APIURL *string
	HanAPI time.Duration
	HTTP   *http.Client // nil ⇒ khachCong
	CB     *breaker.Breaker
	UUID   func() string    // nil ⇒ uuid v4 ngẫu nhiên
	Now    func() time.Time // nil ⇒ clock.NowUTC
}

func (c VNPay) thieuBiMat() error {
	if len(utf16.Encode([]rune(string(c.BiMat)))) < 4 {
		return loiCauHinh("VNPAY_HASH_SECRET")
	}
	return nil
}

var gioVN = time.FixedZone("ICT", 7*3600)

func ngayVN(t time.Time) string { return t.In(gioVN).Format("20060102150405") }

// Tao dựng URL đã ký, không gọi mạng. Số tiền gửi là ×100.
func (c VNPay) Tao(_ context.Context, y YeuCauTao) (KetQuaTao, error) {
	if c.MaMay == nil {
		return KetQuaTao{}, loiCauHinh("VNPAY_TMN_CODE")
	}
	if err := c.thieuBiMat(); err != nil {
		return KetQuaTao{}, err
	}
	locale := y.Locale
	if locale == "" {
		locale = c.Locale
	}
	chu := jsbody.Chuoi
	s, err := chuoiKy(jsbody.TaoObject(
		[]string{"vnp_Version", "vnp_Command", "vnp_TmnCode", "vnp_Locale", "vnp_CurrCode", "vnp_TxnRef", "vnp_OrderInfo", "vnp_OrderType",
			"vnp_Amount", "vnp_ReturnUrl", "vnp_IpAddr", "vnp_CreateDate", "vnp_ExpireDate", "vnp_NotifyUrl"},
		[]jsbody.Value{chu("2.1.0"), chu("pay"), chu(*c.MaMay), chu(locale), chu(y.TienTe), chu(y.PaymentID), chu(y.MoTa), chu("other"),
			chu(y.SoTien.Shift(2).StringFixed(0)), y.TraVe, chu(y.IP), chu(ngayVN(y.TaoLuc)), chu(ngayVN(y.HetHan)), chu(c.IPNURL)}))
	if err != nil {
		return KetQuaTao{}, err
	}
	return KetQuaTao{URL: c.URL + "?" + s + "&vnp_SecureHash=" + hmacHex(sha512.New, string(c.BiMat), s) + "&vnp_SecureHashType=HmacSHA512"}, nil
}

// DocIPN: số tiền VNPay gửi là ×100. Nest đọc số tiền trước khi xét kết quả
// chữ ký, nên số không đọc được là lỗi chứ không phải "sai chữ ký".
func (c VNPay) DocIPN(than jsbody.Value) (KetQua, error) {
	if err := c.thieuBiMat(); err != nil {
		return KetQua{}, err
	}
	k := KetQua{PaymentID: layHay(than, "vnp_TxnRef"), MaGD: layHay(than, "vnp_TransactionNo"),
		Ma: layHay(than, "vnp_ResponseCode"), Tho: than.JSON()}
	k.ThanhCong = la(k.Ma, "00") && la(layHay(than, "vnp_TransactionStatus"), "00")

	nhan, _ := than.Lay("vnp_SecureHash")
	if khopDang(nhan, 128) {
		s, err := chuoiKy(than, "vnp_SecureHash", "vnp_SecureHashType")
		if err != nil {
			return KetQua{}, err
		}
		k.HopLe = khopChuKy(nhan, hmacHex(sha512.New, string(c.BiMat), s), 128)
	}
	tien := layHay(than, "vnp_Amount")
	if la(tien, "") {
		tien = jsbody.Chuoi("0")
	}
	t, err := decimalTu(tien)
	if err != nil {
		return KetQua{}, err
	}
	k.SoTien = chia100(t)
	return k, nil
}

// chia100 dời dấu phẩy của văn bản thập phân sang trái hai chữ số.
func chia100(s string) string {
	if s == "NaN" || strings.HasSuffix(s, "Infinity") {
		return s
	}
	r, err := jsquery.DecimalJS(s + "e-2")
	if err != nil {
		return s // không tới: s là văn bản của DecimalJS
	}
	return r
}
