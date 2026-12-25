package cart

import (
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// Loại vấn đề và thông điệp của Nest (cart.constant.ts, messageFor của
// cart-validation.service.ts). Lỗi của đường ghi dùng lại các thông điệp này.
const (
	maSKUTat   = "SKU_INACTIVE"
	maSPDaXoa  = "PRODUCT_DELETED"
	maShopTat  = "SHOP_INACTIVE"
	maHetHang  = "OUT_OF_STOCK"
	maVuotKho  = "QUANTITY_EXCEEDS_STOCK"
	maGiaTang  = "PRICE_INCREASED"
	maGiaGiam  = "PRICE_DECREASED"
	msgSKUTat  = "SKU is currently inactive"
	msgSPDaXoa = "Product is no longer available"
	msgShopTat = "Shop is currently inactive"
	msgHetHang = "Product is currently out of stock"
	msgVuotKho = "Số lượng yêu cầu vượt quá tồn kho"
	msgGiaTang = "Giá đã tăng so với lúc thêm vào giỏ"
	msgGiaGiam = "Giá đã giảm so với lúc thêm vào giỏ"

	msgKhongChon = "Không có sản phẩm nào được chọn để thanh toán"

	mucChan = "BLOCKING"
	mucCanh = "WARNING"
)

// skuBan là SKU kèm sản phẩm, shop và tồn kho. CoKho=false khi không có dòng
// inventories.
type skuBan struct {
	ID, ShopID                                           uuid.UUID
	Status, SPStatus, SPDeleted, ShopStatus, ShopDeleted int32
	ShopName                                             string
	Price                                                decimal.Decimal
	Attributes                                           []byte
	CoKho                                                bool
	TotalStock, ReservedStock                            int32
}

// conBan là max(0, total - reserved); không có dòng kho ⇒ 0.
func (s skuBan) conBan() int32 {
	if !s.CoKho {
		return 0
	}
	return max(0, s.TotalStock-s.ReservedStock)
}

// loiBan trả mã và thông điệp khi SKU không còn bán được ("", "" khi còn),
// đúng thứ tự kiểm của Nest: SKU, sản phẩm, shop.
func (s skuBan) loiBan() (string, string) {
	switch {
	case s.Status != 1:
		return maSKUTat, msgSKUTat
	case s.SPDeleted == 1 || s.SPStatus != 1:
		return maSPDaXoa, msgSPDaXoa
	case s.ShopStatus != 1 || s.ShopDeleted == 1:
		return maShopTat, msgShopTat
	}
	return "", ""
}

// kiemCacDong port vòng kiểm của CartValidationService.validate trên các dòng
// đã chọn. Mỗi dòng dừng ở vấn đề chặn đầu tiên; đổi giá chỉ cảnh báo.
// latestPrices theo thứ tự ds.
func kiemCacDong(ds []dongGio, theoID map[uuid.UUID]skuBan) *KetQuaKiem {
	kq := &KetQuaKiem{Blocking: []VanDe{}, Warnings: []VanDe{}}
	if len(ds) == 0 {
		kq.Blocking = append(kq.Blocking, VanDe{Kind: maSKUTat, Severity: mucChan, Message: msgKhongChon})
		return kq
	}
	for _, d := range ds {
		chanDong := func(ma, msg string, chiTiet json.RawMessage) {
			kq.Blocking = append(kq.Blocking, VanDe{ItemID: d.ID.String(), SkuID: d.SkuID.String(),
				Kind: ma, Severity: mucChan, Message: msg, Details: chiTiet})
		}
		s, co := theoID[d.SkuID]
		if !co {
			chanDong(maSKUTat, msgSKUTat, nil)
			continue
		}
		kq.LatestPrices = append(kq.LatestPrices, GiaMoi{ItemID: d.ID.String(), Gia: s.Price.StringFixed(4)})
		if ma, msg := s.loiBan(); ma != "" {
			chanDong(ma, msg, nil)
			continue
		}
		switch con := s.conBan(); {
		case con == 0:
			chanDong(maHetHang, msgHetHang, nil)
			continue
		case d.Quantity > con:
			chanDong(maVuotKho, msgVuotKho,
				json.RawMessage(fmt.Sprintf(`{"requested":%d,"available":%d}`, d.Quantity, con)))
			continue
		}
		if !d.Price.Equal(s.Price) {
			ma, msg := maGiaGiam, msgGiaGiam
			if s.Price.GreaterThan(d.Price) {
				ma, msg = maGiaTang, msgGiaTang
			}
			kq.Warnings = append(kq.Warnings, VanDe{ItemID: d.ID.String(), SkuID: d.SkuID.String(),
				Kind: ma, Severity: mucCanh, Message: msg, Details: json.RawMessage(fmt.Sprintf(
					`{"oldPrice":"%s","newPrice":"%s"}`, d.Price.StringFixed(4), s.Price.StringFixed(4)))})
		}
	}
	kq.OK = len(kq.Blocking) == 0
	return kq
}
