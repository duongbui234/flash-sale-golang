package productimage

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
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
)

// serviceGia thay service thật cho handler: trả imgs/err và ghi productId
// nhận được vào *idNhan (nếu khác nil).
type serviceGia struct {
	imgs   []Image
	err    error
	idNhan *string
}

func (g serviceGia) List(_ context.Context, productID string) ([]Image, error) {
	if g.idNhan != nil {
		*g.idNhan = productID
	}
	return g.imgs, g.err
}

// goiList gọi handler với param productId đặt sẵn trong route context của
// chi, như sau DecodePathParams (đã decode đúng một lần, không rỗng).
func goiList(svc imageService, productID string) (*httptest.ResponseRecorder, *http.Request) {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("productId", productID)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/products/x/images", nil)
	req = req.WithContext(httpx.WithErrSlot(context.WithValue(req.Context(), chi.RouteCtxKey, rctx)))
	rec := httptest.NewRecorder()
	newHandler(svc).list(rec, req)
	return rec, req
}

// Envelope thành công: msg của @ResponseMessage (product-image.controller.ts:32),
// data là mảng 8 key theo thứ tự model Prisma. productId đi NGUYÊN tới service.
func TestHandlerList_200Envelope(t *testing.T) {
	pid := uuid.MustParse("5b1b0000-0000-7000-8000-000000000202")
	imgs := []Image{{
		ID: uuid.MustParse("5b1b0000-0000-7000-8000-000000002021"), ProductID: pid,
		URL: "https://picsum.photos/seed/5b1b-2021/600/600", Alt: ptr("Product image 1"), Position: 0, IsMain: true,
		CreatedAt: httpx.NewTime(time.Date(2026, 9, 19, 9, 0, 0, 202_000_000, time.UTC)),
		UpdatedAt: httpx.NewTime(time.Date(2026, 9, 19, 9, 0, 0, 202_000_000, time.UTC)),
	}}
	var id string
	rec, _ := goiList(serviceGia{imgs: imgs, idNhan: &id}, "5B1B0000-0000-7000-8000-000000000202")

	// Đúng thân Nest đã probe trên :8100 cho seed …0202 (status=0 vẫn 200).
	want := `{"success":true,"data":[{"id":"5b1b0000-0000-7000-8000-000000002021","productId":"5b1b0000-0000-7000-8000-000000000202",` +
		`"url":"https://picsum.photos/seed/5b1b-2021/600/600","alt":"Product image 1","position":0,"isMain":true,` +
		`"createdAt":"2026-09-19T09:00:00.202Z","updatedAt":"2026-09-19T09:00:00.202Z"}],"msg":"Lấy danh sách ảnh sản phẩm thành công"}`
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 200 %s", rec.Code, rec.Body.String(), want)
	}
	if id != "5B1B0000-0000-7000-8000-000000000202" {
		t.Errorf("service nhận productId %q, muốn nguyên chuỗi param", id)
	}
}

// Sản phẩm không ảnh ⇒ 200 với data [] (thân Nest đã probe cho seed …0203).
func TestHandlerList_200MangRong(t *testing.T) {
	rec, _ := goiList(serviceGia{imgs: []Image{}}, "5b1b0000-0000-7000-8000-000000000203")
	want := `{"success":true,"data":[],"msg":"Lấy danh sách ảnh sản phẩm thành công"}`
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 200 %s", rec.Code, rec.Body.String(), want)
	}
}

// Không có sản phẩm deleted = 0 ⇒ 404 nguyên văn. Lỗi dưới 500 là hợp đồng
// HTTP bình thường: không cất vào slot của AccessLog.
func TestHandlerList_404KhongTimThaySanPham(t *testing.T) {
	rec, req := goiList(serviceGia{err: errKhongTimThaySanPham}, "5b1b0000-0000-7000-8000-000000000201")
	want := httpxtest.Loi(404, "Không tìm thấy sản phẩm")
	if rec.Code != http.StatusNotFound || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 404 %s", rec.Code, rec.Body.String(), want)
	}
	if got := httpx.ErrFrom(req.Context()); got != nil {
		t.Errorf("httpx.ErrFrom = %v, muốn nil cho 404", got)
	}
}

// Lỗi DB (vd 22P02 với productId "abc") ⇒ 500 như Nest; nguyên nhân vào slot
// qua httpx.Fail để AccessLog ghi attr error.
func TestHandlerList_LoiService500_CatLoiChoAccessLog(t *testing.T) {
	loi := errors.New("invalid input syntax for type uuid")
	rec, req := goiList(serviceGia{err: loi}, "abc")
	want := httpxtest.Loi(500, "Internal server error")
	if rec.Code != http.StatusInternalServerError || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 500 %s", rec.Code, rec.Body.String(), want)
	}
	if got := httpx.ErrFrom(req.Context()); got != loi {
		t.Errorf("httpx.ErrFrom = %v, muốn %v", got, loi)
	}
}
