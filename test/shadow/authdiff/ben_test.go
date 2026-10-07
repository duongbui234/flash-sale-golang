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
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/test/testredis"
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
// request kế; «matkhau», «matkhau-dai» trong thân thay bằng mật khẩu của lượt
// (dạng dài đệm "x" tới 100 ký tự); header nhiều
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
		Than: []byte(`{"password":"` + DauMatKhau + `","p2":"` + DauMatKhauDai + `"}`)}
	for range 2 {
		ph, err := b.Gui(ctx, y)
		if err != nil || ph.Status != http.StatusTeapot || string(ph.Than) != `{"ok":1}` {
			t.Fatalf("Gui = %+v, %v", ph, err)
		}
	}
	gui := `POST /api/v1/auth/login | a+b | {"password":"Pbimat1","p2":"Pbimat1` + strings.Repeat("x", 93) + `"}`
	if got := a.layNhan(); !slices.Equal(got, []string{gui, gui}) {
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

// BenGo: request có path thuộc RouteNest (login) đi app Nest, còn lại đi
// router Go; hàng đợi ghi nhớ tới đúng backend nhận request; đồng hồ đặt cho
// cả hai; Vet gộp vết của router và của app. Xoa (Redis DB 15 và database
// test thật) ở TestBenGo_Xoa_DatLaiNhuAppOffline.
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
	g := &BenGo{URL: router.URL, RouteNest: []string{pathLogin}, Nest: &BenNest{URL: app, URLDieuKhien: dk}, MatKhau: "Pbimat1",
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
	if cho != 0 {
		t.Errorf("Gui đã chờ audit %d lần", cho)
	}
}

// BenGo với RouteNest rỗng và Nest nil (lát 2b, hồi quy 2a): MỌI route —
// login, register, refresh — đi router Go; đồng hồ, hàng đợi, vết chỉ của
// router; path thuộc RouteNest mà Nest nil là lỗi, không panic.
func TestBenGo_RouteNestRong_MoiRouteDiGo(t *testing.T) {
	ctx := context.Background()
	var goNhan []string
	router := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		goNhan = append(goNhan, r.Method+" "+r.URL.Path+" | "+string(b))
		w.WriteHeader(http.StatusCreated)
	}))
	t.Cleanup(router.Close)
	var now []int64
	var hang [][2][]string
	g := &BenGo{URL: router.URL, MatKhau: "Pbimat1",
		DatNow:  func(ms int64) { now = append(now, ms) },
		DatHang: func(u, h []string) { hang = append(hang, [2][]string{u, h}) },
		HangLoi: func() []string { return nil },
		LayVet:  func() [][]string { return [][]string{{"GET", "go"}} },
	}
	g.DatDongHo(7)
	for _, p := range []string{pathLogin, pathRegister, pathRefresh} {
		g.DatHangDoi([]string{"u"}, []string{"h"})
		if ph, err := g.Gui(ctx, YeuCau{Method: http.MethodPost, Path: p, Than: []byte(`{"password":"` + DauMatKhau + `"}`)}); err != nil ||
			ph.Status != http.StatusCreated {
			t.Fatalf("Gui %s = %+v, %v", p, ph, err)
		}
	}
	if !slices.Equal(goNhan, []string{`POST /api/v1/auth/login | {"password":"Pbimat1"}`,
		`POST /api/v1/auth/register | {"password":"Pbimat1"}`, `POST /api/v1/auth/refresh | {"password":"Pbimat1"}`}) {
		t.Errorf("router nhận %q", goNhan)
	}
	if !slices.Equal(now, []int64{7}) || len(hang) != 3 {
		t.Errorf("router: đồng hồ %v, hàng đợi %q", now, hang)
	}
	if v := g.Vet(); len(v) != 1 || v[0][1] != "go" {
		t.Errorf("Vet = %q", v)
	}
	g.RouteNest = []string{pathLogin}
	if _, err := g.Gui(ctx, YeuCau{Method: http.MethodPost, Path: pathLogin}); err == nil ||
		!strings.Contains(err.Error(), "Nest nil") {
		t.Errorf("RouteNest khai mà Nest nil: lỗi %v", err)
	}
}

// Bước dựng RedisLenh chỉ gửi lệnh thuộc LenhRedisDuoc (cùng danh sách với
// golden.LenhRedisDuoc, so tên phân biệt hoa thường): lệnh ngoài danh sách —
// kể cả dạng tưởng vô hại (SELECT 15, SWAPDB 15 15, CONFIG GET, GET) — là lỗi
// trả về TRƯỚC khi bất cứ gì tới Redis (hướng dẫn chung "An toàn hạ tầng
// thật", sự cố SWAPDB 15 0 ngày 2026-10-07). Client trỏ địa chỉ chết
// 127.0.0.1:9, vết ghi cả lệnh lỗi kết nối: thiếu chốt thì lệnh chỉ gặp lỗi
// kết nối (không chạm Redis thật) và vết thấy lệnh. Không cần hạ tầng.
func TestThaoTac_RedisLenhNgoaiDanhSach_LoiTruocKhiGui(t *testing.T) {
	ctx, huy := context.WithTimeout(context.Background(), 30*time.Second)
	defer huy()
	rdb := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:9", DB: 15, MaxRetries: -1, DialTimeout: time.Second,
		DialerRetries: 1, DialerRetryTimeout: time.Millisecond})
	t.Cleanup(func() { _ = rdb.Close() })
	vet := testredis.GhiVet(rdb)
	for _, lenh := range [][]string{
		{"SWAPDB", "15", "0"}, {"SWAPDB", "15", "15"}, {"SELECT", "15"}, {"SELECT", "0"}, {"MOVE", "k", "0"},
		{"COPY", "a", "b", "DB", "0"}, {"FLUSHDB"}, {"FLUSHALL"}, {"CONFIG", "GET", "*"}, {"CONFIG", "SET", "save", ""},
		{"DEBUG", "SLEEP", "0"}, {"SHUTDOWN"}, {"REPLICAOF", "NO", "ONE"}, {"MIGRATE", "h", "6379", "k", "0", "1"},
		{"EVAL", "return 1", "0"}, {"EVALSHA", "x", "0"}, {"SCRIPT", "FLUSH"}, {"CLIENT", "KILL", "TYPE", "normal"},
		{"GET", "k"}, {"set", "k", "v"}, {"Set", "k", "v"}, {" SET", "k", "v"}, {"SET ", "k", "v"}, {""},
	} {
		err := thaoTac(ctx, rdb, nil, Buoc{RedisLenh: lenh})
		if err == nil || !strings.Contains(err.Error(), "không thuộc LenhRedisDuoc") {
			t.Errorf("thaoTac(RedisLenh %q) = %v; muốn lỗi chốt danh sách", lenh, err)
		}
		if err := kiemLenhRedis(lenh); err == nil {
			t.Errorf("kiemLenhRedis(%q) = nil", lenh)
		}
	}
	if v := vet.Lay(); len(v) != 0 {
		t.Fatalf("lệnh ngoài danh sách đã tới client Redis: %q", v)
	}
	// Đối chứng: mọi lệnh của danh sách qua chốt, tới client (địa chỉ chết ⇒
	// lỗi kết nối, không phải lỗi chốt) — chốt không chặn nhầm.
	for _, ten := range LenhRedisDuoc {
		lenh := []string{ten, "k", "1"}
		if err := kiemLenhRedis(lenh); err != nil {
			t.Errorf("kiemLenhRedis(%q) = %v", lenh, err)
		}
		if err := thaoTac(ctx, rdb, nil, Buoc{RedisLenh: lenh}); err == nil || strings.Contains(err.Error(), "không thuộc") {
			t.Errorf("thaoTac(RedisLenh %q) ở địa chỉ chết = %v; muốn lỗi kết nối", lenh, err)
		}
	}
	if v := vet.Lay(); len(v) != len(LenhRedisDuoc) {
		t.Errorf("vết lệnh trong danh sách: %q", v)
	}
	if err := kiemLenhRedis(nil); err == nil {
		t.Error("kiemLenhRedis(nil) = nil")
	}
}

// kiemDBThu chạy TRƯỚC mọi thao tác ghi trên database của bên — thaoTac
// (XoaUser, SuaUser, IDUserMoi), datLaiDB, DatMatKhauSeed (hợp đồng 2b §0
// "Postgres"). docTenDB thay bằng bản giả trả tên database dev "flashsale";
// pool trỏ địa chỉ chết 127.0.0.1:9 (pgxpool nối lười): thiếu lời gọi
// kiemDBThu thì thao tác chỉ gặp lỗi kết nối — không chạm Postgres thật — và
// test đỏ vì lỗi không phải lỗi chốt. Đối chứng: tên database test ⇒ qua chốt,
// tới pool (lỗi kết nối). Không cần hạ tầng.
func TestKiemDBThu_TruocMoiThaoTacGhi(t *testing.T) {
	ctx, huy := context.WithTimeout(context.Background(), 30*time.Second)
	defer huy()
	pool, err := pgxpool.New(ctx, "postgres://khong-co@127.0.0.1:9/flashsale?connect_timeout=1&pool_max_conns=1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var tenGia string
	soLanDoc := 0
	cu := docTenDB
	docTenDB = func(context.Context, *pgxpool.Pool) (string, error) {
		soLanDoc++
		return tenGia, nil
	}
	t.Cleanup(func() { docTenDB = cu })
	const id = "5b2c0000-0000-7000-8000-000000000001"
	khong := 0
	for _, c := range []struct {
		ten string
		f   func() error
	}{
		{"thaoTac XoaUser", func() error { return thaoTac(ctx, nil, pool, Buoc{Ten: "x", XoaUser: id}) }},
		{"thaoTac SuaUser", func() error {
			return thaoTac(ctx, nil, pool, Buoc{Ten: "x", SuaUser: &SuaUser{ID: id, Status: &khong}})
		}},
		{"thaoTac IDUserMoi", func() error { return thaoTac(ctx, nil, pool, Buoc{Ten: "x", IDUserMoi: id}) }},
		{"datLaiDB", func() error { return datLaiDB(ctx, pool, "Thu12345678", 4) }},
		{"DatMatKhauSeed", func() error { return DatMatKhauSeed(ctx, pool, "Thu12345678", 4) }},
	} {
		tenGia, soLanDoc = "flashsale", 0
		if err := c.f(); err == nil || !strings.Contains(err.Error(), "không phải database test") || soLanDoc == 0 {
			t.Errorf("%s trên database %q = %v (đọc tên %d lần); muốn lỗi chốt trước khi gửi", c.ten, tenGia, err, soLanDoc)
		}
		tenGia = "schema_selftest_0123456789ab"
		if err := c.f(); err == nil || strings.Contains(err.Error(), "không phải database test") {
			t.Errorf("%s trên database test = %v; muốn qua chốt rồi lỗi kết nối", c.ten, err)
		}
	}
}

// LenhRedisDuoc: đúng tám lệnh ghi đơn giản trên một key, chữ hoa — cùng
// danh sách với LENH_REDIS_DUOC của scripts/capture-golden.sh và
// p-auth-offline.mjs (golden.LenhRedisDuoc trỏ vào biến này; golden khoá văn
// bản hai script).
func TestLenhRedisDuoc_TamLenhGhiMotKey(t *testing.T) {
	if !slices.Equal(LenhRedisDuoc, []string{"SET", "HSET", "ZADD", "SADD", "INCR", "EXPIRE", "PEXPIRE", "DEL"}) {
		t.Errorf("LenhRedisDuoc = %q", LenhRedisDuoc)
	}
}

// redisInfoGia: Redis giả không mạng (hook go-redis, địa chỉ chết
// 127.0.0.1:9): CLIENT INFO trả info, FLUSHDB trả OK; ghi mọi lệnh nhận.
type redisInfoGia struct {
	info string
	mu   sync.Mutex
	nhan []string
}

func (g *redisInfoGia) DialHook(next goredis.DialHook) goredis.DialHook { return next }

func (g *redisInfoGia) ProcessHook(goredis.ProcessHook) goredis.ProcessHook {
	return func(_ context.Context, cmd goredis.Cmder) error {
		g.mu.Lock()
		g.nhan = append(g.nhan, strings.ToUpper(cmd.Name()))
		g.mu.Unlock()
		switch c := cmd.(type) {
		case *goredis.Cmd:
			c.SetVal(g.info)
		case *goredis.StatusCmd:
			c.SetVal("OK")
		}
		return nil
	}
}

func (g *redisInfoGia) ProcessPipelineHook(goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return func(context.Context, []goredis.Cmder) error { return nil }
}

// flushDB15 (BenGo.Xoa) chỉ FLUSHDB khi CLIENT INFO có đúng trường db=15;
// kết nối ở DB khác (db=0, db=150, thiếu trường) ⇒ lỗi, không FLUSHDB. Redis
// giả không mạng — chốt DB sai không bao giờ thử trên Redis thật.
func TestFlushDB15_ChiKhiClientInfoDB15(t *testing.T) {
	for _, ca := range []struct {
		info string
		muon []string
	}{
		{"id=7 addr=127.0.0.1:5 db=15 cmd=client|info", []string{"CLIENT", "FLUSHDB"}},
		{"id=7 addr=127.0.0.1:5 db=0 cmd=client|info", []string{"CLIENT"}},
		{"id=7 addr=127.0.0.1:5 db=150 cmd=client|info", []string{"CLIENT"}},
		{"id=7 name=db=15x db=1", []string{"CLIENT"}},
		{"", []string{"CLIENT"}},
	} {
		g := &redisInfoGia{info: ca.info}
		rdb := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:9", MaxRetries: -1, DialerRetries: 1})
		rdb.AddHook(g)
		err := flushDB15(context.Background(), rdb)
		_ = rdb.Close()
		if laDB15 := len(ca.muon) == 2; laDB15 != (err == nil) || !slices.Equal(g.nhan, ca.muon) {
			t.Errorf("CLIENT INFO %q: lỗi %v, lệnh %q; muốn %q", ca.info, err, g.nhan, ca.muon)
		}
	}
}
