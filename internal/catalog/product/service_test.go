package product

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/catalog/productview"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pagination"
)

// viewGia thay productview.Reader: trả v/found/err cho cả hai nhánh của
// detail và ghi lại nhánh nào được gọi với chuỗi nào ("id:<chuỗi>" hoặc
// "slug:<chuỗi>"); FindAllCursor trả ds/err, ghi "list" và bộ lọc nhận được
// vào *boLoc (nếu khác nil).
type viewGia struct {
	v     productview.View
	found bool
	ds    []productview.View
	err   error
	goi   *[]string
	boLoc *productview.BoLocDanhSach
}

func (g viewGia) ByID(_ context.Context, id string) (productview.View, bool, error) {
	if g.goi != nil {
		*g.goi = append(*g.goi, "id:"+id)
	}
	return g.v, g.found, g.err
}

func (g viewGia) BySlug(_ context.Context, slug string) (productview.View, bool, error) {
	if g.goi != nil {
		*g.goi = append(*g.goi, "slug:"+slug)
	}
	return g.v, g.found, g.err
}

func (g viewGia) FindAllCursor(_ context.Context, b productview.BoLocDanhSach) ([]productview.View, error) {
	if g.goi != nil {
		*g.goi = append(*g.goi, "list")
	}
	if g.boLoc != nil {
		*g.boLoc = b
	}
	return g.ds, g.err
}

// storeGia thay catalogdb.Queries. errO[tên query] ép query đó trả lỗi; goi
// (nếu khác nil) ghi tên query theo thứ tự gọi; idsQ4/idsQ5 ghi tham số mảng.
type storeGia struct {
	live  bool // false ⇒ Q1 trả pgx.ErrNoRows
	attrs []catalogdb.CatalogProductAttribute
	skus  []catalogdb.CatalogProductSku
	vals  []catalogdb.CatalogAttributeValue
	invs  []catalogdb.CatalogInventory
	errO  map[string]error
	goi   *[]string
	idsQ4 *[]uuid.UUID
	idsQ5 *[]uuid.UUID
}

func (s storeGia) ghi(ten string) error {
	if s.goi != nil {
		*s.goi = append(*s.goi, ten)
	}
	return s.errO[ten]
}

func (s storeGia) GetLiveProductID(_ context.Context, id uuid.UUID) (uuid.UUID, error) {
	if err := s.ghi("Q1"); err != nil {
		return uuid.Nil, err
	}
	if !s.live {
		return uuid.Nil, pgx.ErrNoRows
	}
	return id, nil
}

func (s storeGia) ListAttributesForDetail(context.Context, uuid.UUID) ([]catalogdb.CatalogProductAttribute, error) {
	return s.attrs, s.ghi("Q2")
}

func (s storeGia) ListSkusForDetail(context.Context, uuid.UUID) ([]catalogdb.CatalogProductSku, error) {
	return s.skus, s.ghi("Q3")
}

func (s storeGia) ListAttributeValuesForDetail(_ context.Context, ids []uuid.UUID) ([]catalogdb.CatalogAttributeValue, error) {
	if s.idsQ4 != nil {
		*s.idsQ4 = ids
	}
	return s.vals, s.ghi("Q4")
}

func (s storeGia) ListInventoriesForDetail(_ context.Context, ids []uuid.UUID) ([]catalogdb.CatalogInventory, error) {
	if s.idsQ5 != nil {
		*s.idsQ5 = ids
	}
	return s.invs, s.ghi("Q5")
}

// jsonNest mã hoá như JSON.stringify: không escape <, >, & (encoding/json mặc
// định escape — envelope của httpx cũng vậy, ID-009; so có cấu trúc thì hai
// dạng bằng nhau, nên ở đây tắt để so được BYTE với Nest: thứ tự key, null,
// định dạng số và thời gian).
func jsonNest(t *testing.T, v any) string {
	t.Helper()
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		t.Fatalf("mã hoá: %v", err)
	}
	return string(bytes.TrimSuffix(b.Bytes(), []byte("\n")))
}

func ptr[T any](v T) *T { return &v }

func u(duoi string) uuid.UUID { return uuid.MustParse("5b1b0000-0000-7000-8000-000000000" + duoi) }

func gia(s string) decimal.NullDecimal {
	return decimal.NullDecimal{Decimal: decimal.RequireFromString(s), Valid: true}
}

// viewSong là một dòng view đủ cột của sản phẩm seed …0205 (status=1,
// deleted=0), description NULL.
//
// SkuAttributes viết theo ĐÚNG THỨ TỰ jsonb của PG in ra (key ngắn trước, rồi
// theo byte): "Size" (4 byte) đứng TRƯỚC "10000" (5 byte). JS thì đẩy key chỉ
// số mảng lên đầu, nên "10000" phải lên trước — đó là phép biến đổi duy nhất
// khoá được việc tuViewDTO gọi jsjson.Normalize cho view.SkuAttributes. Key "10"
// vô nghĩa ở đây: PG đã tự in nó trước "Size" nên đột biến "chỉ json.Compact"
// sống sót (seed 1b.2 dùng "10000" vì vậy).
func viewSong() productview.View {
	return productview.View{
		ID: u("205"), Name: "Áo <b>&</b> thun", Status: 1, Deleted: 0,
		ShopID: u("104"), ShopName: "Seed Store", CategoryID: ptr(u("406")),
		MinPrice: gia("199000.0000"), MaxPrice: gia("1500.5000"), TotalStock: 30, SkuCount: 2,
		AvgRating: gia("4.50"), ReviewCount: 2,
		IsFlashSale: true, FlashSalePrice: gia("0.0000"), FlashSaleStock: ptr(int32(5)),
		Slug: ptr("ao-thun-000000000205"), Description: nil, ThumbnailURL: ptr("https://cdn.example/t.png"),
		SoldCount:     7,
		SkuAttributes: []byte(`{"Size": ["M", "S"], "10000": ["x"], "he_so": ["1.0"]}`),
		CategoryPath:  []uuid.UUID{u("401"), u("402")},
		CreatedAt:     time.Date(2026, 9, 19, 9, 0, 0, 205_000_000, time.UTC),
		UpdatedAt:     time.Date(2026, 9, 19, 9, 0, 1, 0, time.UTC),
		ViewedAt:      time.Date(2026, 9, 19, 9, 0, 2, 600_000_000, time.UTC),
	}
}

// storeDu: 2 attribute, 4 value (Q4 trả XEN KẼ giữa hai attribute, như ORDER BY
// position trên cả tập), 3 SKU theo thứ tự KHÔNG theo id (status 0 đứng đầu,
// rồi …305 trước …304), inventory chỉ có cho …303 và …304.
//
// attributes của SKU …305 cũng viết theo thứ tự jsonb của PG ("Size" trước
// "10000"), như viewSong.SkuAttributes.
func storeDu() storeGia {
	tien := decimal.RequireFromString
	t0 := time.Date(2026, 9, 19, 9, 0, 0, 0, time.UTC)
	return storeGia{
		live: true,
		attrs: []catalogdb.CatalogProductAttribute{
			{ID: u("501"), ProductID: u("205"), Name: "Màu sắc", Position: 0},
			{ID: u("502"), ProductID: u("205"), Name: "Size", Position: 1},
		},
		vals: []catalogdb.CatalogAttributeValue{
			{ID: u("603"), AttributeID: u("502"), Value: "M", Position: 0},
			{ID: u("601"), AttributeID: u("501"), Value: "Đỏ", Position: 0},
			{ID: u("602"), AttributeID: u("501"), Value: "Xanh", Position: 1},
			{ID: u("604"), AttributeID: u("502"), Value: "S", Position: 1},
		},
		skus: []catalogdb.CatalogProductSku{
			{ID: u("303"), ProductID: u("205"), Sku: "SEED-205-A", Price: tien("199000.0000"), OriginalPrice: tien("250000.0000"),
				CurrencyCode: "VND", Attributes: []byte(`{"Size": "M", "Màu sắc": "Đỏ"}`), Status: 0, SoldCount: 0},
			{ID: u("305"), ProductID: u("205"), Sku: "SEED-205-C", Price: tien("1500.5000"), OriginalPrice: tien("1500.5000"),
				CurrencyCode: "VND", Attributes: []byte(`{"Size": "M", "10000": "x", "he_so": 1.0}`), Status: 1, SoldCount: 3},
			{ID: u("304"), ProductID: u("205"), Sku: "SEED-205-B", Price: tien("0.0000"), OriginalPrice: tien("10.1000"),
				CurrencyCode: "USD", Attributes: []byte(`{}`), Status: 1, SoldCount: 4},
		},
		invs: []catalogdb.CatalogInventory{
			{ID: u("704"), SkuID: u("304"), TotalStock: 20, ReservedStock: 1, IsFlashSale: true, FlashSaleStock: 5,
				FlashSaleReserved: 2, FlashSaleSold: 3, CreatedAt: t0, UpdatedAt: t0.Add(1500 * time.Millisecond)},
			{ID: u("703"), SkuID: u("303"), TotalStock: 10, CreatedAt: t0, UpdatedAt: t0},
		},
	}
}

// Nhánh id hay slug (product.controller.ts:32-35, 100-102): regex UUID lỏng /i
// trên chuỗi ĐÃ decode; khớp thì findById, còn lại findBySlug. Chuỗi đi NGUYÊN
// (chữ HOA không bị hạ, không uuid.Parse). KS1b mảng detail §1 ý 2, §4 ý 6.
func TestDetail_ChonNhanhIDHaySlug(t *testing.T) {
	const id = "019ea7e7-736c-753f-a134-600cdf4d7387"
	for _, tc := range []struct{ vao, muon string }{
		{id, "id:" + id},
		{strings.ToUpper(id), "id:" + strings.ToUpper(id)},
		{"019EA7e7-736c-753F-a134-600cdf4D7387", "id:019EA7e7-736c-753F-a134-600cdf4D7387"},
		{"{" + id + "}", "slug:{" + id + "}"},
		{strings.ReplaceAll(id, "-", ""), "slug:" + strings.ReplaceAll(id, "-", "")},
		{"zzzzzzzz-0000-0000-0000-000000000000", "slug:zzzzzzzz-0000-0000-0000-000000000000"},
		{id + "\n", "slug:" + id + "\n"},
		{" " + id, "slug: " + id},
		{id + "0", "slug:" + id + "0"},
		{"urn:uuid:" + id, "slug:urn:uuid:" + id},
		{"ao-thun-nam-dep-e98ceffd5423", "slug:ao-thun-nam-dep-e98ceffd5423"},
		{"abc", "slug:abc"},
		{"a/b", "slug:a/b"},
		{"skus", "slug:skus"},
		{"\x00", "slug:\x00"},
	} {
		var goi []string
		svc := newService(viewGia{goi: &goi}, storeGia{})
		_, _ = svc.Detail(context.Background(), tc.vao)
		if len(goi) != 1 || goi[0] != tc.muon {
			t.Errorf("Detail(%q) gọi view %q, muốn đúng một lần %q", tc.vao, goi, tc.muon)
		}
	}
}

// 404 nguyên văn (product.controller.ts:104-106): !view || deleted === 1 ||
// status !== 1. Dừng ở đó: không query variants nào chạy.
func TestDetail_404KhongChamStore(t *testing.T) {
	for _, tc := range []struct {
		ten             string
		found           bool
		deleted, status int32
	}{
		{"khong-co-view", false, 0, 1},
		{"view-deleted-1", true, 1, 1},
		{"view-status-0", true, 0, 0},
		{"view-status-2", true, 0, 2},
		{"view-status-am-1", true, 0, -1},
		{"view-deleted-1-status-0", true, 1, 0},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			v := viewSong()
			v.Deleted, v.Status = tc.deleted, tc.status
			var goi []string
			st := storeDu()
			st.goi = &goi
			_, err := newService(viewGia{v: v, found: tc.found}, st).Detail(context.Background(), v.ID.String())
			if status, msg := httpx.StatusFor(err); status != 404 || msg != "Không tìm thấy sản phẩm" {
				t.Errorf("err=%v ⇒ %d %q, muốn 404 \"Không tìm thấy sản phẩm\"", err, status, msg)
			}
			if len(goi) != 0 {
				t.Errorf("store bị gọi %v, muốn không query nào", goi)
			}
		})
	}
}

// So sánh là `=== 1`, không phải `!== 0`: view deleted=2, status=1 vẫn 200
// (KS1b C4, port nguyên văn).
func TestDetail_Deleted2Status1_200(t *testing.T) {
	v := viewSong()
	v.Deleted = 2
	d, err := newService(viewGia{v: v, found: true}, storeDu()).Detail(context.Background(), v.ID.String())
	if err != nil {
		t.Fatalf("Detail: %v", err)
	}
	if d.Deleted != 2 || len(d.Skus) != 3 {
		t.Errorf("deleted=%d, %d skus; muốn deleted=2, 3 skus", d.Deleted, len(d.Skus))
	}
}

// View còn sống mà products.deleted ≠ 0 (Q1 không có dòng): 200 với
// attributes: [] và skus: [] — mảng rỗng, không null — và dừng sau Q1.
func TestDetail_ProductDaXoa_ViewConSong(t *testing.T) {
	var goi []string
	st := storeDu()
	st.live, st.goi = false, &goi
	d, err := newService(viewGia{v: viewSong(), found: true}, st).Detail(context.Background(), "x")
	if err != nil {
		t.Fatalf("Detail: %v", err)
	}
	if d.Attributes == nil || len(d.Attributes) != 0 || d.Skus == nil || len(d.Skus) != 0 {
		t.Errorf("attributes=%#v skus=%#v, muốn hai slice rỗng non-nil", d.Attributes, d.Skus)
	}
	if !reflect.DeepEqual(goi, []string{"Q1"}) {
		t.Errorf("store bị gọi %v, muốn chỉ Q1", goi)
	}
	if got := jsonNest(t, d); !strings.HasSuffix(got, `,"attributes":[],"skus":[]}`) {
		t.Errorf("JSON kết thúc sai: …%s", got[len(got)-60:])
	}
}

// Ghép theo đúng thứ tự hàng PG trả, KHÔNG sort lại (KS1b §2.2 "Cách ghép",
// §4 ý 1-2): attributes theo Q2; values gom theo attribute_id, giữ thứ tự Q4;
// skus theo Q3 (status 0 trước, …305 trước …304); inventory 1-1 theo sku_id,
// thiếu ⇒ nil. Q4 nhận id attribute theo thứ tự Q2, Q5 nhận id sku theo thứ
// tự Q3.
func TestDetail_GhepGiuThuTuHang(t *testing.T) {
	var goi []string
	var idsQ4, idsQ5 []uuid.UUID
	st := storeDu()
	st.goi, st.idsQ4, st.idsQ5 = &goi, &idsQ4, &idsQ5
	d, err := newService(viewGia{v: viewSong(), found: true}, st).Detail(context.Background(), "x")
	if err != nil {
		t.Fatalf("Detail: %v", err)
	}
	if !reflect.DeepEqual(goi, []string{"Q1", "Q2", "Q3", "Q4", "Q5"}) {
		t.Errorf("thứ tự query %v, muốn Q1…Q5", goi)
	}
	if !reflect.DeepEqual(idsQ4, []uuid.UUID{u("501"), u("502")}) || !reflect.DeepEqual(idsQ5, []uuid.UUID{u("303"), u("305"), u("304")}) {
		t.Errorf("Q4 nhận %v, Q5 nhận %v", idsQ4, idsQ5)
	}

	var got []string
	for _, a := range d.Attributes {
		for _, v := range a.Values {
			got = append(got, a.Name+"="+v.Value)
		}
	}
	if want := []string{"Màu sắc=Đỏ", "Màu sắc=Xanh", "Size=M", "Size=S"}; !reflect.DeepEqual(got, want) {
		t.Errorf("attributes/values = %v, muốn %v", got, want)
	}

	got = nil
	for _, s := range d.Skus {
		inv := "null"
		if s.Inventory != nil {
			inv = s.Inventory.ID.String()[33:]
		}
		got = append(got, s.ID.String()[33:]+":"+inv)
	}
	if want := []string{"303:703", "305:null", "304:704"}; !reflect.DeepEqual(got, want) {
		t.Errorf("skus:inventory = %v, muốn %v", got, want)
	}
}

// Attribute không có value nào vẫn có key values là [] (Prisma include trả
// mảng rỗng), không null.
func TestDetail_AttributeKhongCoValue_MangRong(t *testing.T) {
	st := storeDu()
	st.vals = st.vals[:1] // chỉ còn một value của attribute …502
	d, err := newService(viewGia{v: viewSong(), found: true}, st).Detail(context.Background(), "x")
	if err != nil {
		t.Fatal(err)
	}
	if d.Attributes[0].Values == nil || len(d.Attributes[0].Values) != 0 || len(d.Attributes[1].Values) != 1 {
		t.Errorf("values = %#v / %#v, muốn [] và 1 phần tử", d.Attributes[0].Values, d.Attributes[1].Values)
	}
}

// Sản phẩm không attribute, không SKU: không phát Q4, Q5 (Prisma vẫn phát
// `IN (NULL)`, output như nhau — KS1b §2.2).
func TestDetail_KhongAttributeKhongSku_KhongGoiQ4Q5(t *testing.T) {
	var goi []string
	st := storeGia{live: true, goi: &goi}
	d, err := newService(viewGia{v: viewSong(), found: true}, st).Detail(context.Background(), "x")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(goi, []string{"Q1", "Q2", "Q3"}) {
		t.Errorf("store bị gọi %v, muốn Q1, Q2, Q3", goi)
	}
	if d.Attributes == nil || d.Skus == nil || len(d.Attributes)+len(d.Skus) != 0 {
		t.Errorf("attributes=%#v skus=%#v, muốn hai slice rỗng non-nil", d.Attributes, d.Skus)
	}
}

// BYTE như Nest (KS1b mảng detail §3.2): 27 key đúng thứ tự; description null
// vẫn có key; Decimal là chuỗi cắt số 0 cuối ("199000", "1500.5", "4.5", "0",
// "10.1"); thời gian .SSSZ; jsonb qua jsjson (key chỉ số "10000" bị ĐẨY từ vị
// trí thứ hai — chỗ PG in nó — lên ĐẦU, số 1.0 thành 1, chuỗi "1.0" giữ
// nguyên, khoảng trắng của PG bị bỏ); <b>& không escape ở tầng này; inventory
// null; SKU tắt có mặt.
//
// Hai kỳ vọng "10000" lên đầu (skuAttributes của view và attributes của SKU
// …305) là răng duy nhất của việc tuViewDTO/Detail gọi jsjson.Normalize: thay
// Normalize bằng hàm chỉ json.Compact thì test này đỏ ở cả hai chỗ.
func TestDetail_JSONDungByteNest(t *testing.T) {
	d, err := newService(viewGia{v: viewSong(), found: true}, storeDu()).Detail(context.Background(), "x")
	if err != nil {
		t.Fatalf("Detail: %v", err)
	}
	const p = "5b1b0000-0000-7000-8000-000000000"
	want := `{"id":"` + p + `205","name":"Áo <b>&</b> thun","status":1,"deleted":0,` +
		`"shopId":"` + p + `104","shopName":"Seed Store","categoryId":"` + p + `406",` +
		`"minPrice":"199000","maxPrice":"1500.5","totalStock":30,"skuCount":2,"avgRating":"4.5","reviewCount":2,` +
		`"isFlashSale":true,"flashSalePrice":"0","flashSaleStock":5,` +
		`"slug":"ao-thun-000000000205","description":null,"thumbnailUrl":"https://cdn.example/t.png","soldCount":7,` +
		`"skuAttributes":{"10000":["x"],"Size":["M","S"],"he_so":["1.0"]},` +
		`"categoryPath":["` + p + `401","` + p + `402"],` +
		`"createdAt":"2026-09-19T09:00:00.205Z","updatedAt":"2026-09-19T09:00:01.000Z","viewedAt":"2026-09-19T09:00:02.600Z",` +
		`"attributes":[` +
		`{"id":"` + p + `501","productId":"` + p + `205","name":"Màu sắc","position":0,"values":[` +
		`{"id":"` + p + `601","attributeId":"` + p + `501","value":"Đỏ","position":0},` +
		`{"id":"` + p + `602","attributeId":"` + p + `501","value":"Xanh","position":1}]},` +
		`{"id":"` + p + `502","productId":"` + p + `205","name":"Size","position":1,"values":[` +
		`{"id":"` + p + `603","attributeId":"` + p + `502","value":"M","position":0},` +
		`{"id":"` + p + `604","attributeId":"` + p + `502","value":"S","position":1}]}],` +
		`"skus":[` +
		`{"id":"` + p + `303","productId":"` + p + `205","sku":"SEED-205-A","price":"199000","originalPrice":"250000",` +
		`"currencyCode":"VND","attributes":{"Size":"M","Màu sắc":"Đỏ"},"status":0,"soldCount":0,` +
		`"inventory":{"id":"` + p + `703","skuId":"` + p + `303","totalStock":10,"reservedStock":0,"isFlashSale":false,` +
		`"flashSaleStock":0,"flashSaleReserved":0,"flashSaleSold":0,` +
		`"createdAt":"2026-09-19T09:00:00.000Z","updatedAt":"2026-09-19T09:00:00.000Z"}},` +
		`{"id":"` + p + `305","productId":"` + p + `205","sku":"SEED-205-C","price":"1500.5","originalPrice":"1500.5",` +
		`"currencyCode":"VND","attributes":{"10000":"x","Size":"M","he_so":1},"status":1,"soldCount":3,"inventory":null},` +
		`{"id":"` + p + `304","productId":"` + p + `205","sku":"SEED-205-B","price":"0","originalPrice":"10.1",` +
		`"currencyCode":"USD","attributes":{},"status":1,"soldCount":4,` +
		`"inventory":{"id":"` + p + `704","skuId":"` + p + `304","totalStock":20,"reservedStock":1,"isFlashSale":true,` +
		`"flashSaleStock":5,"flashSaleReserved":2,"flashSaleSold":3,` +
		`"createdAt":"2026-09-19T09:00:00.000Z","updatedAt":"2026-09-19T09:00:01.500Z"}}]}`
	if got := jsonNest(t, d); got != want {
		t.Errorf("DTO:\n  Go   = %s\n  muốn = %s", got, want)
	}
}

// Mọi cột nullable của view là NULL: 10 key vẫn có mặt với giá trị null,
// categoryPath là [] (KS1b §3.2: không omitempty).
func TestDetail_ViewCotNull_KeyVanCoMat(t *testing.T) {
	v := productview.View{
		ID: u("204"), Name: "Không SKU", Status: 1, ShopID: u("104"), ShopName: "Seed Store",
		CategoryPath: []uuid.UUID{},
		CreatedAt:    time.Date(2026, 9, 19, 9, 0, 0, 0, time.UTC),
		UpdatedAt:    time.Date(2026, 9, 19, 9, 0, 0, 0, time.UTC),
		ViewedAt:     time.Date(2026, 9, 19, 9, 0, 0, 0, time.UTC),
	}
	d, err := newService(viewGia{v: v, found: true}, storeGia{live: true}).Detail(context.Background(), "x")
	if err != nil {
		t.Fatalf("Detail: %v", err)
	}
	const p = "5b1b0000-0000-7000-8000-000000000"
	want := `{"id":"` + p + `204","name":"Không SKU","status":1,"deleted":0,"shopId":"` + p + `104","shopName":"Seed Store",` +
		`"categoryId":null,"minPrice":null,"maxPrice":null,"totalStock":0,"skuCount":0,"avgRating":null,"reviewCount":0,` +
		`"isFlashSale":false,"flashSalePrice":null,"flashSaleStock":null,"slug":null,"description":null,"thumbnailUrl":null,` +
		`"soldCount":0,"skuAttributes":null,"categoryPath":[],` +
		`"createdAt":"2026-09-19T09:00:00.000Z","updatedAt":"2026-09-19T09:00:00.000Z","viewedAt":"2026-09-19T09:00:00.000Z",` +
		`"attributes":[],"skus":[]}`
	if got := jsonNest(t, d); got != want {
		t.Errorf("DTO:\n  Go   = %s\n  muốn = %s", got, want)
	}
}

// Lỗi của view hoặc của bất kỳ query nào đi lên nguyên, bọc %w ⇒ 500 như
// Prisma ném lỗi thô qua HttpExceptionFilter (vd `%00` ⇒ PG 22021). jsonb hỏng
// (không xảy ra với PG, nhưng không được nuốt) cũng là 500.
func TestDetail_LoiDiLen500(t *testing.T) {
	loi := errors.New("invalid byte sequence for encoding \"UTF8\": 0x00")
	kiem := func(t *testing.T, err error, boc bool) {
		t.Helper()
		if boc && !errors.Is(err, loi) {
			t.Errorf("err = %v, muốn bọc %v", err, loi)
		}
		if status, msg := httpx.StatusFor(err); status != 500 || msg != "Internal server error" {
			t.Errorf("err=%v ⇒ %d %q, muốn 500", err, status, msg)
		}
	}
	t.Run("view", func(t *testing.T) {
		_, err := newService(viewGia{err: loi}, storeDu()).Detail(context.Background(), "\x00")
		kiem(t, err, true)
	})
	for _, q := range []string{"Q1", "Q2", "Q3", "Q4", "Q5"} {
		t.Run(q, func(t *testing.T) {
			st := storeDu()
			st.errO = map[string]error{q: loi}
			_, err := newService(viewGia{v: viewSong(), found: true}, st).Detail(context.Background(), "x")
			kiem(t, err, true)
		})
	}
	t.Run("skuAttributes-hong", func(t *testing.T) {
		v := viewSong()
		v.SkuAttributes = []byte(`{"a":`)
		_, err := newService(viewGia{v: v, found: true}, storeDu()).Detail(context.Background(), "x")
		kiem(t, err, false)
	})
	t.Run("sku.attributes-hong", func(t *testing.T) {
		st := storeDu()
		st.skus[1].Attributes = []byte(`[1,]`)
		_, err := newService(viewGia{v: viewSong(), found: true}, st).Detail(context.Background(), "x")
		kiem(t, err, false)
	})
}

// tuViewDTO dựng item của listing và 25 key đầu của Detail (spec SP1 §12.B):
// BYTE như Nest với cùng dòng view của TestDetail_JSONDungByteNest, và JSON của
// Detail bắt đầu bằng ĐÚNG các byte đó (bỏ "}" cuối) rồi mới tới attributes.
func TestTuViewDTO_25KeyDungByteNest(t *testing.T) {
	vd, err := tuViewDTO(viewSong())
	if err != nil {
		t.Fatalf("tuViewDTO: %v", err)
	}
	const p = "5b1b0000-0000-7000-8000-000000000"
	want := `{"id":"` + p + `205","name":"Áo <b>&</b> thun","status":1,"deleted":0,` +
		`"shopId":"` + p + `104","shopName":"Seed Store","categoryId":"` + p + `406",` +
		`"minPrice":"199000","maxPrice":"1500.5","totalStock":30,"skuCount":2,"avgRating":"4.5","reviewCount":2,` +
		`"isFlashSale":true,"flashSalePrice":"0","flashSaleStock":5,` +
		`"slug":"ao-thun-000000000205","description":null,"thumbnailUrl":"https://cdn.example/t.png","soldCount":7,` +
		`"skuAttributes":{"10000":["x"],"Size":["M","S"],"he_so":["1.0"]},` +
		`"categoryPath":["` + p + `401","` + p + `402"],` +
		`"createdAt":"2026-09-19T09:00:00.205Z","updatedAt":"2026-09-19T09:00:01.000Z","viewedAt":"2026-09-19T09:00:02.600Z"}`
	if got := jsonNest(t, vd); got != want {
		t.Errorf("ViewDTO:\n  Go   = %s\n  muốn = %s", got, want)
	}

	d, err := newService(viewGia{v: viewSong(), found: true}, storeDu()).Detail(context.Background(), "x")
	if err != nil {
		t.Fatalf("Detail: %v", err)
	}
	if got, dau := jsonNest(t, d), strings.TrimSuffix(want, "}")+`,"attributes":[{`; !strings.HasPrefix(got, dau) {
		t.Errorf("JSON của Detail không bắt đầu bằng 25 key của ViewDTO:\n  Go   = %s\n  muốn = %s…", got, dau)
	}
}

// category_path nil (không xảy ra với cột NOT NULL, nhưng không để phụ thuộc
// codec) ⇒ [] chứ không null; sku_attributes NULL ⇒ null, key vẫn có mặt. Các
// cột nullable khác đã có TestDetail_ViewCotNull_KeyVanCoMat khoá qua Detail.
func TestTuViewDTO_CategoryPathNil_MangRong(t *testing.T) {
	v := viewSong()
	v.SkuAttributes, v.CategoryPath = nil, nil
	vd, err := tuViewDTO(v)
	if err != nil {
		t.Fatalf("tuViewDTO: %v", err)
	}
	if got, muon := jsonNest(t, vd), `"skuAttributes":null,"categoryPath":[],`; !strings.Contains(got, muon) {
		t.Errorf("ViewDTO = %s\n  thiếu %s", got, muon)
	}
}

// jsonb hỏng ⇒ lỗi không mang tiền tố route (listing và detail tự bọc); Detail
// bọc thành ĐÚNG chữ lỗi trước khi tách ViewDTO: "product detail:
// sku_attributes của view <id>: …" (log của route không đổi).
func TestTuViewDTO_SkuAttributesHong_Loi(t *testing.T) {
	v := viewSong()
	v.SkuAttributes = []byte(`{"a":`)
	const dau = "sku_attributes của view 5b1b0000-0000-7000-8000-000000000205: "
	if _, err := tuViewDTO(v); err == nil || !strings.HasPrefix(err.Error(), dau) {
		t.Errorf("tuViewDTO: err = %v, muốn tiền tố %q", err, dau)
	}
	_, err := newService(viewGia{v: v, found: true}, storeDu()).Detail(context.Background(), "x")
	if err == nil || !strings.HasPrefix(err.Error(), "product detail: "+dau) {
		t.Errorf("Detail: err = %v, muốn tiền tố %q", err, "product detail: "+dau)
	}
}

// T7b: ghepAttributes và ghepSkus là hai nửa ghép của Detail (Q4 và Q5), tách
// ra không đổi hành vi. Đầu vào rỗng ⇒ mảng rỗng non-nil (key vẫn là []) và
// KHÔNG phát query nào (Prisma phát `IN (NULL)`, kết quả như nhau — KS1b §2.2).
func TestGhep_DauVaoRong_MangRongKhongGoiStore(t *testing.T) {
	var goi []string
	st := storeDu()
	st.goi = &goi
	s := newService(viewGia{}, st)
	attrs, err := s.ghepAttributes(context.Background(), nil)
	if err != nil || attrs == nil || len(attrs) != 0 {
		t.Errorf("ghepAttributes(nil) = %#v, %v; muốn slice rỗng non-nil", attrs, err)
	}
	skus, err := s.ghepSkus(context.Background(), nil)
	if err != nil || skus == nil || len(skus) != 0 {
		t.Errorf("ghepSkus(nil) = %#v, %v; muốn slice rỗng non-nil", skus, err)
	}
	if len(goi) != 0 {
		t.Errorf("store bị gọi %v, muốn không query nào", goi)
	}
}

// Mỗi nửa phát ĐÚNG query của nó (Q4 hoặc Q5, id theo thứ tự hàng đầu vào) và
// giữ nguyên chữ lỗi mà Detail log trước khi tách (bọc %w).
func TestGhep_MoiNuaMotQuery_ChuLoiGiuNguyen(t *testing.T) {
	loi := errors.New("hỏng")
	for _, tc := range []struct {
		ten, q, chuLoi string
		chay           func(*service) error
	}{
		{"attributes", "Q4", "product detail: attribute values: hỏng", func(s *service) error {
			_, err := s.ghepAttributes(context.Background(), storeDu().attrs)
			return err
		}},
		{"skus", "Q5", "product detail: inventories: hỏng", func(s *service) error {
			_, err := s.ghepSkus(context.Background(), storeDu().skus)
			return err
		}},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			var goi []string
			st := storeDu()
			st.goi = &goi
			if err := tc.chay(newService(viewGia{}, st)); err != nil {
				t.Fatalf("err = %v", err)
			}
			if !reflect.DeepEqual(goi, []string{tc.q}) {
				t.Errorf("store bị gọi %v, muốn đúng [%s]", goi, tc.q)
			}
			st.errO = map[string]error{tc.q: loi}
			err := tc.chay(newService(viewGia{}, st))
			if !errors.Is(err, loi) || err.Error() != tc.chuLoi {
				t.Errorf("err = %v, muốn %q bọc %v", err, tc.chuLoi, loi)
			}
		})
	}
	t.Run("sku.attributes-hong", func(t *testing.T) {
		st := storeDu()
		st.skus[1].Attributes = []byte(`[1,]`)
		_, err := newService(viewGia{}, st).ghepSkus(context.Background(), st.skus)
		if dau := "product detail: attributes của sku 5b1b0000-0000-7000-8000-000000000305: "; err == nil || !strings.HasPrefix(err.Error(), dau) {
			t.Errorf("err = %v, muốn tiền tố %q", err, dau)
		}
	})
}

// dongList là dòng view mã n của listing giả: đủ cột như viewSong, id
// 5b1b0000-0000-7000-8000-000000000<n>, created_at riêng theo n.
func dongList(n int) productview.View {
	v := viewSong()
	v.ID = u(strconv.Itoa(n))
	v.CreatedAt = time.Date(2026, 9, 20, 10, 0, 0, n*1_000_000, time.UTC)
	return v
}

// moTaDS in BoLocDanhSach để so và báo lệch: giá trị sau con trỏ, số kèm bit.
func moTaDS(b productview.BoLocDanhSach) string {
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
	return fmt.Sprintf("{categoryId:%s shopId:%s isFlashSale:%s minPrice:%s maxPrice:%s sapXep:%q cursorID:%s take:%d}",
		chuoi(b.CategoryID), chuoi(b.ShopID), co, so(b.MinPrice), so(b.MaxPrice), b.SapXep, chuoi(b.CursorID), b.Take)
}

// Bộ lọc đi NGUYÊN tới MỘT lần FindAllCursor (product-view.repository.ts:
// 26-40, 55-60): categoryId, shopId chữ HOA hay UUID nil giữ nguyên (Postgres
// so ::uuid); isFlashSale false vẫn là bộ lọc; minPrice/maxPrice +Inf, 1e21
// giữ nguyên bit; sort thành SapXep cùng chữ; Take = limit + 1; không cursor
// ⇒ CursorID nil. Không query sqlc nào chạy.
func TestList_BoLocDiNguyen_TakeLaLimitCong1(t *testing.T) {
	const hoa, nilUUID = "019EA7E7-7176-728B-B5A1-B1C3F825BF7A", "00000000-0000-0000-0000-000000000000"
	for _, tc := range []struct {
		b    BoLoc
		muon productview.BoLocDanhSach
	}{
		{BoLoc{Sort: "recent", Limit: 20}, productview.BoLocDanhSach{SapXep: productview.SapXepRecent, Take: 21}},
		{
			BoLoc{CategoryID: ptr(hoa), ShopID: ptr(nilUUID), IsFlashSale: ptr(false), MinPrice: ptr(math.Inf(1)),
				MaxPrice: ptr(1e21), Sort: "price_desc", Limit: 5},
			productview.BoLocDanhSach{CategoryID: ptr(hoa), ShopID: ptr(nilUUID), IsFlashSale: ptr(false),
				MinPrice: ptr(math.Inf(1)), MaxPrice: ptr(1e21), SapXep: productview.SapXepPriceDesc, Take: 6},
		},
		{BoLoc{IsFlashSale: ptr(true), MaxPrice: ptr(math.Inf(1)), Sort: "popular", Limit: 1},
			productview.BoLocDanhSach{IsFlashSale: ptr(true), MaxPrice: ptr(math.Inf(1)), SapXep: productview.SapXepPopular, Take: 2}},
		{BoLoc{MinPrice: ptr(0.5), Sort: "price_asc", Limit: 100},
			productview.BoLocDanhSach{MinPrice: ptr(0.5), SapXep: productview.SapXepPriceAsc, Take: 101}},
	} {
		t.Run(moTa(tc.b), func(t *testing.T) {
			var goi []string
			var nhan productview.BoLocDanhSach
			st := storeDu()
			st.goi = &goi
			if _, err := newService(viewGia{goi: &goi, boLoc: &nhan}, st).List(context.Background(), tc.b); err != nil {
				t.Fatal(err)
			}
			if got, want := moTaDS(nhan), moTaDS(tc.muon); got != want {
				t.Errorf("FindAllCursor nhận %s\nmuốn %s", got, want)
			}
			if !reflect.DeepEqual(goi, []string{"list"}) {
				t.Errorf("gọi %v, muốn đúng một lần FindAllCursor", goi)
			}
		})
	}
}

// Cursor (`opts.cursor ? decodeCursor(opts.cursor) : null`,
// product-view.repository.ts:24): rỗng hay không giải được ⇒ trang 1
// (CursorID nil, không bao giờ 400); giải được ⇒ CHỈ id đi tiếp, NGUYÊN VĂN —
// chữ HOA, {uuid}, "abc", "" để Postgres và FindAllCursor quyết định (22P02
// ⇒ 500). Cursor không mang sort: cursor phát ở sort này dùng cho sort khác
// vẫn là mỏ neo theo id (KS1c C6); sort lấy từ query.
func TestList_Cursor_ChiIDDiNguyen(t *testing.T) {
	luc := time.Date(2026, 9, 19, 9, 0, 0, 206_000_000, time.UTC)
	const id = "5b1b0000-0000-7000-8000-000000000206"
	for _, tc := range []struct {
		ten, cursor, sort string
		muon              *string
	}{
		{"rong", "", "recent", nil},
		{"rac", "!!!", "popular", nil},
		{"thieu-createdAt", base64.RawURLEncoding.EncodeToString([]byte(`{"id":"` + id + `"}`)), "recent", nil},
		{"hop-le", pagination.Encode(id, luc), "recent", ptr(id)},
		{"sort-khac", pagination.Encode(id, luc), "price_asc", ptr(id)},
		{"HOA", pagination.Encode(strings.ToUpper(id), luc), "popular", ptr(strings.ToUpper(id))},
		{"ngoac-nhon", pagination.Encode("{"+id+"}", luc), "price_desc", ptr("{" + id + "}")},
		{"id-rac", pagination.Encode("abc", luc), "recent", ptr("abc")},
		{"id-rong", pagination.Encode("", luc), "popular", ptr("")},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			var nhan productview.BoLocDanhSach
			b := BoLoc{Sort: tc.sort, Cursor: tc.cursor, Limit: 20}
			if _, err := newService(viewGia{boLoc: &nhan}, storeGia{}).List(context.Background(), b); err != nil {
				t.Fatal(err)
			}
			want := productview.BoLocDanhSach{SapXep: productview.SapXep(tc.sort), CursorID: tc.muon, Take: 21}
			if got, w := moTaDS(nhan), moTaDS(want); got != w {
				t.Errorf("FindAllCursor nhận %s\nmuốn %s", got, w)
			}
		})
	}
}

// Cắt trang (product-view.repository.ts:59-65, product.controller.ts:73): hơn
// limit dòng ⇒ cắt còn limit, nextCursor = cursor(id, createdAt) của ITEM CUỐI
// trang — không phải dòng thừa — ở MỌI sort, hasMore = true; đúng limit dòng
// hay ít hơn ⇒ nextCursor null, hasMore false (trang vừa khít cũng vậy).
// Service giữ thứ tự hàng của store, không sort lại; item là tuViewDTO của
// dòng; không dòng nào ⇒ items [] (non-nil).
func TestList_CatTrang_NextCursorTuItemCuoi(t *testing.T) {
	ds := []productview.View{dongList(803), dongList(801), dongList(802)}
	for _, tc := range []struct {
		ten    string
		ds     []productview.View
		limit  int
		soItem int
		next   *string
	}{
		{"thua-mot-dong", ds, 2, 2, ptr(pagination.Encode(ds[1].ID.String(), ds[1].CreatedAt))},
		{"limit-1", ds, 1, 1, ptr(pagination.Encode(ds[0].ID.String(), ds[0].CreatedAt))},
		{"vua-khit", ds, 3, 3, nil},
		{"it-hon", ds[:2], 3, 2, nil},
		{"rong", []productview.View{}, 20, 0, nil},
		{"rong-nil", nil, 20, 0, nil},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			tr, err := newService(viewGia{ds: tc.ds}, storeGia{}).List(context.Background(), BoLoc{Sort: "popular", Limit: tc.limit})
			if err != nil {
				t.Fatal(err)
			}
			if tr.Items == nil || len(tr.Items) != tc.soItem {
				t.Fatalf("items = %#v, muốn %d item (non-nil)", tr.Items, tc.soItem)
			}
			for i, it := range tr.Items {
				want, err := tuViewDTO(tc.ds[i])
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(it, want) {
					t.Errorf("items[%d] = %s\nmuốn tuViewDTO(dòng %d) = %s", i, jsonNest(t, it), i, jsonNest(t, want))
				}
			}
			switch {
			case tc.next == nil && tr.NextCursor != nil:
				t.Errorf("nextCursor = %q, muốn null", *tr.NextCursor)
			case tc.next != nil && (tr.NextCursor == nil || *tr.NextCursor != *tc.next):
				t.Errorf("nextCursor = %v, muốn %q (item cuối trang)", tr.NextCursor, *tc.next)
			}
			if tr.HasMore != (tc.next != nil) {
				t.Errorf("hasMore = %v, muốn %v", tr.HasMore, tc.next != nil)
			}
		})
	}
	tr, err := newService(viewGia{ds: []productview.View{}}, storeGia{}).List(context.Background(), BoLoc{Sort: "recent", Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := jsonNest(t, tr), `{"items":[],"nextCursor":null,"hasMore":false}`; got != want {
		t.Errorf("trang rỗng = %s, muốn %s", got, want)
	}
}

// Lỗi của store (vd id cursor bị uuid_in từ chối, 22P02) hay jsonb hỏng đi lên
// nguyên, bọc "product list: " ⇒ 500 như Prisma ném lỗi thô qua
// HttpExceptionFilter.
func TestList_LoiDiLen500(t *testing.T) {
	loi := errors.New(`invalid input syntax for type uuid: "abc" (SQLSTATE 22P02)`)
	kiem := func(t *testing.T, err error) {
		t.Helper()
		if status, msg := httpx.StatusFor(err); status != 500 || msg != "Internal server error" {
			t.Errorf("err=%v ⇒ %d %q, muốn 500", err, status, msg)
		}
	}
	_, err := newService(viewGia{err: loi}, storeGia{}).List(context.Background(), BoLoc{Sort: "recent", Limit: 20})
	if !errors.Is(err, loi) || err.Error() != "product list: "+loi.Error() {
		t.Errorf("err = %v, muốn %q bọc %v", err, "product list: "+loi.Error(), loi)
	}
	kiem(t, err)

	v := dongList(801)
	v.SkuAttributes = []byte(`{"a":`)
	_, err = newService(viewGia{ds: []productview.View{v}}, storeGia{}).List(context.Background(), BoLoc{Sort: "recent", Limit: 20})
	if dau := "product list: sku_attributes của view 5b1b0000-0000-7000-8000-000000000801: "; err == nil || !strings.HasPrefix(err.Error(), dau) {
		t.Errorf("err = %v, muốn tiền tố %q", err, dau)
	}
	kiem(t, err)
}
