package cart

// Route thật qua Mount với guard thật (Redis DB15), quyền giả cho qua; service
// giả ghi lại lời gọi. Skip khi -short.

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

const (
	secretThu = "cart-handler-test-secret-0123456789"
	sidThu    = "cart-handler-sid"
)

var dongHoThu = func() time.Time { return time.UnixMilli(msGoc).UTC() }

type quyenHet struct{}

func (quyenHet) CoQuyen(context.Context, string, authz.Permission) (bool, error) { return true, nil }

// moGuard: guard thật và một phiên USER cho uid.
func moGuard(t *testing.T, uid uuid.UUID) (guard.Set, string) {
	t.Helper()
	rdb := testredis.DB15(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := testauth.SeedSession(context.Background(), rdb, sidThu, uid.String(), "USER", dongHoThu(), time.Minute); err != nil {
		t.Fatal(err)
	}
	tok, err := testauth.MintAccess(secretThu, uid.String(), "USER", sidThu, dongHoThu(), 300*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return guard.Set{
		Verifier: authn.NewVerifier(&config.Config{JWTSecret: secretThu}, rdb, dongHoThu),
		Limiter:  ratelimit.New(rdb, 1000, time.Minute, log, dongHoThu),
		Quyen:    quyenHet{},
	}, tok
}

func routerCua(m *Module) http.Handler {
	r := chi.NewRouter()
	r.Use(jsbody.Middleware(slog.New(slog.NewTextHandler(io.Discard, nil))))
	r.Route("/api/v1", m.Mount)
	return r
}

func yeuCau(ctx context.Context, t *testing.T, goc, method, path, than, tok string) *http.Request {
	t.Helper()
	var b io.Reader = http.NoBody
	if than != "" {
		b = strings.NewReader(than)
	}
	req, err := http.NewRequestWithContext(ctx, method, goc+"/api/v1"+path, b)
	if err != nil {
		t.Fatal(err)
	}
	if than != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Cookie", "XSRF-TOKEN=abc")
	req.Header.Set("X-XSRF-TOKEN", "abc")
	return req
}

type serviceGia struct {
	goi []string
}

func (g *serviceGia) ghi(s ...string) (*Gio, error) {
	g.goi = append(g.goi, strings.Join(s, " "))
	return &Gio{Status: "ACTIVE", Shops: []NhomShop{}}, nil
}
func (g *serviceGia) XemGio(context.Context, uuid.UUID) (*Gio, error) { return g.ghi("xem") }
func (g *serviceGia) KiemGio(context.Context, uuid.UUID) (*KetQuaKiem, error) {
	g.goi = append(g.goi, "kiem")
	return &KetQuaKiem{Blocking: []VanDe{}, Warnings: []VanDe{}}, nil
}
func (g *serviceGia) ThemDong(_ context.Context, _ uuid.UUID, skuID string, n int32, _ audit.Nguon) (*Gio, error) {
	return g.ghi("them", skuID, jsonCua(n))
}
func (g *serviceGia) SuaSoLuong(_ context.Context, _ uuid.UUID, id string, n int32, v float64, _ audit.Nguon) (*Gio, error) {
	return g.ghi("sua", id, jsonCua(n), jsonCua(v))
}
func (g *serviceGia) ChonDong(_ context.Context, _ uuid.UUID, id string, chon bool, v float64) (*Gio, error) {
	return g.ghi("chon", id, jsonCua(chon), jsonCua(v))
}
func (g *serviceGia) XoaDong(_ context.Context, _ uuid.UUID, id string, _ audit.Nguon) (*Gio, error) {
	return g.ghi("xoa", id)
}
func (g *serviceGia) XoaHet(context.Context, uuid.UUID, audit.Nguon) (*Gio, error) {
	return g.ghi("xoahet")
}

func jsonCua(v any) string { b, _ := json.Marshal(v); return string(b) }

type thanTraVe struct {
	Msg  string `json:"msg"`
	Code string `json:"code"`
}

func goiGia(t *testing.T, method, path, than string) (int, thanTraVe, []string) {
	t.Helper()
	g, tok := moGuard(t, uuid.MustParse("5b2c0000-0000-7000-8000-000000049941"))
	m := New(Deps{Guards: g, Audit: audit.New(nil, dongHoThu, nil), Now: dongHoThu})
	svc := &serviceGia{}
	m.h.svc = svc
	rec := httptest.NewRecorder()
	routerCua(m).ServeHTTP(rec, yeuCau(context.Background(), t, "", method, path, than, tok))
	var tv thanTraVe
	if err := json.Unmarshal(rec.Body.Bytes(), &tv); err != nil {
		t.Fatalf("thân %q: %v", rec.Body.String(), err)
	}
	return rec.Code, tv, svc.goi
}

const idThu = "01a00000-0000-7000-8000-0000000000d1"

func TestHandler_MsgVaStatus(t *testing.T) {
	for _, c := range []struct {
		method, path, than string
		status             int
		msg, goi           string
	}{
		{"GET", "/cart", "", 200, "Lấy giỏ hàng thành công", "xem"},
		{"GET", "/cart/validation", "", 200, "Validate giỏ hàng thành công", "kiem"},
		{"POST", "/cart/items", `{"skuId":"` + idThu + `","quantity":2}`, 201, "Thêm vào giỏ hàng thành công",
			"them " + idThu + " 2"},
		{"PATCH", "/cart/items/" + idThu, `{"quantity":3,"expectedVersion":4}`, 200, "Cập nhật giỏ hàng thành công",
			"sua " + idThu + " 3 4"},
		{"PATCH", "/cart/items/" + idThu + "/select", `{"isSelected":false,"expectedVersion":5}`, 200,
			"Cập nhật lựa chọn thành công", "chon " + idThu + " false 5"},
		{"DELETE", "/cart/items/" + idThu, "", 200, "Xóa sản phẩm khỏi giỏ thành công", "xoa " + idThu},
		{"DELETE", "/cart", "", 200, "Đã xóa toàn bộ giỏ hàng", "xoahet"},
	} {
		t.Run(c.method+" "+c.path, func(t *testing.T) {
			status, tv, goi := goiGia(t, c.method, c.path, c.than)
			if status != c.status || tv.Msg != c.msg {
				t.Errorf("= %d %q, muốn %d %q", status, tv.Msg, c.status, c.msg)
			}
			if len(goi) != 1 || goi[0] != c.goi {
				t.Errorf("lời gọi service = %q, muốn %q", goi, c.goi)
			}
		})
	}
}

// Thứ tự pipe như voucher (KS1c C3): lỗi DTO thắng lỗi ParseUUIDPipe.
func TestSua_DTOTruocPathSau(t *testing.T) {
	for _, c := range []struct{ method, path, than, msg string }{
		{"PATCH", "/cart/items/rac", `{}`, "quantity tối đa là 99"},
		{"PATCH", "/cart/items/rac", `{"quantity":1,"expectedVersion":0}`, jsquery.MsgPathUUID},
		{"PATCH", "/cart/items/rac/select", `{}`, "isSelected phải là boolean"},
		{"PATCH", "/cart/items/rac/select", `{"isSelected":true,"expectedVersion":0}`, jsquery.MsgPathUUID},
		{"DELETE", "/cart/items/rac", "", jsquery.MsgPathUUID},
	} {
		status, tv, goi := goiGia(t, c.method, c.path, c.than)
		if status != 400 || tv.Msg != c.msg || len(goi) != 0 {
			t.Errorf("%s %s %s = %d %q %q, muốn 400 %q", c.method, c.path, c.than, status, tv.Msg, goi, c.msg)
		}
	}
}

func TestThem_GiuNguyenVanSkuID(t *testing.T) {
	hoa := strings.ToUpper(idThu)
	_, _, goi := goiGia(t, "POST", "/cart/items", `{"skuId":"`+hoa+`","quantity":1}`)
	if len(goi) != 1 || goi[0] != "them "+hoa+" 1" {
		t.Errorf("lời gọi = %q", goi)
	}
}

// Client ngắt giữa lúc đang ghi: như Nest, transaction chạy tới cùng và audit
// vẫn ghi.
func TestThemDong_ClientNgat_VanGhi(t *testing.T) {
	k, ctx := moKho(t), context.Background()
	uid := k.nguoi()
	g, tok := moGuard(t, uid)
	gio := k.gio(&uid, "ACTIVE")
	s := k.sku(nil)
	d := k.dong(gio, s, 1, true, "88000")

	m := New(Deps{DB: k.pool, Guards: g, Audit: k.s.au, Now: k.s.now, Env: "development"})
	xongHandler := make(chan struct{})
	h := routerCua(m)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(xongHandler)
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)

	tx, err := k.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT 1 FROM trading.cart_items WHERE id = $1 FOR UPDATE`, d); err != nil {
		t.Fatal(err)
	}

	ctxKhach, ngat := context.WithCancel(ctx)
	khach := make(chan error, 1)
	go func() {
		res, err := http.DefaultClient.Do(yeuCau(ctxKhach, t, srv.URL, "POST", "/cart/items",
			`{"skuId":"`+s.id.String()+`","quantity":2}`, tok))
		if err == nil {
			res.Body.Close()
		}
		khach <- err
	}()
	k.choBiChan(khach)
	ngat()
	if err := <-khach; err == nil {
		t.Fatal("client không bị ngắt")
	}
	time.Sleep(200 * time.Millisecond) // server thấy kết nối đóng
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case <-xongHandler:
	case <-time.After(10 * time.Second):
		t.Fatal("handler không kết thúc")
	}
	if err := k.s.au.Cho(ctx); err != nil {
		t.Fatal(err)
	}
	if n, v := k.soLuong(d); n != 3 || v != 1 {
		t.Errorf("dòng = %d/%d, muốn 3/1", n, v)
	}
	if n := k.dem(`SELECT count(*) FROM platform.audit_logs WHERE action = 'cart.item.added'`); n != 1 {
		t.Errorf("audit = %d dòng, muốn 1", n)
	}
}
