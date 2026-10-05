package authdiff

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
)

// appGia: app Nest giả (ghi request nhận) và cổng điều khiển giả (ghi lời gọi,
// GET /vet trả một lệnh và trạng thái hàng đợi cho trước).
type appGia struct {
	mu     sync.Mutex
	nhan   []string // "METHOD path | header | thân"
	dk     []string // "METHOD đường | thân"
	conLai hangConLai
}

func moAppGia(t *testing.T) (*appGia, string, string) {
	t.Helper()
	a := &appGia{}
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		a.mu.Lock()
		a.nhan = append(a.nhan, r.Method+" "+r.URL.Path+" | "+strings.Join(r.Header.Values("X-Xsrf-Token"), "+")+" | "+string(b))
		a.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTeapot)
		_, _ = w.Write([]byte(`{"ok":1}`))
	}))
	dk := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		a.mu.Lock()
		defer a.mu.Unlock()
		a.dk = append(a.dk, r.Method+" "+r.URL.Path+" | "+string(b))
		if r.URL.Path == "/__dieu-khien/vet" {
			_ = json.NewEncoder(w).Encode(map[string]any{"vet": [][]string{{"GET", "k"}}, "hangDoi": a.conLai})
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(app.Close)
	t.Cleanup(dk.Close)
	return a, app.URL, dk.URL
}

func (a *appGia) layNhan() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.nhan)
}

func (a *appGia) layDK() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.dk)
}

// BenNest: đồng hồ và hàng đợi ghi nhớ được đưa tới app MỘT lần, ngay trước
// request kế; «matkhau» trong thân thay bằng mật khẩu của lượt; header nhiều
// giá trị đi thành nhiều dòng; sau mỗi request lấy vết; Vet trả rồi xoá;
// hàng đợi dùng thiếu/thừa và lỗi của app thành loiHang; Xoa gọi /xoa.
func TestBenNest_DieuKhienVaGui(t *testing.T) {
	ctx := context.Background()
	a, app, dk := moAppGia(t)
	a.conLai = hangConLai{UUID: []string{"u-con"}, Loi: []string{"randomBytes(32) gọi khi hàng đợi hex32 đã hết"}}
	b := &BenNest{URL: app, URLDieuKhien: dk, MatKhau: "Pbimat1"}
	b.DatDongHo(1791180000123)
	b.DatHangDoi([]string{"u-1"}, nil)
	y := YeuCau{Method: http.MethodPost, Path: pathLogin, Header: hdr("X-XSRF-TOKEN", "a", "X-XSRF-TOKEN", "b"),
		Than: []byte(`{"password":"` + DauMatKhau + `"}`)}
	for range 2 {
		ph, err := b.Gui(ctx, y)
		if err != nil || ph.Status != http.StatusTeapot || string(ph.Than) != `{"ok":1}` {
			t.Fatalf("Gui = %+v, %v", ph, err)
		}
	}
	if got := a.layNhan(); !slices.Equal(got, []string{
		`POST /api/v1/auth/login | a+b | {"password":"Pbimat1"}`, `POST /api/v1/auth/login | a+b | {"password":"Pbimat1"}`}) {
		t.Errorf("app nhận %q", got)
	}
	if got := a.layDK(); !slices.Equal(got, []string{
		`POST /__dieu-khien/dong-ho | {"ms":1791180000123}`, `POST /__dieu-khien/hang-doi | {"hex32":[],"uuid":["u-1"]}`,
		"GET /__dieu-khien/vet | ", "GET /__dieu-khien/vet | "}) {
		t.Errorf("điều khiển nhận %q", got)
	}
	if v := b.Vet(); len(v) != 2 || b.Vet() != nil {
		t.Errorf("Vet = %q, lần hai phải rỗng", v)
	}
	if got := b.loiHang(); !slices.Equal(got, []string{a.conLai.Loi[0], a.conLai.Loi[0], "thừa 1 uuid"}) {
		t.Errorf("loiHang = %q", got)
	}
	if err := b.Xoa(ctx); err != nil || b.loiHang() != nil {
		t.Fatalf("Xoa = %v, loiHang sau Xoa %q", err, b.loiHang())
	}
	if got := a.layDK(); got[len(got)-1] != "POST /__dieu-khien/xoa | " {
		t.Errorf("Xoa không gọi /xoa: %q", got)
	}
}

// BenGo: request của RouteChuaCat2a (login) đi app Nest, còn lại đi router Go;
// hàng đợi ghi nhớ tới đúng backend nhận request; đồng hồ đặt cho cả hai; Vet
// gộp vết của router và của app; Xoa chờ audit, gọi /xoa của app, xoá vết và
// hàng đợi của router.
func TestBenGo_DinhTuyen(t *testing.T) {
	ctx := context.Background()
	a, app, dk := moAppGia(t)
	var goNhan []string
	router := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		goNhan = append(goNhan, r.Method+" "+r.URL.Path)
		w.WriteHeader(http.StatusCreated)
	}))
	t.Cleanup(router.Close)
	var now []int64
	var hang [][2][]string
	cho := 0
	g := &BenGo{URL: router.URL, Nest: &BenNest{URL: app, URLDieuKhien: dk}, MatKhau: "Pbimat1",
		DatNow:   func(ms int64) { now = append(now, ms) },
		DatHang:  func(u, h []string) { hang = append(hang, [2][]string{u, h}) },
		HangLoi:  func() []string { return nil },
		LayVet:   func() [][]string { return [][]string{{"GET", "go"}} },
		ChoAudit: func(context.Context) error { cho++; return nil },
	}
	g.DatDongHo(5)
	g.DatHangDoi([]string{"u-1"}, []string{"h-1"})
	if _, err := g.Gui(ctx, YeuCau{Method: http.MethodPost, Path: pathLogin}); err != nil {
		t.Fatal(err)
	}
	g.DatHangDoi(nil, []string{"h-2"})
	if ph, err := g.Gui(ctx, YeuCau{Method: http.MethodPost, Path: pathRefresh}); err != nil || ph.Status != http.StatusCreated {
		t.Fatalf("Gui refresh = %+v, %v", ph, err)
	}
	if !slices.Equal(now, []int64{5}) || len(hang) != 1 || !slices.Equal(hang[0][1], []string{"h-2"}) {
		t.Errorf("router: đồng hồ %v, hàng đợi %q", now, hang)
	}
	if !slices.Equal(goNhan, []string{"POST /api/v1/auth/refresh"}) || len(a.layNhan()) != 1 ||
		!strings.HasPrefix(a.layNhan()[0], "POST /api/v1/auth/login") {
		t.Errorf("router nhận %q, app nhận %q", goNhan, a.layNhan())
	}
	if got := a.layDK(); !slices.Contains(got, `POST /__dieu-khien/hang-doi | {"hex32":["h-1"],"uuid":["u-1"]}`) ||
		!slices.Contains(got, `POST /__dieu-khien/dong-ho | {"ms":5}`) {
		t.Errorf("app điều khiển nhận %q", got)
	}
	if v := g.Vet(); len(v) != 2 || v[0][1] != "go" || v[1][1] != "k" {
		t.Errorf("Vet = %q", v)
	}
	hang = nil
	if err := g.Xoa(ctx); err != nil || cho != 1 || len(hang) != 1 || hang[0][0] != nil || hang[0][1] != nil {
		t.Errorf("Xoa = %v, chờ audit %d, hàng đợi router %q", err, cho, hang)
	}
}
