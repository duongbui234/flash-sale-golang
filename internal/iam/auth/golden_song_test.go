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
// định) được gửi. Charset utf-16/32/7 và Content-Encoding br (ID-026) thì Go
// trả 500 còn Nest giải mã rồi chạy DTO: chỉ các mục của thanGiaiMa được gửi.
// Status Go dự đoán phải nằm trong statusKhongDoi của route, và 500 chỉ được
// nhận với mục của id500KhongDoi. Lớp 2 (sau từng request sống) ở
// scripts/capture-golden.sh (hau_kiem_trang_thai; kiem_user_409 trước mọi
// request của lượt register); script chạy chính các test TestYeuCauGoldenSong_*
// này trước mọi request của lượt có POST sống tới login hay register.

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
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
	"unicode/utf16"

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

// mauRouteGhiAuth: path (cắt ở "?" hay "#" đầu tiên, như parseurl của
// Express) mà Express của Nest khớp vào route login hay register — không phân
// biệt hoa thường, nhận "/" cuối (router của Express 5: caseSensitive và
// strict đều tắt). Cùng luật với MAU_ROUTE_GHI_AUTH của
// scripts/capture-golden.sh.
var mauRouteGhiAuth = regexp.MustCompile(`(?i)^/api/v1/auth/(login|register)/*$`)

// statusKhongDoi: status mà route trả được khi KHÔNG đổi trạng thái dev —
// STATUS_KHONG_DOI của scripts/capture-golden.sh (lớp 2 dừng ở status khác).
// 500 thêm điều kiện id500KhongDoi.
var statusKhongDoi = map[string][]int{"login": {400, 429, 500}, "register": {400, 409, 429, 500}}

// id500KhongDoi: mục golden sống DUY NHẤT được nhận 500 là "không đổi trạng
// thái" — ID_500_KHONG_DOI của scripts/capture-golden.sh, sắp theo chữ. 500
// của login, register có thể đến SAU bước đổi trạng thái (INCR login_attempts
// rồi Redis lỗi; user đã INSERT, phiên đã ghi rồi COMMIT hay audit lỗi), nên
// chỉ các mục 500 đã biết đến từ body-parser (thân 110 KiB, charset latin1:
// NB-038) hay isEmail ném (email surrogate: NB-046) được nhận; mục 500 khác ⇒
// đỏ ở đây, và lớp 2 coi như đổi trạng thái.
var id500KhongDoi = []string{"auth-login-110kb", "auth-login-charset-latin1", "auth-login-email-surrogate",
	"auth-register-110kb", "auth-register-email-surrogate"}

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

// thanGiaiMa: mục golden sống DUY NHẤT được gửi thân mà Go trả 500 ở
// body-parser còn body-parser 2.2.2 của Nest GIẢI MÃ được rồi JSON.parse và
// chạy DTO (ID-026): charset utf-* khác UTF-8 mà iconv-lite biết (utf-16*,
// utf-32*, utf-7*) hay Content-Encoding br (zlib.createBrotliDecompress của
// lib/read.js). Than là byte gửi đi (đúng byte, kể cả byte nén); NestThay là
// văn bản JSON sau giải mã — DTO Go phải trượt trên nó với đúng msg golden
// Nest đã trả. Chưa có mục nào: mục mới dạng này mặc định ĐỎ (một request sống
// tới DTO, vd register UTF-16 email mới, sẽ tạo user trên dev).
var thanGiaiMa = map[string]thanDaKhang{}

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

// trongTapKhongDoi: lỗi khi status ma (Go dự đoán ở buoc cho mục id) ngoài
// statusKhongDoi của route, hay là 500 mà id ngoài id500KhongDoi — lớp 2 sẽ
// dừng lượt chụp ở mục này.
func trongTapKhongDoi(id, route string, ma int, buoc string) error {
	if !slices.Contains(statusKhongDoi[route], ma) {
		return fmt.Errorf("%s ra %d, ngoài statusKhongDoi[%q] %v", buoc, ma, route, statusKhongDoi[route])
	}
	if ma == http.StatusInternalServerError && !slices.Contains(id500KhongDoi, id) {
		return fmt.Errorf("%s ra 500 nhưng %q ngoài id500KhongDoi: 500 của route có thể đến SAU bước đổi trạng thái "+
			"(lớp 2 sẽ dừng) — chỉ thêm id vào id500KhongDoi (và ID_500_KHONG_DOI của scripts/capture-golden.sh) "+
			"khi 500 đến từ body-parser hay DTO", buoc, id)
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
	for h := range r.Headers {
		if strings.EqualFold(h, "Content-Encoding") {
			return errors.New("thân urlencoded có Content-Encoding: thân đã khẳng định là byte KHÔNG nén")
		}
	}
	return kiemNestThay(r, route, schema, k, "thanUrlencoded")
}

// kiemNestThay: thân của r đúng byte k.Than, và DTO Go trượt trên thân Nest
// thấy k.NestThay (msg trùng golden Nest đã chụp, nếu có; status trong tập
// không đổi). nguon là tên danh sách khai k, cho thông báo lỗi.
func kiemNestThay(r golden.Request, route string, schema jsquery.SchemaThan, k thanDaKhang, nguon string) error {
	than, err := r.ThanByte()
	if err != nil {
		return err
	}
	if string(than) != k.Than {
		return fmt.Errorf("%s[%q]: thân %q khác thân đã khẳng định %q", nguon, r.ID, than, k.Than)
	}
	v, err := jsbody.Parse([]byte(k.NestThay))
	if err != nil {
		return fmt.Errorf("%s[%q].NestThay không phải JSON: %v", nguon, r.ID, err)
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
	return trongTapKhongDoi(r.ID, route, ma, "DTO trên thân Nest thấy")
}

// nestGiaiDuoc: Doc của r lỗi errGoc, không phải SyntaxError (Go ⇒ 500). Trả
// lý do khi lỗi đó có thể là charset hay Content-Encoding mà body-parser của
// Nest GIẢI ĐƯỢC rồi chạy DTO (ID-026); "" khi Nest cũng dừng ở body-parser.
// Nguyên nhân lấy từ chính Doc: dựng lại request với Content-Type chỉ
// "application/json" (bỏ charset), rồi không Content-Encoding — lỗi khác errGoc
// thì header đó gây lỗi. Nest giải được — xét rộng tay: Content-Type có
// "utf-" (charset utf-* mà Go không coi là UTF-8; tên utf-* iconv không biết
// thì Nest 415, đỏ vẫn an toàn), Content-Encoding có "br".
func nestGiaiDuoc(t *testing.T, r golden.Request, errGoc error) string {
	t.Helper()
	loiKhi := func(ten string, thay ...string) string {
		h := map[string]string{}
		for k, v := range r.Headers {
			if !strings.EqualFold(k, ten) {
				h[k] = v
			}
		}
		if len(thay) > 0 {
			h[ten] = thay[0]
		}
		r2 := r
		r2.Headers = h
		_, err := jsbody.Doc(requestGoldenSong(t, r2))
		return fmt.Sprint(err)
	}
	giaTri := func(ten string) string {
		var ds []string
		for k, v := range r.Headers {
			if strings.EqualFold(k, ten) {
				ds = append(ds, strings.ToLower(v))
			}
		}
		return strings.Join(ds, ", ")
	}
	goc := fmt.Sprint(errGoc)
	if ct := giaTri("Content-Type"); strings.Contains(ct, "utf-") && loiKhi("Content-Type", "application/json") != goc {
		return fmt.Sprintf("charset của Content-Type %q (iconv-lite của Nest giải utf-16*/utf-32*/utf-7*)", ct)
	}
	if ce := giaTri("Content-Encoding"); strings.Contains(ce, "br") && loiKhi("Content-Encoding") != goc {
		return fmt.Sprintf("Content-Encoding %q (body-parser của Nest giải br)", ce)
	}
	return ""
}

// kiemMucGoldenSong: nil khi mục r (POST tới route) không tới bước đổi trạng
// thái của Nest dev: lỗi ở body-parser hay DTO thật (400; 500 chỉ với mục của
// id500KhongDoi), hay đúng mục 409 (qua DTO với email tài khoản golden);
// urlencoded theo kiemUrlencoded; thân Nest giải mã được mà Go không
// (nestGiaiDuoc) theo thanGiaiMa.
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
		// như jsbody.Middleware: *LoiCuPhap ⇒ 400, còn lại 500
		var cp *jsbody.LoiCuPhap
		if errors.As(err, &cp) {
			return trongTapKhongDoi(r.ID, route, http.StatusBadRequest, "body-parser")
		}
		if lyDo := nestGiaiDuoc(t, r, err); lyDo != "" {
			k, ok := thanGiaiMa[r.ID]
			if !ok {
				return fmt.Errorf("Go trả 500 ở body-parser (%v) nhưng %s RỒI chạy DTO — không suy được mục có trượt DTO; "+
					"thêm vào thanGiaiMa kèm thân Nest thấy", err, lyDo)
			}
			return kiemNestThay(r, route, schema, k, "thanGiaiMa")
		}
		return trongTapKhongDoi(r.ID, route, http.StatusInternalServerError, "body-parser")
	}
	than, err := schema.Validate(v)
	if r.ID == idDangKy409 {
		if err != nil {
			return fmt.Errorf("mục 409 không qua RegisterDto (%v) — golden không còn là ca 409", err)
		}
		if e := than.Lay("email"); e.Kieu() != jsbody.KieuChuoi || e.ChuoiWTF8() != emailGolden409 {
			return fmt.Errorf("mục 409 gửi email %q, muốn đúng %q (có trên dev ⇒ 409, không tạo user)", e.ChuoiWTF8(), emailGolden409)
		}
		return trongTapKhongDoi(r.ID, route, http.StatusConflict, "mục 409")
	}
	if err == nil {
		return fmt.Errorf("qua DTO %s — request sống sẽ tới bước đổi trạng thái của Nest dev (login_attempts, audit, phiên, user mới)", route)
	}
	ma, _ := httpx.StatusFor(err)
	return trongTapKhongDoi(r.ID, route, ma, "DTO")
}

// routeGhiAuth: "login" | "register" khi r là POST tới route đó, "" còn lại.
func routeGhiAuth(r golden.Request) string {
	if !strings.EqualFold(r.Method, http.MethodPost) {
		return ""
	}
	path := r.Path
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	m := mauRouteGhiAuth.FindStringSubmatch(path)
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

// laUrlencoded nhận diện theo media type của MỌI header Content-Type (khai
// tên header khác hoa thường): bỏ tham số và khoảng trắng, không phân biệt hoa
// thường. Nhận thừa an toàn (mục bị đỏ cho tới khi khai thanUrlencoded), nhận
// thiếu thì một thân urlencoded tới DTO của Nest trên dev.
func TestLaUrlencoded_NhanDien(t *testing.T) {
	for _, c := range []struct {
		ten     string
		headers map[string]string
		muon    bool
	}{
		{"đúng chữ", map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, true},
		{"hoa thường lẫn", map[string]string{"Content-Type": "Application/X-WWW-Form-URLEncoded"}, true},
		{"có charset", map[string]string{"Content-Type": "application/x-www-form-urlencoded; charset=latin1"}, true},
		{"charset không khoảng trắng", map[string]string{"Content-Type": "application/x-www-form-urlencoded;charset=utf-8"}, true},
		{"khoảng trắng hai đầu", map[string]string{"Content-Type": " \tapplication/x-www-form-urlencoded \t; charset=utf-8"}, true},
		{"tên header chữ thường", map[string]string{"content-type": "application/x-www-form-urlencoded"}, true},
		{"nhiều key: một json, một urlencoded", map[string]string{"Content-Type": "application/json",
			"content-type": "application/x-www-form-urlencoded", "X-Forwarded-For": "10.120.5.250"}, true},
		{"nhiều key: không key nào urlencoded", map[string]string{"Content-Type": "application/json",
			"CONTENT-TYPE": "text/plain", "Accept": "application/x-www-form-urlencoded"}, false},
		{"json", map[string]string{"Content-Type": "application/json; charset=utf-8"}, false},
		{"tiền tố dài hơn", map[string]string{"Content-Type": "application/x-www-form-urlencodedx"}, false},
		{"urlencoded nằm ở tham số", map[string]string{"Content-Type": "text/plain; application/x-www-form-urlencoded"}, false},
		{"không Content-Type", map[string]string{"X-Forwarded-For": "10.120.5.250"}, false},
	} {
		t.Run(c.ten, func(t *testing.T) {
			if got := laUrlencoded(golden.Request{ID: "thu", Method: http.MethodPost, Headers: c.headers}); got != c.muon {
				t.Errorf("laUrlencoded(%q) = %v, muốn %v", c.headers, got, c.muon)
			}
		})
	}
}

// Mục urlencoded trong thanUrlencoded, đúng byte thân, nhưng có
// Content-Encoding (bất kể giá trị hay hoa thường của tên header): đỏ — thân
// đã khẳng định là byte KHÔNG nén, body-parser của Nest giải nén trước khi qs
// parse nên thân Nest thấy có thể khác.
func TestYeuCauGoldenSong_Urlencoded_CoContentEncoding(t *testing.T) {
	for _, h := range []map[string]string{
		{"Content-Encoding": "gzip"},
		{"content-encoding": "identity"},
		{"CONTENT-ENCODING": "br"},
	} {
		headers := map[string]string{"Content-Type": "application/x-www-form-urlencoded", "X-Forwarded-For": "10.120.5.250"}
		for k, v := range h {
			headers[k] = v
		}
		r := golden.Request{ID: "auth-login-urlencoded", Method: http.MethodPost, Path: "/api/v1/auth/login",
			Body: thanUrlencoded["auth-login-urlencoded"].Than, Headers: headers}
		if err := kiemMucGoldenSong(t, r, routeGhiAuth(r)); err == nil || !strings.Contains(err.Error(), "Content-Encoding") {
			t.Errorf("%v: kiemMucGoldenSong = %v, muốn lỗi Content-Encoding", h, err)
		}
	}
}

// utf16LE: s mã hoá UTF-16LE (thân charset=utf-16le mà iconv-lite của Nest giải).
func utf16LE(s string) []byte {
	var b []byte
	for _, u := range utf16.Encode([]rune(s)) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return b
}

// Charset utf-16/32/7 và Content-Encoding br (ID-026): Go trả 500 ở
// body-parser, nhưng body-parser 2.2.2 của Nest GIẢI MÃ được (iconv-lite,
// zlib.createBrotliDecompress) rồi JSON.parse và chạy DTO — nên lớp chốt 1
// không được suy "dừng ở body-parser" từ lỗi của Go. Mục giả dưới (register
// UTF-16 email mới) là ca Nest TẠO user, phiên, audit trên dev. Chỉ mục trong
// thanGiaiMa (id cố định, đúng byte thân, thân Nest thấy trượt DTO) được qua.
// Charset không bắt đầu bằng "utf-" (latin1) thì Nest cũng 415 ⇒ 500 trước
// DTO, kể cả khi kèm br (charset xét trước Content-Encoding).
func TestYeuCauGoldenSong_GiaiMaNest_TheoDanhSach(t *testing.T) {
	const thanDangKy = `{"name":"Moi","email":"moi_utf16_b11@flashsale.test","password":"Fakepass456!"}`
	const thanDangNhap = `{"email":"a@b.co","password":"Fakepass456!"}`
	b64 := base64.StdEncoding.EncodeToString
	muc := func(id, path, ct, ce string, than []byte) golden.Request {
		h := map[string]string{"Content-Type": ct, "X-Forwarded-For": "10.120.5.251"}
		if ce != "" {
			h["Content-Encoding"] = ce
		}
		return golden.Request{ID: id, Method: http.MethodPost, Path: path, BodyB64: b64(than), Headers: h}
	}
	for _, tc := range []struct {
		ten string
		r   golden.Request
	}{
		{"register UTF-16LE email mới", muc("auth-register-utf16-gia", "/api/v1/auth/register",
			"application/json; charset=utf-16le", "", utf16LE(thanDangKy))},
		{"register charset UTF-16 viết hoa", muc("auth-register-utf16-hoa-gia", "/api/v1/auth/register",
			"application/json; charset=UTF-16", "", utf16LE(thanDangKy))},
		{"login Content-Encoding br", muc("auth-login-br-gia", "/api/v1/auth/login",
			"application/json", "br", []byte{0x0b, 0x02, 0x80})},
		{"login Content-Encoding BR hoa", muc("auth-login-br-hoa-gia", "/api/v1/auth/login",
			"application/json", "BR", []byte{0x0b, 0x02, 0x80})},
		{"login charset utf-32", muc("auth-login-utf32-gia", "/api/v1/auth/login",
			"application/json; charset=utf-32", "", []byte(thanDangNhap))},
		{"login charset utf-7", muc("auth-login-utf7-gia", "/api/v1/auth/login",
			"application/json; charset=utf-7", "", []byte(thanDangNhap))},
		// id trong id500KhongDoi: chỉ chốt giải mã chặn được.
		{"id trong id500KhongDoi, charset utf-16", muc("auth-login-charset-latin1", "/api/v1/auth/login",
			"application/json; charset=utf-16", "", utf16LE(thanDangNhap))},
	} {
		t.Run("đỏ: "+tc.ten, func(t *testing.T) {
			err := kiemMucGoldenSong(t, tc.r, routeGhiAuth(tc.r))
			if err == nil || !strings.Contains(err.Error(), "thanGiaiMa") {
				t.Fatalf("kiemMucGoldenSong = %v, muốn lỗi nêu thanGiaiMa — Nest giải thân rồi tới DTO, sẽ đổi trạng thái dev", err)
			}
		})
	}
	t.Run("qua: latin1 kèm br (Nest 415 ở charset, trước Content-Encoding)", func(t *testing.T) {
		r := muc("auth-login-charset-latin1", "/api/v1/auth/login", "application/json; charset=latin1", "br", []byte("{}"))
		if err := kiemMucGoldenSong(t, r, "login"); err != nil {
			t.Fatalf("kiemMucGoldenSong = %v, muốn qua", err)
		}
	})
	t.Run("qua: gzip hỏng (Nest cũng lỗi zlib)", func(t *testing.T) {
		r := muc("auth-login-110kb", "/api/v1/auth/login", "application/json", "gzip", []byte("khong-phai-gzip"))
		if err := kiemMucGoldenSong(t, r, "login"); err != nil {
			t.Fatalf("kiemMucGoldenSong = %v, muốn qua", err)
		}
	})

	const id = "auth-register-utf16-gia"
	than := utf16LE(`{"email":"x"}`)
	r := muc(id, "/api/v1/auth/register", "application/json; charset=utf-16le", "", than)
	khai := func(t *testing.T, k thanDaKhang) {
		thanGiaiMa[id] = k
		t.Cleanup(func() { delete(thanGiaiMa, id) })
	}
	t.Run("qua: id trong thanGiaiMa, thân Nest thấy trượt DTO", func(t *testing.T) {
		khai(t, thanDaKhang{Than: string(than), NestThay: `{"email":"x"}`})
		if err := kiemMucGoldenSong(t, r, "register"); err != nil {
			t.Fatalf("kiemMucGoldenSong = %v, muốn qua", err)
		}
	})
	t.Run("đỏ: id trong thanGiaiMa, thân khác thân đã khẳng định", func(t *testing.T) {
		khai(t, thanDaKhang{Than: string(utf16LE(`{"email":"y"}`)), NestThay: `{"email":"x"}`})
		if err := kiemMucGoldenSong(t, r, "register"); err == nil {
			t.Fatal("kiemMucGoldenSong qua dù thân khác thân đã khẳng định")
		}
	})
	t.Run("đỏ: id trong thanGiaiMa nhưng thân Nest thấy qua DTO", func(t *testing.T) {
		khai(t, thanDaKhang{Than: string(than), NestThay: thanDangKy})
		if err := kiemMucGoldenSong(t, r, "register"); err == nil || !strings.Contains(err.Error(), "QUA DTO") {
			t.Fatalf("kiemMucGoldenSong = %v, muốn lỗi QUA DTO", err)
		}
	})
}

// 500 của login, register có thể đến SAU bước đổi trạng thái (INCR
// login_attempts rồi Redis lỗi, user đã INSERT rồi audit lỗi…), nên chỉ mục
// trong id500KhongDoi — 500 đã biết đến từ body-parser hay isEmail ném — được
// coi là "không đổi trạng thái" (lớp 2: ID_500_KHONG_DOI của
// scripts/capture-golden.sh). Mục khác mà Go dự đoán 500 ⇒ đỏ.
func TestYeuCauGoldenSong_500ChiTheoDanhSach(t *testing.T) {
	muc := func(id, ct, than string) golden.Request {
		return golden.Request{ID: id, Method: http.MethodPost, Path: "/api/v1/auth/login", Body: than,
			Headers: map[string]string{"Content-Type": ct, "X-Forwarded-For": "10.120.5.252"}}
	}
	for _, tc := range []struct {
		ten string
		r   golden.Request
	}{
		{"charset latin1, id ngoài danh sách", muc("auth-login-latin1-gia", "application/json; charset=latin1", "{}")},
		{"email surrogate (isEmail ném), id ngoài danh sách", muc("auth-login-surrogate-gia", "application/json",
			`{"email":"a\ud800@b.co","password":"Fakepass456!"}`)},
	} {
		t.Run("đỏ: "+tc.ten, func(t *testing.T) {
			err := kiemMucGoldenSong(t, tc.r, "login")
			if err == nil || !strings.Contains(err.Error(), "id500KhongDoi") {
				t.Fatalf("kiemMucGoldenSong = %v, muốn lỗi nêu id500KhongDoi", err)
			}
		})
	}
	t.Run("qua: cùng thân, id trong danh sách", func(t *testing.T) {
		if err := kiemMucGoldenSong(t, muc("auth-login-charset-latin1", "application/json; charset=latin1", "{}"), "login"); err != nil {
			t.Fatalf("kiemMucGoldenSong = %v, muốn qua", err)
		}
	})
	t.Run("danh sách đúng năm mục 500 của golden sống", func(t *testing.T) {
		var co []string
		for _, id := range goldenSongLoginRegister {
			rec, err := golden.Load(id)
			if err != nil {
				t.Fatal(err)
			}
			if rec.Status == http.StatusInternalServerError {
				co = append(co, id)
			}
		}
		if slices.Sort(co); !slices.Equal(co, id500KhongDoi) {
			t.Errorf("golden sống 500: %q, id500KhongDoi: %q", co, id500KhongDoi)
		}
	})
}

// routeGhiAuth cắt path ở "?" hay "#" đầu tiên như parseurl của Express (mục
// "/api/v1/auth/login#x" vẫn tới route login); docYeuCauChup của test/golden
// và kiem_muc của script từ chối path absolute-form hay có "#" ở mục ghi.
func TestRouteGhiAuth_CatQueryVaFragment(t *testing.T) {
	for path, muon := range map[string]string{
		"/api/v1/auth/login":        "login",
		"/api/v1/auth/login#x":      "login",
		"/api/v1/auth/Register/#?a": "register",
		"/api/v1/auth/login?a#b":    "login",
		"/api/v1/auth/login?a/#":    "login",
		"/api/v1/auth/loginx#":      "",
		"/api/v1/auth/refresh#":     "",
	} {
		if got := routeGhiAuth(golden.Request{Method: http.MethodPost, Path: path}); got != muon {
			t.Errorf("routeGhiAuth(POST %q) = %q, muốn %q", path, got, muon)
		}
	}
}

// Hằng của lớp chốt 2 có hai bản: ở đây (mauRouteGhiAuth, statusKhongDoi,
// id500KhongDoi, emailGolden409) và ở scripts/capture-golden.sh
// (MAU_ROUTE_GHI_AUTH, STATUS_KHONG_DOI, ID_500_KHONG_DOI, EMAIL_GOLDEN_409).
// Test so đúng văn bản các dòng đó của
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
	ds500 := make([]string, 0, len(id500KhongDoi))
	for _, id := range id500KhongDoi {
		ds500 = append(ds500, "'"+id+"'")
	}
	dong := strings.Split(string(raw), "\n")
	for _, muon := range []string{
		"MAU_ROUTE_GHI_AUTH = re.compile(r'" + mau + "', re.IGNORECASE)",
		"STATUS_KHONG_DOI = {" + strings.Join(tap, ", ") + "}",
		"ID_500_KHONG_DOI = (" + strings.Join(ds500, ", ") + ")",
		"EMAIL_GOLDEN_409 = '" + emailGolden409 + "'",
	} {
		if !slices.Contains(dong, muon) {
			t.Errorf("scripts/capture-golden.sh không có dòng %q — hằng hai bên đã lệch", muon)
		}
	}
}
