// Package provider là ba cổng thanh toán: đọc và kiểm thông báo (IPN), tạo lượt
// thanh toán, hoàn tiền. Port verifyWebhook, createPayment và refund của
// VNPayProvider, MoMoProvider, MockProvider (backend/src/modules/payment/providers,
// Nest 3ed244e). Chỉ MoMo.Tao và Hoan của VNPay, MoMo gọi mạng. Corpus
// testdata/{ipn,taocong,hoan}.jsonl khoá từng ca với provider thật.
package provider

import (
	"crypto/hmac"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// KetQua là WebhookVerificationResult. PaymentID, MaGD, Ma giữ nguyên kiểu JS:
// khoá lặp của VNPay hay thân JSON của mock có thể không phải chuỗi, và Nest
// chỉ hỏng khi đưa chúng vào DB.
type KetQua struct {
	HopLe     bool // chữ ký đúng
	ThanhCong bool // cổng báo thu tiền thành công
	PaymentID jsbody.Value
	MaGD      jsbody.Value
	Ma        jsbody.Value // mã trả lời của cổng
	// SoTien là văn bản thập phân của new Prisma.Decimal(…), có thể là
	// "Infinity" hay "NaN".
	SoTien string
	Tho    json.RawMessage // rawData, ghi vào payment_transactions.raw_request
}

// Cong đọc IPN của một cổng. than là object JS: query đã parse (VNPay) hay thân
// JSON. Lỗi trả về là chỗ Nest ném (thiếu cấu hình, số tiền không đọc được);
// sai chữ ký KHÔNG phải lỗi (HopLe false).
type Cong interface {
	DocIPN(than jsbody.Value) (KetQua, error)
}

// BiMat là khoá ký. In ra bằng fmt hay log chỉ thấy "[che]".
type BiMat string

func (BiMat) String() string   { return "[che]" }
func (BiMat) GoString() string { return "[che]" }

var (
	errThieuCauHinh = errors.New("provider: thiếu cấu hình cổng thanh toán")
	errURI          = errors.New("provider: URI malformed (surrogate lẻ)")
)

// layHay là `than[khoa] || ”`: giá trị falsy của JS thành chuỗi rỗng.
func layHay(than jsbody.Value, khoa string) jsbody.Value {
	v, _ := than.Lay(khoa)
	if falsy(v) {
		return jsbody.Chuoi("")
	}
	return v
}

func falsy(v jsbody.Value) bool {
	switch v.Kieu() {
	case jsbody.KieuUndefined, jsbody.KieuNull:
		return true
	case jsbody.KieuBool:
		return !v.Bool()
	case jsbody.KieuSo:
		return v.So() == 0
	case jsbody.KieuChuoi:
		return v.ChuoiWTF8() == ""
	}
	return false
}

// la là `v === s`.
func la(v jsbody.Value, s string) bool {
	return v.Kieu() == jsbody.KieuChuoi && v.ChuoiWTF8() == s
}

// decimalTu là new Prisma.Decimal(v) với v là chuỗi hay số.
func decimalTu(v jsbody.Value) (string, error) {
	if k := v.Kieu(); k != jsbody.KieuChuoi && k != jsbody.KieuSo {
		return "", jsquery.ErrDecimalJS
	}
	return jsquery.DecimalJS(jsbody.ChuoiJS(v))
}

// chuoiKy dựng chuỗi ký kiểu VNPay (VNPaySigner và MockSigner dùng chung luật):
// bỏ khoá trong bo và giá trị rỗng, null; sắp khoá theo đơn vị UTF-16; nối
// khoá=encodeURIComponent(giá trị) bằng &. Khoá không mã hoá.
func chuoiKy(than jsbody.Value, bo ...string) (string, error) {
	type cap struct {
		khoa string
		thu  []uint16
		gt   string
	}
	var ds []cap
	for k, v := range than.CacCap() {
		if slices.Contains(bo, k) || v.Kieu() == jsbody.KieuNull || v.Kieu() == jsbody.KieuUndefined || la(v, "") {
			continue
		}
		s := jsbody.ChuoiJS(v)
		if !utf8.ValidString(s) {
			return "", errURI
		}
		ds = append(ds, cap{khoa: k, thu: utf16.Encode([]rune(k)), gt: jsquery.MaHoaURIComponent(s)})
	}
	slices.SortStableFunc(ds, func(a, b cap) int { return slices.Compare(a.thu, b.thu) })
	ps := make([]string, len(ds))
	for i, c := range ds {
		ps[i] = c.khoa + "=" + c.gt
	}
	return strings.Join(ps, "&"), nil
}

func hmacHex(bam func() hash.Hash, biMat, s string) string {
	h := hmac.New(bam, []byte(biMat))
	h.Write([]byte(s))
	return hex.EncodeToString(h.Sum(nil))
}

// khopChuKy: nhan đúng dạng và bằng tinh (không phân biệt hoa), so trong thời
// gian hằng.
func khopChuKy(nhan jsbody.Value, tinh string, dai int) bool {
	return khopDang(nhan, dai) && hmac.Equal([]byte(strings.ToLower(nhan.ChuoiWTF8())), []byte(tinh))
}

// khopDang: chuỗi đúng dai ký tự hex.
func khopDang(nhan jsbody.Value, dai int) bool {
	s := nhan.ChuoiWTF8()
	if len(s) != dai {
		return false
	}
	for i := range len(s) {
		if c := s[i]; (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return false
		}
	}
	return true
}

func loiCauHinh(ten string) error { return fmt.Errorf("%w: %s", errThieuCauHinh, ten) }
