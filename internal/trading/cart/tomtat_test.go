package cart

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

var (
	idGio   = uuid.MustParse("01a00000-0000-7000-8000-000000000001")
	idShopA = uuid.MustParse("01a00000-0000-7000-8000-0000000000a1")
	idShopB = uuid.MustParse("01a00000-0000-7000-8000-0000000000b1")
	idDong1 = uuid.MustParse("01a00000-0000-7000-8000-0000000000d1")
	idDong2 = uuid.MustParse("01a00000-0000-7000-8000-0000000000d2")
	idSKU1  = uuid.MustParse("01a00000-0000-7000-8000-000000000501")
	idSKU2  = uuid.MustParse("01a00000-0000-7000-8000-000000000502")
)

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func chuoi(s string) *string { return &s }

func dong(shop uuid.UUID, gia string, soLuong int32, chon bool) dongGio {
	return dongGio{ID: idDong1, CartID: idGio, ShopID: shop, SkuID: idSKU1, ShopName: chuoi("Shop"),
		Price: dec(gia), Quantity: soLuong, IsSelected: chon}
}

func tomTat(t *testing.T, ds ...dongGio) *Gio {
	t.Helper()
	g, err := dungTomTat(gio{ID: idGio, Status: "ACTIVE", UpdatedAt: time.UnixMilli(1794625445678).UTC()}, ds)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestDungTomTat(t *testing.T) {
	t.Run("rong", func(t *testing.T) {
		b, err := json.Marshal(tomTat(t))
		if err != nil {
			t.Fatal(err)
		}
		muon := `{"cartId":"01a00000-0000-7000-8000-000000000001","status":"ACTIVE","shops":[],` +
			`"totalItemCount":0,"selectedItemCount":0,"selectedSubtotal":"0.0000",` +
			`"updatedAt":"2026-11-14T03:04:05.678Z"}`
		if string(b) != muon {
			t.Errorf("tóm tắt giỏ rỗng = %s\nmuốn %s", b, muon)
		}
	})

	t.Run("gom-theo-shop-giu-thu-tu", func(t *testing.T) {
		g := tomTat(t, dong(idShopB, "1", 1, true), dong(idShopA, "2", 1, true), dong(idShopB, "3", 1, true))
		if len(g.Shops) != 2 || g.Shops[0].ShopID != idShopB || g.Shops[1].ShopID != idShopA ||
			len(g.Shops[0].Items) != 2 || len(g.Shops[1].Items) != 1 {
			t.Fatalf("nhóm = %+v", g.Shops)
		}
		if g.Shops[0].Items[0].Price != "1.0000" || g.Shops[0].Items[1].Price != "3.0000" {
			t.Errorf("thứ tự dòng trong nhóm B = %+v", g.Shops[0].Items)
		}
		if g.Shops[0].Subtotal != "4.0000" || g.SelectedSubtotal != "6.0000" {
			t.Errorf("tổng = %s / %s", g.Shops[0].Subtotal, g.SelectedSubtotal)
		}
	})

	t.Run("ten-shop-dong-dau", func(t *testing.T) {
		a, b := dong(idShopA, "1", 1, true), dong(idShopA, "1", 1, true)
		a.ShopName, b.ShopName = chuoi("Tên cũ"), chuoi("Tên mới")
		g := tomTat(t, a, b)
		if len(g.Shops) != 1 || g.Shops[0].ShopName == nil || *g.Shops[0].ShopName != "Tên cũ" {
			t.Errorf("shopName = %+v", g.Shops)
		}
	})

	t.Run("bo-tick", func(t *testing.T) {
		g := tomTat(t, dong(idShopA, "100", 2, true), dong(idShopA, "50", 3, false))
		n := g.Shops[0]
		if n.Subtotal != "350.0000" || n.SelectedSubtotal != "200.0000" || n.SelectedItemCount != 1 {
			t.Errorf("nhóm = %s / %s / %d", n.Subtotal, n.SelectedSubtotal, n.SelectedItemCount)
		}
		if g.TotalItemCount != 2 || g.SelectedItemCount != 1 || g.SelectedSubtotal != "200.0000" {
			t.Errorf("giỏ = %d / %d / %s", g.TotalItemCount, g.SelectedItemCount, g.SelectedSubtotal)
		}
	})

	t.Run("gia-le-cu", func(t *testing.T) {
		it := tomTat(t, dong(idShopA, "120000.5", 3, true)).Shops[0].Items[0]
		if it.Price != "120000.5000" || it.LineTotal != "360001.5000" {
			t.Errorf("price %s lineTotal %s", it.Price, it.LineTotal)
		}
	})

	t.Run("gia-lon-nhat", func(t *testing.T) {
		g := tomTat(t, dong(idShopA, "999999999999999", 99, true))
		if got := g.Shops[0].Items[0].LineTotal; got != "98999999999999901.0000" {
			t.Errorf("lineTotal = %s", got)
		}
		if g.SelectedSubtotal != "98999999999999901.0000" {
			t.Errorf("selectedSubtotal = %s", g.SelectedSubtotal)
		}
	})

	t.Run("sku-info", func(t *testing.T) {
		d := dong(idShopA, "1", 1, true)
		d.SkuInfo = []byte(`{"10":"x","2":1.0}`)
		e := dong(idShopA, "1", 1, true)
		g := tomTat(t, d, e)
		if got := string(g.Shops[0].Items[0].SkuInfo); got != `{"2":1,"10":"x"}` {
			t.Errorf("skuInfo = %s", got)
		}
		b, err := json.Marshal(g.Shops[0].Items[1])
		if err != nil {
			t.Fatal(err)
		}
		muon := `{"id":"01a00000-0000-7000-8000-0000000000d1","skuId":"01a00000-0000-7000-8000-000000000501",` +
			`"quantity":1,"price":"1.0000","lineTotal":"1.0000","isSelected":true,"version":0,` +
			`"productImg":null,"skuInfo":null}`
		if string(b) != muon {
			t.Errorf("dòng = %s\nmuốn %s", b, muon)
		}
	})
}
