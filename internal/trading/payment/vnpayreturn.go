// internal/trading/payment/vnpayreturn.go
package payment

import (
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// traVNPay port handleReturn (vnpay-webhook.controller.ts:49): trang VNPay
// chuyển trình duyệt về, chỉ để hiển thị — không kiểm chữ ký, không đọc DB.
// Key vắng thì bỏ (undefined); key lặp in mảng, và mảng không bao giờ === '00'.
func traVNPay(q jsquery.Query) []byte {
	la00 := func(key string) bool {
		e, co := q.Get(key)
		return co && !e.IsArray() && e.Vals[0] == "00"
	}
	b := []byte(`{"success":false`)
	if la00("vnp_ResponseCode") && la00("vnp_TransactionStatus") {
		b = []byte(`{"success":true`)
	}
	for _, c := range [...]struct{ ra, vao string }{
		{"paymentId", "vnp_TxnRef"}, {"providerTxnId", "vnp_TransactionNo"}, {"responseCode", "vnp_ResponseCode"},
	} {
		e, co := q.Get(c.vao)
		if !co {
			continue
		}
		b = append(b, `,"`+c.ra+`":`...)
		if !e.IsArray() {
			b = jsjson.AppendChuoi(b, e.Vals[0])
			continue
		}
		for i, v := range e.Vals {
			dau := byte(',')
			if i == 0 {
				dau = '['
			}
			b = jsjson.AppendChuoi(append(b, dau), v)
		}
		b = append(b, ']')
	}
	return append(b, '}')
}
