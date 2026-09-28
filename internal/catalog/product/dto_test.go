package product

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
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

// corpusJsquery là corpus mà scripts/probe/p-jsquery.mjs ghi từ code THẬT của
// Nest (ValidationPipe + ListProductsDto). Test của jsquery kiểm nó trên bản
// sao schema (schemaProducts) trong test của chính package đó; test ở đây kiểm
// SCHEMA THẬT của route (schemaBoLoc) và phần đặt mặc định của docBoLoc, để
// hai bản không trôi khỏi nhau.
const corpusJsquery = "../../platform/jsquery/testdata/corpus.jsonl"

// soVectorProducts: số vector loại "products" lúc chốt lát 1c.1 (bằng
// soVectorToiThieu["products"] của jsquery). Ít hơn = corpus bị cắt.
const soVectorProducts = 1109

type vectorProducts struct {
	Loai   string            `json:"loai"`
	Ten    string            `json:"ten"`
	Vao    string            `json:"vao"`
	Status int               `json:"status"`
	Msg0   string            `json:"msg0"`
	Dto    map[string]string `json:"dto"`
}

// boLocTuDto đổi dto mà probe ghi (nhãn "s:…", "b:…", "n:<bit float64>"; gồm
// cả giá trị mặc định của lớp) thành BoLoc mà service phải nhận: field vắng
// ⇒ nil, cursor vắng ⇒ "".
func boLocTuDto(t *testing.T, dto map[string]string) BoLoc {
	t.Helper()
	chuoi := func(k string) *string {
		v, co := dto[k]
		if !co {
			return nil
		}
		s := strings.TrimPrefix(v, "s:")
		return &s
	}
	so := func(k string) *float64 {
		v, co := dto[k]
		if !co {
			return nil
		}
		b, err := hex.DecodeString(strings.TrimPrefix(v, "n:"))
		if err != nil || len(b) != 8 {
			t.Fatalf("nhãn số %q của %s", v, k)
		}
		f := math.Float64frombits(binary.BigEndian.Uint64(b))
		return &f
	}
	sort, limit := chuoi("sort"), so("limit")
	if sort == nil || limit == nil {
		t.Fatalf("dto thiếu giá trị mặc định của lớp: %v", dto)
	}
	b := BoLoc{
		CategoryID: chuoi("categoryId"), ShopID: chuoi("shopId"),
		MinPrice: so("minPrice"), MaxPrice: so("maxPrice"),
		Sort: *sort, Limit: int(*limit),
	}
	if v, co := dto["isFlashSale"]; co {
		f := v == "b:true"
		b.IsFlashSale = &f
	}
	if c := chuoi("cursor"); c != nil {
		b.Cursor = *c
	}
	return b
}

// moTa in BoLoc để so và báo lệch: giá trị sau con trỏ (nil in "nil"), số
// kèm bit (Infinity, 1e400, 1e21 phân biệt được).
func moTa(b BoLoc) string {
	chuoi := func(p *string) string {
		if p == nil {
			return "nil"
		}
		return strconv.Quote(*p)
	}
	so := func(p *float64) string {
		if p == nil {
			return "nil"
		}
		return fmt.Sprintf("%v(%#x)", *p, math.Float64bits(*p))
	}
	co := "nil"
	if b.IsFlashSale != nil {
		co = strconv.FormatBool(*b.IsFlashSale)
	}
	return fmt.Sprintf("{categoryId:%s shopId:%s isFlashSale:%s minPrice:%s maxPrice:%s sort:%q cursor:%q limit:%d}",
		chuoi(b.CategoryID), chuoi(b.ShopID), co, so(b.MinPrice), so(b.MaxPrice), b.Sort, b.Cursor, b.Limit)
}

// Schema thật của route khớp Nest trên mọi vector "products" của corpus: 400
// cùng msg[0]; 200 thì BoLoc đúng giá trị Nest dùng — sort = 'recent', limit =
// 20 khi vắng; categoryId=/shopId= rỗng ⇒ không lọc; UUID chữ HOA, nil, max đi
// NGUYÊN VĂN; Boolean('false') = true, isFlashSale= ⇒ false (vẫn lọc);
// Infinity, 1e400 ⇒ +Inf; 0x10 = 16.
func TestDocBoLoc_KhopCorpusNest(t *testing.T) {
	f, err := os.Open(corpusJsquery)
	if err != nil {
		t.Fatalf("mở corpus của jsquery: %v", err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	so, lech := 0, 0
	for dong := 1; sc.Scan(); dong++ {
		var v vectorProducts
		if err := json.Unmarshal(sc.Bytes(), &v); err != nil {
			t.Fatalf("%s:%d: %v", corpusJsquery, dong, err)
		}
		if v.Loai != "products" {
			continue
		}
		so++
		got, err := docBoLoc(jsquery.Parse(v.Vao))
		var bao string
		switch {
		case err != nil:
			if status, msg := httpx.StatusFor(err); status != v.Status || msg != v.Msg0 {
				bao = "Go " + msg + ", Nest " + v.Msg0
			}
		case v.Status != 200:
			bao = "Go 200, Nest " + v.Msg0
		default:
			if g, w := moTa(got), moTa(boLocTuDto(t, v.Dto)); g != w {
				bao = "BoLoc Go " + g + ", Nest " + w
			}
		}
		if bao != "" {
			if lech++; lech <= 20 {
				t.Errorf("corpus dòng %d (%s %q): %s", dong, v.Ten, v.Vao, bao)
			}
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if lech > 0 {
		t.Errorf("%d/%d vector lệch", lech, so)
	}
	if so < soVectorProducts {
		t.Errorf("corpus có %d vector products, muốn ≥ %d", so, soVectorProducts)
	}
}

// data của listing có ĐÚNG 3 key theo thứ tự items, nextCursor, hasMore (KS1c
// mảng listing §3, C5; `{...result, hasMore}` của product.controller.ts:73);
// nextCursor null vẫn giữ key, items rỗng là [] chứ không null.
func TestTrangSanPham_3KeyTheoThuTu(t *testing.T) {
	if got := strings.Join(keyJSON(t, TrangSanPham{}), " "); got != "items nextCursor hasMore" {
		t.Errorf("key = %s, muốn items nextCursor hasMore", got)
	}
	cur := "eyJpZCI6IngifQ"
	for _, ca := range []struct {
		trang TrangSanPham
		want  string
	}{
		{TrangSanPham{Items: []ViewDTO{}}, `{"items":[],"nextCursor":null,"hasMore":false}`},
		{TrangSanPham{Items: []ViewDTO{}, NextCursor: &cur, HasMore: true}, `{"items":[],"nextCursor":"eyJpZCI6IngifQ","hasMore":true}`},
	} {
		if got := jsonNest(t, ca.trang); got != ca.want {
			t.Errorf("TrangSanPham = %s, muốn %s", got, ca.want)
		}
	}
}
