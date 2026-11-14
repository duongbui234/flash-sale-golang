package category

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

// serviceGia thay service thật cho handler: Tree trả nodes/err, Breadcrumb
// trả bc/err, Descendants trả ds/err; hai route có id ghi id nhận được vào
// *idNhan (nếu khác nil).
type serviceGia struct {
	nodes  []*Node
	bc     []*Category
	ds     []Descendant
	err    error
	idNhan *string
}

func (s serviceGia) Tree(context.Context) ([]*Node, error) { return s.nodes, s.err }

// Đường ghi: handler ghi được phủ bằng router thật (cmd/api
// TestCategoryGhi_RouterThat); giả ở đây chỉ để thoả interface.
func (s serviceGia) Create(context.Context, TaoCategory) (*Category, error) { return nil, s.err }
func (s serviceGia) Update(context.Context, string, SuaCategory) (*Category, error) {
	return nil, s.err
}
func (s serviceGia) Move(context.Context, string, Truong[string]) (*Category, error) {
	return nil, s.err
}
func (s serviceGia) Delete(context.Context, string) (string, error) { return "", s.err }

func (s serviceGia) Breadcrumb(_ context.Context, id string) ([]*Category, error) {
	if s.idNhan != nil {
		*s.idNhan = id
	}
	return s.bc, s.err
}

func (s serviceGia) Descendants(_ context.Context, id string) ([]Descendant, error) {
	if s.idNhan != nil {
		*s.idNhan = id
	}
	return s.ds, s.err
}

func goiTree(svc categoryService) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	newHandler(svc).tree(rec, httptest.NewRequest(http.MethodGet, "/api/v1/categories/tree", nil))
	return rec
}

// Envelope thành công: msg của @ResponseMessage (category.controller.ts:22),
// data là mảng node đúng thứ tự key của model Prisma.
func TestHandlerTree_200Envelope(t *testing.T) {
	icon := "https://cdn.example/a.png"
	cha := uuid.MustParse("019ea7e7-0000-7000-8000-000000000009")
	n := &Node{
		ID: uuid.MustParse("019ea7e7-0000-7000-8000-000000000001"), Name: "Điện tử", Slug: "dien-tu",
		IconURL: &icon, Level: 1, Position: 2, ParentID: &cha, IsActive: true,
		CreatedAt: httpx.NewTime(time.Date(2026, 6, 8, 15, 43, 43, 510_000_000, time.UTC)),
		UpdatedAt: httpx.NewTime(time.Date(2026, 6, 8, 15, 43, 43, 0, time.UTC)),
		Children:  []*Node{},
	}
	rec := goiTree(serviceGia{nodes: []*Node{n}})

	want := `{"success":true,"data":[{"id":"019ea7e7-0000-7000-8000-000000000001","name":"Điện tử","slug":"dien-tu",` +
		`"iconUrl":"https://cdn.example/a.png","level":1,"position":2,"parentId":"019ea7e7-0000-7000-8000-000000000009",` +
		`"isActive":true,"createdAt":"2026-06-08T15:43:43.510Z","updatedAt":"2026-06-08T15:43:43.000Z","children":[]}],` +
		`"msg":"Lấy cây category thành công"}`
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 200 %s", rec.Code, rec.Body.String(), want)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Errorf("Content-Type = %q", got)
	}
}

// Bảng rỗng ⇒ data: [] (spec §9.4).
func TestHandlerTree_BangRong(t *testing.T) {
	rec := goiTree(serviceGia{nodes: []*Node{}})
	want := `{"success":true,"data":[],"msg":"Lấy cây category thành công"}`
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 200 %s", rec.Code, rec.Body.String(), want)
	}
}

// Lỗi DB ⇒ 500 như Prisma ném lỗi thô qua HttpExceptionFilter.
func TestHandlerTree_LoiService500(t *testing.T) {
	rec := goiTree(serviceGia{err: errors.New("pg sập")})
	want := `{"success":false,"data":null,"msg":"Internal server error"}`
	if rec.Code != http.StatusInternalServerError || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 500 %s", rec.Code, rec.Body.String(), want)
	}
}

// Lỗi 500 đi qua httpx.Fail (spec SP1 §11.4): nguyên nhân được cất vào slot
// của context để AccessLog ghi attr error; client vẫn chỉ thấy envelope 500.
func TestHandlerTree_LoiService500_CatLoiChoAccessLog(t *testing.T) {
	loi := errors.New("pg sập")
	req := httptest.NewRequest(http.MethodGet, "/api/v1/categories/tree", nil)
	req = req.WithContext(httpx.WithErrSlot(req.Context()))
	rec := httptest.NewRecorder()
	newHandler(serviceGia{err: loi}).tree(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, muốn 500", rec.Code)
	}
	if got := httpx.ErrFrom(req.Context()); got != loi {
		t.Errorf("httpx.ErrFrom = %v, muốn %v — handler phải trả lỗi bằng httpx.Fail", got, loi)
	}
}

// Lưới an toàn (spec §9.4 "không tràn stack"): thuật toán 2 lượt không bao giờ
// đưa chu trình tới encoder (TestTree_KhopGetTreeNestJS). Nếu một thay đổi sau
// này làm được điều đó, encoding/json phát hiện chu trình con trỏ sau 1000 mức
// và writeJSON trả 500 cùng envelope — test khoá rằng Go KHÔNG tràn stack.
func TestHandlerTree_ChuTrinhToiEncoder_500KhongTranStack(t *testing.T) {
	a := &Node{Name: "A", Children: []*Node{}}
	b := &Node{Name: "B", Children: []*Node{a}}
	a.Children = append(a.Children, b)
	rec := goiTree(serviceGia{nodes: []*Node{a}})
	want := `{"success":false,"data":null,"msg":"Internal server error"}`
	if rec.Code != http.StatusInternalServerError || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 500 %s", rec.Code, rec.Body.String(), want)
	}
}

// goiBreadcrumb gọi handler với param id đặt sẵn trong route context của chi,
// như sau DecodePathParams (id đã decode đúng một lần, không rỗng).
func goiBreadcrumb(svc categoryService, id string) (*httptest.ResponseRecorder, *http.Request) {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/categories/x/breadcrumb", nil)
	req = req.WithContext(httpx.WithErrSlot(context.WithValue(req.Context(), chi.RouteCtxKey, rctx)))
	rec := httptest.NewRecorder()
	newHandler(svc).breadcrumb(rec, req)
	return rec, req
}

// Envelope thành công: msg của @ResponseMessage (category.controller.ts:38);
// mỗi phần tử 10 key như tree nhưng KHÔNG có children; phần tử nil ra null.
// id đi NGUYÊN tới service (không uuid.Parse — spec §11.A).
func TestHandlerBreadcrumb_200Envelope(t *testing.T) {
	c := &Category{
		ID: uuid.MustParse("5b1b0000-0000-7000-8000-000000000401"), Name: "Có icon", Slug: "co-icon",
		IconURL: ptr("https://cdn.example/a.png"), Level: 0, Position: 3, IsActive: false,
		CreatedAt: httpx.NewTime(time.Date(2026, 9, 19, 9, 0, 0, 401_000_000, time.UTC)),
		UpdatedAt: httpx.NewTime(time.Date(2026, 9, 19, 9, 0, 0, 0, time.UTC)),
	}
	var id string
	rec, _ := goiBreadcrumb(serviceGia{bc: []*Category{nil, c}, idNhan: &id}, "{5B1B0000-0000-7000-8000-000000000401}")

	want := `{"success":true,"data":[null,{"id":"5b1b0000-0000-7000-8000-000000000401","name":"Có icon","slug":"co-icon",` +
		`"iconUrl":"https://cdn.example/a.png","level":0,"position":3,"parentId":null,"isActive":false,` +
		`"createdAt":"2026-09-19T09:00:00.401Z","updatedAt":"2026-09-19T09:00:00.000Z"}],"msg":"Lấy breadcrumb thành công"}`
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 200 %s", rec.Code, rec.Body.String(), want)
	}
	if id != "{5B1B0000-0000-7000-8000-000000000401}" {
		t.Errorf("service nhận id %q, muốn nguyên chuỗi param", id)
	}
}

// Q1 rỗng ⇒ 404 "Category không tồn tại" (category.service.ts:118). Lỗi dưới
// 500 là hợp đồng HTTP bình thường: không cất vào slot của AccessLog.
func TestHandlerBreadcrumb_404CategoryKhongTonTai(t *testing.T) {
	rec, req := goiBreadcrumb(serviceGia{err: errCategoryKhongTonTai}, "00000000-0000-0000-0000-000000000000")
	want := `{"success":false,"data":null,"msg":"Category không tồn tại"}`
	if rec.Code != http.StatusNotFound || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 404 %s", rec.Code, rec.Body.String(), want)
	}
	if got := httpx.ErrFrom(req.Context()); got != nil {
		t.Errorf("httpx.ErrFrom = %v, muốn nil cho 404", got)
	}
}

// Lỗi DB (vd 22P02 với id "abc") ⇒ 500 như Nest; nguyên nhân vào slot qua
// httpx.Fail để AccessLog ghi attr error.
func TestHandlerBreadcrumb_LoiService500_CatLoiChoAccessLog(t *testing.T) {
	loi := errors.New("invalid input syntax for type uuid")
	rec, req := goiBreadcrumb(serviceGia{err: loi}, "abc")
	want := `{"success":false,"data":null,"msg":"Internal server error"}`
	if rec.Code != http.StatusInternalServerError || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 500 %s", rec.Code, rec.Body.String(), want)
	}
	if got := httpx.ErrFrom(req.Context()); got != loi {
		t.Errorf("httpx.ErrFrom = %v, muốn %v", got, loi)
	}
}

// goiDescendants gọi handler với param id đặt sẵn trong route context của
// chi, như sau DecodePathParams (id đã decode đúng một lần, không rỗng).
func goiDescendants(svc categoryService, id string) (*httptest.ResponseRecorder, *http.Request) {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/categories/x/descendants", nil)
	req = req.WithContext(httpx.WithErrSlot(context.WithValue(req.Context(), chi.RouteCtxKey, rctx)))
	rec := httptest.NewRecorder()
	newHandler(svc).descendants(rec, req)
	return rec, req
}

// Envelope thành công: msg của @ResponseMessage (category.controller.ts:30);
// mỗi phần tử 10 key như breadcrumb rồi depth ở CUỐI; phần tử mất Category
// chỉ còn {"depth":n}. id đi NGUYÊN tới service (không uuid.Parse — spec
// §11.A).
func TestHandlerDescendants_200Envelope(t *testing.T) {
	cha := uuid.MustParse("5b1b0000-0000-7000-8000-000000000401")
	c := &Category{
		ID: uuid.MustParse("5b1b0000-0000-7000-8000-000000000402"), Name: "Đã tắt", Slug: "da-tat",
		Level: 1, Position: 0, ParentID: &cha, IsActive: false,
		CreatedAt: httpx.NewTime(time.Date(2026, 9, 19, 9, 0, 0, 402_000_000, time.UTC)),
		UpdatedAt: httpx.NewTime(time.Date(2026, 9, 19, 9, 0, 0, 0, time.UTC)),
	}
	var id string
	rec, _ := goiDescendants(serviceGia{ds: []Descendant{{Category: c, Depth: 1}, {Depth: 2}}, idNhan: &id},
		"{5B1B0000-0000-7000-8000-000000000401}")

	want := `{"success":true,"data":[{"id":"5b1b0000-0000-7000-8000-000000000402","name":"Đã tắt","slug":"da-tat",` +
		`"iconUrl":null,"level":1,"position":0,"parentId":"5b1b0000-0000-7000-8000-000000000401","isActive":false,` +
		`"createdAt":"2026-09-19T09:00:00.402Z","updatedAt":"2026-09-19T09:00:00.000Z","depth":1},{"depth":2}],` +
		`"msg":"Lấy descendants thành công"}`
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 200 %s", rec.Code, rec.Body.String(), want)
	}
	if id != "{5B1B0000-0000-7000-8000-000000000401}" {
		t.Errorf("service nhận id %q, muốn nguyên chuỗi param", id)
	}
}

// Q1 rỗng ⇒ 200 với data [] (KS1b bản sửa C4) — không phải 404 như
// breadcrumb.
func TestHandlerDescendants_MangRong(t *testing.T) {
	rec, _ := goiDescendants(serviceGia{ds: []Descendant{}}, "019ea7e7-0000-7000-8000-000000000000")
	want := `{"success":true,"data":[],"msg":"Lấy descendants thành công"}`
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 200 %s", rec.Code, rec.Body.String(), want)
	}
}

// Lỗi DB (vd 22P02 với id "abc") ⇒ 500 như Nest; nguyên nhân vào slot qua
// httpx.Fail để AccessLog ghi attr error.
func TestHandlerDescendants_LoiService500_CatLoiChoAccessLog(t *testing.T) {
	loi := errors.New("invalid input syntax for type uuid")
	rec, req := goiDescendants(serviceGia{err: loi}, "abc")
	want := `{"success":false,"data":null,"msg":"Internal server error"}`
	if rec.Code != http.StatusInternalServerError || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 500 %s", rec.Code, rec.Body.String(), want)
	}
	if got := httpx.ErrFrom(req.Context()); got != loi {
		t.Errorf("httpx.ErrFrom = %v, muốn %v", got, loi)
	}
}

func ptr[T any](v T) *T { return &v }
