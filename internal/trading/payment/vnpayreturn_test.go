package payment

import (
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

func TestVNPayReturn(t *testing.T) {
	for _, c := range []struct{ query, muon string }{
		{"vnp_ResponseCode=00&vnp_TransactionStatus=00&vnp_TxnRef=p1&vnp_TransactionNo=123",
			`{"success":true,"paymentId":"p1","providerTxnId":"123","responseCode":"00"}`},
		{"vnp_ResponseCode=24&vnp_TxnRef=p1", `{"success":false,"paymentId":"p1","responseCode":"24"}`},
		{"vnp_ResponseCode=00&vnp_TransactionStatus=02", `{"success":false,"responseCode":"00"}`},
		{"", `{"success":false}`},
		{"vnp_TxnRef=", `{"success":false,"paymentId":""}`},
		{"vnp_TxnRef=a&vnp_TxnRef=b", `{"success":false,"paymentId":["a","b"]}`},
		{"vnp_ResponseCode=00&vnp_ResponseCode=00&vnp_TransactionStatus=00", `{"success":false,"responseCode":["00","00"]}`},
		{"vnp_TxnRef=%3Cb%3E%22%C3%A1", `{"success":false,"paymentId":"<b>\"á"}`},
	} {
		if got := string(traVNPay(jsquery.Parse(c.query))); got != c.muon {
			t.Errorf("%q:\n  %s\nmuốn\n  %s", c.query, got, c.muon)
		}
	}
}
