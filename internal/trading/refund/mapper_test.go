package refund

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

var (
	idThu  = uuid.MustParse("0192a4c4-7c5e-7d10-8a3b-1f2e3d4c5b6a")
	uidThu = uuid.MustParse("5b2c0000-0000-7000-8000-000000049941")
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

func TestTenHang(t *testing.T) {
	const thay = "SKU 0192a4c4"
	for _, c := range []struct{ info, muon string }{
		{`{"name":" Áo "}`, " Áo "},
		{`{"name":"  "}`, thay},
		{`{"name":"\u00a0\ufeff"}`, thay}, // trim() của JS bỏ cả NBSP và BOM
		{`{"name":5}`, thay},
		{`{"name":null}`, thay},
		{`{}`, thay},
		{`[{"name":"x"}]`, thay},
		{`"x"`, thay},
		{`null`, thay},
		{``, thay},
	} {
		var info []byte
		if c.info != "" {
			info = []byte(c.info)
		}
		if got, err := tenHang(info, idThu); err != nil || got != c.muon {
			t.Errorf("%s = %q, %v, muốn %q", c.info, got, err, c.muon)
		}
	}
}

func TestDungYeuCau(t *testing.T) {
	luc := time.UnixMilli(1794625445678)
	const tg = `"2026-11-14T03:04:05.678Z"`
	d := dongYeuCau{ID: idThu, OrderID: idThu, UserID: uidThu, ReasonCode: "OTHER", ReasonText: "lý do <b>", Status: "PENDING", CreatedAt: luc}
	const dau = `{"id":"0192a4c4-7c5e-7d10-8a3b-1f2e3d4c5b6a","orderId":"0192a4c4-7c5e-7d10-8a3b-1f2e3d4c5b6a",` +
		`"userId":"5b2c0000-0000-7000-8000-000000049941","reasonCode":"OTHER","reasonText":"lý do <b>","evidenceUrls":`
	if got, muon := jsonCua(t, yeuCauTu(d)), dau+`[],"status":"PENDING","adminNote":null,"paymentId":null,"refundedAmount":null,`+
		`"providerRefundId":null,"createdAt":`+tg+`,"processedAt":null}`; got != muon {
		t.Errorf("chưa hoàn:\n%s\nmuốn\n%s", got, muon)
	}
	ghiChu := "ok"
	d.EvidenceUrls, d.Status, d.AdminNote, d.PaymentID = []string{"a", "b"}, "APPROVED", &ghiChu, &idThu
	d.RefundedAmount, d.ProviderRefundID, d.ProcessedAt = decimal.NewNullDecimal(decimal.RequireFromString("50000.0000")), &ghiChu, &luc
	xong := dau + `["a","b"],"status":"APPROVED","adminNote":"ok","paymentId":"0192a4c4-7c5e-7d10-8a3b-1f2e3d4c5b6a","refundedAmount":"50000",` +
		`"providerRefundId":"ok","createdAt":` + tg + `,"processedAt":` + tg
	if got := jsonCua(t, yeuCauTu(d)); got != xong+"}" {
		t.Errorf("đã hoàn:\n%s\nmuốn\n%s", got, xong+"}")
	}

	ad := YeuCauAdmin{YeuCau: yeuCauTu(d), Order: DonHoan{ID: idThu, OrderNumber: "ORD-1", Status: "DELIVERED", TotalPrice: "100000",
		Items: []DongHoan{{ID: uidThu, Name: "Áo", Quantity: 2, UnitPrice: "50000"}}},
		User: NguoiMua{ID: uidThu, Email: "a@b.c"}}
	don := `,"order":{"id":"0192a4c4-7c5e-7d10-8a3b-1f2e3d4c5b6a","orderNumber":"ORD-1","status":"DELIVERED","deliveredAt":null,"totalPrice":"100000",` +
		`"items":[{"id":"5b2c0000-0000-7000-8000-000000049941","name":"Áo","quantity":2,"unitPrice":"50000","thumbnailUrl":null}],"payment":`
	nguoi := `},"user":{"id":"5b2c0000-0000-7000-8000-000000049941","email":"a@b.c","name":null}}`
	if got, muon := jsonCua(t, ad), xong+don+`null`+nguoi; got != muon {
		t.Errorf("admin:\n%s\nmuốn\n%s", got, muon)
	}
	ad.Order.Payment = &PaymentHoan{ID: idThu, Provider: "MOCK", Amount: "100000", Status: "COMPLETED"}
	if got, muon := jsonCua(t, ad), xong+don+
		`{"id":"0192a4c4-7c5e-7d10-8a3b-1f2e3d4c5b6a","provider":"MOCK","amount":"100000","status":"COMPLETED"}`+nguoi; got != muon {
		t.Errorf("admin có payment:\n%s\nmuốn\n%s", got, muon)
	}
}
