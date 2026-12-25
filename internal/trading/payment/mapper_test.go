package payment

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

func jsonCua(t *testing.T, v any) string {
	t.Helper()
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		t.Fatal(err)
	}
	return string(bytes.TrimSpace(b.Bytes()))
}

func TestCong(t *testing.T) {
	const hai = `{"name":"VNPAY","displayName":"VNPay","logoUrl":"/logos/vnpay.svg","enabled":true},` +
		`{"name":"MOMO","displayName":"MoMo","logoUrl":"/logos/momo.svg","enabled":true}`
	const mock = `,{"name":"MOCK","displayName":"Mock (Dev)","logoUrl":"/logos/mock.svg","enabled":true}`
	for env, muon := range map[string]string{
		"production": "[" + hai + "]", "development": "[" + hai + mock + "]", "": "[" + hai + mock + "]",
	} {
		if got := jsonCua(t, congTheoEnv(env)); got != muon {
			t.Errorf("NODE_ENV=%q: %s", env, got)
		}
	}
}

func TestDungThanhToan(t *testing.T) {
	id, nhom := uuid.MustParse("0192a4c4-7c5e-7d10-8a3b-1f2e3d4c5b6a"), uuid.MustParse("01a00000-0000-7000-8000-000000000001")
	luc := time.UnixMilli(1794625445678)
	d := dongPayment{ID: id, GroupID: nhom, Amount: decimal.RequireFromString("100000.5000"), RefundedAmount: decimal.RequireFromString("0.0000"),
		CurrencyCode: "VND", Provider: "MOCK", Status: "PENDING", ExpiredAt: luc, Metadata: []byte(`{"b":1.0,"1":null}`),
		Version: 2, CreatedAt: luc, UpdatedAt: luc}
	const tg = `"2026-11-14T03:04:05.678Z"`
	if got, muon := jsonCua(t, thanhToanTu(d)), `{"id":"`+id.String()+`","groupId":"`+nhom.String()+
		`","status":"PENDING","provider":"MOCK","amount":"100000.5","refundedAmount":"0","currencyCode":"VND","paidAt":null,"failedAt":null,`+
		`"refundedAt":null,"expiredAt":`+tg+`,"failureCode":null,"createdAt":`+tg+`}`; got != muon {
		t.Errorf("người mua:\n%s\nmuốn\n%s", got, muon)
	}
	ad, err := thanhToanAdminTu(d)
	if err != nil {
		t.Fatal(err)
	}
	if got, muon := jsonCua(t, ad), `{"id":"`+id.String()+`","groupId":"`+nhom.String()+
		`","userId":null,"amount":"100000.5","refundedAmount":"0","currencyCode":"VND","provider":"MOCK","providerTxnId":null,"status":"PENDING",`+
		`"paidAt":null,"expiredAt":`+tg+`,"failedAt":null,"refundedAt":null,"metadata":{"1":null,"b":1},"failureCode":null,"version":2,`+
		`"createdAt":`+tg+`,"updatedAt":`+tg+`}`; got != muon {
		t.Errorf("admin:\n%s\nmuốn\n%s", got, muon)
	}
	gd, err := giaoDichTu(dongGiaoDich{ID: id, PaymentID: nhom, Type: "WEBHOOK", Status: "SUCCESS", Amount: decimal.RequireFromString("5.0000"),
		RawResponse: []byte(`{}`), CreatedAt: luc})
	if err != nil {
		t.Fatal(err)
	}
	if got, muon := jsonCua(t, gd), `{"id":"`+id.String()+`","paymentId":"`+nhom.String()+
		`","type":"WEBHOOK","status":"SUCCESS","amount":"5","providerRef":null,"providerCode":null,"errorMessage":null,`+
		`"rawRequest":null,"rawResponse":{},"createdAt":`+tg+`}`; got != muon {
		t.Errorf("giao dịch:\n%s\nmuốn\n%s", got, muon)
	}
}
