package order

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

func dec(t *testing.T, s string) decimal.Decimal {
	t.Helper()
	d, err := decimal.NewFromString(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestDungDon(t *testing.T) {
	luc := time.Date(2026, 12, 1, 2, 3, 4, 5_000_000, time.UTC)
	uid := uuid.MustParse("5b2c0000-0000-7000-8000-000000049941")
	d := dongDon{
		ID: uuid.MustParse(uuidThu), OrderNumber: "ORD-1", UserID: &uid,
		ShopID: uuid.MustParse("01a00000-0000-7000-8000-000000000001"), ShopName: "Shop & <b>",
		SubTotal: dec(t, "250000.5000"), ShippingFee: dec(t, "0.0000"), Discount: dec(t, "10.0500"), TotalPrice: dec(t, "249990.4500"),
		CurrencyCode: "VND", ShippingAddress: []byte(`{"10":"x","2":1.0}`), Status: "PAID", Version: 3,
		CreatedAt: luc, UpdatedAt: luc.Add(time.Millisecond),
	}
	hang := dongHang{ID: uid, OrderID: d.ID, SkuID: d.ShopID, Price: dec(t, "88000.0000"), Quantity: 2}

	rong, err := dungDon(d, []Dong{})
	if err != nil {
		t.Fatal(err)
	}
	const dau = `{"id":"0192a4c4-7c5e-7d10-8a3b-1f2e3d4c5b6a","orderNumber":"ORD-1","groupId":null,` +
		`"userId":"5b2c0000-0000-7000-8000-000000049941","shopId":"01a00000-0000-7000-8000-000000000001","shopName":"Shop & <b>",` +
		`"subTotal":"250000.5","shippingFee":"0","discount":"10.05","totalPrice":"249990.45","currencyCode":"VND",` +
		`"shippingAddress":{"2":1,"10":"x"},"status":"PAID","appliedCoupon":null,"idempotencyKey":null,"version":3,` +
		`"createdAt":"2026-12-01T02:03:04.005Z","updatedAt":"2026-12-01T02:03:04.006Z","deliveredAt":null,"items":`
	if got := jsonCua(t, rong); got != dau+`[]}` {
		t.Errorf("đơn không dòng:\n%s", got)
	}

	h, err := dongTu(hang)
	if err != nil {
		t.Fatal(err)
	}
	don, err := dungDon(d, []Dong{h})
	if err != nil {
		t.Fatal(err)
	}
	const dong = `"id":"5b2c0000-0000-7000-8000-000000049941","orderId":"0192a4c4-7c5e-7d10-8a3b-1f2e3d4c5b6a",` +
		`"skuId":"01a00000-0000-7000-8000-000000000001","skuInfo":null,"productImg":null,"price":"88000","quantity":2`
	if got := jsonCua(t, don); got != dau+`[{`+dong+`}]}` {
		t.Errorf("đơn một dòng:\n%s", got)
	}

	ct, err := dungDon(d, []DongChiTiet{{Dong: h}})
	if err != nil {
		t.Fatal(err)
	}
	if got := jsonCua(t, ct); got != dau+`[{`+dong+`,"productId":null,"productName":null,"skuAttributes":null}]}` {
		t.Errorf("chi tiết, SKU mất:\n%s", got)
	}
}

func TestLichSuTu(t *testing.T) {
	ly := "x"
	id := uuid.MustParse(uuidThu)
	ls, err := lichSuTu(dongLichSu{ID: id, OrderID: id, FromStatus: "PENDING", ToStatus: "PAID", Reason: &ly,
		ChangedBy: "system", Metadata: []byte(`{"b":1,"a":null}`), CreatedAt: time.UnixMilli(0)})
	if err != nil {
		t.Fatal(err)
	}
	if got := jsonCua(t, ls); got != `{"id":"`+uuidThu+`","orderId":"`+uuidThu+`","fromStatus":"PENDING","toStatus":"PAID",`+
		`"reason":"x","changedBy":"system","metadata":{"b":1,"a":null},"createdAt":"1970-01-01T00:00:00.000Z"}` {
		t.Errorf("got %s", got)
	}
}
