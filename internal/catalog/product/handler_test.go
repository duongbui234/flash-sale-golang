package product

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// serviceGia thay service thật cho handler. Detail trả d/err và ghi chuỗi
// nhận được vào *nhan (nếu khác nil). List chạy chay (nếu có), trả trang/err
// và ghi BoLoc cùng hạn của context vào *nhanList (nếu khác nil).
type serviceGia struct {
	d        *Detail
	trang    *TrangSanPham
	err      error
	nhan     *string
	nhanList *nhanDuoc
	chay     func(ctx context.Context) error
}

type nhanDuoc struct {
	goi   int
	boLoc BoLoc
	han   time.Time
	coHan bool
}

func (g serviceGia) Detail(_ context.Context, idOrSlug string) (*Detail, error) {
	if g.nhan != nil {
		*g.nhan = idOrSlug
	}
	return g.d, g.err
}

func (g serviceGia) List(ctx context.Context, b BoLoc) (*TrangSanPham, error) {
	if g.nhanList != nil {
		g.nhanList.goi++
		g.nhanList.boLoc = b
		g.nhanList.han, g.nhanList.coHan = ctx.Deadline()
	}
	if g.chay != nil {
		if err := g.chay(ctx); err != nil {
			return nil, err
		}
	}
	return g.trang, g.err
}

// goiDetail gọi handler với param idOrSlug đặt sẵn trong route context của
// chi, như sau DecodePathParams (đã decode đúng một lần, không rỗng).
func goiDetail(svc productService, idOrSlug string) (*httptest.ResponseRecorder, *http.Request) {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("idOrSlug", idOrSlug)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/products/x", nil)
	req = req.WithContext(httpx.WithErrSlot(context.WithValue(req.Context(), chi.RouteCtxKey, rctx)))
	rec := httptest.NewRecorder()
	newHandler(svc, time.Second).detail(rec, req)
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

// goiList gọi handler listing với query thô, như sau guard Protected() (route
// không có path param).
func goiList(svc productService, han time.Duration, query string) (*httptest.ResponseRecorder, *http.Request) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/products?"+query, nil)
	req = req.WithContext(httpx.WithErrSlot(req.Context()))
	rec := httptest.NewRecorder()
	newHandler(svc, han).list(rec, req)
	return rec, req
}

// 200: msg của @ResponseMessage (product.controller.ts:59), data {items,
// nextCursor, hasMore} với item là ViewDTO 25 key; không query ⇒ BoLoc mang
// mặc định của lớp (sort = 'recent', limit = 20), mọi filter nil.
func TestHandlerList_200Envelope(t *testing.T) {
	t0 := httpx.NewTime(time.Date(2026, 9, 19, 9, 0, 0, 206_000_000, time.UTC))
	cur := "eyJpZCI6IngifQ"
	trang := &TrangSanPham{
		Items: []ViewDTO{{
			ID: uuid.MustParse("5b1b0000-0000-7000-8000-000000000206"), Name: "Seed 206", Status: 1,
			ShopID: uuid.MustParse("5b1b0000-0000-7000-8000-000000000104"), ShopName: "Seed Store",
			CategoryPath: []uuid.UUID{}, CreatedAt: t0, UpdatedAt: t0, ViewedAt: t0,
		}},
		NextCursor: &cur, HasMore: true,
	}
	var n nhanDuoc
	rec, _ := goiList(serviceGia{trang: trang, nhanList: &n}, time.Second, "")
	want := `{"success":true,"data":{"items":[{"id":"5b1b0000-0000-7000-8000-000000000206","name":"Seed 206",` +
		`"status":1,"deleted":0,"shopId":"5b1b0000-0000-7000-8000-000000000104","shopName":"Seed Store",` +
		`"categoryId":null,"minPrice":null,"maxPrice":null,"totalStock":0,"skuCount":0,"avgRating":null,` +
		`"reviewCount":0,"isFlashSale":false,"flashSalePrice":null,"flashSaleStock":null,"slug":null,` +
		`"description":null,"thumbnailUrl":null,"soldCount":0,"skuAttributes":null,"categoryPath":[],` +
		`"createdAt":"2026-09-19T09:00:00.206Z","updatedAt":"2026-09-19T09:00:00.206Z",` +
		`"viewedAt":"2026-09-19T09:00:00.206Z"}],"nextCursor":"eyJpZCI6IngifQ","hasMore":true},` +
		`"msg":"Lấy danh sách sản phẩm thành công"}`
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 200 %s", rec.Code, rec.Body.String(), want)
	}
	if got, w := moTa(n.boLoc), moTa(BoLoc{Sort: "recent", Limit: 20}); n.goi != 1 || got != w {
		t.Errorf("service nhận %d lần %s, muốn 1 lần %s", n.goi, got, w)
	}
}

// Query đọc từ RawQuery NGUYÊN VĂN qua jsquery rồi thành BoLoc: UUID chữ HOA,
// nil, max đi nguyên văn; categoryId=/shopId= rỗng ⇒ không lọc;
// @ToBoolean() (Nest 475ac71): false ⇒ false, 0 ⇒ false (vẫn lọc); Infinity, 1e400
// ⇒ +Inf; 0x10 = 16, 1e1 = 10; key tên hàm của Object.prototype bị bỏ im
// lặng; '#' cắt query.
func TestHandlerList_QueryThanhBoLoc(t *testing.T) {
	const hoa = "019EA7E7-7176-728B-B5A1-B1C3F825BF7A"
	chuoi := func(s string) *string { return &s }
	co := func(b bool) *bool { return &b }
	so := func(f float64) *float64 { return &f }
	for _, tc := range []struct {
		query string
		muon  BoLoc
	}{
		{"categoryId=" + hoa + "&shopId=&isFlashSale=false&minPrice=1e400&maxPrice=0x10&sort=price_desc&cursor=abc&limit=1e1#&x=1",
			BoLoc{CategoryID: chuoi(hoa), IsFlashSale: co(false), MinPrice: so(math.Inf(1)), MaxPrice: so(16),
				Sort: "price_desc", Cursor: "abc", Limit: 10}},
		{"isFlashSale=0&categoryId=&shopId=00000000-0000-0000-0000-000000000000&minPrice=Infinity&cursor=",
			BoLoc{ShopID: chuoi("00000000-0000-0000-0000-000000000000"), IsFlashSale: co(false), MinPrice: so(math.Inf(1)),
				Sort: "recent", Limit: 20}},
		{"categoryId=ffffffff-ffff-ffff-ffff-ffffffffffff&maxPrice=1e21&toString=1&sort=popular&limit=100",
			BoLoc{CategoryID: chuoi("ffffffff-ffff-ffff-ffff-ffffffffffff"), MaxPrice: so(1e21), Sort: "popular", Limit: 100}},
	} {
		t.Run(tc.query, func(t *testing.T) {
			var n nhanDuoc
			rec, _ := goiList(serviceGia{trang: &TrangSanPham{Items: []ViewDTO{}}, nhanList: &n}, time.Second, tc.query)
			if rec.Code != http.StatusOK {
				t.Fatalf("= %d %s", rec.Code, rec.Body.String())
			}
			if got, want := moTa(n.boLoc), moTa(tc.muon); got != want {
				t.Errorf("BoLoc = %s\nmuốn %s", got, want)
			}
		})
	}
}

// 400 msg[0] của ValidationPipe (KS1c mảng listing §1, mảng "Decode query…"
// §4.2, đã probe): whitelist trước; rồi categoryId → shopId → isFlashSale →
// minPrice → maxPrice → sort → cursor → limit; trong limit, Max → Min →
// IsInt. Service không được gọi; lỗi dưới 500 không cất vào slot AccessLog.
func TestHandlerList_400(t *testing.T) {
	const msgSort = "sort must be one of the following values: recent, popular, price_asc, price_desc"
	for _, ca := range []struct{ query, msg string }{
		{"q=ao", "property q should not exist"},
		{"categoryId=abc&zzz=1", "property zzz should not exist"},
		{"limit=abc&categoryId=abc", "categoryId phải là UUID hợp lệ"},
		{"categoryId=%7B019ea7e7-7176-728b-b5a1-b1c3f825bf7a%7D", "categoryId phải là UUID hợp lệ"},
		{"shopId=019ea7e7-7176-028b-b5a1-b1c3f825bf7a", "shopId phải là UUID hợp lệ"},
		{"isFlashSale=1&isFlashSale=2&sort=x", "isFlashSale must be a boolean value"},
		{"maxPrice=abc&minPrice=abc", "minPrice must be a positive number"},
		{"minPrice=", "minPrice must be a positive number"},
		{"maxPrice=0", "maxPrice must be a positive number"},
		{"sort=RECENT", msgSort},
		{"cursor=a&cursor=b&sort=x", msgSort},
		{"limit=abc&cursor=a&cursor=b", "Cursor phải là chuỗi"},
		{"limit=abc", "Số records tối đa là 100"},
		{"limit=101", "Số records tối đa là 100"},
		{"limit=0", "Số records tối thiểu là 1"},
		{"limit=", "Số records tối thiểu là 1"},
		{"limit=1.5", "Số records phải là số nguyên"},
	} {
		t.Run(ca.query, func(t *testing.T) {
			var n nhanDuoc
			rec, req := goiList(serviceGia{nhanList: &n}, time.Second, ca.query)
			want := `{"success":false,"data":null,"msg":"` + ca.msg + `"}`
			if rec.Code != http.StatusBadRequest || rec.Body.String() != want {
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
	goiList(serviceGia{trang: &TrangSanPham{Items: []ViewDTO{}}, nhanList: &n}, 8*time.Second, "")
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
	rec, req := goiList(serviceGia{chay: cho}, 20*time.Millisecond, "")
	want := `{"success":false,"data":null,"msg":"Internal server error"}`
	if rec.Code != http.StatusInternalServerError || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 500 %s", rec.Code, rec.Body.String(), want)
	}
	if err := httpx.ErrFrom(req.Context()); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("slot AccessLog = %v, muốn context.DeadlineExceeded", err)
	}
}

// Hạn của truy vấn động sinh từ r.Context() (spec §12.2, S30), không từ
// context.Background(): client huỷ request (đóng kết nối, proxy huỷ lượt
// mirror) thì service thấy ngay context đã huỷ và câu SQL bị huỷ theo, thay vì
// chạy hết 8 giây; giá trị gắn vào context của request cũng đi theo. Đổi
// handler sang context.WithTimeout(context.Background(), h.han) thì test này
// đỏ (TestHandlerList_DatHanTruyVan vẫn xanh).
func TestHandlerList_HanSinhTuContextRequest(t *testing.T) {
	type khoaThu struct{}
	// Err() đọc NGAY lúc service được gọi: sau khi list trả về, defer cancel()
	// của handler huỷ context nào cũng vậy.
	var nhan context.Context
	var loiLucGoi error
	svc := serviceGia{trang: &TrangSanPham{Items: []ViewDTO{}}, chay: func(ctx context.Context) error {
		nhan, loiLucGoi = ctx, ctx.Err()
		return nil
	}}
	ctx, huy := context.WithCancel(context.WithValue(context.Background(), khoaThu{}, "cua-request"))
	huy()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/products", nil)
	req = req.WithContext(httpx.WithErrSlot(ctx))
	newHandler(svc, 8*time.Second).list(httptest.NewRecorder(), req)
	if nhan == nil {
		t.Fatal("service không được gọi")
	}
	if v, _ := nhan.Value(khoaThu{}).(string); v != "cua-request" {
		t.Errorf("context của service không mang giá trị của request (%q): không sinh từ r.Context()", v)
	}
	if !errors.Is(loiLucGoi, context.Canceled) {
		t.Errorf("context của service lúc gọi: Err() = %v, muốn context.Canceled (request đã huỷ)", loiLucGoi)
	}
	if _, co := nhan.Deadline(); !co {
		t.Error("context của service không có hạn")
	}
}
