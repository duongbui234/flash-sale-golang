package category

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

type treeGia struct {
	nodes []*Node
	err   error
}

func (s treeGia) Tree(context.Context) ([]*Node, error) { return s.nodes, s.err }

func goiTree(svc treeService) *httptest.ResponseRecorder {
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
	rec := goiTree(treeGia{nodes: []*Node{n}})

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
	rec := goiTree(treeGia{nodes: []*Node{}})
	want := `{"success":true,"data":[],"msg":"Lấy cây category thành công"}`
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 200 %s", rec.Code, rec.Body.String(), want)
	}
}

// Lỗi DB ⇒ 500 như Prisma ném lỗi thô qua HttpExceptionFilter.
func TestHandlerTree_LoiService500(t *testing.T) {
	rec := goiTree(treeGia{err: errors.New("pg sập")})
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
	newHandler(treeGia{err: loi}).tree(rec, req)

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
	rec := goiTree(treeGia{nodes: []*Node{a}})
	want := `{"success":false,"data":null,"msg":"Internal server error"}`
	if rec.Code != http.StatusInternalServerError || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 500 %s", rec.Code, rec.Body.String(), want)
	}
}
