package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Hợp đồng ba route auth của NestJS mà trafficgen dùng (spec SP1 §11.2; KS1b
// mảng "Đăng nhập, seed, golden cho route JWT" §1, đã probe; auth.controller.ts,
// csrf.guard.ts). Cả ba đi QUA PROXY: rule `*` của routes.yaml đưa về NestJS,
// không mirror sang Go.
//   - login: POST, body {email, password}, không cần CSRF ⇒ 201; access token ở
//     data.accessToken, refresh token chỉ ở cookie refreshToken, kèm cookie
//     XSRF-TOKEN. Throttle theo IP (5 request/60s + token bucket 5), nên mỗi
//     người dùng ảo login bằng CHÍNH XFF của mình và chỉ một lần.
//   - refresh: POST, chỉ gửi cookie refreshToken ⇒ 201, cookie xoay vòng. Gửi
//     lại cookie cũ thì NestJS thu hồi cả phiên.
//   - logout: POST, Bearer + cookie XSRF-TOKEN bằng header X-XSRF-TOKEN.
const (
	pathLogin   = "/api/v1/auth/login"
	pathRefresh = "/api/v1/auth/refresh"
	pathLogout  = "/api/v1/auth/logout"

	cookieRefresh = "refreshToken"
	cookieXSRF    = "XSRF-TOKEN"
	headerXSRF    = "X-XSRF-TOKEN"

	// refreshTruoc: refresh khi now > exp − 120 s (access token sống 900 s).
	refreshTruoc = 120 * time.Second
	// authTimeout: trần cho MỘT lời gọi login/refresh/logout. Ba lời gọi này
	// không theo context của phiên: bị ngắt giữa chừng thì NestJS có thể đã
	// tạo phiên hoặc xoay cookie mà trafficgen không nhận được, và phiên đó
	// không còn cách nào logout.
	authTimeout = 30 * time.Second
	// phienToiDa: NestJS giữ tối đa 5 phiên mỗi user, phiên cũ nhất bị đá
	// (auth.service.ts generateTokens).
	phienToiDa = 5
	// tranThanAuth: trần đọc thân response của route auth.
	tranThanAuth = 1 << 20
)

// errThieuMatKhau: kịch bản cần login mà không có mật khẩu ⇒ main exit 2.
var errThieuMatKhau = errors.New("kịch bản cần login nhưng thiếu mật khẩu: đặt env SEED_USER_PASSWORD " +
	"(hoặc SMOKE_USER_PASSWORD), vd `set -a && . ./.env && set +a`")

// matKhauTuEnv đọc mật khẩu chung của user seed (spec SP1 §11.2): env
// SEED_USER_PASSWORD, mặc định lấy SMOKE_USER_PASSWORD. Không hard-code, không
// in ra, không ghi vào file nào.
func matKhauTuEnv(getenv func(string) string) string {
	if v := getenv("SEED_USER_PASSWORD"); v != "" {
		return v
	}
	return getenv("SMOKE_USER_PASSWORD")
}

// errCauHinh đánh dấu lỗi CẤU HÌNH của lệnh (sửa cờ rồi chạy lại), phân biệt
// với lỗi của một lượt bắn thật. Cùng mã thoát 2 với errThieuMatKhau.
var errCauHinh = errors.New("cấu hình sai")

// maThoat: mã thoát của main theo lỗi Run trả về.
func maThoat(err error) int {
	if errors.Is(err, errThieuMatKhau) || errors.Is(err, errCauHinh) {
		return 2
	}
	return 1
}

// TaiKhoan là dải tài khoản seed dành riêng cho trafficgen (spec SP1 §11.2:
// user_049901…user_049920) — các cờ -accounts, -account-from, -account-count,
// cộng mật khẩu đọc từ env. Người dùng ảo i dùng tài khoản i % SoLuong.
type TaiKhoan struct {
	Mau     string // mẫu fmt có đúng một %d, vd "user_%06d@flashsale.com"
	Tu      int    // số của tài khoản đầu dải
	SoLuong int
	MatKhau string
}

// Email trả email của tài khoản mà người dùng ảo thứ nguoi (0-based) dùng.
func (tk TaiKhoan) Email(nguoi int) string {
	return fmt.Sprintf(tk.Mau, tk.Tu+nguoi%tk.SoLuong)
}

// kiem từ chối cấu hình sẽ làm hỏng phiên shadow trước khi gửi request nào.
func (tk TaiKhoan) kiem(ips int) error {
	// Trước mọi request: -ips âm từng lọt qua đây, login THẬT rồi mới panic ở
	// make([]string, ips) trong subs — thừa một vòng login + logout (hai dòng
	// audit_logs) và exit bằng traceback (T5(a)).
	if ips < 1 {
		return fmt.Errorf("%w: -ips = %d, cần ít nhất 1 người dùng ảo", errCauHinh, ips)
	}
	if tk.MatKhau == "" {
		return errThieuMatKhau
	}
	if tk.SoLuong < 1 {
		return fmt.Errorf("-account-count = %d: cần ít nhất 1 tài khoản", tk.SoLuong)
	}
	a, b := fmt.Sprintf(tk.Mau, tk.Tu), fmt.Sprintf(tk.Mau, tk.Tu+1)
	if a == b || strings.Contains(a, "%!") {
		return fmt.Errorf("-accounts %q: mẫu phải có đúng một %%d (vd user_%%06d@flashsale.com)", tk.Mau)
	}
	if ips > phienToiDa*tk.SoLuong {
		return fmt.Errorf("-ips %d với -account-count %d: mỗi người dùng ảo là một phiên, mà NestJS chỉ giữ "+
			"%d phiên mỗi tài khoản (phiên cũ nhất bị đá ⇒ 401 giữa chừng); cần -ips ≤ %d",
			ips, tk.SoLuong, phienToiDa, phienToiDa*tk.SoLuong)
	}
	return nil
}

// loiHTTP: route auth trả status ngoài mong đợi. Chỉ mang status và msg của
// envelope lỗi — không bao giờ mang thân response (thân 201 chứa token).
type loiHTTP struct {
	viec   string
	email  string
	status int
	msg    string
}

func (e *loiHTTP) Error() string {
	return fmt.Sprintf("%s %s: status %d %q", e.viec, e.email, e.status, e.msg)
}

func la401(err error) bool {
	var lh *loiHTTP
	return errors.As(err, &lh) && lh.status == http.StatusUnauthorized
}

// giaiMaJWT đọc sub và exp trong payload của access token. KHÔNG verify chữ
// ký (trafficgen không có JWT_SECRET và không cần: token vừa nhận từ chính
// NestJS). Lỗi không bao giờ chép lại token.
func giaiMaJWT(tok string) (sub string, exp time.Time, err error) {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return "", time.Time{}, fmt.Errorf("access token có %d phần, muốn 3", len(parts))
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", time.Time{}, errors.New("payload access token không phải base64url")
	}
	var p struct {
		Sub string `json:"sub"`
		Exp int64  `json:"exp"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return "", time.Time{}, errors.New("payload access token không phải JSON")
	}
	if p.Sub == "" || p.Exp <= 0 {
		return "", time.Time{}, errors.New("payload access token thiếu sub hoặc exp")
	}
	return p.Sub, time.Unix(p.Exp, 0), nil
}

// canLamMoi: đã tới lúc refresh chưa — now > exp − 120 s (KS1b §1.6 ý 4).
func canLamMoi(now, exp time.Time) bool {
	return now.After(exp.Add(-refreshTruoc))
}

// phien là phiên đăng nhập của MỘT người dùng ảo. Mọi trường dưới `khoa` chỉ
// đọc/ghi khi giữ khoa.
type phien struct {
	nguoi int
	email string
	ip    string
	// khoa là khoá của TÀI KHOẢN (các người dùng ảo chung tài khoản dùng
	// chung một khoá): refresh tuần tự theo tài khoản, và request nào cũng
	// thấy cookie/token mới nhất.
	khoa *sync.Mutex

	access     string
	sub        string
	exp        time.Time
	refresh    string
	xsrf       string
	daLoginLai bool
	hong       error // phiên không dùng được nữa; mọi request sau trả lại lỗi này
}

// boPhien giữ phiên của mọi người dùng ảo cần token trong một lượt Run.
type boPhien struct {
	proxy  string
	client *http.Client
	tk     TaiKhoan

	phien     map[int]*phien // ghi ở dangNhap (tuần tự), sau đó chỉ đọc
	soRefresh atomic.Int64
}

func moBoPhien(proxy string, client *http.Client, tk TaiKhoan) *boPhien {
	return &boPhien{proxy: proxy, client: client, tk: tk, phien: map[int]*phien{}}
}

// goi gửi một POST tới route auth với XFF của người dùng ảo và trả status,
// header, thân (đã cắt trần). Context của lời gọi TÁCH khỏi việc huỷ phiên
// (xem authTimeout).
func (b *boPhien) goi(ctx context.Context, path, ip string, than []byte, dat func(*http.Request)) (int, http.Header, []byte, error) {
	ctx, huy := context.WithTimeout(context.WithoutCancel(ctx), authTimeout)
	defer huy()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.proxy+path, bytes.NewReader(than))
	if err != nil {
		return 0, nil, nil, err
	}
	req.Header.Set("X-Forwarded-For", ip)
	if than != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if dat != nil {
		dat(req)
	}
	resp, err := b.client.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, tranThanAuth))
	if err != nil {
		return 0, nil, nil, err
	}
	return resp.StatusCode, resp.Header, raw, nil
}

// msgCuaEnvelope lấy msg của envelope lỗi {success:false, data:null, msg}.
func msgCuaEnvelope(raw []byte) string {
	var e struct {
		Msg string `json:"msg"`
	}
	if json.Unmarshal(raw, &e) != nil {
		return ""
	}
	if r := []rune(e.Msg); len(r) > 200 {
		return string(r[:200]) + "…"
	}
	return e.Msg
}

// nhanToken (giữ p.khoa) đọc response 201 của login/refresh — cùng một dạng —
// và ghi token, cookie mới vào p ngay.
func (p *phien) nhanToken(viec string, status int, h http.Header, raw []byte) error {
	if status != http.StatusCreated {
		return &loiHTTP{viec: viec, email: p.email, status: status, msg: msgCuaEnvelope(raw)}
	}
	var body struct {
		Data struct {
			AccessToken string `json:"accessToken"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &body); err != nil || body.Data.AccessToken == "" {
		return fmt.Errorf("%s %s: response 201 không có data.accessToken", viec, p.email)
	}
	// Status đã là 201 ⇒ NestJS ĐÃ tạo phiên. Ghi access token NGAY, trước mọi
	// bước còn có thể hỏng: có nó là còn logout được, nên dangNhap vẫn đưa
	// phiên vào danh sách phải đóng thay vì bỏ lại phiên mồ côi 7 ngày (M4b).
	p.access = body.Data.AccessToken
	sub, exp, err := giaiMaJWT(body.Data.AccessToken)
	if err != nil {
		return fmt.Errorf("%s %s: %w", viec, p.email, err)
	}
	p.sub, p.exp = sub, exp
	var refresh, xsrf string
	for _, c := range (&http.Response{Header: h}).Cookies() {
		switch c.Name {
		case cookieRefresh:
			refresh = c.Value
		case cookieXSRF:
			xsrf = c.Value
		}
	}
	// Cookie nào có thì nhận ngay; thiếu thì giữ cookie cũ (response không xoay
	// thì không có gì để thay).
	if refresh != "" {
		p.refresh = refresh
	}
	if xsrf != "" {
		p.xsrf = xsrf
	}
	if refresh == "" || xsrf == "" {
		return fmt.Errorf("%s %s: response 201 thiếu cookie %s hoặc %s", viec, p.email, cookieRefresh, cookieXSRF)
	}
	return nil
}

// xsrfTuSinh dựng một cặp cookie/header XSRF cho ca login 201 mà thiếu cookie
// XSRF-TOKEN: CsrfService.verify của NestJS là double-submit KHÔNG trạng thái
// (chỉ timingSafeEqual cookie với header), nên một cặp bất kỳ khác rỗng là
// qua — scripts/rebuild-product-view.sh đã dựa vào đúng điều này.
func xsrfTuSinh() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("không sinh được cặp %s dự phòng: %w", cookieXSRF, err)
	}
	return hex.EncodeToString(b[:]), nil
}

// login (giữ p.khoa) đăng nhập người dùng ảo p bằng XFF của chính nó.
func (b *boPhien) login(ctx context.Context, p *phien) error {
	than, err := json.Marshal(struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}{p.email, b.tk.MatKhau})
	if err != nil {
		return err
	}
	status, h, raw, err := b.goi(ctx, pathLogin, p.ip, than, nil)
	if err != nil {
		return fmt.Errorf("login %s: %w", p.email, err)
	}
	return p.nhanToken("login", status, h, raw)
}

// lamMoi (giữ p.khoa) refresh phiên p: chỉ gửi cookie refreshToken, lưu cookie
// mới ngay khi nhận.
func (b *boPhien) lamMoi(ctx context.Context, p *phien) error {
	b.soRefresh.Add(1)
	status, h, raw, err := b.goi(ctx, pathRefresh, p.ip, nil, func(r *http.Request) {
		r.AddCookie(&http.Cookie{Name: cookieRefresh, Value: p.refresh})
	})
	if err != nil {
		return fmt.Errorf("refresh %s: %w", p.email, err)
	}
	return p.nhanToken("refresh", status, h, raw)
}

// dangNhap login TUẦN TỰ các người dùng ảo trong nguoi (đã sắp tăng dần), mỗi
// người đúng một lần. Lỗi đầu tiên dừng ngay: login 401 mà thử tiếp sẽ chạm
// khoá brute-force của NestJS (5 lần sai/email ⇒ 15 phút, 20 lần/IP ⇒ 1 giờ).
// Context bị huỷ thì dừng TRƯỚC lần login kế tiếp.
func (b *boPhien) dangNhap(ctx context.Context, nguoi []int) error {
	khoaTK := map[string]*sync.Mutex{}
	for _, i := range nguoi {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("dừng trước khi login xong: %w", context.Cause(ctx))
		}
		email := b.tk.Email(i)
		if khoaTK[email] == nil {
			khoaTK[email] = &sync.Mutex{}
		}
		p := &phien{nguoi: i, email: email, ip: ipForIndex(i), khoa: khoaTK[email]}
		p.khoa.Lock()
		err := b.login(ctx, p)
		if err != nil && p.access != "" {
			p.hong = err
		}
		p.khoa.Unlock()
		if err != nil {
			// login trả 201 (phiên ĐÃ tạo) nhưng bước đọc response hỏng: phiên
			// vẫn phải vào danh sách để dangXuat đóng.
			if p.access != "" {
				b.phien[i] = p
			}
			return fmt.Errorf("%w — dừng cả phiên, không thử lại", err)
		}
		b.phien[i] = p
	}
	return nil
}

// subs trả sub của từng người dùng ảo (rỗng với người không login) cho Schedule.
func (b *boPhien) subs(ips int) []string {
	out := make([]string, ips)
	for i, p := range b.phien {
		if i < ips {
			out[i] = p.sub
		}
	}
	return out
}

// soTaiKhoan đếm tài khoản khác nhau đã login.
func (b *boPhien) soTaiKhoan() int {
	thay := map[string]bool{}
	for _, p := range b.phien {
		thay[p.email] = true
	}
	return len(thay)
}

// bearer trả access token còn hạn của người dùng ảo nguoi, refresh trước nếu
// đã tới ngưỡng. Refresh 401 (phiên bị thu hồi) thì login lại ĐÚNG MỘT LẦN cho
// cả lượt chạy; hỏng lần nữa thì phiên này hỏng hẳn. Lỗi trả về là lỗi dừng
// cả phiên trafficgen.
func (b *boPhien) bearer(ctx context.Context, nguoi int) (string, error) {
	p := b.phien[nguoi]
	if p == nil {
		return "", fmt.Errorf("người dùng ảo %d chưa login", nguoi)
	}
	p.khoa.Lock()
	defer p.khoa.Unlock()
	if p.hong != nil {
		return "", p.hong
	}
	if !canLamMoi(time.Now(), p.exp) {
		return p.access, nil
	}
	err := b.lamMoi(ctx, p)
	if la401(err) {
		if p.daLoginLai {
			err = fmt.Errorf("%w — đã login lại một lần, không login nữa", err)
		} else {
			p.daLoginLai = true
			err = b.login(ctx, p)
		}
	}
	if err != nil {
		p.hong = err
		return "", err
	}
	return p.access, nil
}

// dangXuat logout MỌI phiên đã login, kể cả khi lượt chạy hỏng hay bị ngắt
// giữa chừng. Trả số phiên đã đóng / tổng số phiên và lỗi gộp của các phiên
// không đóng được (phiên đó còn nằm trong Redis tới khi hết TTL 7 ngày).
func (b *boPhien) dangXuat(ctx context.Context) (dong, tong int, err error) {
	thuTu := make([]int, 0, len(b.phien))
	for i := range b.phien {
		thuTu = append(thuTu, i)
	}
	sort.Ints(thuTu)
	var loi []error
	for _, i := range thuTu {
		daDong, e := b.logout(ctx, b.phien[i])
		if e != nil {
			loi = append(loi, e)
		}
		if daDong {
			dong++
		}
	}
	return dong, len(thuTu), errors.Join(loi...)
}

// logout đóng phiên p và trả (phiên đã hết nằm trong Redis chưa, lỗi gộp).
//
// Token sắp hết hạn thì refresh trước (logout cần Bearer còn hạn). Refresh 401
// nghĩa là NestJS đã thu hồi phiên — không còn gì để đóng. Kết luận đó chỉ
// đúng khi THẬT SỰ gửi refresh token: phiên login-201-hỏng (access token không
// giải mã được) có p.exp zero và p.refresh rỗng, refresh với cookie rỗng luôn
// ra 401 dù phiên còn sống. Không có refresh token hoặc không biết hạn thì
// không refresh, đi thẳng tới POST logout bằng access token hiện có. Refresh lỗi
// KHÁC 401 (transport, timeout 30 s, 429, 5xx) thì phiên VẪN sống và access token
// hiện có còn hạn tới 120 s, nên vẫn thử đóng bằng nó rồi mới gộp lỗi (M4a):
// bỏ luôn bước logout là để phiên nằm lại Redis 7 ngày dù còn cơ hội đóng.
func (b *boPhien) logout(ctx context.Context, p *phien) (bool, error) {
	p.khoa.Lock()
	defer p.khoa.Unlock()
	var loi []error
	if p.refresh != "" && !p.exp.IsZero() && canLamMoi(time.Now(), p.exp) {
		err := b.lamMoi(ctx, p)
		if la401(err) {
			return true, nil // NestJS đã thu hồi: không còn phiên nào trong Redis
		}
		if err != nil {
			loi = append(loi, fmt.Errorf("logout %s: %w", p.email, err))
		}
	}
	if p.access == "" {
		return false, errors.Join(append(loi, fmt.Errorf("logout %s: không có access token", p.email))...)
	}
	xsrf := p.xsrf
	if xsrf == "" {
		tam, err := xsrfTuSinh()
		if err != nil {
			return false, errors.Join(append(loi, err)...)
		}
		xsrf = tam
	}
	status, _, raw, err := b.goi(ctx, pathLogout, p.ip, nil, func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+p.access)
		r.AddCookie(&http.Cookie{Name: cookieXSRF, Value: xsrf})
		r.Header.Set(headerXSRF, xsrf)
	})
	switch {
	case err != nil:
		loi = append(loi, fmt.Errorf("logout %s: %w", p.email, err))
	case status != http.StatusOK && status != http.StatusCreated:
		loi = append(loi, &loiHTTP{viec: "logout", email: p.email, status: status, msg: msgCuaEnvelope(raw)})
	default:
		return true, errors.Join(loi...)
	}
	return false, errors.Join(loi...)
}
