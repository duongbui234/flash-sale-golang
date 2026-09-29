package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// matKhauThu: mật khẩu CHỈ của NestJS giả trong test này — không phải mật khẩu
// seed thật (mật khẩu thật chỉ đến từ env, xem matKhauTuEnv).
const matKhauThu = "mat-khau-thu-1"

// phienGia: một phiên (sid) phía NestJS giả.
type phienGia struct {
	email, sub, sid       string
	access, refresh, xsrf string
	exp                   time.Time
	song                  bool
}

// yeuCauGia: một request KHÔNG thuộc /auth mà NestJS giả nhận được.
type yeuCauGia struct {
	method, uri, xff string
	authorization    string // "", "hop-le", "hop-le-thua", "sai"
}

// nestGia đóng vai NestJS sau shadowproxy cho ba route auth, theo đúng hợp
// đồng đã probe (KS1b mảng "Đăng nhập, seed, golden cho route JWT" §1.2, §1.4;
// auth.controller.ts, csrf.guard.ts của NestJS):
//   - POST /api/v1/auth/login: 201, body {success, data:{accessToken,
//     permissions}, msg}, Set-Cookie refreshToken (Path=/api/v1/auth/refresh,
//     HttpOnly, SameSite=Lax) và XSRF-TOKEN (Path=/, SameSite=Strict); sai mật
//     khẩu ⇒ 401.
//   - POST /api/v1/auth/refresh: chỉ đọc cookie refreshToken; xoay vòng; dùng
//     lại cookie cũ ⇒ thu hồi cả phiên + 401 (refresh_token_reuse_detected).
//   - POST /api/v1/auth/logout: Bearer hợp lệ + cookie XSRF-TOKEN bằng header
//     X-XSRF-TOKEN, khác rỗng (403 nếu thiếu); 201.
//   - Mọi path khác: route JWT giả — thiếu hoặc sai token ⇒ 401, token lấy
//     theo split(' ')[1] như jwt-auth.guard.ts ⇒ "Bearer <tok> thua" vẫn 200.
type nestGia struct {
	mu sync.Mutex

	ttl              time.Duration   // TTL access token cấp ra
	tuChoiLogin      map[string]bool // email ⇒ login trả 401
	tuChoiLogout     map[string]bool // email ⇒ logout trả 503, phiên VẪN sống
	thuHoiKhiRefresh int             // số lần refresh kế tiếp trả 401 "phiên đã bị thu hồi"
	loiRefresh       int             // số lần refresh kế tiếp trả 503 (lỗi KHÁC 401)
	boCookieXSRF     bool            // login/refresh 201 nhưng KHÔNG gửi cookie XSRF-TOKEN
	accessKhongJWT   bool            // login 201 nhưng accessToken không phải JWT (payload lạ)
	khiNhan          func(soYeuCau int)

	dem             int
	phien           map[string]*phienGia // theo sid
	refreshCu       map[string]string    // cookie refresh đã xoay ⇒ sid
	emailTheoXFF    map[string]string
	loginTheoIP     map[string]int
	loginTheoEmail  map[string]int
	thuTuLogin      []string
	soRefresh       int
	dangRefresh     map[string]int // theo email: số refresh đang chạy
	refreshChong    int            // số lần thấy >1 refresh cùng tài khoản chạy đồng thời
	refreshCoAuth   int            // refresh mà lại mang Authorization
	thuHoiDoDungLai int
	soLogout        int
	tokenSaiNguoi   int
	yeuCau          []yeuCauGia
	biMat           []string // mọi token/cookie đã cấp — test kiểm không lọt ra out/err
}

func taoNestGia(ttl time.Duration) *nestGia {
	return &nestGia{
		ttl:            ttl,
		tuChoiLogin:    map[string]bool{},
		tuChoiLogout:   map[string]bool{},
		phien:          map[string]*phienGia{},
		refreshCu:      map[string]string{},
		emailTheoXFF:   map[string]string{},
		loginTheoIP:    map[string]int{},
		loginTheoEmail: map[string]int{},
		dangRefresh:    map[string]int{},
		biMat:          []string{matKhauThu},
	}
}

// moNestGia dựng NestJS giả và server httptest của nó (đóng khi test xong).
func moNestGia(t *testing.T, ttl time.Duration) (*nestGia, *httptest.Server) {
	t.Helper()
	n := taoNestGia(ttl)
	srv := httptest.NewServer(n)
	t.Cleanup(srv.Close)
	return n, srv
}

func (n *nestGia) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/api/v1/auth/login":
		n.login(w, r)
	case r.Method == http.MethodPost && r.URL.Path == "/api/v1/auth/refresh":
		n.refresh(w, r)
	case r.Method == http.MethodPost && r.URL.Path == "/api/v1/auth/logout":
		n.logout(w, r)
	default:
		n.routeJWT(w, r)
	}
}

func vietEnvelope(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

func vietLoi(w http.ResponseWriter, status int, msg string) {
	vietEnvelope(w, status, fmt.Sprintf(`{"success":false,"data":null,"msg":%q}`, msg))
}

// jwtGia dựng JWT đúng dạng NestJS cấp: header {"alg":"HS256","typ":"JWT"},
// payload theo thứ tự sub, role, sid, tokenType, iat, exp. Chữ ký là rác:
// trafficgen không verify.
func jwtGia(sub, sid string, iat, exp time.Time, dem int) string {
	b64 := base64.RawURLEncoding.EncodeToString
	payload := fmt.Sprintf(`{"sub":%q,"role":"USER","sid":%q,"tokenType":"access","iat":%d,"exp":%d}`,
		sub, sid, iat.Unix(), exp.Unix())
	return b64([]byte(`{"alg":"HS256","typ":"JWT"}`)) + "." + b64([]byte(payload)) + "." +
		b64([]byte(fmt.Sprintf("chu-ky-gia-%d", dem)))
}

// capToken (giữ n.mu) cấp access/refresh/XSRF mới cho phiên p và ghi response
// 201 như login/refresh của NestJS. Set-Cookie viết đúng thứ tự thuộc tính
// Express in ra (KS1b §1.2).
func (n *nestGia) capToken(w http.ResponseWriter, p *phienGia, msg string) {
	n.dem++
	now := time.Now()
	if p.refresh != "" {
		n.refreshCu[p.refresh] = p.sid
	}
	p.exp = now.Add(n.ttl)
	p.access = jwtGia(p.sub, p.sid, now, p.exp, n.dem)
	if n.accessKhongJWT {
		p.access = fmt.Sprintf("khong-phai-jwt-%s-%d", p.sid, n.dem)
	}
	p.refresh = fmt.Sprintf("refresh-gia-%s-%d", p.sid, n.dem)
	p.xsrf = fmt.Sprintf("%064x", n.dem)
	n.biMat = append(n.biMat, p.access, p.refresh, p.xsrf)

	het := now.Add(7 * 24 * time.Hour).UTC().Format(http.TimeFormat)
	w.Header().Add("Set-Cookie", "refreshToken="+p.refresh+
		"; Max-Age=604800; Path=/api/v1/auth/refresh; Expires="+het+"; HttpOnly; SameSite=Lax")
	if !n.boCookieXSRF {
		w.Header().Add("Set-Cookie", "XSRF-TOKEN="+p.xsrf+
			"; Max-Age=604800; Path=/; Expires="+het+"; SameSite=Strict")
	}
	vietEnvelope(w, http.StatusCreated, fmt.Sprintf(
		`{"success":true,"data":{"accessToken":%q,"permissions":["product:read"]},"msg":%q}`, p.access, msg))
}

func (n *nestGia) login(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		vietLoi(w, http.StatusBadRequest, "body hỏng")
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	xff := r.Header.Get("X-Forwarded-For")
	n.loginTheoIP[xff]++
	n.loginTheoEmail[body.Email]++
	n.thuTuLogin = append(n.thuTuLogin, body.Email)
	if n.tuChoiLogin[body.Email] || body.Password != matKhauThu {
		vietLoi(w, http.StatusUnauthorized, "Email hoặc mật khẩu không chính xác")
		return
	}
	n.emailTheoXFF[xff] = body.Email
	sid := fmt.Sprintf("sid-%d", len(n.phien)+1)
	p := &phienGia{email: body.Email, sub: "sub-" + body.Email, sid: sid, song: true}
	n.phien[sid] = p
	n.capToken(w, p, "Đăng nhập thành công")
}

func (n *nestGia) refresh(w http.ResponseWriter, r *http.Request) {
	n.mu.Lock()
	n.soRefresh++
	if r.Header.Get("Authorization") != "" {
		n.refreshCoAuth++
	}
	c, err := r.Cookie("refreshToken")
	if err != nil || c.Value == "" {
		n.mu.Unlock()
		vietLoi(w, http.StatusUnauthorized, "Không có refresh token")
		return
	}
	var p *phienGia
	for _, q := range n.phien {
		if q.song && q.refresh == c.Value {
			p = q
		}
	}
	if p == nil {
		// Cookie cũ của một phiên còn sống ⇒ NestJS thu hồi cả phiên.
		if sid, ok := n.refreshCu[c.Value]; ok && n.phien[sid].song {
			n.phien[sid].song = false
			n.thuHoiDoDungLai++
		}
		n.mu.Unlock()
		vietLoi(w, http.StatusUnauthorized, "Refresh token không hợp lệ")
		return
	}
	if n.thuHoiKhiRefresh > 0 {
		n.thuHoiKhiRefresh--
		p.song = false
		n.mu.Unlock()
		vietLoi(w, http.StatusUnauthorized, "Phiên đăng nhập đã bị thu hồi")
		return
	}
	if n.loiRefresh > 0 {
		// Lỗi KHÁC 401 (5xx, 429, timeout): phiên VẪN còn sống bên NestJS.
		n.loiRefresh--
		n.mu.Unlock()
		vietLoi(w, http.StatusServiceUnavailable, "Service Unavailable")
		return
	}
	n.dangRefresh[p.email]++
	if n.dangRefresh[p.email] > 1 {
		n.refreshChong++
	}
	n.mu.Unlock()

	time.Sleep(5 * time.Millisecond) // nới cửa sổ đua: refresh song song sẽ lộ ra

	n.mu.Lock()
	defer n.mu.Unlock()
	n.dangRefresh[p.email]--
	n.capToken(w, p, "Làm mới token thành công")
}

// phienTheoBearer (giữ n.mu) lấy token theo split(' ')[1] như NestJS và trả
// phiên còn sống, chưa hết hạn; thua=true khi header có hơn hai phần.
func (n *nestGia) phienTheoBearer(r *http.Request) (p *phienGia, thua bool) {
	parts := strings.Split(r.Header.Get("Authorization"), " ")
	if len(parts) < 2 || parts[0] != "Bearer" {
		return nil, false
	}
	for _, q := range n.phien {
		if q.song && q.access == parts[1] && time.Now().Before(q.exp) {
			return q, len(parts) > 2
		}
	}
	return nil, false
}

func (n *nestGia) logout(w http.ResponseWriter, r *http.Request) {
	n.mu.Lock()
	defer n.mu.Unlock()
	p, _ := n.phienTheoBearer(r)
	if p == nil {
		vietLoi(w, http.StatusUnauthorized, "Token không hợp lệ")
		return
	}
	c, err := r.Cookie("XSRF-TOKEN")
	if h := r.Header.Get("X-XSRF-TOKEN"); err != nil || c.Value == "" || c.Value != h {
		vietLoi(w, http.StatusForbidden, "CSRF token invalid or missing")
		return
	}
	if n.tuChoiLogout[p.email] {
		vietLoi(w, http.StatusServiceUnavailable, "Service Unavailable")
		return
	}
	p.song = false
	n.soLogout++
	vietEnvelope(w, http.StatusCreated, `{"success":true,"data":null,"msg":"Đăng xuất thành công"}`)
}

// ghiYeuCau ghi một request không thuộc /auth vào n.yeuCau (phân loại
// Authorization như jwt-auth.guard.ts), gọi khiNhan, rồi trả phiên hợp lệ của
// token; nil nếu thiếu hoặc sai token. Route JWT giả nào cũng đi qua đây.
func (n *nestGia) ghiYeuCau(r *http.Request) *phienGia {
	n.mu.Lock()
	yc := yeuCauGia{method: r.Method, uri: r.RequestURI, xff: r.Header.Get("X-Forwarded-For")}
	p, thua := n.phienTheoBearer(r)
	switch {
	case p != nil && thua:
		yc.authorization = "hop-le-thua"
	case p != nil:
		yc.authorization = "hop-le"
	case r.Header.Get("Authorization") != "":
		yc.authorization = "sai"
	}
	if p != nil && n.emailTheoXFF[yc.xff] != p.email {
		n.tokenSaiNguoi++
	}
	n.yeuCau = append(n.yeuCau, yc)
	soYeuCau, khiNhan := len(n.yeuCau), n.khiNhan
	n.mu.Unlock()

	if khiNhan != nil {
		khiNhan(soYeuCau)
	}
	return p
}

func (n *nestGia) routeJWT(w http.ResponseWriter, r *http.Request) {
	if n.ghiYeuCau(r) == nil {
		vietLoi(w, http.StatusUnauthorized, "Token không tồn tại")
		return
	}
	vietEnvelope(w, http.StatusOK, `{"success":true,"data":{},"msg":"ok"}`)
}

// khoaDeKiem giữ n.mu tới hết test: request bị ngắt giữa chừng có thể còn
// handler đang chạy phía server, nên mọi phép đọc trạng thái sau Run đều phải
// giữ khoá.
func (n *nestGia) khoaDeKiem(t *testing.T) {
	t.Helper()
	n.mu.Lock()
	t.Cleanup(n.mu.Unlock)
}

// soPhienSong (giữ n.mu) đếm phiên chưa logout, chưa bị thu hồi.
func (n *nestGia) soPhienSong() int {
	song := 0
	for _, p := range n.phien {
		if p.song {
			song++
		}
	}
	return song
}

// kiemKhongLoBiMat (giữ n.mu): không token, cookie hay mật khẩu nào được xuất
// hiện trong những gì trafficgen in ra hoặc trả về (HOP-DONG §0).
func (n *nestGia) kiemKhongLoBiMat(t *testing.T, vanBan ...string) {
	t.Helper()
	for _, v := range vanBan {
		for i, bm := range n.biMat {
			if strings.Contains(v, bm) {
				t.Errorf("bí mật thứ %d (0 là mật khẩu, còn lại là token/cookie đã cấp) lọt vào output/lỗi", i)
			}
		}
	}
}

// kichBanAuth4: bốn biến thể của một route JWT giả — có token (GET, HEAD),
// "Bearer <tok> thua", và không token.
var kichBanAuth4 = Scenario{
	Name: "thu-auth-4",
	Variants: []Variant{
		{Name: "co-token", Method: http.MethodGet, Path: "/api/v1/thu/a", Auth: true},
		{Name: "head", Method: http.MethodHead, Path: "/api/v1/thu/a", Auth: true},
		{Name: "bearer-thua", Method: http.MethodGet, Path: "/api/v1/thu/b", Auth: true, AuthDuoi: " thua"},
		{Name: "khong-token", Method: http.MethodGet, Path: "/api/v1/thu/c"},
	},
}

// dangKyKichBanThu đưa một kịch bản chỉ dùng cho test vào catalog (Run tra
// kịch bản theo tên), gỡ ra khi test xong.
func dangKyKichBanThu(t *testing.T, sc Scenario) {
	t.Helper()
	catalog[sc.Name] = sc
	t.Cleanup(func() { delete(catalog, sc.Name) })
}

func taiKhoanThu(soLuong int) TaiKhoan {
	return TaiKhoan{Mau: "user_%06d@flashsale.com", Tu: 49901, SoLuong: soLuong, MatKhau: matKhauThu}
}

// Luồng đầy đủ: mỗi người dùng ảo login ĐÚNG MỘT LẦN bằng chính XFF của nó,
// dùng tài khoản i % count; biến thể Auth mang token của đúng người đó; biến
// thể không Auth đi không token; cuối phiên logout hết, không còn phiên sống.
func TestRun_Auth_LoginMoiNguoiMotLan_LogoutHet(t *testing.T) {
	dangKyKichBanThu(t, kichBanAuth4)
	nest, srv := moNestGia(t, 900*time.Second)

	var out strings.Builder
	counts, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "thu-auth-4", N: 40, RPS: 1000, IPs: 5,
		TaiKhoan: taiKhoanThu(5), Client: srv.Client(), Out: &out})
	nest.khoaDeKiem(t)
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, out.String())
	}
	if counts[200] != 30 || counts[401] != 10 {
		t.Errorf("counts = %v, muốn 200:30 (3 biến thể Auth) và 401:10 (khong-token)", counts)
	}
	for i := range 5 {
		ip, email := ipForIndex(i), fmt.Sprintf("user_%06d@flashsale.com", 49901+i)
		if nest.loginTheoIP[ip] != 1 {
			t.Errorf("IP %s login %d lần, muốn đúng 1", ip, nest.loginTheoIP[ip])
		}
		if nest.loginTheoEmail[email] != 1 || nest.emailTheoXFF[ip] != email {
			t.Errorf("người %d: tài khoản %q login %d lần (XFF→%q), muốn %q đúng 1 lần",
				i, email, nest.loginTheoEmail[email], nest.emailTheoXFF[ip], email)
		}
	}
	if len(nest.loginTheoIP) != 5 {
		t.Errorf("login từ %d IP, muốn 5", len(nest.loginTheoIP))
	}
	if nest.tokenSaiNguoi != 0 {
		t.Errorf("%d request mang token của người dùng ảo khác", nest.tokenSaiNguoi)
	}
	for _, yc := range nest.yeuCau {
		muon := "hop-le"
		switch {
		case strings.HasSuffix(yc.uri, "/b"):
			muon = "hop-le-thua"
		case strings.HasSuffix(yc.uri, "/c"):
			muon = ""
		}
		if yc.authorization != muon {
			t.Errorf("%s %s: Authorization %q, muốn %q", yc.method, yc.uri, yc.authorization, muon)
		}
	}
	if nest.soLogout != 5 || nest.soPhienSong() != 0 {
		t.Errorf("logout %d lần, còn %d phiên sống; muốn 5 và 0", nest.soLogout, nest.soPhienSong())
	}
	if nest.soRefresh != 0 {
		t.Errorf("refresh %d lần dù token còn 900s", nest.soRefresh)
	}
	for _, muon := range []string{"đăng nhập 5 người dùng ảo, 5 tài khoản", "logout 5/5"} {
		if !strings.Contains(out.String(), muon) {
			t.Errorf("out thiếu %q:\n%s", muon, out.String())
		}
	}
	nest.kiemKhongLoBiMat(t, out.String())
}

// Login ít nhất có thể: người dùng ảo không được giao biến thể Auth nào thì
// không login (mỗi vòng login + logout là một phiên Redis 7 ngày và HAI dòng
// audit_logs: user.login.success và user.logout).
func TestRun_Auth_ChiLoginNguoiCanToken(t *testing.T) {
	dangKyKichBanThu(t, Scenario{Name: "thu-auth-2", Variants: []Variant{
		{Name: "co-token", Method: http.MethodGet, Path: "/api/v1/thu/a", Auth: true},
		{Name: "khong-token", Method: http.MethodGet, Path: "/api/v1/thu/c"},
	}})
	nest, srv := moNestGia(t, 900*time.Second)

	var out strings.Builder
	// Request i: người i%4, biến thể i%2 ⇒ chỉ người 0 và 2 gặp biến thể Auth.
	if _, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "thu-auth-2", N: 8, RPS: 1000, IPs: 4,
		TaiKhoan: taiKhoanThu(4), Client: srv.Client(), Out: &out}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	nest.khoaDeKiem(t)
	if len(nest.loginTheoIP) != 2 || nest.loginTheoIP["10.0.0.0"] != 1 || nest.loginTheoIP["10.0.0.2"] != 1 {
		t.Errorf("login theo IP = %v, muốn đúng 10.0.0.0 và 10.0.0.2", nest.loginTheoIP)
	}
	if nest.soLogout != 2 || nest.soPhienSong() != 0 {
		t.Errorf("logout %d, còn %d phiên sống", nest.soLogout, nest.soPhienSong())
	}
}

// Access token còn dưới 120 s thì refresh trước khi dùng. Hai người dùng ảo
// chung MỘT tài khoản, bắn gần như đồng thời: refresh phải tuần tự theo tài
// khoản và luôn gửi cookie mới nhất — NestJS giả thu hồi phiên ngay khi thấy
// cookie cũ, như NestJS thật.
func TestRun_Auth_RefreshTuanTuTheoTaiKhoan(t *testing.T) {
	dangKyKichBanThu(t, kichBanAuthThu)
	nest, srv := moNestGia(t, 60*time.Second)

	var out strings.Builder
	counts, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "thu-auth", N: 30, RPS: 1000, IPs: 2,
		TaiKhoan: taiKhoanThu(1), Client: srv.Client(), Out: &out})
	nest.khoaDeKiem(t)
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, out.String())
	}
	if counts[200] != 30 {
		t.Errorf("counts = %v, muốn 200:30", counts)
	}
	if nest.soRefresh < 30 {
		t.Errorf("refresh %d lần, muốn ≥30 (token 60s < ngưỡng 120s nên request nào cũng refresh)", nest.soRefresh)
	}
	if nest.refreshChong != 0 {
		t.Errorf("%d lần refresh chồng nhau trên cùng tài khoản", nest.refreshChong)
	}
	if nest.thuHoiDoDungLai != 0 {
		t.Errorf("%d phiên bị thu hồi do gửi lại cookie refresh cũ", nest.thuHoiDoDungLai)
	}
	if nest.refreshCoAuth != 0 {
		t.Errorf("%d request refresh mang Authorization; refresh chỉ gửi cookie", nest.refreshCoAuth)
	}
	if nest.loginTheoEmail["user_049901@flashsale.com"] != 2 || nest.soLogout != 2 || nest.soPhienSong() != 0 {
		t.Errorf("login %v, logout %d, còn %d phiên sống; muốn 2 phiên cùng tài khoản, logout cả 2",
			nest.loginTheoEmail, nest.soLogout, nest.soPhienSong())
	}
	nest.kiemKhongLoBiMat(t, out.String())
}

// Login 401 ⇒ dừng ngay cả phiên: không thử lại (5 lần sai/email là khoá 15
// phút), không login tiếp tài khoản sau, không bắn request nào, và logout
// những người đã login.
func TestRun_Auth_Login401_DungCaPhien(t *testing.T) {
	dangKyKichBanThu(t, kichBanAuth4)
	nest, srv := moNestGia(t, 900*time.Second)
	nest.tuChoiLogin["user_049903@flashsale.com"] = true

	var out strings.Builder
	counts, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "thu-auth-4", N: 40, RPS: 1000, IPs: 5,
		TaiKhoan: taiKhoanThu(5), Client: srv.Client(), Out: &out})
	nest.khoaDeKiem(t)
	if err == nil {
		t.Fatalf("Run trả nil dù login 401; out:\n%s", out.String())
	}
	for _, muon := range []string{"user_049903@flashsale.com", "401", "Email hoặc mật khẩu không chính xác"} {
		if !strings.Contains(err.Error(), muon) {
			t.Errorf("err = %v, muốn chứa %q", err, muon)
		}
	}
	if len(counts) != 0 || len(nest.yeuCau) != 0 {
		t.Errorf("đã bắn %d request (counts %v) dù login hỏng", len(nest.yeuCau), counts)
	}
	muonThuTu := []string{"user_049901@flashsale.com", "user_049902@flashsale.com", "user_049903@flashsale.com"}
	if strings.Join(nest.thuTuLogin, ",") != strings.Join(muonThuTu, ",") {
		t.Errorf("thứ tự login = %v, muốn %v (dừng ngay ở tài khoản 401, không thử lại)", nest.thuTuLogin, muonThuTu)
	}
	if nest.soLogout != 2 || nest.soPhienSong() != 0 {
		t.Errorf("logout %d, còn %d phiên sống; muốn logout 2 người đã login", nest.soLogout, nest.soPhienSong())
	}
	nest.kiemKhongLoBiMat(t, out.String(), err.Error())
}

// Refresh 401 ⇒ login lại MỘT lần rồi chạy tiếp.
func TestRun_Auth_Refresh401_LoginLaiMotLan(t *testing.T) {
	dangKyKichBanThu(t, kichBanAuthThu)
	nest, srv := moNestGia(t, 60*time.Second)
	nest.thuHoiKhiRefresh = 1

	var out strings.Builder
	counts, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "thu-auth", N: 6, RPS: 1000, IPs: 1,
		TaiKhoan: taiKhoanThu(1), Client: srv.Client(), Out: &out})
	nest.khoaDeKiem(t)
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, out.String())
	}
	if counts[200] != 6 {
		t.Errorf("counts = %v, muốn 200:6", counts)
	}
	if got := nest.loginTheoEmail["user_049901@flashsale.com"]; got != 2 {
		t.Errorf("login %d lần, muốn 2 (lần đầu + một lần login lại)", got)
	}
	if nest.soPhienSong() != 0 {
		t.Errorf("còn %d phiên sống", nest.soPhienSong())
	}
}

// Refresh 401 lần thứ hai (sau khi đã login lại) ⇒ dừng cả phiên, không login
// thêm lần nào nữa.
func TestRun_Auth_Refresh401LanHai_DungCaPhien(t *testing.T) {
	dangKyKichBanThu(t, kichBanAuthThu)
	nest, srv := moNestGia(t, 60*time.Second)
	nest.thuHoiKhiRefresh = 1 << 30

	var out strings.Builder
	_, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "thu-auth", N: 6, RPS: 1000, IPs: 1,
		TaiKhoan: taiKhoanThu(1), Client: srv.Client(), Out: &out})
	nest.khoaDeKiem(t)
	if err == nil || !strings.Contains(err.Error(), "refresh") {
		t.Fatalf("err = %v, muốn lỗi nêu refresh", err)
	}
	if got := nest.loginTheoEmail["user_049901@flashsale.com"]; got != 2 {
		t.Errorf("login %d lần, muốn đúng 2", got)
	}
	if nest.soPhienSong() != 0 {
		t.Errorf("còn %d phiên sống", nest.soPhienSong())
	}
	nest.kiemKhongLoBiMat(t, out.String(), err.Error())
}

// Bị ngắt giữa chừng (Ctrl-C ⇒ context huỷ): dừng bắn, vẫn logout hết.
func TestRun_Auth_BiNgat_VanLogout(t *testing.T) {
	dangKyKichBanThu(t, kichBanAuth4)
	nest, srv := moNestGia(t, 900*time.Second)
	ctx, huy := context.WithCancel(context.Background())
	defer huy()
	nest.khiNhan = func(soYeuCau int) {
		if soYeuCau == 5 {
			huy()
		}
	}

	var out strings.Builder
	batDau := time.Now()
	// 200 request ở 20 rps = 10 giây nếu không bị ngắt.
	_, err := Run(ctx, ThamSo{Proxy: srv.URL, Route: "thu-auth-4", N: 200, RPS: 20, IPs: 3,
		TaiKhoan: taiKhoanThu(3), Client: srv.Client(), Out: &out})
	nest.khoaDeKiem(t)
	if err == nil || !strings.Contains(err.Error(), "dừng giữa chừng") {
		t.Fatalf("err = %v, muốn lỗi \"dừng giữa chừng\"", err)
	}
	if lau := time.Since(batDau); lau > 5*time.Second {
		t.Errorf("Run mất %v sau khi bị ngắt", lau)
	}
	if len(nest.yeuCau) >= 200 {
		t.Errorf("vẫn bắn đủ %d request", len(nest.yeuCau))
	}
	if nest.soLogout != 3 || nest.soPhienSong() != 0 {
		t.Errorf("logout %d, còn %d phiên sống; muốn 3 và 0", nest.soLogout, nest.soPhienSong())
	}
	if !strings.Contains(out.String(), "request chưa bắn") {
		t.Errorf("out thiếu số request chưa bắn:\n%s", out.String())
	}
}

// Thiếu mật khẩu mà kịch bản cần login ⇒ errThieuMatKhau (main exit 2), không
// gửi request nào. Kịch bản không cần login thì không đòi mật khẩu (các test
// e2e cũ chạy không có TaiKhoan).
func TestRun_Auth_ThieuMatKhau(t *testing.T) {
	dangKyKichBanThu(t, kichBanAuth4)
	nest, srv := moNestGia(t, 900*time.Second)

	tk := taiKhoanThu(5)
	tk.MatKhau = ""
	var out strings.Builder
	_, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "thu-auth-4", N: 8, RPS: 1000, IPs: 2,
		TaiKhoan: tk, Client: srv.Client(), Out: &out})
	nest.khoaDeKiem(t)
	if !errors.Is(err, errThieuMatKhau) {
		t.Fatalf("err = %v, muốn errThieuMatKhau", err)
	}
	if maThoat(err) != 2 || maThoat(errors.New("khác")) != 1 {
		t.Errorf("maThoat: thiếu mật khẩu ⇒ %d (muốn 2), lỗi khác ⇒ %d (muốn 1)", maThoat(err), maThoat(errors.New("khác")))
	}
	if len(nest.loginTheoIP) != 0 || len(nest.yeuCau) != 0 {
		t.Errorf("đã gửi request dù thiếu mật khẩu: login %v, request %d", nest.loginTheoIP, len(nest.yeuCau))
	}
}

// http.Client có Jar sẽ trộn cookie của các người dùng ảo (cùng host) ⇒ từ chối.
func TestRun_Auth_ClientCoJar_TuChoi(t *testing.T) {
	dangKyKichBanThu(t, kichBanAuth4)
	nest, srv := moNestGia(t, 900*time.Second)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := srv.Client()
	client.Jar = jar

	var out strings.Builder
	if _, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "thu-auth-4", N: 8, RPS: 1000, IPs: 2,
		TaiKhoan: taiKhoanThu(5), Client: client, Out: &out}); err == nil || !strings.Contains(err.Error(), "Jar") {
		t.Fatalf("err = %v, muốn lỗi nêu Jar", err)
	}
	nest.khoaDeKiem(t)
	if len(nest.loginTheoIP) != 0 {
		t.Errorf("đã login dù client có Jar: %v", nest.loginTheoIP)
	}
}

// M2/M9: đóng terminal hay rớt SSH gửi SIGHUP. Mặc định SIGHUP giết tiến
// trình NGAY, không chạy defer — một phiên shadow giữ 18 phiên user, nên 18
// phiên nằm lại Redis tới hết TTL 7 ngày và không dòng nào cảnh báo. Trái
// ràng buộc "luôn logout cuối lượt". capture-golden.sh đã bắt cả SIGHUP.
//
// Cách kiểm: Ignore SIGHUP TRƯỚC, rồi NotifyContext với đúng danh sách của
// main. signal.Notify đè lên Ignore, nên danh sách có SIGHUP thì context bị
// huỷ; danh sách THIẾU SIGHUP thì tín hiệu vẫn bị bỏ qua và test đỏ sạch (chứ
// không giết luôn tiến trình test).
func TestTinHieuDung_CoSIGHUP(t *testing.T) {
	for _, sig := range []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP} {
		if !slices.Contains(tinHieuDung, sig) {
			t.Errorf("tinHieuDung thiếu %v", sig)
		}
	}
	signal.Ignore(syscall.SIGHUP)
	t.Cleanup(func() { signal.Reset(syscall.SIGHUP) })

	ctx, dung := signal.NotifyContext(context.Background(), tinHieuDung...)
	defer dung()
	if err := syscall.Kill(syscall.Getpid(), syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Error("SIGHUP không huỷ context: trafficgen chết mà không logout, phiên nằm lại Redis 7 ngày")
	}
}

// moPhienThu login MỘT người dùng ảo thẳng vào NestJS giả, không qua Run.
func moPhienThu(t *testing.T, srv *httptest.Server) (*boPhien, *phien) {
	t.Helper()
	bp := moBoPhien(srv.URL, srv.Client(), taiKhoanThu(1))
	p := &phien{nguoi: 0, email: bp.tk.Email(0), ip: ipForIndex(0), khoa: &sync.Mutex{}}
	p.khoa.Lock()
	err := bp.login(context.Background(), p)
	p.khoa.Unlock()
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	bp.phien[0] = p
	return bp, p
}

// M4(a): logout refresh TRƯỚC khi đóng (logout cần Bearer còn hạn). Refresh
// 401 nghĩa là NestJS đã thu hồi phiên — không còn gì để đóng. Nhưng refresh
// lỗi KHÁC 401 (transport, timeout 30 s, 429, 5xx) thì phiên VẪN sống và
// access token hiện có còn hạn tới 120 s: phải thử logout bằng nó rồi mới
// gộp lỗi, thay vì bỏ luôn bước logout và để phiên nằm lại 7 ngày.
func TestLogout_RefreshLoiKhac401_VanThuLogoutBangTokenHienCo(t *testing.T) {
	nest, srv := moNestGia(t, 60*time.Second) // 60 s < ngưỡng 120 s ⇒ logout refresh trước
	bp, p := moPhienThu(t, srv)
	nest.mu.Lock()
	nest.loiRefresh = 1 << 30
	nest.mu.Unlock()

	daDong, err := bp.logout(context.Background(), p)
	nest.khoaDeKiem(t)
	if !daDong {
		t.Error("logout báo phiên CHƯA đóng dù POST /auth/logout đã 201")
	}
	if nest.soLogout != 1 || nest.soPhienSong() != 0 {
		t.Errorf("logout %d lần, còn %d phiên sống; muốn 1 và 0 (refresh 503 không được làm mất bước logout)",
			nest.soLogout, nest.soPhienSong())
	}
	if err == nil || !strings.Contains(err.Error(), "refresh") {
		t.Errorf("err = %v, muốn gộp lỗi refresh để người chạy thấy", err)
	}
	nest.kiemKhongLoBiMat(t, fmt.Sprint(err))
}

// M4(b)/M8: NestJS trả 201 (phiên ĐÃ tạo) nhưng bước đọc response hỏng —
// thiếu cookie XSRF-TOKEN. Trước đây phiên không vào bp.phien nên dangXuat
// không bao giờ đóng nó: phiên mồ côi 7 ngày, dòng "logout 0/0" vẫn trông
// sạch. Đọc được access token là đủ để logout: CsrfGuard của NestJS là
// double-submit KHÔNG trạng thái, nên tự sinh một cặp XSRF là qua
// (rebuild-product-view.sh đã dựa vào đúng điều này).
func TestRun_Auth_Login201ThieuCookieXSRF_VanLogout(t *testing.T) {
	dangKyKichBanThu(t, kichBanAuth4)
	nest, srv := moNestGia(t, 900*time.Second)
	nest.boCookieXSRF = true

	var out strings.Builder
	_, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "thu-auth-4", N: 8, RPS: 1000, IPs: 2,
		TaiKhoan: taiKhoanThu(2), Client: srv.Client(), Out: &out})
	nest.khoaDeKiem(t)
	if err == nil || !strings.Contains(err.Error(), cookieXSRF) {
		t.Fatalf("err = %v, muốn lỗi nêu thiếu cookie %s", err, cookieXSRF)
	}
	if nest.loginTheoEmail["user_049901@flashsale.com"] != 1 {
		t.Errorf("login %v, muốn dừng ngay sau người đầu", nest.loginTheoEmail)
	}
	if nest.soLogout != 1 || nest.soPhienSong() != 0 {
		t.Errorf("logout %d lần, còn %d phiên sống; muốn 1 và 0 (phiên 201 hỏng vẫn phải được đóng)",
			nest.soLogout, nest.soPhienSong())
	}
	if !strings.Contains(out.String(), "logout 1/1") {
		t.Errorf("out thiếu \"logout 1/1\":\n%s", out.String())
	}
	nest.kiemKhongLoBiMat(t, out.String(), err.Error())
}

// Re-review đợt sửa cuối: login 201 nhưng access token KHÔNG giải mã được
// (payload lạ). Phiên vẫn vào danh sách phải đóng (M4b), nhưng p.exp là zero
// và p.refresh rỗng (nhanToken dừng trước khi đọc cookie). logout từng thấy
// canLamMoi(now, zero) = true ⇒ refresh với cookie rỗng ⇒ 401 ⇒ diễn giải là
// "NestJS đã thu hồi" và báo "đã đóng" mà KHÔNG hề POST /auth/logout: phiên
// nằm lại Redis 7 ngày còn output in "logout 1/1". Không có refresh token thì
// không refresh: đi thẳng tới POST logout bằng access token hiện có.
func TestRun_Auth_Login201AccessKhongPhaiJWT_VanLogoutThat(t *testing.T) {
	dangKyKichBanThu(t, kichBanAuth4)
	nest, srv := moNestGia(t, 900*time.Second)
	nest.accessKhongJWT = true

	var out strings.Builder
	_, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "thu-auth-4", N: 8, RPS: 1000, IPs: 2,
		TaiKhoan: taiKhoanThu(2), Client: srv.Client(), Out: &out})
	nest.khoaDeKiem(t)
	if err == nil {
		t.Fatal("err = nil, muốn lỗi nêu access token không giải mã được")
	}
	if nest.soRefresh != 0 {
		t.Errorf("refresh %d lần, muốn 0 (không có refresh token thì không refresh)", nest.soRefresh)
	}
	if nest.soLogout != 1 || nest.soPhienSong() != 0 {
		t.Errorf("logout %d lần, còn %d phiên sống; muốn 1 và 0 (phải POST /auth/logout thật)",
			nest.soLogout, nest.soPhienSong())
	}
	if !strings.Contains(out.String(), "logout 1/1") {
		t.Errorf("out thiếu \"logout 1/1\":\n%s", out.String())
	}
	nest.kiemKhongLoBiMat(t, out.String(), err.Error())
}

// T5(a): `-ips` âm lọt kiem ⇒ trafficgen login THẬT rồi mới panic ở
// make([]string, ips) trong subs (thừa một vòng login + logout, hai dòng
// audit_logs, và exit bằng traceback). Chặn trước mọi request.
func TestRun_IPsNhoHon1_TuChoiTruocMoiRequest(t *testing.T) {
	dangKyKichBanThu(t, kichBanAuth4)
	for _, ips := range []int{0, -1} {
		t.Run(fmt.Sprint(ips), func(t *testing.T) {
			nest, srv := moNestGia(t, 900*time.Second)
			var out strings.Builder
			_, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "thu-auth-4", N: 8, RPS: 1000, IPs: ips,
				TaiKhoan: taiKhoanThu(2), Client: srv.Client(), Out: &out})
			nest.khoaDeKiem(t)
			if err == nil || !strings.Contains(err.Error(), "-ips") {
				t.Fatalf("err = %v, muốn lỗi nêu -ips", err)
			}
			if got := maThoat(err); got != 2 {
				t.Errorf("maThoat = %d, muốn 2 (lỗi cấu hình: sửa lệnh rồi chạy lại)", got)
			}
			if len(nest.loginTheoIP) != 0 || len(nest.yeuCau) != 0 {
				t.Errorf("đã login %v / bắn %d request dù -ips = %d", nest.loginTheoIP, len(nest.yeuCau), ips)
			}
		})
	}
}

// T5(b): lượt đã hỏng (login 401 ở tài khoản thứ ba) MÀ logout cũng không
// hết (logout của tài khoản đầu trả 503) thì lỗi trả về phải mang CẢ HAI:
// trước đây lỗi logout bị bỏ khi err != nil, người chạy chỉ thấy lỗi login và
// không biết còn một phiên nằm lại Redis 7 ngày.
func TestRun_Auth_LuotHongVaLogoutKhongHet_GiuCaHaiLoi(t *testing.T) {
	dangKyKichBanThu(t, kichBanAuth4)
	nest, srv := moNestGia(t, 900*time.Second)
	nest.tuChoiLogin["user_049903@flashsale.com"] = true
	nest.tuChoiLogout["user_049901@flashsale.com"] = true

	var out strings.Builder
	_, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "thu-auth-4", N: 40, RPS: 1000, IPs: 5,
		TaiKhoan: taiKhoanThu(5), Client: srv.Client(), Out: &out})
	nest.khoaDeKiem(t)
	if err == nil {
		t.Fatalf("Run trả nil; out:\n%s", out.String())
	}
	for _, muon := range []string{"Email hoặc mật khẩu không chính xác", "logout không hết", "user_049901@flashsale.com",
		"503"} {
		if !strings.Contains(err.Error(), muon) {
			t.Errorf("err = %v, muốn chứa %q", err, muon)
		}
	}
	if !strings.Contains(out.String(), "logout 1/2") || nest.soPhienSong() != 1 {
		t.Errorf("out:\n%s\ncòn %d phiên sống; muốn \"logout 1/2\" và đúng 1 phiên sống", out.String(), nest.soPhienSong())
	}
	nest.kiemKhongLoBiMat(t, out.String(), err.Error())
}

func TestTaiKhoan_EmailVaKiem(t *testing.T) {
	tk := taiKhoanThu(20)
	for nguoi, muon := range map[int]string{
		0:  "user_049901@flashsale.com",
		19: "user_049920@flashsale.com",
		20: "user_049901@flashsale.com", // người 20 quay lại tài khoản 0
		45: "user_049906@flashsale.com",
	} {
		if got := tk.Email(nguoi); got != muon {
			t.Errorf("Email(%d) = %q, muốn %q", nguoi, got, muon)
		}
	}
	if err := tk.kiem(100); err != nil {
		t.Errorf("20 tài khoản, 100 người dùng ảo (5 phiên mỗi tài khoản): %v", err)
	}
	for _, tc := range []struct {
		name string
		tk   TaiKhoan
		ips  int
		loi  string
	}{
		{"thiếu mật khẩu", TaiKhoan{Mau: tk.Mau, Tu: 1, SoLuong: 1}, 1, "SEED_USER_PASSWORD"},
		{"không có tài khoản", TaiKhoan{Mau: tk.Mau, Tu: 1, SoLuong: 0, MatKhau: "x"}, 1, "-account-count"},
		{"mẫu không có %d", TaiKhoan{Mau: "co-dinh@flashsale.com", Tu: 1, SoLuong: 2, MatKhau: "x"}, 1, "-accounts"},
		{"mẫu sai verb", TaiKhoan{Mau: "user_%s@flashsale.com", Tu: 1, SoLuong: 2, MatKhau: "x"}, 1, "-accounts"},
		{"quá 5 phiên mỗi tài khoản", taiKhoanThu(20), 101, "5 phiên"},
		{"-ips 0", taiKhoanThu(20), 0, "-ips"},
		{"-ips âm", taiKhoanThu(20), -1, "-ips"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.tk.kiem(tc.ips)
			if err == nil || !strings.Contains(err.Error(), tc.loi) {
				t.Errorf("err = %v, muốn chứa %q", err, tc.loi)
			}
			// Mọi lỗi của kiem là lỗi cấu hình lệnh; riêng nhóm errCauHinh và
			// errThieuMatKhau cho exit 2 (sửa cờ rồi chạy lại).
			if strings.HasPrefix(tc.name, "-ips") && maThoat(err) != 2 {
				t.Errorf("maThoat = %d, muốn 2", maThoat(err))
			}
		})
	}
}

func TestMatKhauTuEnv(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if got := matKhauTuEnv(env(map[string]string{"SEED_USER_PASSWORD": "a", "SMOKE_USER_PASSWORD": "b"})); got != "a" {
		t.Errorf("có cả hai: %q, muốn SEED_USER_PASSWORD", got)
	}
	if got := matKhauTuEnv(env(map[string]string{"SMOKE_USER_PASSWORD": "b"})); got != "b" {
		t.Errorf("chỉ SMOKE_USER_PASSWORD: %q", got)
	}
	if got := matKhauTuEnv(env(nil)); got != "" {
		t.Errorf("không có biến nào: %q, muốn rỗng", got)
	}
}

func TestGiaiMaJWT(t *testing.T) {
	iat := time.Unix(1_800_000_000, 0)
	tok := jwtGia("019ea7e7-5a6d-73e0-9dd1-5766fae854b3", "sid-1", iat, iat.Add(900*time.Second), 1)
	sub, exp, err := giaiMaJWT(tok)
	if err != nil || sub != "019ea7e7-5a6d-73e0-9dd1-5766fae854b3" || !exp.Equal(iat.Add(900*time.Second)) {
		t.Fatalf("giaiMaJWT = (%q, %v, %v)", sub, exp, err)
	}
	b64 := base64.RawURLEncoding.EncodeToString
	for _, tc := range []struct{ name, tok string }{
		{"hai phần", "a.b"},
		{"bốn phần", "a.b.c.d"},
		{"payload không phải base64url", "a.@@@.c"},
		{"payload không phải JSON", "a." + b64([]byte("nope")) + ".c"},
		{"thiếu sub", "a." + b64([]byte(`{"exp":1800000900}`)) + ".c"},
		{"thiếu exp", "a." + b64([]byte(`{"sub":"u"}`)) + ".c"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := giaiMaJWT(tc.tok); err == nil {
				t.Error("không báo lỗi")
			} else if strings.Contains(err.Error(), tc.tok) {
				t.Errorf("lỗi chép lại token: %v", err)
			}
		})
	}
}

// Ngưỡng refresh: now > exp − 120 s (KS1b §1.6 ý 4), so sánh chặt.
func TestCanLamMoi(t *testing.T) {
	exp := time.Unix(1_800_000_900, 0)
	for _, tc := range []struct {
		now  time.Time
		muon bool
	}{
		{exp.Add(-900 * time.Second), false},
		{exp.Add(-120 * time.Second), false},
		{exp.Add(-120*time.Second + time.Nanosecond), true},
		{exp.Add(time.Second), true},
	} {
		if got := canLamMoi(tc.now, exp); got != tc.muon {
			t.Errorf("canLamMoi(exp%v) = %v, muốn %v", tc.now.Sub(exp), got, tc.muon)
		}
	}
}
