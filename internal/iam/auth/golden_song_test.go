package auth

// Chốt "không đổi trạng thái" của golden sống login, register — lớp 1, TRƯỚC
// khi chụp (hợp đồng 2b §2 Task 9; spec SP2 §12.5.2, §10.7): golden sống chụp
// từ Nest :8100 dùng chung với dev, nên không mục nào được tới bước đổi trạng
// thái của route (login: login_attempts, audit, phiên; register: dòng
// iam.users). Test dựng lại request của từng mục requests.yaml như
// scripts/capture-golden.sh gửi, cho qua body-parser (jsbody.Doc) rồi DTO thật
// (schemaDangNhap, schemaDangKy): mọi mục phải LỖI ở một trong hai bước (400
// hay 500 — kể cả isEmail ném, NB-046); riêng auth-register-409 phải qua DTO
// với email đúng của tài khoản golden (đã có trên dev ⇒ 409 trước bcrypt, không
// tạo user). Thân application/x-www-form-urlencoded thì Nest parse (qs) rồi mới
// chạy DTO, Go không parse: chỉ các mục của thanUrlencoded (thân đã khẳng
// định) được gửi. Status Go dự đoán phải nằm trong statusKhongDoi của route.
// Lớp 2 (sau từng request sống) ở scripts/capture-golden.sh
// (hau_kiem_trang_thai; kiem_user_409 trước mọi request của lượt register).

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/test/golden"
)

// goldenSongLoginRegister: id golden sống của POST /api/v1/auth/login,
// /auth/register (hợp đồng 2b §2 Task 9, chốt ở hợp đồng): mục thứ i khai
// X-Forwarded-For 10.120.5.<40+i>. Ba mục validation-* của SP0 đứng ở đầu
// requests.yaml (chụp lại với XFF riêng), nên thứ tự trong file khác thứ tự
// n — test so theo id.
var goldenSongLoginRegister = []string{
	"auth-login-than-object-rong", "auth-login-than-mang-rong", "auth-login-khong-than", "auth-login-text-plain",
	"auth-login-thieu-password", "auth-login-email-so", "auth-login-email-khoang-trang", "auth-login-password-7",
	"auth-login-password-unicode", "auth-login-key-foo", "auth-login-key-name", "auth-login-key-so",
	"auth-login-proto", "auth-login-email-surrogate", "auth-login-urlencoded", "auth-login-than-ngoac",
	"auth-login-than-null", "auth-login-110kb", "auth-login-charset-latin1", "auth-login-gzip-object-rong",
	"auth-register-than-object-rong", "auth-register-thieu-name", "auth-register-name-so", "auth-register-name-rong",
	"auth-register-email-sai", "auth-register-key-role", "auth-register-password-khong-so",
	"auth-register-email-surrogate", "auth-register-409", "auth-register-urlencoded", "auth-register-than-ngoac",
	"auth-register-110kb",
	"validation-key-la", "validation-missing-required", "validation-bad-format",
}

const (
	idDangKy409    = "auth-register-409"
	emailGolden409 = "user_049900@flashsale.com" // tài khoản golden (spec SP2 §10.7): có trên dev và trong auth-seed.sql
)

// mauRouteGhiAuth: path (bỏ query) mà Express của Nest khớp vào route login
// hay register — không phân biệt hoa thường, nhận "/" cuối (router của
// Express 5: caseSensitive và strict đều tắt). Cùng luật với
// MAU_ROUTE_GHI_AUTH của scripts/capture-golden.sh.
var mauRouteGhiAuth = regexp.MustCompile(`(?i)^/api/v1/auth/(login|register)/*$`)

// statusKhongDoi: status mà route trả được khi KHÔNG đổi trạng thái dev —
// STATUS_KHONG_DOI của scripts/capture-golden.sh (lớp 2 dừng ở status khác).
var statusKhongDoi = map[string][]int{"login": {400, 429, 500}, "register": {400, 409, 429, 500}}

// thanDaKhang: thân urlencoded đúng byte (Than) và object Nest thấy sau qs
// (extended: true) của express.urlencoded — NestThay, JSON.
type thanDaKhang struct{ Than, NestThay string }

// thanUrlencoded: mục golden sống DUY NHẤT được gửi thân
// application/x-www-form-urlencoded. Danh sách cố định thay cho việc mô phỏng
// qs bằng url.ParseQuery: qs (ngoặc vuông, lồng tới 5 tầng, key trùng thành
// mảng, "+", allowPrototypes, parameterLimit, charset) khác ParseQuery ở nhiều
// chỗ, đoán sai là một request sống tới DTO — nên mục urlencoded mới mặc định
// ĐỎ cho tới khi được thêm ở đây với thân Nest thấy, và DTO Go phải trượt
// trên thân đó với đúng msg golden Nest đã trả (email[]=a ⇒ {email: ['a']} ⇒
// 400 "Email không hợp lệ"; ID-023, lechCoChuY.nestMsg của cmd/api).
var thanUrlencoded = map[string]thanDaKhang{
	"auth-login-urlencoded":    {Than: "email[]=a", NestThay: `{"email":["a"]}`},
	"auth-register-urlencoded": {Than: "email[]=a", NestThay: `{"email":["a"]}`},
}

// laUrlencoded: Nest parse thân của r bằng express.urlencoded — Content-Type
// (bỏ tham số, khoảng trắng, không phân biệt hoa thường) là
// application/x-www-form-urlencoded. Xét MỌI header Content-Type của mục (khai
// trùng khác hoa thường thì script gửi được cả hai).
func laUrlencoded(r golden.Request) bool {
	for k, v := range r.Headers {
		if !strings.EqualFold(k, "Content-Type") {
			continue
		}
		if mt, _, _ := strings.Cut(v, ";"); strings.EqualFold(strings.TrimSpace(mt), "application/x-www-form-urlencoded") {
			return true
		}
	}
	return false
}

// trongTapKhongDoi: lỗi khi status ma (Go dự đoán ở buoc) ngoài statusKhongDoi
// của route — lớp 2 sẽ dừng lượt chụp ở mục này.
func trongTapKhongDoi(route string, ma int, buoc string) error {
	if !slices.Contains(statusKhongDoi[route], ma) {
		return fmt.Errorf("%s ra %d, ngoài statusKhongDoi[%q] %v", buoc, ma, route, statusKhongDoi[route])
	}
	return nil
}

// kiemUrlencoded: mục urlencoded qua lớp 1 chỉ khi nằm trong thanUrlencoded,
// đúng byte thân, không nén, và DTO Go trượt trên thân Nest thấy (msg trùng
// golden Nest đã chụp, nếu có).
func kiemUrlencoded(r golden.Request, route string, schema jsquery.SchemaThan) error {
	k, ok := thanUrlencoded[r.ID]
	if !ok {
		return errors.New("thân application/x-www-form-urlencoded ngoài thanUrlencoded: Nest parse (qs) RỒI mới chạy DTO, " +
			"jsbody.Doc của Go thì không — không suy được mục có trượt DTO; thêm vào thanUrlencoded kèm thân Nest thấy")
	}
	than, err := r.ThanByte()
	if err != nil {
		return err
	}
	if string(than) != k.Than {
		return fmt.Errorf("thân urlencoded %q khác thân đã khẳng định %q", than, k.Than)
	}
	for h := range r.Headers {
		if strings.EqualFold(h, "Content-Encoding") {
			return errors.New("thân urlencoded có Content-Encoding: thân đã khẳng định là byte KHÔNG nén")
		}
	}
	v, err := jsbody.Parse([]byte(k.NestThay))
	if err != nil {
		return fmt.Errorf("thanUrlencoded[%q].NestThay không phải JSON: %v", r.ID, err)
	}
	if _, err = schema.Validate(v); err == nil {
		return fmt.Errorf("Nest thấy %s ⇒ QUA DTO %s — request sống sẽ tới bước đổi trạng thái của Nest dev", k.NestThay, route)
	}
	ma, msg := httpx.StatusFor(err)
	rec, errG := golden.Load(r.ID)
	switch {
	case errors.Is(errG, fs.ErrNotExist): // chưa chụp lần nào: chưa có msg Nest để đối chiếu
	case errG != nil:
		return errG
	default:
		nestMsg, err := rec.Msg()
		if err != nil {
			return err
		}
		if msg != nestMsg {
			return fmt.Errorf("DTO Go trên thân Nest thấy %s báo %q, golden Nest báo %q — thân Nest thấy khai sai", k.NestThay, msg, nestMsg)
		}
	}
	return trongTapKhongDoi(route, ma, "DTO trên thân Nest thấy")
}

// kiemMucGoldenSong: nil khi mục r (POST tới route) không tới bước đổi trạng
// thái của Nest dev: lỗi ở body-parser hay DTO thật (400/500), hay đúng mục
// 409 (qua DTO với email tài khoản golden); urlencoded theo kiemUrlencoded.
func kiemMucGoldenSong(t *testing.T, r golden.Request, route string) error {
	t.Helper()
	schema := schemaDangNhap
	if route == "register" {
		schema = schemaDangKy
	}
	if laUrlencoded(r) {
		return kiemUrlencoded(r, route, schema)
	}
	v, err := jsbody.Doc(requestGoldenSong(t, r))
	if err != nil {
		if r.ID == idDangKy409 {
			return fmt.Errorf("body-parser lỗi (%v): mục 409 phải tới DTO", err)
		}
		ma := http.StatusInternalServerError // như jsbody.Middleware: *LoiCuPhap ⇒ 400, còn lại 500
		var cp *jsbody.LoiCuPhap
		if errors.As(err, &cp) {
			ma = http.StatusBadRequest
		}
		return trongTapKhongDoi(route, ma, "body-parser")
	}
	than, err := schema.Validate(v)
	if r.ID == idDangKy409 {
		if err != nil {
			return fmt.Errorf("mục 409 không qua RegisterDto (%v) — golden không còn là ca 409", err)
		}
		if e := than.Lay("email"); e.Kieu() != jsbody.KieuChuoi || e.ChuoiWTF8() != emailGolden409 {
			return fmt.Errorf("mục 409 gửi email %q, muốn đúng %q (có trên dev ⇒ 409, không tạo user)", e.ChuoiWTF8(), emailGolden409)
		}
		return trongTapKhongDoi(route, http.StatusConflict, "mục 409")
	}
	if err == nil {
		return fmt.Errorf("qua DTO %s — request sống sẽ tới bước đổi trạng thái của Nest dev (login_attempts, audit, phiên, user mới)", route)
	}
	ma, _ := httpx.StatusFor(err)
	return trongTapKhongDoi(route, ma, "DTO")
}

// routeGhiAuth: "login" | "register" khi r là POST tới route đó, "" còn lại.
func routeGhiAuth(r golden.Request) string {
	if !strings.EqualFold(r.Method, http.MethodPost) {
		return ""
	}
	m := mauRouteGhiAuth.FindStringSubmatch(strings.SplitN(r.Path, "?", 2)[0])
	if m == nil {
		return ""
	}
	return strings.ToLower(m[1])
}

// nhomGoldenSong: route mà tiền tố id của golden sống nhận ("login" cho
// auth-login-* và validation-*, "register" cho auth-register-*), "" còn lại.
func nhomGoldenSong(id string) string {
	switch {
	case strings.HasPrefix(id, "auth-login-"), strings.HasPrefix(id, "validation-"):
		return "login"
	case strings.HasPrefix(id, "auth-register-"):
		return "register"
	}
	return ""
}

// requestGoldenSong dựng request như scripts/capture-golden.sh gửi: thân
// golden.Request.ThanByte; có thân thì Content-Type mặc định application/json,
// header của mục ghi đè.
func requestGoldenSong(t *testing.T, r golden.Request) *http.Request {
	t.Helper()
	than, err := r.ThanByte()
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(r.Method, r.Path, nil)
	if than != nil {
		req = httptest.NewRequest(r.Method, r.Path, bytes.NewReader(than))
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range r.Headers {
		req.Header.Set(k, v)
	}
	return req
}

func TestYeuCauGoldenSong_KhongDoiTrangThai(t *testing.T) {
	reqs, err := golden.YeuCauChup()
	if err != nil {
		t.Fatal(err)
	}
	var gap []string
	xff := map[string]string{}
	for _, r := range reqs {
		route, nhom := routeGhiAuth(r), nhomGoldenSong(r.ID)
		if r.Probe != "" || (route == "" && nhom == "") {
			continue // golden offline (app Nest offline, database test) hay mục không tới hai route này
		}
		gap = append(gap, r.ID)
		for k, v := range r.Headers {
			if strings.EqualFold(k, "X-Forwarded-For") {
				xff[r.ID] = v
			}
		}
		t.Run(r.ID, func(t *testing.T) {
			if route != nhom {
				t.Fatalf("%s %s tới route %q, tiền tố id nhận route %q: mỗi mục Nest sống tới login/register phải "+
					"thuộc đúng nhóm auth-login-*/validation-* hay auth-register-*", r.Method, r.Path, route, nhom)
			}
			if err := kiemMucGoldenSong(t, r, route); err != nil {
				t.Fatal(err)
			}
		})
	}
	if !slices.Equal(slices.Sorted(slices.Values(gap)), slices.Sorted(slices.Values(goldenSongLoginRegister))) {
		t.Errorf("requests.yaml có golden sống login/register %q, hợp đồng 2b §2 Task 9 chốt %q", gap, goldenSongLoginRegister)
	}
	for i, id := range goldenSongLoginRegister {
		if muon := "10.120.5." + strconv.Itoa(40+i); xff[id] != muon {
			t.Errorf("%s: X-Forwarded-For %q, hợp đồng chốt %q (n từ 40 theo thứ tự id)", id, xff[id], muon)
		}
	}
}

// Thân application/x-www-form-urlencoded (ID-023): Nest parse bằng qs
// (extended) RỒI mới chạy DTO, còn jsbody.Doc của Go trả Undefined — nên lớp
// chốt 1 không được suy "trượt DTO" từ Go. Chỉ mục trong thanUrlencoded (id cố
// định, đúng byte thân, không nén) được qua, và chính DTO Go phải trượt trên
// thân Nest thấy đã khai. Mục giả dưới (email, password dạng chuỗi đơn) là ca
// Nest trả 401, INCR login_attempts và ghi audit trên dev.
func TestYeuCauGoldenSong_Urlencoded_TheoDanhSach(t *testing.T) {
	reqs, err := golden.YeuCauChup()
	if err != nil {
		t.Fatal(err)
	}
	theoID := map[string]golden.Request{}
	for _, r := range reqs {
		theoID[r.ID] = r
	}
	const thanQuaDTO = "email=a%40b.co&password=Fakepass456!"
	mucGia := func(id, path, ct, than string) golden.Request {
		return golden.Request{ID: id, Method: http.MethodPost, Path: path, Body: than,
			Headers: map[string]string{"Content-Type": ct, "X-Forwarded-For": "10.120.5.250"}}
	}
	for _, id := range []string{"auth-login-urlencoded", "auth-register-urlencoded"} {
		t.Run("qua: "+id, func(t *testing.T) {
			r, ok := theoID[id]
			if !ok {
				t.Fatalf("requests.yaml không có %s", id)
			}
			if !laUrlencoded(r) {
				t.Fatalf("%s không bị nhận là urlencoded", id)
			}
			if err := kiemMucGoldenSong(t, r, routeGhiAuth(r)); err != nil {
				t.Fatalf("%s phải qua lớp chốt 1: %v", id, err)
			}
		})
	}
	for _, tc := range []struct {
		ten string
		r   golden.Request
	}{
		{"id ngoài danh sách, thân qua DTO", mucGia("auth-login-urlencoded-gia", "/api/v1/auth/login",
			"application/x-www-form-urlencoded", thanQuaDTO)},
		{"Content-Type hoa thường, có charset", mucGia("auth-login-urlencoded-gia", "/api/v1/auth/login",
			" Application/X-WWW-Form-Urlencoded ; charset=utf-8", thanQuaDTO)},
		{"id trong danh sách, thân khác thân đã khẳng định", mucGia("auth-login-urlencoded", "/api/v1/auth/login",
			"application/x-www-form-urlencoded", thanQuaDTO)},
		{"register: id ngoài danh sách", mucGia("auth-register-urlencoded-gia", "/api/v1/auth/register",
			"application/x-www-form-urlencoded", "name=a&"+thanQuaDTO)},
	} {
		t.Run("đỏ: "+tc.ten, func(t *testing.T) {
			if err := kiemMucGoldenSong(t, tc.r, routeGhiAuth(tc.r)); err == nil {
				t.Fatalf("%s qua lớp chốt 1 — Nest parse thân rồi tới DTO, sẽ đổi trạng thái dev", tc.r.Body)
			}
		})
	}
	t.Run("đỏ: id trong danh sách nhưng thân Nest thấy qua DTO", func(t *testing.T) {
		const id = "auth-login-urlencoded-gia"
		thanUrlencoded[id] = thanDaKhang{Than: thanQuaDTO, NestThay: `{"email":"a@b.co","password":"Fakepass456!"}`}
		t.Cleanup(func() { delete(thanUrlencoded, id) })
		r := mucGia(id, "/api/v1/auth/login", "application/x-www-form-urlencoded", thanQuaDTO)
		if err := kiemMucGoldenSong(t, r, "login"); err == nil || !strings.Contains(err.Error(), "QUA DTO") {
			t.Fatalf("kiemMucGoldenSong = %v, muốn lỗi QUA DTO", err)
		}
	})
}

// Hằng của lớp chốt 2 có hai bản: ở đây (mauRouteGhiAuth, statusKhongDoi,
// emailGolden409) và ở scripts/capture-golden.sh (MAU_ROUTE_GHI_AUTH,
// STATUS_KHONG_DOI, EMAIL_GOLDEN_409). Test so đúng văn bản các dòng đó của
// script (như TestHangSearch_KhopCaptureGoldenSh của test/golden), để sửa một
// bên mà quên bên kia là đỏ.
func TestHangGhiAuth_KhopCaptureGoldenSh(t *testing.T) {
	sh := filepath.Join(filepath.Dir(golden.RequestsPath()), "..", "..", "scripts", "capture-golden.sh")
	raw, err := os.ReadFile(sh)
	if err != nil {
		t.Fatalf("đọc %s: %v", sh, err)
	}
	mau, ok := strings.CutPrefix(mauRouteGhiAuth.String(), "(?i)")
	if !ok {
		t.Fatalf("mauRouteGhiAuth %q phải không phân biệt hoa thường ((?i) — re.IGNORECASE của script)", mauRouteGhiAuth)
	}
	var tap []string
	for _, route := range slices.Sorted(maps.Keys(statusKhongDoi)) {
		so := make([]string, 0, len(statusKhongDoi[route]))
		for _, s := range statusKhongDoi[route] {
			so = append(so, strconv.Itoa(s))
		}
		tap = append(tap, "'"+route+"': ("+strings.Join(so, ", ")+")")
	}
	dong := strings.Split(string(raw), "\n")
	for _, muon := range []string{
		"MAU_ROUTE_GHI_AUTH = re.compile(r'" + mau + "', re.IGNORECASE)",
		"STATUS_KHONG_DOI = {" + strings.Join(tap, ", ") + "}",
		"EMAIL_GOLDEN_409 = '" + emailGolden409 + "'",
	} {
		if !slices.Contains(dong, muon) {
			t.Errorf("scripts/capture-golden.sh không có dòng %q — hằng hai bên đã lệch", muon)
		}
	}
}
