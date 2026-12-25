package cart

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
)

const (
	jDong1 = `"01a00000-0000-7000-8000-0000000000d1"`
	jSKU1  = `"01a00000-0000-7000-8000-000000000501"`
)

func vanDeJSON(kind, severity, msg, details string) string {
	s := `{"itemId":` + jDong1 + `,"skuId":` + jSKU1 + `,"kind":"` + kind + `","severity":"` + severity +
		`","message":"` + msg + `"`
	if details != "" {
		s += `,"details":` + details
	}
	return s + `}`
}

// chanJSON: một vấn đề chặn, giá mới nhất là gia ("" ⇒ latestPrices rỗng).
func chanJSON(kind, msg, details, gia string) string {
	lp := `{}`
	if gia != "" {
		lp = `{` + jDong1 + `:"` + gia + `"}`
	}
	return `{"ok":false,"blocking":[` + vanDeJSON(kind, "BLOCKING", msg, details) + `],"warnings":[],"latestPrices":` + lp + `}`
}

func canh(kind, msg, details, gia string) string {
	return `{"ok":true,"blocking":[],"warnings":[` + vanDeJSON(kind, "WARNING", msg, details) +
		`],"latestPrices":{` + jDong1 + `:"` + gia + `"}}`
}

func TestKiemCacDong(t *testing.T) {
	const (
		tat       = "SKU is currently inactive"
		spXoa     = "Product is no longer available"
		shopTat   = "Shop is currently inactive"
		hetHang   = "Product is currently out of stock"
		vuotKho   = "Số lượng yêu cầu vượt quá tồn kho"
		giaTang   = "Giá đã tăng so với lúc thêm vào giỏ"
		giaGiam   = "Giá đã giảm so với lúc thêm vào giỏ"
		giaGoc    = "88000.0000"
		khongChon = "Không có sản phẩm nào được chọn để thanh toán"
	)
	gocSKU := func() skuBan {
		return skuBan{ID: idSKU1, ShopID: idShopA, Status: 1, SPStatus: 1, ShopStatus: 1, Price: dec("88000"),
			CoKho: true, TotalStock: 10, ReservedStock: 4} // còn bán 6
	}
	for _, c := range []struct {
		ten  string
		sku  func(*skuBan)
		dong func(*dongGio)
		vang bool // SKU không có trong map
		muon string
	}{
		{ten: "khong-co-sku", vang: true, muon: chanJSON("SKU_INACTIVE", tat, "", "")},
		{ten: "sku-tat", sku: func(s *skuBan) { s.Status = 0 }, muon: chanJSON("SKU_INACTIVE", tat, "", giaGoc)},
		{ten: "sp-da-xoa", sku: func(s *skuBan) { s.SPDeleted = 1 }, muon: chanJSON("PRODUCT_DELETED", spXoa, "", giaGoc)},
		{ten: "sp-an", sku: func(s *skuBan) { s.SPStatus = 0 }, muon: chanJSON("PRODUCT_DELETED", spXoa, "", giaGoc)},
		{ten: "shop-tat", sku: func(s *skuBan) { s.ShopStatus = 0 }, muon: chanJSON("SHOP_INACTIVE", shopTat, "", giaGoc)},
		{ten: "shop-da-xoa", sku: func(s *skuBan) { s.ShopDeleted = 1 }, muon: chanJSON("SHOP_INACTIVE", shopTat, "", giaGoc)},
		{ten: "het-hang", sku: func(s *skuBan) { s.ReservedStock = 10 }, muon: chanJSON("OUT_OF_STOCK", hetHang, "", giaGoc)},
		{ten: "khong-co-kho", sku: func(s *skuBan) { s.CoKho = false }, muon: chanJSON("OUT_OF_STOCK", hetHang, "", giaGoc)},
		{ten: "giu-qua-tong", sku: func(s *skuBan) { s.ReservedStock = 12 }, muon: chanJSON("OUT_OF_STOCK", hetHang, "", giaGoc)},
		{ten: "vuot-kho", dong: func(d *dongGio) { d.Quantity = 7 },
			muon: chanJSON("QUANTITY_EXCEEDS_STOCK", vuotKho, `{"requested":7,"available":6}`, giaGoc)},
		{ten: "vua-bang-kho", dong: func(d *dongGio) { d.Quantity = 6 },
			muon: `{"ok":true,"blocking":[],"warnings":[],"latestPrices":{` + jDong1 + `:"` + giaGoc + `"}}`},
		{ten: "gia-tang", sku: func(s *skuBan) { s.Price = dec("99000") },
			muon: canh("PRICE_INCREASED", giaTang, `{"oldPrice":"88000.0000","newPrice":"99000.0000"}`, "99000.0000")},
		{ten: "gia-giam", sku: func(s *skuBan) { s.Price = dec("250000.5") }, dong: func(d *dongGio) { d.Price = dec("300000") },
			muon: canh("PRICE_DECREASED", giaGiam, `{"oldPrice":"300000.0000","newPrice":"250000.5000"}`, "250000.5000")},
		{ten: "tat-va-doi-gia", sku: func(s *skuBan) { s.Status, s.Price = 0, dec("99000") },
			muon: chanJSON("SKU_INACTIVE", tat, "", "99000.0000")},
	} {
		t.Run(c.ten, func(t *testing.T) {
			s, d := gocSKU(), dong(idShopA, "88000", 1, true)
			if c.sku != nil {
				c.sku(&s)
			}
			if c.dong != nil {
				c.dong(&d)
			}
			theoID := map[uuid.UUID]skuBan{idSKU1: s}
			if c.vang {
				theoID = map[uuid.UUID]skuBan{}
			}
			b, err := json.Marshal(kiemCacDong([]dongGio{d}, theoID))
			if err != nil {
				t.Fatal(err)
			}
			if string(b) != c.muon {
				t.Errorf("kết quả = %s\nmuốn      %s", b, c.muon)
			}
		})
	}

	t.Run("khong-dong-nao", func(t *testing.T) {
		b, err := json.Marshal(kiemCacDong(nil, map[uuid.UUID]skuBan{}))
		if err != nil {
			t.Fatal(err)
		}
		muon := `{"ok":false,"blocking":[{"itemId":"","skuId":"","kind":"SKU_INACTIVE","severity":"BLOCKING",` +
			`"message":"` + khongChon + `"}],"warnings":[],"latestPrices":{}}`
		if string(b) != muon {
			t.Errorf("kết quả = %s\nmuốn      %s", b, muon)
		}
	})

	t.Run("latestPrices-theo-thu-tu-dong", func(t *testing.T) {
		a, b := dong(idShopA, "88000", 1, true), dong(idShopA, "88000", 1, true)
		a.ID, b.ID = idDong2, idDong1 // id giảm dần: không được sắp lại
		kq := kiemCacDong([]dongGio{a, b}, map[uuid.UUID]skuBan{idSKU1: gocSKU()})
		if len(kq.LatestPrices) != 2 || kq.LatestPrices[0].ItemID != idDong2.String() || kq.LatestPrices[1].ItemID != idDong1.String() {
			t.Errorf("latestPrices = %+v", kq.LatestPrices)
		}
	})
}
