package shop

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

// serviceGia thay service thật cho handler: trả s/err và ghi id nhận được
// vào *idNhan (nếu khác nil).
type serviceGia struct {
	s      *Shop
	err    error
	idNhan *string
}

func (g serviceGia) GetPublic(_ context.Context, id string) (*Shop, error) {
	if g.idNhan != nil {
		*g.idNhan = id
	}
	return g.s, g.err
}

// goiGetPublic gọi handler với param id đặt sẵn trong route context của chi,
// như sau DecodePathParams (id đã decode đúng một lần, không rỗng).
func goiGetPublic(svc shopService, id string) (*httptest.ResponseRecorder, *http.Request) {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/shops/x", nil)
	req = req.WithContext(httpx.WithErrSlot(context.WithValue(req.Context(), chi.RouteCtxKey, rctx)))
	rec := httptest.NewRecorder()
	newHandler(svc).getPublic(rec, req)
	return rec, req
}

// Envelope thành công: msg của @ResponseMessage (shop.controller.ts:110),
// data 9 key theo thứ tự model Prisma. id đi NGUYÊN tới service.
func TestHandlerGetPublic_200Envelope(t *testing.T) {
	s := &Shop{
		ID:      uuid.MustParse("019ea7e7-6e96-719b-8d0f-c4849ec277db"),
		OwnerID: uuid.MustParse("019ea7e7-59e9-75c4-bf78-42b546c055f6"),
		Name:    "Trung tâm Đỗ Store", Description: ptr("Diverse user-facing local area network"),
		Status: 1, Deleted: 0,
		CreatedAt: httpx.NewTime(time.Date(2026, 6, 8, 15, 43, 42, 957_000_000, time.UTC)),
		UpdatedAt: httpx.NewTime(time.Date(2026, 6, 8, 15, 43, 42, 957_000_000, time.UTC)),
	}
	var id string
	rec, _ := goiGetPublic(serviceGia{s: s, idNhan: &id}, "019EA7E7-6E96-719B-8D0F-C4849EC277DB")

	// Đúng thân Nest đã probe (KS1b mảng shops §3.1).
	want := `{"success":true,"data":{"id":"019ea7e7-6e96-719b-8d0f-c4849ec277db","ownerId":"019ea7e7-59e9-75c4-bf78-42b546c055f6",` +
		`"name":"Trung tâm Đỗ Store","description":"Diverse user-facing local area network","logoUrl":null,"status":1,"deleted":0,` +
		`"createdAt":"2026-06-08T15:43:42.957Z","updatedAt":"2026-06-08T15:43:42.957Z"},"msg":"Lấy thông tin shop thành công"}`
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 200 %s", rec.Code, rec.Body.String(), want)
	}
	if id != "019EA7E7-6E96-719B-8D0F-C4849EC277DB" {
		t.Errorf("service nhận id %q, muốn nguyên chuỗi param", id)
	}
}

// Không có shop status=1 ⇒ 404 nguyên văn. Lỗi dưới 500 là hợp đồng HTTP
// bình thường: không cất vào slot của AccessLog.
func TestHandlerGetPublic_404ShopKhongTonTai(t *testing.T) {
	rec, req := goiGetPublic(serviceGia{err: errShopKhongTonTai}, "5b1b0000-0000-7000-8000-000000000101")
	want := httpxtest.Loi(404, "Shop không tồn tại hoặc đã ngừng hoạt động")
	if rec.Code != http.StatusNotFound || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 404 %s", rec.Code, rec.Body.String(), want)
	}
	if got := httpx.ErrFrom(req.Context()); got != nil {
		t.Errorf("httpx.ErrFrom = %v, muốn nil cho 404", got)
	}
}

// Lỗi DB (vd 22P02 với id "abc") ⇒ 500 như Nest; nguyên nhân vào slot qua
// httpx.Fail để AccessLog ghi attr error.
func TestHandlerGetPublic_LoiService500_CatLoiChoAccessLog(t *testing.T) {
	loi := errors.New("invalid input syntax for type uuid")
	rec, req := goiGetPublic(serviceGia{err: loi}, "abc")
	want := httpxtest.Loi(500, "Internal server error")
	if rec.Code != http.StatusInternalServerError || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 500 %s", rec.Code, rec.Body.String(), want)
	}
	if got := httpx.ErrFrom(req.Context()); got != loi {
		t.Errorf("httpx.ErrFrom = %v, muốn %v", got, loi)
	}
}
