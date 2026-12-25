package provider

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/breaker"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
)

const (
	// HanHTTPMoMo là CREATE_TIMEOUT_MS; breaker mặc định (5 s) thường tới trước.
	HanHTTPMoMo = 10 * time.Second
	dauLoiMoMo  = "MoMo createPayment failed: "
)

// CauHinhBreaker là targets[ten] ("momo-charge", "vnpay-charge") của
// resilience.config.ts. Tham số ≤ 0 (chỉ gặp khi test dựng config bằng literal)
// là mặc định 5000 / 50.
func CauHinhBreaker(ten string, timeoutMS, nguongLoiPhanTram float64) breaker.Config {
	if timeoutMS <= 0 {
		timeoutMS = 5000
	}
	if nguongLoiPhanTram <= 0 {
		nguongLoiPhanTram = 50
	}
	return breaker.Config{
		Ten:               ten,
		Timeout:           time.Duration(timeoutMS * float64(time.Millisecond)),
		NguongLoiPhanTram: nguongLoiPhanTram,
		NguongLuot:        5,
		CuaSo:             10 * time.Second,
		SoBucket:          10,
		ThoiGianMo:        30 * time.Second,
	}
}

// Tao gọi POST /v2/gateway/api/create. Không tự gửi lại: MoMo có thể đã nhận
// lượt trước. MaGD là requestId trong thân MoMo trả, không phải cái đã gửi.
// Breaker hết giờ thì request bị huỷ (ID-046).
func (c MoMo) Tao(ctx context.Context, y YeuCauTao) (KetQuaTao, error) {
	for _, b := range []struct {
		ten string
		gt  *string
	}{{"MOMO_ACCESS_KEY", c.KhoaTruyCap}, {"MOMO_IPN_URL", c.IPNURL}, {"MOMO_PARTNER_CODE", c.MaDoiTac},
		{"MOMO_REDIRECT_URL", c.RedirectURL}, {"MOMO_SECRET_KEY", c.BiMat}} {
		if b.gt == nil {
			return KetQuaTao{}, loiCauHinh(b.ten)
		}
	}
	f, _ := y.SoTien.Float64()
	tien := math.Floor(f + 0.5) // Math.round
	yc := sinhUUID(c.UUID)
	ky := fmt.Sprintf("accessKey=%s&amount=%.0f&extraData=&ipnUrl=%s&orderId=%s&orderInfo=%s&partnerCode=%s&redirectUrl=%s&requestId=%s&requestType=captureWallet",
		*c.KhoaTruyCap, tien, *c.IPNURL, y.PaymentID, y.MoTa, *c.MaDoiTac, *c.RedirectURL, yc)
	lang := "vi"
	if y.Locale == "en" {
		lang = "en"
	}
	chu := jsbody.Chuoi
	than := jsbody.TaoObject(
		[]string{"partnerCode", "requestId", "amount", "orderId", "orderInfo", "redirectUrl", "ipnUrl", "requestType", "extraData", "lang", "signature"},
		[]jsbody.Value{chu(*c.MaDoiTac), chu(yc), jsbody.So(tien), chu(y.PaymentID), chu(y.MoTa), chu(*c.RedirectURL), chu(*c.IPNURL),
			chu("captureWallet"), chu(""), chu(lang), chu(hmacHex(sha256.New, *c.BiMat, jsbody.Chuoi(ky).ChuoiUTF8()))}).JSON()

	var tra jsbody.Value
	if err := c.CB.Do(ctx, func(ctx context.Context) (err error) {
		tra, err = goiCong(ctx, c.HTTP, c.Endpoint, "MOMO_ENDPOINT", than, HanHTTPMoMo)
		return err
	}); err != nil {
		return KetQuaTao{}, loiCong{msg: dauLoiMoMo + loiMang(err, HanHTTPMoMo), goc: err}
	}
	if tra.Kieu() == jsbody.KieuNull {
		return KetQuaTao{}, errors.New("provider: MoMo trả thân null") // TypeError của Nest
	}
	if ma, _ := tra.Lay("resultCode"); ma.Kieu() != jsbody.KieuSo || ma.So() != 0 {
		s := jsbody.ChuoiJS(ma)
		return KetQuaTao{}, loiCong{msg: dauLoiMoMo + thongDiepMoMo(s) + " (code=" + s + ")"}
	}
	url, _ := tra.Lay("payUrl")
	if url.Kieu() != jsbody.KieuChuoi || url.ChuoiWTF8() == "" {
		return KetQuaTao{}, loiCong{msg: dauLoiMoMo + "missing payUrl in response"}
	}
	k := KetQuaTao{URL: url.ChuoiUTF8()}
	if v, _ := tra.Lay("requestId"); v.Kieu() == jsbody.KieuChuoi {
		s := v.ChuoiUTF8()
		k.MaGD = &s
	}
	return k, nil
}

// maMoMo là MOMO_RESPONSE_CODE_MAP (momo-response-codes.ts).
var maMoMo = map[string]string{
	"0":    "Giao dịch thành công",
	"9000": "Giao dịch đã được xác nhận, đang xử lý",
	"8000": "Giao dịch đang được xử lý",
	"7000": "Giao dịch đã khởi tạo, chờ người dùng xác nhận",
	"1000": "Giao dịch yêu cầu xác thực",
	"1001": "Giao dịch thất bại do số dư không đủ",
	"1002": "Giao dịch bị từ chối bởi nhà phát hành",
	"1003": "Giao dịch đã bị huỷ",
	"1004": "Số tiền vượt hạn mức thanh toán",
	"1005": "URL hoặc QR code đã hết hạn",
	"1006": "Người dùng từ chối xác nhận thanh toán",
	"2019": "Không tìm thấy đơn hàng",
	"4001": "Chữ ký không hợp lệ",
}

func thongDiepMoMo(ma string) string {
	if s, co := maMoMo[ma]; co {
		return s
	}
	return "Mã lỗi MoMo không xác định: " + ma
}
