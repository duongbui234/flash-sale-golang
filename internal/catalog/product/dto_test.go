package product

import (
	"reflect"
	"strings"
	"testing"
)

// keyJSON trả tag json của từng field theo thứ tự khai báo — cũng là thứ tự
// key encoding/json phát. Field struct nhúng KHÔNG tag (ViewDTO trong Detail)
// được trải tại chỗ, như encoding/json làm. Báo lỗi nếu field thiếu tag hoặc
// có tuỳ chọn (omitempty, string…): Prisma trả null cho cột NULL, key vẫn phải
// có mặt.
func keyJSON(t *testing.T, v any) []string {
	t.Helper()
	typ := reflect.TypeOf(v)
	var keys []string
	for i := range typ.NumField() {
		f := typ.Field(i)
		tag, co := f.Tag.Lookup("json")
		if f.Anonymous && !co && f.Type.Kind() == reflect.Struct {
			keys = append(keys, keyJSON(t, reflect.Zero(f.Type).Interface())...)
			continue
		}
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
//
// ViewDTO là item của listing (KS1c mảng listing §3, probe HTTP): ĐÚNG 25 key,
// trùng khít 25 key đầu của Detail.
func TestDTO_KeyDungThuTuPrisma(t *testing.T) {
	for _, tc := range []struct {
		ten  string
		got  []string
		want string
	}{
		{"ViewDTO", keyJSON(t, ViewDTO{}), "id name status deleted shopId shopName categoryId minPrice maxPrice totalStock " +
			"skuCount avgRating reviewCount isFlashSale flashSalePrice flashSaleStock slug description thumbnailUrl " +
			"soldCount skuAttributes categoryPath createdAt updatedAt viewedAt"},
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
	if n := len(keyJSON(t, ViewDTO{})); n != 25 {
		t.Errorf("ViewDTO có %d key, muốn 25", n)
	}
	if n := len(keyJSON(t, Detail{})); n != 27 {
		t.Errorf("Detail có %d key, muốn 27", n)
	}
}

// Detail = ViewDTO nhúng KHÔNG tag, rồi attributes, skus (spec SP1 §12.B): 25
// key của item listing và của detail có MỘT nguồn, nên hai route không lệch
// nhau được. Chép lại 25 field vào Detail thì test trên vẫn xanh, test này đỏ.
func TestDetail_NhungViewDTO(t *testing.T) {
	typ := reflect.TypeOf(Detail{})
	if typ.NumField() != 3 {
		t.Fatalf("Detail có %d field, muốn 3 (ViewDTO, Attributes, Skus)", typ.NumField())
	}
	f := typ.Field(0)
	if _, coTag := f.Tag.Lookup("json"); !f.Anonymous || f.Type != reflect.TypeOf(ViewDTO{}) || coTag {
		t.Errorf("field đầu của Detail = %s %s `%s`, muốn ViewDTO nhúng không tag", f.Name, f.Type, f.Tag)
	}
}
