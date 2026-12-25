package provider

import (
	"crypto/sha256"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
)

// Mock: cổng giả ngoài production, HMAC-SHA256 cùng luật ghép chuỗi với VNPay
// (mock.signer.ts). Thân là JSON tuỳ ý của người gọi.
type Mock struct{ BiMat BiMat }

func (c Mock) DocIPN(than jsbody.Value) (KetQua, error) {
	k := KetQua{PaymentID: layHay(than, "mock_TxnRef"), MaGD: layHay(than, "mock_TransactionNo"),
		Ma: layHay(than, "mock_ResponseCode"), Tho: than.JSON()}
	k.ThanhCong = la(k.Ma, "00") && la(layHay(than, "mock_TransactionStatus"), "00")

	nhan, _ := than.Lay("mock_SecureHash")
	// Chữ ký hỏng dạng thì Nest trả false trước khi ghép chuỗi.
	if khopDang(nhan, 64) {
		s, err := chuoiKy(than, "mock_SecureHash")
		if err != nil {
			return KetQua{}, err
		}
		k.HopLe = khopChuKy(nhan, hmacHex(sha256.New, string(c.BiMat), s), 64)
	}
	tien := layHay(than, "mock_Amount")
	if la(tien, "") {
		tien = jsbody.Chuoi("0")
	}
	var err error
	k.SoTien, err = decimalTu(tien)
	return k, err
}
