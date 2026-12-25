package provider

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"syscall"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/breaker"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
)

const (
	// HanHTTPMoMo là CREATE_TIMEOUT_MS; breaker mặc định (5 s) thường tới trước.
	HanHTTPMoMo  = 10 * time.Second
	tranThanMoMo = 1 << 20
	dauLoiMoMo   = "MoMo createPayment failed: "
)

// CauHinhBreaker là targets['momo-charge'] của resilience.config.ts. Tham số
// ≤ 0 (chỉ gặp khi test dựng config bằng literal) là mặc định 5000 / 50.
func CauHinhBreaker(timeoutMS, nguongLoiPhanTram float64) breaker.Config {
	if timeoutMS <= 0 {
		timeoutMS = 5000
	}
	if nguongLoiPhanTram <= 0 {
		nguongLoiPhanTram = 50
	}
	return breaker.Config{
		Ten:               "momo-charge",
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
		tra, err = c.gui(ctx, than)
		return err
	}); err != nil {
		return KetQuaTao{}, loiCong{msg: dauLoiMoMo + loiMang(err), goc: err}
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

// loiAxios mang nguyên văn thông điệp mà axios đưa cho Nest.
type loiAxios string

func (e loiAxios) Error() string { return string(e) }

// gui gửi than và đọc thân trả lời như axios: 2xx là thành công, thân không
// phải JSON là chuỗi.
func (c MoMo) gui(ctx context.Context, than []byte) (jsbody.Value, error) {
	if c.Endpoint == nil { // getOrThrow nằm trong hàm được breaker bọc
		return jsbody.Value{}, loiAxios(`Configuration key "MOMO_ENDPOINT" does not exist`)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, *c.Endpoint, bytes.NewReader(than))
	if err != nil {
		return jsbody.Value{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return jsbody.Value{}, err
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(res.Body, tranThanMoMo))
	if err != nil {
		return jsbody.Value{}, err
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return jsbody.Value{}, loiAxios(fmt.Sprintf("Request failed with status code %d", res.StatusCode))
	}
	v, err := jsbody.Parse(b)
	if err != nil {
		return jsbody.Chuoi(string(b)), nil //nolint:nilerr // axios bỏ qua lỗi JSON.parse
	}
	return v, nil
}

// loiMang dịch lỗi mạng của Go sang câu của Node: Nest đưa câu đó cho client.
// Lỗi không có câu tương ứng thì chỉ nói "Network Error"; nguyên nhân ở log.
func loiMang(err error) string {
	var (
		ax  loiAxios
		dns *net.DNSError
		op  *net.OpError
		ne  net.Error
	)
	switch {
	case errors.Is(err, breaker.ErrOpen), errors.Is(err, breaker.ErrTimeout), errors.As(err, &ax):
		return err.Error()
	case errors.As(err, &dns):
		return "getaddrinfo ENOTFOUND " + dns.Name
	case errors.Is(err, syscall.ECONNREFUSED) && errors.As(err, &op) && op.Addr != nil:
		return "connect ECONNREFUSED " + op.Addr.String()
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, syscall.ECONNRESET):
		return "socket hang up"
	case errors.As(err, &ne) && ne.Timeout():
		return fmt.Sprintf("timeout of %dms exceeded", HanHTTPMoMo.Milliseconds())
	}
	return "Network Error"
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
