package provider

import (
	"crypto/sha512"
	"strings"
	"unicode/utf16"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// VNPay: HMAC-SHA512 trên query (vnpay.signer.ts).
type VNPay struct{ BiMat BiMat }

// DocIPN: số tiền VNPay gửi là ×100. Nest đọc số tiền trước khi xét kết quả
// chữ ký, nên số không đọc được là lỗi chứ không phải "sai chữ ký".
func (c VNPay) DocIPN(than jsbody.Value) (KetQua, error) {
	if len(utf16.Encode([]rune(string(c.BiMat)))) < 4 {
		return KetQua{}, loiCauHinh("VNPAY_HASH_SECRET")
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
