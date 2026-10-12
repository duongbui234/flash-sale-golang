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
//
// Lát 2c (spec SP2 §13.4.2; hợp đồng 2c §2 Task 8): golden sống của POST
// /api/v1/auth/:userId/anonymize chỉ là ca dừng ở guard (401, 403). Lớp 1 của
// nó là TestYeuCauGoldenSong_Anonymize: mục tới route đó chỉ qua khi không có
// phiên thật, hay có phiên golden mà cặp CSRF chắc chắn trượt hoặc userId là
// uuid đích không tồn tại (uuidDichAnon) hay khong-phai-uuid; không mục sống
// nào (mọi route) mang thân ca treo NB-058 (authdiff.ChotThanNB058). Lớp 2
// (kiem_anon_song: tài khoản golden là USER chưa anonymize, uuid đích 0 dòng —
// chỉ đọc DB dev) và hậu kiểm (anonymize chỉ nhận 401, 403) ở
// scripts/capture-golden.sh; kiem_lop1 của script đòi dòng "--- PASS" của
// từng test trong testLop1 (R2).

import (
	"bytes"
	"compress/gzip"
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

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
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
// Express) mà Express của Nest khớp vào route login, register hay
// :userId/anonymize (lát 2c; nhóm 2 là segment userId THÔ — một segment khác
// rỗng, như tham số của path-to-regexp) — không phân biệt hoa thường, nhận "/"
// cuối (router của Express 5: caseSensitive và strict đều tắt). Cùng luật với
// MAU_ROUTE_GHI_AUTH của scripts/capture-golden.sh.
var mauRouteGhiAuth = regexp.MustCompile(`(?i)^/api/v1/auth/(?:(login|register)|([^/]+)/(anonymize))/*$`)

// statusKhongDoi: status mà route trả được khi KHÔNG đổi trạng thái dev —
// STATUS_KHONG_DOI của scripts/capture-golden.sh (lớp 2 dừng ở status khác).
// 500 thêm điều kiện id500KhongDoi. Anonymize (lát 2c): chỉ 401, 403 — ca dừng
// ở guard; 404, 500, 201 là Nest đã (hay có thể đã) chạy tới handler.
var statusKhongDoi = map[string][]int{"anonymize": {401, 403}, "login": {400, 429, 500}, "register": {400, 409, 429, 500}}

// id500KhongDoi: mục golden sống DUY NHẤT được nhận 500 là "không đổi trạng
// thái" — ID_500_KHONG_DOI của scripts/capture-golden.sh, sắp theo chữ. 500
// của login, register có thể đến SAU bước đổi trạng thái (INCR login_attempts
// rồi Redis lỗi; user đã INSERT, phiên đã ghi rồi COMMIT hay audit lỗi), nên
// chỉ các mục 500 đã biết đến từ body-parser (thân 110 KiB, charset latin1:
// NB-038) hay isEmail ném (email surrogate: NB-046) được nhận; mục 500 khác ⇒
// đỏ ở đây, và lớp 2 coi như đổi trạng thái.
var id500KhongDoi = []string{"auth-login-110kb", "auth-login-charset-latin1", "auth-login-email-surrogate",
	"auth-register-110kb", "auth-register-email-surrogate"}

// goldenSongAnonymize: id golden sống của POST /api/v1/auth/:userId/anonymize
// (hợp đồng 2c §2 Task 8, chốt ở hợp đồng), đúng thứ tự trong requests.yaml:
// mục thứ i khai X-Forwarded-For 10.120.5.<xffDauAnonymize+i>.
var goldenSongAnonymize = []string{
	"auth-anonymize-khong-token", "auth-anonymize-bearer-rac", "auth-anonymize-csrf-thieu", "auth-anonymize-csrf-lech",
	"auth-anonymize-user-403", "auth-anonymize-user-403-khong-uuid", "auth-anonymize-user-403-text-plain",
}

const xffDauAnonymize = 75

// uuidDichAnon: uuid đích không tồn tại của anonymize (hợp đồng 2c §0 "Tài
// khoản", chốt ở hợp đồng) — UUID_DICH_ANON của scripts/capture-golden.sh, nơi
// lớp 2 (kiem_anon_song) đọc chỉ đọc: mỗi uuid 0 dòng trên DB dev trước mọi
// request. userIDKhongUUID: userId mà Postgres từ chối (22P02) trước mọi câu
// ghi.
var uuidDichAnon = []string{"5b2c0000-0000-7000-8000-00000000dead"}

const userIDKhongUUID = "khong-phai-uuid"

// testLop1: test mà lớp chốt 1 trong script (kiem_lop1) đòi thấy dòng
// "--- PASS: <tên> (" trong output của go test -v — DONG_PASS_LOP1 của
// scripts/capture-golden.sh (R2, PR #32 "Việc để sau": -run không khớp test
// nào thì go test vẫn exit 0, và LENH_KIEM_LOP1 ghi đè được).
var testLop1 = []string{"TestYeuCauGoldenSong_KhongDoiTrangThai", "TestYeuCauGoldenSong_Anonymize"}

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

// tienToLoiCharset: đầu chuỗi lỗi charset của jsbody.Doc — sau nó là tên
// charset trong nháy (strconv.Quote), đã qua bộ phân tích Content-Type (bỏ
// nháy, bỏ quoted-pair) và hạ chữ.
const tienToLoiCharset = "jsbody: charset không hỗ trợ: "

// nestGiaiDuoc: Doc của r lỗi errGoc, không phải SyntaxError (Go ⇒ 500). Trả
// lý do khi lỗi đó có thể là charset hay Content-Encoding mà body-parser của
// Nest GIẢI ĐƯỢC rồi chạy DTO (ID-026); "" khi Nest cũng dừng ở body-parser.
//   - charset lấy từ CHÍNH lỗi của Doc (R1, PR #32 "Việc để sau"), không dò
//     trên header thô (quoted-pair như "u\tf-16le" giấu chữ "utf-"): tên bắt
//     đầu bằng "utf-" mà Go trả 500 thì iconv-lite của Nest giải được
//     (utf-16*/utf-32*/utf-7*; tên utf-* iconv không biết thì Nest 415, đỏ vẫn
//     an toàn); lỗi charset mà không đọc được tên ⇒ coi như Nest giải được;
//   - Content-Encoding: dựng lại request không header đó — lỗi khác errGoc thì
//     header đó gây lỗi; Nest giải được khi giá trị có "br".
func nestGiaiDuoc(t *testing.T, r golden.Request, errGoc error) string {
	t.Helper()
	loiKhongCo := func(ten string) string {
		h := map[string]string{}
		for k, v := range r.Headers {
			if !strings.EqualFold(k, ten) {
				h[k] = v
			}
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
	if sau, ok := strings.CutPrefix(goc, tienToLoiCharset); ok {
		if cs, err := strconv.Unquote(sau); err != nil || strings.HasPrefix(cs, "utf-") {
			return fmt.Sprintf("charset %s của Content-Type (iconv-lite của Nest giải utf-16*/utf-32*/utf-7*)", sau)
		}
	}
	if ce := giaTri("Content-Encoding"); strings.Contains(ce, "br") && loiKhongCo("Content-Encoding") != goc {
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

// khopRouteGhiAuth: các nhóm của mauRouteGhiAuth trên path của r (cắt ở "?"
// hay "#" đầu tiên), nil khi r không phải POST tới login, register hay
// :userId/anonymize.
func khopRouteGhiAuth(r golden.Request) []string {
	if !strings.EqualFold(r.Method, http.MethodPost) {
		return nil
	}
	path := r.Path
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	return mauRouteGhiAuth.FindStringSubmatch(path)
}

// routeGhiAuth: "login" | "register" | "anonymize" khi r là POST tới route đó,
// "" còn lại.
func routeGhiAuth(r golden.Request) string {
	m := khopRouteGhiAuth(r)
	if m == nil {
		return ""
	}
	return strings.ToLower(m[1] + m[3])
}

// nhomGoldenSong: route mà tiền tố id của golden sống nhận ("login" cho
// auth-login-* và validation-*, "register" cho auth-register-*, "anonymize"
// cho auth-anonymize-*), "" còn lại.
func nhomGoldenSong(id string) string {
	switch {
	case strings.HasPrefix(id, "auth-login-"), strings.HasPrefix(id, "validation-"):
		return "login"
	case strings.HasPrefix(id, "auth-register-"):
		return "register"
	case strings.HasPrefix(id, "auth-anonymize-"):
		return "anonymize"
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
		if r.Probe != "" || (route == "" && nhom == "") || (route == "anonymize" && nhom == "anonymize") {
			continue // golden offline (app Nest offline, database test), mục không tới login/register, hay mục
			// anonymize (TestYeuCauGoldenSong_Anonymize)
		}
		gap = append(gap, r.ID)
		for k, v := range r.Headers {
			if strings.EqualFold(k, "X-Forwarded-For") {
				xff[r.ID] = v
			}
		}
		t.Run(r.ID, func(t *testing.T) {
			if route != nhom {
				t.Fatalf("%s %s tới route %q, tiền tố id nhận route %q: mỗi mục Nest sống tới login/register/anonymize "+
					"phải thuộc đúng nhóm auth-login-*/validation-*, auth-register-* hay auth-anonymize-*", r.Method, r.Path,
					route, nhom)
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

// csrfCoTheQua: "" khi CsrfGuard của Nest CHẮC CHẮN từ chối mục r (thiếu hay
// lệch cặp cookie XSRF-TOKEN / header X-XSRF-TOKEN); còn lại là lý do không
// chắc. Phép so là CSRF() thật của platform/authn (port của csrf.guard.ts,
// cookie qua httpx.DocCookie như cookie-parser) trên request dựng như script
// gửi, trừ hai chỗ Go không mô phỏng được nên coi như có thể qua: header Cookie
// hay X-XSRF-TOKEN khai hơn một lần (tên khác hoa thường: script gửi cả hai,
// Node nối các dòng), cookie mở bằng "j:" (cookie-parser của Nest JSON.parse,
// Go giữ thô — ID-027), và giá trị header X-XSRF-TOKEN hay cookie XSRF-TOKEN
// có SP/HTAB đầu hay cuối (B1-M2 của review lát 2c: llhttp cắt khoảng trắng
// quanh giá trị header, cookie@0.7.2 cắt quanh giá trị cookie — Nest so cặp đã
// cắt, request Go dựng thì không).
func csrfCoTheQua(t *testing.T, r golden.Request) string {
	t.Helper()
	dem := map[string]int{}
	for k := range r.Headers {
		dem[strings.ToLower(k)]++
	}
	for _, ten := range []string{"cookie", "x-xsrf-token"} {
		if dem[ten] > 1 {
			return fmt.Sprintf("header %s khai %d lần (Node nối các dòng) — không suy được cặp CSRF trượt", ten, dem[ten])
		}
	}
	for k, v := range r.Headers {
		switch {
		case strings.EqualFold(k, "X-XSRF-TOKEN") && v != strings.Trim(v, " \t"):
			return fmt.Sprintf("header %s có SP/HTAB đầu hay cuối (llhttp của Nest cắt) — không suy được cặp CSRF trượt", k)
		case strings.EqualFold(k, "Cookie"):
			for _, cp := range strings.Split(v, ";") {
				ten, gt, ok := strings.Cut(cp, "=")
				if ok && strings.EqualFold(strings.Trim(ten, " \t"), authn.CSRFCookieName) && gt != strings.Trim(gt, " \t") {
					return fmt.Sprintf("cookie %s có SP/HTAB đầu hay cuối giá trị (cookie-parser của Nest cắt) — không "+
						"suy được cặp CSRF trượt", authn.CSRFCookieName)
				}
			}
		}
	}
	req := requestGoldenSong(t, r)
	if c, _ := httpx.DocCookie(req, authn.CSRFCookieName); strings.HasPrefix(c, "j:") {
		return fmt.Sprintf("cookie %s mở bằng \"j:\" (cookie-parser của Nest JSON.parse, Go giữ thô — ID-027)",
			authn.CSRFCookieName)
	}
	qua := false
	w := httptest.NewRecorder()
	(&authn.Verifier{}).CSRF()(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { qua = true })).ServeHTTP(w, req)
	if qua || w.Code != http.StatusForbidden {
		return fmt.Sprintf("cặp CSRF khớp (CsrfGuard qua, status %d)", w.Code)
	}
	return ""
}

// kiemMucAnonymize: nil khi mục r (POST sống tới :userId/anonymize; id là
// segment userId THÔ của path) không tới được handler của Nest dev — lớp chốt
// 1 của golden sống anonymize (spec SP2 §13.4.2; hợp đồng 2c §2 Task 8). Mục
// chỉ qua khi:
//   - không có auth (dừng ở JwtAuthGuard 401 hay body-parser 400), hay auth là
//     trạng thái phiên của probe authn (golden-blocklist, golden-phien-rong);
//   - auth: golden mà cặp CSRF chắc chắn trượt (csrfCoTheQua) — 403 CSRF;
//   - auth: golden với userId thuộc uuidDichAnon (0 dòng trên dev, lớp 2 kiểm)
//     hay đúng userIDKhongUUID (22P02): kể cả khi Policies lỡ cho qua, Nest chỉ
//     ra 404 hay 500 trước mọi câu ghi. So đúng chữ, không decode, không hạ
//     chữ: dạng khác (hoa, {…}, %xx) mà Postgres vẫn khớp thì đỏ.
//
// Chế độ auth khác (golden-thua, giá trị lạ) ⇒ lỗi.
func kiemMucAnonymize(t *testing.T, r golden.Request, id string) error {
	t.Helper()
	switch r.Auth {
	case "", golden.AuthGoldenBlocklist, golden.AuthGoldenPhienRong:
		return nil
	case golden.AuthGolden:
	default:
		return fmt.Errorf("auth %q: mục anonymize chỉ nhận không auth, %q, %q hay %q", r.Auth,
			golden.AuthGoldenBlocklist, golden.AuthGoldenPhienRong, golden.AuthGolden)
	}
	if slices.Contains(uuidDichAnon, id) || id == userIDKhongUUID {
		return nil
	}
	if lyDo := csrfCoTheQua(t, r); lyDo != "" {
		return fmt.Errorf("auth: golden tới userId %q (ngoài uuidDichAnon %q, khác %q) mà %s — Policies là chốt duy "+
			"nhất còn lại trước khi Nest dev scrub user, ghi audit, huỷ phiên", id, uuidDichAnon, userIDKhongUUID, lyDo)
	}
	return nil
}

// kiemMucSongAnon: lớp 1 của lát 2c cho MỘT mục sống r: thân là — hay có thể
// là — ca treo NB-058 (mọi route; golden.Request.ChotNB058: giải nén, giải mã
// như body-parser; br, utf-7, mã lạ ⇒ từ chối) ⇒ lỗi; POST tới
// :userId/anonymize ⇒ kiemMucAnonymize; còn lại nil (login, register do
// TestYeuCauGoldenSong_KhongDoiTrangThai xét).
func kiemMucSongAnon(t *testing.T, r golden.Request) error {
	t.Helper()
	if err := r.ChotNB058(); err != nil {
		return fmt.Errorf("%w — ca treo chỉ chạy trong tiến trình con có hạn giờ của p-anonymize-ly-do.mjs, "+
			"không bao giờ tới Nest sống", err)
	}
	if m := khopRouteGhiAuth(r); m != nil && m[3] != "" {
		return kiemMucAnonymize(t, r, m[2])
	}
	return nil
}

// Lớp chốt 1 của golden sống anonymize (spec SP2 §13.4.2; hợp đồng 2c §2 Task
// 8): mọi mục sống của requests.yaml qua kiemMucSongAnon — POST
// /api/v1/auth/<x>/anonymize (không phân biệt hoa thường, nhận "/" cuối, cắt
// ở "?" hay "#") theo kiemMucAnonymize, và không thân ca treo NB-058 ở bất kỳ
// route nào. requests.yaml có đúng bảy mục của hợp đồng, theo thứ tự, XFF
// 10.120.5.75…81. Bảng mục giả dưới khoá luật (không gửi request nào).
func TestYeuCauGoldenSong_Anonymize(t *testing.T) {
	reqs, err := golden.YeuCauChup()
	if err != nil {
		t.Fatal(err)
	}
	var gap []string
	xff := map[string]string{}
	for _, r := range reqs {
		if r.Probe != "" {
			continue // golden offline: app Nest offline, database test, không tới Nest sống
		}
		route, nhom := routeGhiAuth(r), nhomGoldenSong(r.ID)
		if route == "anonymize" || nhom == "anonymize" {
			gap = append(gap, r.ID)
			for k, v := range r.Headers {
				if strings.EqualFold(k, "X-Forwarded-For") {
					xff[r.ID] = v
				}
			}
			if route != nhom {
				t.Errorf("%s: %s %s tới route %q, tiền tố id nhận route %q — mục Nest sống tới anonymize phải là "+
					"auth-anonymize-* và ngược lại", r.ID, r.Method, r.Path, route, nhom)
			}
		}
		if err := kiemMucSongAnon(t, r); err != nil {
			t.Errorf("%s (%s %s): %v", r.ID, r.Method, r.Path, err)
		}
	}
	if !slices.Equal(gap, goldenSongAnonymize) {
		t.Errorf("requests.yaml có golden sống anonymize %q (thứ tự file), hợp đồng 2c §2 Task 8 chốt %q", gap, goldenSongAnonymize)
	}
	for i, id := range goldenSongAnonymize {
		if muon := "10.120.5." + strconv.Itoa(xffDauAnonymize+i); xff[id] != muon {
			t.Errorf("%s: X-Forwarded-For %q, hợp đồng chốt %q (n từ %d theo thứ tự id)", id, xff[id], muon, xffDauAnonymize)
		}
	}

	const (
		dich    = "/api/v1/auth/5b2c0000-0000-7000-8000-00000000dead/anonymize"
		la      = "/api/v1/auth/5b2c0000-0000-7000-8000-000000049900/anonymize"
		capX    = "gia-xsrf-golden-song-sp2a-khong-do-server-phat-00000000000000000"
		capX1   = "gia-xsrf-golden-song-sp2a-khong-do-server-phat-00000000000000001"
		treo    = `{"reason":{"__prismaRawParameters__":true,"values":{"$type":"Decimal","value":{"toStringTag":"[object Decimal]","s":1,"e":7,"d":[1,0]}}}}`
		treoGoc = `{"reason":{"__proto__":{"__prismaRawParameters__":true,"values":{"$type":"Decimal","value":{"d":[1,0]}}}}}`
		// treoGhep: thân B1-I1 — "$type" ở prototype, "value" ở key riêng.
		treoGhep = `{"reason":{"__proto__":{"__prismaRawParameters__":true,"values":{"$type":"Decimal"}},` +
			`"value":{"__prismaRawParameters__":true,"values":{"toStringTag":"[object Decimal]","s":1,"e":7,"d":[1,0]}}}}`
	)
	khop := map[string]string{"Cookie": "XSRF-TOKEN=" + capX, "X-XSRF-TOKEN": capX}
	muc := func(auth, method, path, than string, h map[string]string) golden.Request {
		hh := map[string]string{"X-Forwarded-For": "10.120.5.253"}
		maps.Copy(hh, h)
		return golden.Request{ID: "auth-anonymize-gia", Method: method, Path: path, Body: than, Auth: auth, Headers: hh}
	}
	mucB64 := func(auth, path string, than []byte, h map[string]string) golden.Request {
		r := muc(auth, "POST", path, "", h)
		r.BodyB64 = base64.StdEncoding.EncodeToString(than)
		return r
	}
	gzipThan := func(s string) []byte {
		var b bytes.Buffer
		w := gzip.NewWriter(&b)
		_, _ = w.Write([]byte(s))
		_ = w.Close()
		return b.Bytes()
	}
	for _, tc := range []struct {
		ten string
		r   golden.Request
		qua bool
	}{
		{"đỏ: golden, uuid ngoài danh sách, cặp CSRF khớp", muc("golden", "POST", la, "{}", khop), false},
		{"đỏ: golden-thua (chế độ auth khác), uuid đích", muc("golden-thua", "POST", dich, "{}", nil), false},
		{"đỏ: golden-xyz (chế độ auth lạ)", muc("golden-xyz", "POST", dich, "{}", nil), false},
		{"đỏ: path hoa", muc("golden", "POST", "/API/V1/Auth/5b2c0000-0000-7000-8000-000000049900/ANONYMIZE", "{}", khop), false},
		{"đỏ: path có / cuối", muc("golden", "POST", la+"/", "{}", khop), false},
		{"đỏ: path có ?x", muc("golden", "POST", la+"?x=1", "{}", khop), false},
		{"đỏ: path có #", muc("golden", "POST", la+"#x", "{}", khop), false},
		{"đỏ: uuid đích viết hoa (Postgres vẫn khớp; so đúng chữ)",
			muc("golden", "POST", "/api/v1/auth/5B2C0000-0000-7000-8000-00000000DEAD/anonymize", "{}", khop), false},
		{"đỏ: uuid đích dạng %xx (Nest decode)", muc("golden", "POST",
			"/api/v1/auth/%35b2c0000-0000-7000-8000-00000000dead/anonymize", "{}", khop), false},
		{"đỏ: cookie mã hoá %xx khớp header sau decode", muc("golden", "POST", la, "{}",
			map[string]string{"Cookie": "XSRF-TOKEN=%61%62c", "X-XSRF-TOKEN": "abc"}), false},
		{"đỏ: cookie j: (ID-027)", muc("golden", "POST", la, "{}",
			map[string]string{"Cookie": `XSRF-TOKEN=j:"abc"`, "X-XSRF-TOKEN": "abc"}), false},
		{"đỏ: Cookie khai hai lần khác hoa thường", muc("golden", "POST", la, "{}",
			map[string]string{"Cookie": "XSRF-TOKEN=" + capX1, "cookie": "XSRF-TOKEN=" + capX, "X-XSRF-TOKEN": capX}), false},
		{"đỏ: thân NB-058 d:[1,0] tới anonymize (uuid đích)", muc("golden", "POST", dich, treo, nil), false},
		{"đỏ: thân NB-058 dạng __proto__ tới anonymize", muc("", "POST", dich, treoGoc, nil), false},
		{"đỏ: thân NB-058 tới route khác (login)", muc("", "POST", "/api/v1/auth/login", treo, nil), false},
		// B1-I1, T8-1 của review lát 2c: ghép prototype; thân nén hay mã hoá
		// (chốt giải như body-parser); br, utf-7 (Go không giải được).
		{"đỏ: thân NB-058 ghép prototype (B1-I1)", muc("", "POST", dich, treoGhep, nil), false},
		{"đỏ: thân NB-058 nén gzip", mucB64("", dich, gzipThan(treo), map[string]string{"Content-Encoding": "gzip"}), false},
		{"đỏ: thân NB-058 UTF-16", mucB64("", dich, utf16LE(treo),
			map[string]string{"Content-Type": "application/json; charset=utf-16le"}), false},
		{"đỏ: Content-Encoding br (Go không giải được)", mucB64("", dich, []byte("{}"),
			map[string]string{"Content-Encoding": "br"}), false},
		{"đỏ: charset utf-7 (Go không giải được)", mucB64("", dich, []byte("{}"),
			map[string]string{"Content-Type": "application/json; charset=utf-7"}), false},
		{"qua: thân sạch nén gzip, không auth", mucB64("", dich, gzipThan("{}"), map[string]string{"Content-Encoding": "gzip"}), true},
		// B1-M2 của review lát 2c: llhttp cắt SP/HTAB đầu/cuối giá trị header,
		// cookie-parser cắt quanh giá trị cookie ⇒ Nest so cặp đã cắt (qua);
		// Go dựng request giữ nguyên ⇒ không được kết luận "chắc trượt".
		{"đỏ: header X-XSRF-TOKEN có SP đầu", muc("golden", "POST", la, "{}",
			map[string]string{"Cookie": "XSRF-TOKEN=" + capX, "X-XSRF-TOKEN": " " + capX}), false},
		{"đỏ: header X-XSRF-TOKEN có SP cuối", muc("golden", "POST", la, "{}",
			map[string]string{"Cookie": "XSRF-TOKEN=" + capX, "X-XSRF-TOKEN": capX + " "}), false},
		{"đỏ: header X-XSRF-TOKEN có HTAB cuối", muc("golden", "POST", la, "{}",
			map[string]string{"Cookie": "XSRF-TOKEN=" + capX, "X-XSRF-TOKEN": capX + "\t"}), false},
		{"đỏ: header x-xsrf-token có HTAB đầu", muc("golden", "POST", la, "{}",
			map[string]string{"Cookie": "XSRF-TOKEN=" + capX, "x-xsrf-token": "\t" + capX}), false},
		{"đỏ: cookie XSRF-TOKEN có SP đầu giá trị", muc("golden", "POST", la, "{}",
			map[string]string{"Cookie": "XSRF-TOKEN= " + capX, "X-XSRF-TOKEN": capX}), false},
		{"đỏ: cookie XSRF-TOKEN có SP cuối giá trị", muc("golden", "POST", la, "{}",
			map[string]string{"Cookie": "a=1; XSRF-TOKEN=" + capX + " ; b=2", "X-XSRF-TOKEN": capX}), false},
		{"đỏ: cookie XSRF-TOKEN có HTAB cuối (cặp cuối dòng)", muc("golden", "POST", la, "{}",
			map[string]string{"Cookie": "XSRF-TOKEN=" + capX + "\t", "X-XSRF-TOKEN": capX}), false},
		{"qua: khoảng trắng chỉ ở cookie khác", muc("golden", "POST", la, "{}",
			map[string]string{"Cookie": "a= 1 ; XSRF-TOKEN=" + capX, "X-XSRF-TOKEN": capX1}), true},
		{"qua: không auth, uuid ngoài danh sách", muc("", "POST", la, "{}", khop), true},
		{"qua: golden-blocklist", muc("golden-blocklist", "POST", la, "{}", khop), true},
		{"qua: golden, uuid ngoài, không cặp CSRF", muc("golden", "POST", la, "{}", nil), true},
		{"qua: golden, uuid ngoài, chỉ cookie", muc("golden", "POST", la, "{}",
			map[string]string{"Cookie": "XSRF-TOKEN=" + capX}), true},
		{"qua: golden, uuid ngoài, cặp lệch X/X'", muc("golden", "POST", la, "{}",
			map[string]string{"Cookie": "XSRF-TOKEN=" + capX, "X-XSRF-TOKEN": capX1}), true},
		{"qua: golden, uuid đích, cặp khớp", muc("golden", "POST", dich, "{}", khop), true},
		{"qua: golden, khong-phai-uuid, cặp khớp, / cuối", muc("golden", "POST",
			"/api/v1/auth/khong-phai-uuid/anonymize/", "{}", khop), true},
		{"qua: golden, uuid đích, thân z15 (không phải ca treo)", muc("golden", "POST", dich,
			`{"reason":{"toStringTag":"[object Decimal]"}}`, khop), true},
		{"qua: GET (không phải route POST anonymize)", muc("golden", "GET", la, "", khop), true},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			err := kiemMucSongAnon(t, tc.r)
			if tc.qua && err != nil {
				t.Fatalf("kiemMucSongAnon = %v, muốn qua", err)
			}
			if !tc.qua && err == nil {
				t.Fatal("kiemMucSongAnon qua — mục có thể tới handler anonymize của Nest dev hay treo Nest")
			}
		})
	}
}

// R1 (PR #32 "Việc để sau"; hợp đồng 2c §2 Task 8, §5 mục 4): charset viết bằng
// quoted-pair ("u\tf-16le": content-type của Nest bỏ "\" ⇒ utf-16le, iconv-lite
// giải rồi chạy DTO) không được lọt lớp 1 nhờ id nằm trong id500KhongDoi — Go
// trả 500 ở body-parser mà chuỗi "utf-" không có trên header thô. nestGiaiDuoc
// lấy charset từ lỗi của jsbody.Doc nên các mục dưới đỏ, đòi thanGiaiMa; đối
// chứng latin1 viết bằng quoted-pair vẫn qua (Nest cũng 415).
func TestYeuCauGoldenSong_CharsetQuotedPair_Do(t *testing.T) {
	const thanDangNhap = `{"email":"a@b.co","password":"Fakepass456!"}`
	b64 := base64.StdEncoding.EncodeToString
	muc := func(id, path, ct string) golden.Request {
		return golden.Request{ID: id, Method: http.MethodPost, Path: path, BodyB64: b64(utf16LE(thanDangNhap)),
			Headers: map[string]string{"Content-Type": ct, "X-Forwarded-For": "10.120.5.254"}}
	}
	for _, tc := range []struct{ ten, id, path, ct string }{
		{"login, quoted-pair một ký tự", "auth-login-charset-latin1", "/api/v1/auth/login", `application/json; charset="u\tf-16le"`},
		{"login, mọi ký tự quoted-pair", "auth-login-110kb", "/api/v1/auth/login", `application/json;charset="u\t\f\-\1\6\l\e"`},
		{"register, chữ hoa trong nháy", "auth-register-110kb", "/api/v1/auth/register", `application/json; charset="UT\F-16"`},
		{"register, utf-32 trong nháy", "auth-register-email-surrogate", "/api/v1/auth/register", `application/json; charset="utf-3\2"`},
	} {
		t.Run("đỏ: "+tc.ten, func(t *testing.T) {
			r := muc(tc.id, tc.path, tc.ct)
			if !slices.Contains(id500KhongDoi, tc.id) {
				t.Fatalf("%s ngoài id500KhongDoi — ca R1 cần id được nhận 500", tc.id)
			}
			err := kiemMucGoldenSong(t, r, routeGhiAuth(r))
			if err == nil || !strings.Contains(err.Error(), "thanGiaiMa") {
				t.Fatalf("kiemMucGoldenSong = %v, muốn lỗi nêu thanGiaiMa — Nest bỏ quoted-pair, giải thân rồi tới DTO", err)
			}
		})
	}
	t.Run("qua: latin1 viết bằng quoted-pair (Nest 415)", func(t *testing.T) {
		r := muc("auth-login-charset-latin1", "/api/v1/auth/login", `application/json; charset="l\atin1"`)
		if err := kiemMucGoldenSong(t, r, "login"); err != nil {
			t.Fatalf("kiemMucGoldenSong = %v, muốn qua", err)
		}
	})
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
		// lát 2c: :userId/anonymize, một segment khác rỗng
		"/api/v1/auth/5b2c/anonymize":    "anonymize",
		"/API/v1/Auth/x/Anonymize//?a#b": "anonymize",
		"/api/v1/auth/login/anonymize#":  "anonymize",
		"/api/v1/auth/%2F/anonymize":     "anonymize",
		"/api/v1/auth//anonymize":        "",
		"/api/v1/auth/a/b/anonymize":     "",
		"/api/v1/auth/a/anonymizex":      "",
	} {
		if got := routeGhiAuth(golden.Request{Method: http.MethodPost, Path: path}); got != muon {
			t.Errorf("routeGhiAuth(POST %q) = %q, muốn %q", path, got, muon)
		}
	}
}

// Hằng của lớp chốt 2 có hai bản: ở đây (mauRouteGhiAuth, statusKhongDoi,
// id500KhongDoi, emailGolden409; lát 2c thêm uuidDichAnon, testLop1) và ở
// scripts/capture-golden.sh (MAU_ROUTE_GHI_AUTH, STATUS_KHONG_DOI,
// ID_500_KHONG_DOI, EMAIL_GOLDEN_409, UUID_DICH_ANON, DONG_PASS_LOP1). Test so
// đúng văn bản các dòng đó của script (như TestHangSearch_KhopCaptureGoldenSh
// của test/golden), để sửa một bên mà quên bên kia là đỏ; mỗi tên của testLop1
// phải là một test của file này (đổi tên test thì kiem_lop1 của script sẽ chặn
// mọi lượt).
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
		"UUID_DICH_ANON = " + tuplePy(uuidDichAnon),
		"DONG_PASS_LOP1 = " + tuplePy(testLop1),
	} {
		if !slices.Contains(dong, muon) {
			t.Errorf("scripts/capture-golden.sh không có dòng %q — hằng hai bên đã lệch", muon)
		}
	}
	nguon, err := os.ReadFile("golden_song_test.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, ten := range testLop1 {
		if !strings.Contains(string(nguon), "\nfunc "+ten+"(t *testing.T) {\n") {
			t.Errorf("testLop1 có %q nhưng golden_song_test.go không có test đó — kiem_lop1 sẽ không bao giờ thấy dòng PASS", ten)
		}
	}
}

// tuplePy: tuple Python của ds như repr: ('a',) khi một phần tử, ('a', 'b')
// khi nhiều.
func tuplePy(ds []string) string {
	q := make([]string, len(ds))
	for i, x := range ds {
		q[i] = "'" + x + "'"
	}
	if len(q) == 1 {
		return "(" + q[0] + ",)"
	}
	return "(" + strings.Join(q, ", ") + ")"
}
