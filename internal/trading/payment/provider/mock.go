package provider

import (
	"context"
	"crypto/sha256"
	"strings"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
)

// Mock: cổng giả ngoài production, HMAC-SHA256 cùng luật ghép chuỗi với VNPay
// (mock.signer.ts). Thân là JSON tuỳ ý của người gọi.
type Mock struct {
	BiMat       BiMat
	FrontendURL string
	UUID        func() string    // nil ⇒ uuid v4 ngẫu nhiên
	Now         func() time.Time // nil ⇒ clock.NowUTC
}

// Tao trả trang chờ của frontend; bên gọi hẹn IPN tự xác nhận (IPNTuDong).
func (c Mock) Tao(_ context.Context, y YeuCauTao) (KetQuaTao, error) {
	ma := "MOCK-" + strings.ToUpper(sinhUUID(c.UUID)[:8])
	return KetQuaTao{URL: c.FrontendURL + "/payment/mock-pending?paymentId=" + y.PaymentID, MaGD: &ma}, nil
}

// maHong: mã lỗi và xác suất (FAIL_CODES của mock-confirm.processor.ts).
var maHong = []struct {
	ma string
	xs float64
}{{"51", 0.4}, {"24", 0.3}, {"11", 0.2}, {"07", 0.1}}

// IPNTuDong dựng thân IPN mà MockConfirmJobProcessor tự gửi: hỏng với xác suất
// tyLeHong, mã theo maHong. ngauNhien là Math.random.
func (c Mock) IPNTuDong(paymentID, maGD, soTien string, tyLeHong float64, ngauNhien func() float64, luc time.Time) (jsbody.Value, error) {
	ma, tt := "00", "00"
	if ngauNhien() < tyLeHong {
		ma, tt = "99", "02"
		r, tong := ngauNhien(), 0.0
		for _, m := range maHong {
			if tong += m.xs; r <= tong {
				ma = m.ma
				break
			}
		}
	}
	khoa := []string{"mock_TxnRef", "mock_TransactionNo", "mock_Amount", "mock_ResponseCode", "mock_TransactionStatus", "mock_PayDate"}
	gt := []jsbody.Value{jsbody.Chuoi(paymentID), jsbody.Chuoi(maGD), jsbody.Chuoi(soTien), jsbody.Chuoi(ma), jsbody.Chuoi(tt),
		jsbody.Chuoi(luc.UTC().Format("20060102150405"))}
	s, err := chuoiKy(jsbody.TaoObject(khoa, gt))
	if err != nil {
		return jsbody.Value{}, err
	}
	return jsbody.TaoObject(append(khoa, "mock_SecureHash"), append(gt, jsbody.Chuoi(hmacHex(sha256.New, string(c.BiMat), s)))), nil
}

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
