package review

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
)

// serviceGia thay service thật cho handler: ghi productId, BoLoc và hạn của
// context nhận được; chay (nếu có) quyết định kết quả.
type serviceGia struct {
	trang *Trang
	err   error
	chay  func(ctx context.Context) error
	nhan  *nhanDuoc
}

type nhanDuoc struct {
	goi       int
	productID string
	boLoc     BoLoc
	han       time.Time
	coHan     bool
}

func (g serviceGia) List(ctx context.Context, productID string, b BoLoc) (*Trang, error) {
	if g.nhan != nil {
		g.nhan.goi++
		g.nhan.productID, g.nhan.boLoc = productID, b
		g.nhan.han, g.nhan.coHan = ctx.Deadline()
	}
	if g.chay != nil {
		if err := g.chay(ctx); err != nil {
			return nil, err
		}
	}
	return g.trang, g.err
}

// goiList gọi handler với param productId đặt sẵn trong route context của chi
// (như sau DecodePathParams: đã decode một lần, không rỗng) và query thô.
func goiList(svc reviewService, han time.Duration, productID, query string) (*httptest.ResponseRecorder, *http.Request) {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("productId", productID)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/products/x/reviews?"+query, nil)
	req = req.WithContext(httpx.WithErrSlot(context.WithValue(req.Context(), chi.RouteCtxKey, rctx)))
	rec := httptest.NewRecorder()
	newHandler(svc, han).list(rec, req)
	return rec, req
}

const pid209 = "5b1b0000-0000-7000-8000-000000000209"

// 200: msg mặc định của TransformInterceptor (listByProduct không có
// @ResponseMessage), data {items, nextCursor}; productId đi NGUYÊN (kể cả chữ
// HOA) và BoLoc mang mặc định của lớp DTO.
func TestHandlerList_200Envelope(t *testing.T) {
	var n nhanDuoc
	rec, _ := goiList(serviceGia{trang: &Trang{Items: []Review{}}, nhan: &n}, time.Second,
		"5B1B0000-0000-7000-8000-000000000209", "")
	want := `{"success":true,"data":{"items":[],"nextCursor":null},"msg":"Thao tác thành công"}`
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 200 %s", rec.Code, rec.Body.String(), want)
	}
	if n.goi != 1 || n.productID != "5B1B0000-0000-7000-8000-000000000209" || n.boLoc != (BoLoc{Sort: "recent", Limit: 20}) {
		t.Errorf("service nhận %+v", n)
	}
}

// Query đọc từ RawQuery NGUYÊN VĂN qua jsquery: @ToBoolean() (Nest 475ac71)
// ' TRUE ' = true, 0 = false, 1e1 = 10, '#' cắt query.
func TestHandlerList_QueryThanhBoLoc(t *testing.T) {
	var n nhanDuoc
	rec, _ := goiList(serviceGia{trang: &Trang{Items: []Review{}}, nhan: &n}, time.Second, pid209,
		"rating=5&hasMedia=%20TRUE%20&hasReply=0&sort=helpful&cursor=abc&limit=1e1#&x=1")
	if rec.Code != http.StatusOK {
		t.Fatalf("= %d %s", rec.Code, rec.Body.String())
	}
	if want := (BoLoc{Rating: 5, HasMedia: true, Sort: "helpful", Cursor: "abc", Limit: 10}); n.boLoc != want {
		t.Errorf("BoLoc = %+v, muốn %+v", n.boLoc, want)
	}
}

// Thứ tự của Nest (KS1c C3, đã probe): lỗi query (whitelist trước, rồi field
// theo thứ tự khai báo) THẮNG lỗi ParseUUIDPipe của path; service không được
// gọi. UUID path theo regex lỏng: chữ HOA qua, 32 hex liền và {uuid} trượt.
func TestHandlerList_400(t *testing.T) {
	for _, ca := range []struct {
		productID, query, msg string
	}{
		{"abc", "limit=abc", "limit must not be greater than 50"},
		{"abc", "limit=abc&foo=1", "property foo should not exist"},
		{"abc", "", "Validation failed (uuid is expected)"},
		{"5b1b00000000700080000000000000209", "", "Validation failed (uuid is expected)"},
		{"{" + pid209 + "}", "", "Validation failed (uuid is expected)"},
		{pid209 + "\n", "", "Validation failed (uuid is expected)"},
		{pid209, "sort=RECENT", "sort must be one of the following values: recent, helpful, highest, lowest"},
		{pid209, "sort=bad&limit=abc&rating=abc", "rating must not be greater than 5"},
		{pid209, "cursor=a&cursor=b", "cursor must be a string"},
		{pid209, "rating=", "rating must not be less than 1"},
	} {
		t.Run(ca.productID+"?"+ca.query, func(t *testing.T) {
			var n nhanDuoc
			rec, req := goiList(serviceGia{nhan: &n}, time.Second, ca.productID, ca.query)
			want := ca.msg
			// ParseUUIDPipe ném message chuỗi (không errors); ValidationPipe
			// ném mảng.
			khop := httpxtest.KhopKiemTra(rec.Body.String(), ca.msg)
			if strings.HasPrefix(ca.msg, "Validation failed (uuid") {
				khop = rec.Body.String() == httpxtest.Loi(400, ca.msg)
			}
			if rec.Code != http.StatusBadRequest || !khop {
				t.Errorf("= %d %s\nmuốn 400 %s", rec.Code, rec.Body.String(), want)
			}
			if n.goi != 0 {
				t.Errorf("service bị gọi %d lần, muốn 0", n.goi)
			}
			if err := httpx.ErrFrom(req.Context()); err != nil {
				t.Errorf("lỗi 400 bị cất vào slot của AccessLog: %v", err)
			}
		})
	}
}

// Truy vấn động chạy dưới hạn do handler đặt (spec §12.2, S30): context của
// service có deadline = lúc gọi + han.
func TestHandlerList_DatHanTruyVan(t *testing.T) {
	var n nhanDuoc
	truoc := time.Now()
	goiList(serviceGia{trang: &Trang{Items: []Review{}}, nhan: &n}, 8*time.Second, pid209, "")
	sau := time.Now()
	if !n.coHan || n.han.Before(truoc.Add(8*time.Second)) || n.han.After(sau.Add(8*time.Second)) {
		t.Errorf("deadline = %v (có: %v), muốn trong [%v, %v]", n.han, n.coHan, truoc.Add(8*time.Second), sau.Add(8*time.Second))
	}
}

// Hết hạn ⇒ 500 "Internal server error", nguyên nhân cất vào slot để
// AccessLog ghi (ID-015: Nest không có hạn nào).
func TestHandlerList_HetHan500(t *testing.T) {
	cho := func(ctx context.Context) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
			return errors.New("context không hết hạn sau 2 giây")
		}
	}
	rec, req := goiList(serviceGia{chay: cho}, 20*time.Millisecond, pid209, "")
	want := httpxtest.Loi(500, "Internal server error")
	if rec.Code != http.StatusInternalServerError || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 500 %s", rec.Code, rec.Body.String(), want)
	}
	if err := httpx.ErrFrom(req.Context()); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("slot AccessLog = %v, muốn context.DeadlineExceeded", err)
	}
}
