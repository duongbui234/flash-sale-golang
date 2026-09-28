package product

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// serviceGia thay service thật cho handler: trả d/err và ghi chuỗi nhận được
// vào *nhan (nếu khác nil).
type serviceGia struct {
	d    *Detail
	err  error
	nhan *string
}

func (g serviceGia) Detail(_ context.Context, idOrSlug string) (*Detail, error) {
	if g.nhan != nil {
		*g.nhan = idOrSlug
	}
	return g.d, g.err
}

// goiDetail gọi handler với param idOrSlug đặt sẵn trong route context của
// chi, như sau DecodePathParams (đã decode đúng một lần, không rỗng).
func goiDetail(svc detailService, idOrSlug string) (*httptest.ResponseRecorder, *http.Request) {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("idOrSlug", idOrSlug)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/products/x", nil)
	req = req.WithContext(httpx.WithErrSlot(context.WithValue(req.Context(), chi.RouteCtxKey, rctx)))
	rec := httptest.NewRecorder()
	newHandler(svc).detail(rec, req)
	return rec, req
}

// Envelope thành công: msg của @ResponseMessage (product.controller.ts:88).
// Thân đi qua json.Marshal của httpx nên <, >, & trong name và trong jsonb bị
// escape (ID-009) — parse ra thì bằng Nest. Param đi NGUYÊN tới service.
func TestHandlerDetail_200Envelope(t *testing.T) {
	t0 := httpx.NewTime(time.Date(2026, 9, 19, 9, 0, 0, 0, time.UTC))
	d := &Detail{
		ViewDTO: ViewDTO{
			ID: uuid.MustParse("5b1b0000-0000-7000-8000-000000000204"), Name: "A&B", Status: 1,
			ShopID: uuid.MustParse("5b1b0000-0000-7000-8000-000000000104"), ShopName: "Seed Store",
			SkuAttributes: []byte(`{"10":["<x>"]}`), CategoryPath: []uuid.UUID{},
			CreatedAt: t0, UpdatedAt: t0, ViewedAt: t0,
		},
		Attributes: []Attribute{}, Skus: []Sku{},
	}
	var nhan string
	rec, _ := goiDetail(serviceGia{d: d, nhan: &nhan}, "Ao-Thun-000000000204")

	want := `{"success":true,"data":{"id":"5b1b0000-0000-7000-8000-000000000204","name":"A\u0026B","status":1,"deleted":0,` +
		`"shopId":"5b1b0000-0000-7000-8000-000000000104","shopName":"Seed Store","categoryId":null,"minPrice":null,` +
		`"maxPrice":null,"totalStock":0,"skuCount":0,"avgRating":null,"reviewCount":0,"isFlashSale":false,` +
		`"flashSalePrice":null,"flashSaleStock":null,"slug":null,"description":null,"thumbnailUrl":null,"soldCount":0,` +
		`"skuAttributes":{"10":["\u003cx\u003e"]},"categoryPath":[],"createdAt":"2026-09-19T09:00:00.000Z",` +
		`"updatedAt":"2026-09-19T09:00:00.000Z","viewedAt":"2026-09-19T09:00:00.000Z","attributes":[],"skus":[]},` +
		`"msg":"Lấy thông tin sản phẩm thành công"}`
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 200 %s", rec.Code, rec.Body.String(), want)
	}
	if nhan != "Ao-Thun-000000000204" {
		t.Errorf("service nhận %q, muốn nguyên chuỗi param", nhan)
	}
}

// 404 nguyên văn NotFoundException của product.controller.ts:105. Lỗi dưới
// 500 là hợp đồng HTTP bình thường: không cất vào slot của AccessLog.
func TestHandlerDetail_404KhongTimThaySanPham(t *testing.T) {
	rec, req := goiDetail(serviceGia{err: errKhongTimThaySanPham}, "5b1b0000-0000-7000-8000-000000000201")
	want := `{"success":false,"data":null,"msg":"Không tìm thấy sản phẩm"}`
	if rec.Code != http.StatusNotFound || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 404 %s", rec.Code, rec.Body.String(), want)
	}
	if got := httpx.ErrFrom(req.Context()); got != nil {
		t.Errorf("httpx.ErrFrom = %v, muốn nil cho 404", got)
	}
}

// Lỗi DB (vd 22021 với `%00`) ⇒ 500 như Nest; nguyên nhân vào slot qua
// httpx.Fail để AccessLog ghi attr error.
func TestHandlerDetail_LoiService500_CatLoiChoAccessLog(t *testing.T) {
	loi := errors.New("invalid byte sequence for encoding \"UTF8\": 0x00")
	rec, req := goiDetail(serviceGia{err: loi}, "\x00")
	want := `{"success":false,"data":null,"msg":"Internal server error"}`
	if rec.Code != http.StatusInternalServerError || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 500 %s", rec.Code, rec.Body.String(), want)
	}
	if got := httpx.ErrFrom(req.Context()); got != loi {
		t.Errorf("httpx.ErrFrom = %v, muốn %v", got, loi)
	}
}
