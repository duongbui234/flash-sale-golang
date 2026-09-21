package product

import (
	"reflect"
	"strings"
	"testing"
)

// keyJSON trả tag json của từng field theo thứ tự khai báo — cũng là thứ tự
// key encoding/json phát. Báo lỗi nếu field thiếu tag hoặc có tuỳ chọn
// (omitempty, string…): Prisma trả null cho cột NULL, key vẫn phải có mặt.
func keyJSON(t *testing.T, v any) []string {
	t.Helper()
	typ := reflect.TypeOf(v)
	var keys []string
	for i := range typ.NumField() {
		f := typ.Field(i)
		tag, co := f.Tag.Lookup("json")
		if !co || tag == "" || tag == "-" {
			t.Errorf("%s.%s: thiếu tag json", typ.Name(), f.Name)
			continue
		}
		if strings.Contains(tag, ",") {
			t.Errorf("%s.%s: tag %q có tuỳ chọn — không được omitempty (key null vẫn phải in)", typ.Name(), f.Name, tag)
		}
		keys = append(keys, tag)
	}
	return keys
}

// Hợp đồng key của response (KS1b mảng detail §3.2, probe Object.keys trên kết
// quả Prisma thật): data có ĐÚNG 27 key — 25 key của view theo thứ tự model
// Prisma product-view.prisma, rồi attributes, skus. Phần tử con theo thứ tự
// model Prisma của product.prisma và inventory.prisma, quan hệ (values,
// inventory) đứng cuối. Không có starDistribution hay key nào khác.
func TestDTO_KeyDungThuTuPrisma(t *testing.T) {
	for _, tc := range []struct {
		ten  string
		got  []string
		want string
	}{
		{"Detail", keyJSON(t, Detail{}), "id name status deleted shopId shopName categoryId minPrice maxPrice totalStock " +
			"skuCount avgRating reviewCount isFlashSale flashSalePrice flashSaleStock slug description thumbnailUrl " +
			"soldCount skuAttributes categoryPath createdAt updatedAt viewedAt attributes skus"},
		{"Attribute", keyJSON(t, Attribute{}), "id productId name position values"},
		{"AttributeValue", keyJSON(t, AttributeValue{}), "id attributeId value position"},
		{"Sku", keyJSON(t, Sku{}), "id productId sku price originalPrice currencyCode attributes status soldCount inventory"},
		{"Inventory", keyJSON(t, Inventory{}), "id skuId totalStock reservedStock isFlashSale flashSaleStock " +
			"flashSaleReserved flashSaleSold createdAt updatedAt"},
	} {
		if got := strings.Join(tc.got, " "); got != tc.want {
			t.Errorf("%s:\n  key  = %s\n  muốn = %s", tc.ten, got, tc.want)
		}
	}
	if n := len(keyJSON(t, Detail{})); n != 27 {
		t.Errorf("Detail có %d key, muốn 27", n)
	}
}
