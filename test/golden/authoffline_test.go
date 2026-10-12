package golden

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/ddevtk/flash-sale-golang/test/shadow/authdiff"
)

// mucOffHopLe: một mục probe auth-offline đủ trường, hợp lệ (phần sau
// "- id: auth-off-thu\n").
const mucOffHopLe = `  method: POST
  path: /api/v1/auth/refresh
  probe: auth-offline
  headers:
    X-Forwarded-For: '10.121.0.9'
    X-Correlation-ID: golden-off-thu
  dongHo: 1791170432250
  hangDoi: {hex32: [c001c001c001c001c001c001c001c001c001c001c001c001c001c001c001c001]}
  truoc:
    - login:
        email: user_049941@flashsale.com
        hangDoi: {uuid: ['5b2c51d0-0000-4000-8000-000000000100']}
        dongHo: 1791170430250
    - tienDongHo: 1000
    - refresh:
        lap: 2
    - logout:
        dongHo: 1791170431250
        khongCSRF: true
    - redisSet:
        key: 'session:x'
        value: '5'
        ex: 60
    - redisDel:
        key: 'perms:USER'
    - xoaUser:
        id: 5b2c0000-0000-7000-8000-000000049941
  token:
    noi: cookie
    loai: refresh
    sub: '5b2c0000-0000-7000-8000-000000049941'
    sid: '5b2c51d0-0000-4000-8000-000000000100'
    tokenType: refresh
    ky: refresh
    alg: HS256
    iat: 1791170430
    exp: 1791775230
`

// mucOff2bHopLe: một mục probe auth-offline lát 2b (login) đủ năm bước mới,
// hợp lệ (phần sau "- id: auth-off-login-thu\n").
const mucOff2bHopLe = `  method: POST
  path: /api/v1/auth/login
  probe: auth-offline
  headers:
    X-Forwarded-For: '10.121.0.99'
    X-Correlation-ID: golden-off-login-thu
  body: '{"email":"user_049941@flashsale.com","password":"«matkhau»","x":"«matkhau-dai»"}'
  dongHo: 1791260060250
  hangDoi: {uuid: ['5b2c51d0-0000-4000-8000-000000002b01'], hex32: [b001b001b001b001b001b001b001b001b001b001b001b001b001b001b001b001]}
  truoc:
    - redisLenh: [HSET, 'tb:login:10.121.0.99', tokens, '0', updated, '1791260000250']
    - suaUser:
        id: 5b2c0000-0000-7000-8000-000000049941
        status: 0
        deleted: 1
        password: giu-cho-khong-phai-bcrypt
    - idUserMoi: 5b2c0000-0000-7000-8000-00000000b201
    - commitLoi: true
    - tienDongHo: 1791260000250
    - loginSai:
        email: user_049941@flashsale.com
        lap: 5
`

func TestDocYeuCauChup_AuthOfflineHopLe(t *testing.T) {
	reqs, err := docYeuCauChup([]byte("- id: auth-off-thu\n" + mucOffHopLe))
	if err != nil {
		t.Fatal(err)
	}
	r := reqs[0]
	if !r.LaGoldenAuthOffline() || r.LaGoldenAuthSong() || r.ReplayOCmdAPI() || r.MoiTruongProduction() {
		t.Errorf("LaGoldenAuthOffline %v, LaGoldenAuthSong %v, ReplayOCmdAPI %v, MoiTruongProduction %v; muốn true, false, false, false",
			r.LaGoldenAuthOffline(), r.LaGoldenAuthSong(), r.ReplayOCmdAPI(), r.MoiTruongProduction())
	}
	if r.DongHo != 1791170432250 || len(r.HangDoi.Hex32) != 1 || len(r.Truoc) != 7 || r.Token == nil ||
		r.Truoc[0].Login.HangDoi.UUID[0] != "5b2c51d0-0000-4000-8000-000000000100" || r.Truoc[1].TienDongHo != 1000 ||
		r.Truoc[2].Refresh.Lap != 2 || !r.Truoc[3].Logout.KhongCSRF || r.Truoc[4].RedisSet.Ex != 60 ||
		r.Truoc[5].RedisDel.Key != "perms:USER" || r.Truoc[6].XoaUser.ID != "5b2c0000-0000-7000-8000-000000049941" ||
		*r.Token.Iat != 1791170430 || *r.Token.Exp != 1791775230 {
		t.Errorf("đọc sai: %+v", r)
	}
	prod, err := docYeuCauChup([]byte("- id: auth-off-prod-thu\n" + mucOffHopLe))
	if err != nil || !prod[0].MoiTruongProduction() {
		t.Errorf("auth-off-prod-thu: %v, MoiTruongProduction = %v", err, err == nil && prod[0].MoiTruongProduction())
	}

	// Lát 2b: login/register, năm bước mới, dấu thay mật khẩu trong body.
	r2b, err := docYeuCauChup([]byte("- id: auth-off-login-thu\n" + mucOff2bHopLe))
	if err != nil {
		t.Fatal(err)
	}
	b := r2b[0].Truoc
	if !r2b[0].LaRouteLat2b() || r2b[0].KhongXFF() || len(b) != 6 || !slices.Equal(b[0].RedisLenh, []string{"HSET", "tb:login:10.121.0.99",
		"tokens", "0", "updated", "1791260000250"}) || b[1].SuaUser.ID != "5b2c0000-0000-7000-8000-000000049941" ||
		*b[1].SuaUser.Status != 0 || *b[1].SuaUser.Deleted != 1 || *b[1].SuaUser.Password != "giu-cho-khong-phai-bcrypt" ||
		b[2].IDUserMoi != "5b2c0000-0000-7000-8000-00000000b201" || !b[3].CommitLoi || b[4].TienDongHo != 1791260000250 ||
		b[5].LoginSai.Email != "user_049941@flashsale.com" || b[5].LoginSai.Lap != 5 {
		t.Errorf("đọc sai mục 2b: %+v", r2b[0])
	}
	for _, p := range []string{PathAuthRegister, PathAuthRefresh, PathAuthLogout} {
		if _, err := docYeuCauChup([]byte("- id: auth-off-login-thu\n" + strings.Replace(mucOff2bHopLe, PathAuthLogin, p, 1))); err != nil {
			t.Errorf("path %s: %v", p, err)
		}
	}
	// Hậu tố -khong-xff: mục duy nhất gửi không X-Forwarded-For.
	kx, err := docYeuCauChup([]byte("- id: auth-off-login-khong-xff\n" +
		strings.Replace(strings.Replace(mucOff2bHopLe, "    X-Forwarded-For: '10.121.0.99'\n", "", 1), "10.121.0.99", "khong-xff", -1)))
	if err != nil || !kx[0].KhongXFF() {
		t.Errorf("auth-off-login-khong-xff không XFF: %v", err)
	}
}

func TestDocYeuCauChup_AuthOfflineSaiLuat(t *testing.T) {
	thay := func(cu, moi string) string {
		if strings.Count(mucOffHopLe, cu) != 1 {
			t.Fatalf("mẫu thay %q không khớp đúng một lần", cu)
		}
		return strings.Replace(mucOffHopLe, cu, moi, 1)
	}
	for _, tc := range []struct {
		name string
		id   string
		muc  string
		loi  string
	}{
		{"id không tiền tố auth-off-", "auth-thu", mucOffHopLe, `id phải bắt đầu bằng "auth-off-"`},
		{"tiền tố auth-off- không probe", "auth-off-thu", thay("  probe: auth-offline\n", ""),
			`id tiền tố "auth-off-" cần probe "auth-offline"`},
		{"GET", "auth-off-thu", thay("method: POST", "method: GET"), "chỉ chụp POST"},
		{"path khác", "auth-off-thu", thay("path: /api/v1/auth/refresh", "path: /api/v1/auth/me"), "chỉ chụp POST"},
		{"dongHo vắng", "auth-off-thu", thay("  dongHo: 1791170432250\n", ""), "dongHo"},
		{"kèm auth", "auth-off-thu", thay("  probe: auth-offline\n", "  probe: auth-offline\n  auth: golden\n"), "không được kèm auth"},
		{"kèm fixture", "auth-off-thu", thay("  probe: auth-offline\n", "  probe: auth-offline\n  fixture: [iam.users]\n"),
			"không được kèm fixture"},
		{"thiếu X-Correlation-ID", "auth-off-thu", thay("    X-Correlation-ID: golden-off-thu\n", ""), "X-Correlation-ID"},
		{"hai X-Correlation-ID", "auth-off-thu", thay("    X-Correlation-ID: golden-off-thu\n",
			"    X-Correlation-ID: golden-off-thu\n    x-correlation-id: khac\n"), "X-Correlation-ID"},
		{"XFF ngoài dải", "auth-off-thu", thay("'10.121.0.9'", "'10.121.1.9'"), "10.121.0.<n>"},
		{"XFF vắng", "auth-off-thu", thay("    X-Forwarded-For: '10.121.0.9'\n", ""), "10.121.0.<n>"},
		{"uuid hoa", "auth-off-thu", thay("'5b2c51d0-0000-4000-8000-000000000100']}", "'5B2C51D0-0000-4000-8000-000000000100']}"),
			"không phải UUID chữ thường"},
		{"hex32 sai", "auth-off-thu", thay("c001c001c001c001c001c001c001c001c001c001c001c001c001c001c001c001", "c001"), "64 hex thường"},
		{"bước hai trường", "auth-off-thu", thay("    - tienDongHo: 1000\n", "    - tienDongHo: 1000\n      redisDel: {key: a}\n"),
			"cần đúng một trường"},
		{"bước rỗng", "auth-off-thu", thay("    - tienDongHo: 1000\n", "    - {}\n"), "cần đúng một trường"},
		{"login thiếu sid", "auth-off-thu", thay("        hangDoi: {uuid: ['5b2c51d0-0000-4000-8000-000000000100']}\n", ""),
			"hangDoi.uuid đúng một sid"},
		{"đồng hồ lùi", "auth-off-thu", thay("        dongHo: 1791170431250\n", "        dongHo: 1791170430000\n"), "không lùi"},
		{"dongHo đích trước bước dựng", "auth-off-thu", thay("  dongHo: 1791170432250\n", "  dongHo: 1791170431000\n"),
			"nhỏ hơn đồng hồ sau các bước dựng"},
		{"tienDongHo âm", "auth-off-thu", thay("    - tienDongHo: 1000\n", "    - tienDongHo: -5\n"), "tienDongHo -5 < 0"},
		{"lap âm", "auth-off-thu", thay("        lap: 2\n", "        lap: -1\n"), "lap -1 < 0"},
		{"redisSet thiếu key", "auth-off-thu", thay("        key: 'session:x'\n", ""), "redisSet: cần key"},
		{"xoaUser id sai", "auth-off-thu", thay("        id: 5b2c0000-0000-7000-8000-000000049941\n", "        id: abc\n"),
			"xoaUser: id"},
		{"token noi lạ", "auth-off-thu", thay("    noi: cookie\n", "    noi: than\n"), "token: noi"},
		{"token alg none", "auth-off-thu", thay("    alg: HS256\n", "    alg: none\n"), "token: noi"},
		{"token refresh có role", "auth-off-thu", thay("    loai: refresh\n", "    loai: refresh\n    role: USER\n"),
			"loai refresh không có claim role"},
		{"claim có nháy kép", "auth-off-thu", thay("    tokenType: refresh\n", "    tokenType: 'a\"b'\n"), "ASCII in được"},
		{"token cookie kèm header Cookie", "auth-off-thu", thay("    X-Correlation-ID: golden-off-thu\n",
			"    X-Correlation-ID: golden-off-thu\n    cookie: 'a=b'\n"), "headers không được khai Cookie"},
		{"token sha256 khai tay", "auth-off-thu", thay("    exp: 1791775230\n", "    exp: 1791775230\n    sha256: "+
			strings.Repeat("a", 64)+"\n"), "token.sha256 do scripts/capture-golden.sh ghi"},
		{"dongHo không probe", "khac", "  method: POST\n  path: /x\n  dongHo: 5\n", `dongHo chỉ đi cùng probe "auth-offline"`},
		{"token không probe", "khac", "  method: POST\n  path: /x\n  token: {noi: cookie}\n", `token chỉ đi cùng probe "auth-offline"`},
		{"XFF 10.121.0 ở mục không probe", "khac", "  method: GET\n  path: /x\n  headers:\n    X-Forwarded-For: 10.121.0.5\n",
			"thuộc dải 10.121.0.0/24"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reqs, err := docYeuCauChup([]byte("- id: " + tc.id + "\n" + tc.muc))
			if err == nil {
				t.Fatalf("không báo lỗi; đọc được %+v", reqs)
			}
			if !strings.Contains(err.Error(), tc.loi) {
				t.Errorf("lỗi = %v; muốn chứa %q", err, tc.loi)
			}
		})
	}
	thay2b := func(cu, moi string) string {
		if strings.Count(mucOff2bHopLe, cu) != 1 {
			t.Fatalf("mẫu thay %q không khớp đúng một lần", cu)
		}
		return strings.Replace(mucOff2bHopLe, cu, moi, 1)
	}
	for _, tc := range []struct{ name, id, muc, loi string }{
		{"redisLenh rỗng", "auth-off-login-thu", thay2b("    - redisLenh: [HSET, 'tb:login:10.121.0.99', tokens, '0', updated, '1791260000250']\n",
			"    - redisLenh: ['']\n"), "redisLenh: cần [tên lệnh"},
		{"redisLenh FLUSHDB", "auth-off-login-thu", thay2b("    - redisLenh: [HSET, 'tb:login:10.121.0.99', tokens, '0', updated, '1791260000250']\n",
			"    - redisLenh: [FLUSHDB]\n"), `redisLenh: lệnh "FLUSHDB" không thuộc`},
		{"redisLenh SELECT", "auth-off-login-thu", thay2b("    - redisLenh: [HSET, 'tb:login:10.121.0.99', tokens, '0', updated, '1791260000250']\n",
			"    - redisLenh: [SELECT, '0']\n"), `redisLenh: lệnh "SELECT" không thuộc`},
		{"redisLenh EVAL", "auth-off-login-thu", thay2b("    - redisLenh: [HSET, 'tb:login:10.121.0.99', tokens, '0', updated, '1791260000250']\n",
			"    - redisLenh: [EVAL, 'return 1', '0']\n"), `redisLenh: lệnh "EVAL" không thuộc`},
		{"redisLenh chữ thường", "auth-off-login-thu", thay2b("    - redisLenh: [HSET, 'tb:login:10.121.0.99', tokens, '0', updated, '1791260000250']\n",
			"    - redisLenh: [hset, 'tb:login:10.121.0.99', tokens, '0']\n"), `redisLenh: lệnh "hset" không thuộc`},
		{"suaUser không cột", "auth-off-login-thu", thay2b("        status: 0\n        deleted: 1\n        password: giu-cho-khong-phai-bcrypt\n", ""),
			"suaUser: cần ít nhất một cột"},
		{"suaUser password có khoảng trắng", "auth-off-login-thu", thay2b("password: giu-cho-khong-phai-bcrypt", "password: 'a b'"),
			"suaUser: password chỉ nhận chuỗi giữ chỗ"},
		{"suaUser password mở đầu $", "auth-off-login-thu", thay2b("password: giu-cho-khong-phai-bcrypt", "password: '$x'"),
			"suaUser: password chỉ nhận chuỗi giữ chỗ"},
		{"suaUser id sai", "auth-off-login-thu", thay2b("        id: 5b2c0000-0000-7000-8000-000000049941\n", "        id: abc\n"),
			"suaUser: id"},
		{"idUserMoi hoa", "auth-off-login-thu", thay2b("idUserMoi: 5b2c0000-0000-7000-8000-00000000b201", "idUserMoi: 5B2C0000-0000-7000-8000-00000000B201"),
			"idUserMoi"},
		{"loginSai lap âm", "auth-off-login-thu", thay2b("        lap: 5\n", "        lap: -1\n"), "loginSai: cần email và lap ≥ 0"},
		{"loginSai thiếu email", "auth-off-login-thu", thay2b("        email: user_049941@flashsale.com\n        lap: 5\n", "        lap: 5\n"),
			"loginSai: cần email"},
		{"loginSai khi đồng hồ chưa đặt", "auth-off-login-thu", "  method: POST\n  path: /api/v1/auth/login\n  probe: auth-offline\n" +
			"  headers:\n    X-Forwarded-For: '10.121.0.98'\n    X-Correlation-ID: g\n  dongHo: 5\n" +
			"  truoc:\n    - loginSai: {email: a@b.co}\n", "phải > 0"},
		{"bước hai trường 2b", "auth-off-login-thu", thay2b("    - commitLoi: true\n", "    - {commitLoi: true, loginSai: {email: a}}\n"),
			"cần đúng một trường"},
		{"dấu mật khẩu trong header", "auth-off-login-thu", thay2b("    X-Correlation-ID: golden-off-login-thu\n",
			"    X-Correlation-ID: golden-off-login-thu\n    X-Thu: '«matkhau»'\n"), "chỉ được nằm trong body văn bản, có trong header"},
		{"dấu mật khẩu trong bodyB64", "auth-off-login-thu", thay2b(`  body: '{"email":"user_049941@flashsale.com","password":"«matkhau»","x":"«matkhau-dai»"}'`,
			"  bodyB64: "+base64.StdEncoding.EncodeToString([]byte(`{"password":"«matkhau»"}`))), "có trong bodyB64"},
		{"dấu mật khẩu trong bước dựng", "auth-off-login-thu", thay2b("        email: user_049941@flashsale.com\n        lap: 5\n",
			"        email: '«matkhau-dai»'\n        lap: 5\n"), "có trong truoc"},
		{"khong-xff mà có XFF", "auth-off-login-khong-xff", mucOff2bHopLe, `không được khai X-Forwarded-For`},
		{"không hậu tố khong-xff mà thiếu XFF", "auth-off-login-thu", thay2b("    X-Forwarded-For: '10.121.0.99'\n", ""), "10.121.0.<n>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reqs, err := docYeuCauChup([]byte("- id: " + tc.id + "\n" + tc.muc))
			if err == nil {
				t.Fatalf("không báo lỗi; đọc được %+v", reqs)
			}
			if !strings.Contains(err.Error(), tc.loi) {
				t.Errorf("lỗi = %v; muốn chứa %q", err, tc.loi)
			}
		})
	}
	// Hai mục offline cùng một X-Forwarded-For.
	hai := "- id: auth-off-a\n" + mucOffHopLe + "- id: auth-off-b\n" + strings.Replace(mucOffHopLe, "golden-off-thu", "golden-off-b", 1)
	if _, err := docYeuCauChup([]byte(hai)); err == nil || !strings.Contains(err.Error(), "đã dùng ở mục") {
		t.Errorf("hai mục cùng XFF: %v", err)
	}
}

func TestTokenGia_HeaderPayloadVaSecret(t *testing.T) {
	so := func(v int64) *int64 { return &v }
	for _, tc := range []struct {
		t               TokenGia
		header, payload string
		secret          string
	}{
		{TokenGia{Loai: "access", Sub: "u", Role: "USER", SID: "s", TokenType: "access", Ky: "access", Alg: "HS256", Iat: so(10), Exp: so(910)},
			`{"alg":"HS256","typ":"JWT"}`, `{"sub":"u","role":"USER","sid":"s","tokenType":"access","iat":10,"exp":910}`, "A"},
		{TokenGia{Loai: "refresh", Sub: "u", SID: "s", TokenType: "refresh", Ky: "refresh", Alg: "HS512", Iat: so(10), Exp: so(604810)},
			`{"alg":"HS512","typ":"JWT"}`, `{"sub":"u","sid":"s","tokenType":"refresh","iat":10,"exp":604810}`, "R"},
		{TokenGia{Loai: "refresh", Sub: "u", TokenType: "refresh", Ky: "khac", Alg: "HS384"},
			`{"alg":"HS384","typ":"JWT"}`, `{"sub":"u","tokenType":"refresh"}`, KhoaKyKhac},
		{TokenGia{Loai: "access", Ky: "access", Alg: "HS256"}, `{"alg":"HS256","typ":"JWT"}`, `{}`, "A"},
	} {
		h, p := tc.t.HeaderPayload()
		s, err := tc.t.Secret("A", "R")
		if string(h) != tc.header || string(p) != tc.payload || err != nil || s != tc.secret {
			t.Errorf("%+v: header %s, payload %s, secret %q (%v); muốn %s, %s, %q", tc.t, h, p, s, err, tc.header, tc.payload, tc.secret)
		}
		if !json.Valid(p) {
			t.Errorf("payload %s không phải JSON", p)
		}
	}
	if _, err := (TokenGia{Ky: "dev"}).Secret("A", "R"); err == nil {
		t.Error("Secret với ky lạ không báo lỗi")
	}
}

// TestTokenGia_RoleJSON_HeaderPayload: claim role dựng từ RoleJSON (byte JSON
// thô ""/null/số/true/false, đặt cả khi falsy) đúng vị trí giữa sub và sid;
// Role (chuỗi) khi không có RoleJSON; vắng cả hai ⇒ không claim role (lát 2c,
// spec SP2 §13.4.3). RoleJSONRaw mở một lớp chuỗi (YAML/golden lưu "null",
// "5", "\"\"") ra byte thô; kiemTokenGia giới hạn tập.
func TestTokenGia_RoleJSON_HeaderPayload(t *testing.T) {
	base := func(rj string, role string) TokenGia {
		return TokenGia{Noi: "bearer", Loai: "access", Sub: "u", Role: role, RoleJSON: RoleJSONRaw(rj),
			SID: "s", TokenType: "access", Ky: "access", Alg: "HS256"}
	}
	for _, tc := range []struct {
		ten     string
		t       TokenGia
		payload string
	}{
		{"roleJSON rỗng (\"\")", base(`""`, ""), `{"sub":"u","role":"","sid":"s","tokenType":"access"}`},
		{"roleJSON null", base("null", ""), `{"sub":"u","role":null,"sid":"s","tokenType":"access"}`},
		{"roleJSON số", base("5", ""), `{"sub":"u","role":5,"sid":"s","tokenType":"access"}`},
		{"roleJSON true", base("true", ""), `{"sub":"u","role":true,"sid":"s","tokenType":"access"}`},
		{"role chuỗi (không roleJSON)", base("", "ADMIN"), `{"sub":"u","role":"ADMIN","sid":"s","tokenType":"access"}`},
		{"vắng cả hai (role-vang)", base("", ""), `{"sub":"u","sid":"s","tokenType":"access"}`},
	} {
		if _, p := tc.t.HeaderPayload(); string(p) != tc.payload {
			t.Errorf("%s: payload %s, muốn %s", tc.ten, p, tc.payload)
		}
	}
	// kiemTokenGia: roleJSON chỉ nhận "", null, số, true, false; có roleJSON ⇒
	// Role rỗng; refresh không có claim role.
	hopLe := func(rj, role, loai string) error {
		r := Request{Probe: ProbeAuthOffline, ID: "auth-off-thu", Method: "POST", Path: PathAuthLogin, DongHo: 1,
			Headers: map[string]string{"X-Correlation-ID": "c"},
			Token: &TokenGia{Noi: "bearer", Loai: loai, Sub: "u", Role: role, RoleJSON: RoleJSONRaw(rj),
				TokenType: "access", Ky: "access", Alg: "HS256"}}
		return kiemTokenGia(r)
	}
	for _, rj := range []string{`""`, "null", "true", "false", "5", "-32000", "1e+21"} {
		if err := hopLe(rj, "", "access"); err != nil {
			t.Errorf("roleJSON %q hợp lệ mà báo lỗi: %v", rj, err)
		}
	}
	for _, bad := range []struct{ rj, role, loai, vi string }{
		{`"ADMIN"`, "", "access", "chuỗi khác rỗng"}, {`[1]`, "", "access", "mảng"}, {`{}`, "", "access", "object"},
		{"5", "USER", "access", "có cả role"}, {"null", "", "refresh", "refresh có role"},
		{"-3.2e4", "", "access", "số không ở dạng chuẩn JS (T9-m4: JSON.stringify ra -32000)"},
	} {
		if err := hopLe(bad.rj, bad.role, bad.loai); err == nil {
			t.Errorf("roleJSON %q (%s) phải báo lỗi", bad.rj, bad.vi)
		}
	}
}

// banGhiHopLe: một golden offline auth tổng hợp, đủ trường, hợp lệ.
const banGhiHopLe = `{
  "request": {"id": "auth-off-thu", "method": "POST", "path": "/api/v1/auth/refresh", "probe": "auth-offline",
    "headers": {"X-Forwarded-For": "10.121.0.9", "X-Correlation-ID": "golden-off-thu"}, "dongHo": 1791170432250,
    "token": {"noi": "cookie", "loai": "refresh", "sub": "u", "sid": "s", "tokenType": "refresh", "ky": "refresh",
      "alg": "HS256", "iat": 1791170430, "exp": 1791775230,
      "sha256": "1212121212121212121212121212121212121212121212121212121212121212"}},
  "status": 201, "headers": {"vary": "Origin"}, "volatileHeaders": ["set-cookie"], "body": {"success": true},
  "bodyRaw": null, "nguon": "probe:p-auth-offline",
  "redisTruoc": [], "redisSau": [{"key": "session:s", "kieu": "string", "giaTri": "{}", "ttlMs": -1}],
  "dbTruoc": ["xoaUser 5b2c0000-0000-7000-8000-000000049941"], "vetRedis": [["GET", "session:s"]],
  "audit": [{"userId": null, "action": "a", "entityType": "User", "entityId": "e", "newValue": {"sid": "s"},
    "ipAddress": "10.121.0.9", "userAgent": "unknown", "correlationId": "golden-off-thu",
    "createdAt": "2026-10-05T03:20:32.250Z"}],
  "setCookie": [{"ten": "refreshToken", "giaTri": "", "thuocTinh": ["Path=/"]}],
  "thanSha256": "cdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcd"
}`

// Luật bản ghi của golden offline (docAuthOffline = phần đọc của
// LoadAuthOffline): đọc STRICT, kiemGoldenAuthOffline. Bản ghi tổng hợp hợp lệ
// đọc được; mỗi chỗ sai luật báo lỗi.
func TestDocAuthOffline_LuatBanGhi(t *testing.T) {
	rec, err := docAuthOffline([]byte(banGhiHopLe), "auth-off-thu")
	if err != nil {
		t.Fatal(err)
	}
	if rec.ThanSha256 == "" || len(rec.RedisSau) != 1 || len(rec.Audit) != 1 || rec.Audit[0].UserID != nil ||
		!rec.Audit[0].CreatedAt.Equal(time.UnixMilli(1791170432250)) || rec.Request.Token.Sha256 == "" {
		t.Errorf("đọc sai: %+v", rec)
	}
	for _, tc := range []struct {
		ten string
		id  string
		sua func(m map[string]any)
		loi string
	}{
		{"trường lạ ở gốc", "", func(m map[string]any) { m["thua"] = 1 }, `unknown field "thua"`},
		{"trường lạ trong request.token", "", func(m map[string]any) { req(m)["token"].(map[string]any)["x"] = 1 }, `unknown field "x"`},
		{"trường lạ trong audit", "", func(m map[string]any) { m["audit"].([]any)[0].(map[string]any)["id"] = "x" }, `unknown field "id"`},
		{"id lệch tên file", "auth-off-khac", func(map[string]any) {}, "request.id bên trong"},
		{"nguon sai", "", func(m map[string]any) { m["nguon"] = "probe:p-search-offline" }, "nguon"},
		{"token thiếu sha256", "", func(m map[string]any) { delete(req(m)["token"].(map[string]any), "sha256") }, "token.sha256 vắng"},
		{"dbTruoc sai dạng", "", func(m map[string]any) { m["dbTruoc"] = []any{"DELETE FROM iam.users"} }, "dbTruoc"},
		{"thanSha256 vắng", "", func(m map[string]any) { delete(m, "thanSha256") }, "thanSha256"},
		{"Set-Cookie ở 401", "", func(m map[string]any) { m["status"] = 401 }, "chỉ response 201 có Set-Cookie"},
		{"201 không Set-Cookie", "", func(m map[string]any) { m["setCookie"] = []any{} }, "chỉ response 201 có Set-Cookie"},
		{"request sai luật", "", func(m map[string]any) { req(m)["method"] = "GET" }, "chỉ chụp POST"},
		{"probe khác", "", func(m map[string]any) { req(m)["probe"] = "search-offline" }, "probe"},
		{"dbTruoc suaUser trơn", "", func(m map[string]any) { m["dbTruoc"] = []any{"suaUser 5b2c0000-0000-7000-8000-000000049941"} }, "dbTruoc"},
		{"dbTruoc suaUser cột lạ", "", func(m map[string]any) {
			m["dbTruoc"] = []any{"suaUser 5b2c0000-0000-7000-8000-000000049941 name=x"}
		}, "dbTruoc"},
		{"dbTruoc suaUser sai thứ tự cột", "", func(m map[string]any) {
			m["dbTruoc"] = []any{"suaUser 5b2c0000-0000-7000-8000-000000049941 deleted=1 status=0"}
		}, "dbTruoc"},
		{"dbTruoc idUserMoi sai", "", func(m map[string]any) { m["dbTruoc"] = []any{"idUserMoi abc"} }, "dbTruoc"},
		{"bcryptRounds âm", "", func(m map[string]any) { m["bcryptRounds"] = -1 }, "bcryptRounds -1 < 0"},
		{"login thiếu bcryptRounds", "", func(m map[string]any) { req(m)["path"] = PathAuthLogin }, "bcryptRounds 0"},
		{"trường lạ trong dbSau", "", func(m map[string]any) { m["dbSau"] = []any{map[string]any{"phone": "x"}} }, `unknown field "phone"`},
		{"trường lạ trong dbSau.matKhau", "", func(m map[string]any) {
			m["dbSau"] = []any{map[string]any{"matKhau": map[string]any{"hash": "x"}}}
		}, `unknown field "hash"`},
	} {
		var m map[string]any
		if err := json.Unmarshal([]byte(banGhiHopLe), &m); err != nil {
			t.Fatal(err)
		}
		tc.sua(m)
		raw, _ := json.Marshal(m)
		id := tc.id
		if id == "" {
			id = "auth-off-thu"
		}
		if _, err := docAuthOffline(raw, id); err == nil || !strings.Contains(err.Error(), tc.loi) {
			t.Errorf("%s: %v; muốn lỗi chứa %q", tc.ten, err, tc.loi)
		}
	}
}

func req(m map[string]any) map[string]any { return m["request"].(map[string]any) }

// Bản ghi lát 2b: login có bcryptRounds > 0, dbTruoc bốn dạng mới, dbSau đọc
// STRICT ra authdiff.DongUser.
func TestDocAuthOffline_LuatBanGhi2b(t *testing.T) {
	var m map[string]any
	if err := json.Unmarshal([]byte(banGhiHopLe), &m); err != nil {
		t.Fatal(err)
	}
	req(m)["path"] = PathAuthLogin
	delete(req(m), "token")
	m["bcryptRounds"] = 10
	m["dbTruoc"] = []any{"suaUser 5b2c0000-0000-7000-8000-000000049941 status=0 deleted=1",
		"suaUser 5b2c0000-0000-7000-8000-000000049941 password=giu-cho", "idUserMoi 5b2c0000-0000-7000-8000-00000000b201", "commitLoi",
		"xoaUser 5b2c0000-0000-7000-8000-000000049942"}
	m["dbSau"] = []any{map[string]any{"id": "u", "email": "a@b.co", "name": nil, "role": "USER", "status": 0, "deleted": 1,
		"matKhau":   map[string]any{"phienBan": "2b", "cost": 10, "khopMatKhauThu": true, "khop72Dau": true},
		"createdAt": "2026-10-05T00:00:00.000Z", "updatedAt": "2026-10-05T00:00:00.000Z"}}
	raw, _ := json.Marshal(m)
	rec, err := docAuthOffline(raw, "auth-off-thu")
	if err != nil {
		t.Fatal(err)
	}
	if rec.BcryptRounds != 10 || len(rec.DbSau) != 1 || rec.DbSau[0].Status != 0 || rec.DbSau[0].MatKhau.Cost != 10 ||
		rec.DbSau[0].Name != nil || !rec.DbSau[0].CreatedAt.Equal(time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)) || len(rec.DbTruoc) != 5 {
		t.Errorf("đọc sai: %+v", rec)
	}
}

// KhoaKyKhac (secret của token.ky "khac"), MatKhauSai (bước loginSai) và hai
// dấu thay mật khẩu có hai bản: ở đây (dấu ở test/shadow/authdiff) và ở
// scripts/probe/p-auth-offline.mjs. Sửa một bên mà quên bên kia là đỏ.
func TestHangAuthOffline_KhopProbe(t *testing.T) {
	p := filepath.Join(filepath.Dir(RequestsPath()), "..", "..", "scripts", "probe", "p-auth-offline.mjs")
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	dong := strings.Split(string(raw), "\n")
	for _, muon := range []string{
		"const KHOA_KY_KHAC = '" + KhoaKyKhac + "';",
		"const MAU_TEN_DB = /^schema_selftest_[0-9a-f]{12}$/;",
		"const MAT_KHAU_SAI = '" + MatKhauSai + "';",
		"const DAU_MAT_KHAU = '" + authdiff.DauMatKhau + "';",
		"const DAU_MAT_KHAU_DAI = '" + authdiff.DauMatKhauDai + "';",
		"const DO_DAI_MAT_KHAU_DAI = " + strconv.Itoa(authdiff.DoDaiMatKhauDai) + ";",
		"const LENH_REDIS_DUOC = ['" + strings.Join(LenhRedisDuoc, "', '") + "'];",
	} {
		if !slices.Contains(dong, muon) {
			t.Errorf("%s không có dòng %q — hằng hai bên đã lệch", p, muon)
		}
	}
}

// NhomChupAuthOffline: tiền tố CHI_MUC của đúng một nhóm route — chụp lại một
// golden offline không bao giờ là CHI_MUC=auth-off- hay auth-off-prod- trơn
// (chụp lại golden của cả hai lát).
func TestNhomChupAuthOffline(t *testing.T) {
	for id, muon := range map[string]string{
		"auth-off-refresh-ok":            "auth-off-refresh-",
		"auth-off-logout-cookie-j":       "auth-off-logout-",
		"auth-off-login-khong-xff":       "auth-off-login-",
		"auth-off-register-commit-loi":   "auth-off-register-",
		"auth-off-prod-refresh-ok":       "auth-off-prod-refresh-",
		"auth-off-prod-register-ok":      "auth-off-prod-register-",
		"auth-off-me-ok":                 "",
		"auth-off-login":                 "",
		"auth-login-sai":                 "",
		"auth-off-prod-":                 "",
		"auth-off-prod-logoutx-ok":       "",
		"auth-off-registerlogin-ok-thua": "",
	} {
		if got := NhomChupAuthOffline(id); got != muon {
			t.Errorf("NhomChupAuthOffline(%q) = %q, muốn %q", id, got, muon)
		}
	}
}

// golden.LenhRedisDuoc là CHÍNH authdiff.LenhRedisDuoc (nguồn duy nhất của
// allowlist bước redisLenh của golden offline và bước dựng RedisLenh của
// authdiff): cùng phần tử, cùng mảng nền — một bên đổi thành literal riêng là
// đỏ.
func TestLenhRedisDuoc_TroAuthdiff(t *testing.T) {
	if !slices.Equal(LenhRedisDuoc, authdiff.LenhRedisDuoc) || len(LenhRedisDuoc) == 0 ||
		&LenhRedisDuoc[0] != &authdiff.LenhRedisDuoc[0] {
		t.Errorf("golden.LenhRedisDuoc %q không trỏ authdiff.LenhRedisDuoc %q", LenhRedisDuoc, authdiff.LenhRedisDuoc)
	}
}

// Lời gọi chốt NB-058 ở hai loader (T9-m3 của review lát 2c; T8-1, T9-3):
// docYeuCauChup (requests.yaml) và docAuthOffline (golden offline đã ghi)
// phải từ chối thân ca treo — thô, ghép prototype (B1-I1), nén gzip/deflate,
// UTF-16/32 — và Content-Encoding br, mã lạ, charset utf-7, qua
// Request.ChotNB058 (authdiff.ChotThanNB058). Xoá lời gọi ở một loader ⇒ đỏ.
// Hàm thuần, không mạng.
func TestChotNB058_LoiGoiOLoader(t *testing.T) {
	const treo = `{"reason":{"__prismaRawParameters__":true,"values":{"$type":"Decimal","value":` +
		`{"toStringTag":"[object Decimal]","s":1,"e":7,"d":[1,0]}}}}`
	const ghep = `{"reason":{"__proto__":{"__prismaRawParameters__":true,"values":{"$type":"Decimal"}},` +
		`"value":{"__prismaRawParameters__":true,"values":{"toStringTag":"[object Decimal]","s":1,"e":7,"d":[1,0]}}}}`
	var gz bytes.Buffer
	w := gzip.NewWriter(&gz)
	_, _ = w.Write([]byte(treo))
	_ = w.Close()
	u16 := []byte{0xff, 0xfe}
	for _, x := range utf16.Encode([]rune(treo)) {
		u16 = append(u16, byte(x), byte(x>>8))
	}
	b64 := base64.StdEncoding.EncodeToString
	for _, c := range []struct {
		ten, than string // than: bodyB64
		h         map[string]string
		loi       string
	}{
		{"thô", b64([]byte(treo)), nil, "ca treo NB-058"},
		{"ghép prototype (B1-I1)", b64([]byte(ghep)), nil, "ca treo NB-058"},
		{"gzip", b64(gz.Bytes()), map[string]string{"Content-Encoding": "gzip"}, "ca treo NB-058"},
		{"utf-16", b64(u16), map[string]string{"Content-Type": "application/json; charset=utf-16"}, "ca treo NB-058"},
		{"br", b64([]byte(`{}`)), map[string]string{"Content-Encoding": "br"}, "Content-Encoding br"},
		{"mã lạ", b64([]byte(`{}`)), map[string]string{"Content-Encoding": "compress"}, "Content-Encoding lạ"},
		{"utf-7", b64([]byte(`{}`)), map[string]string{"Content-Type": "application/json; charset=utf-7"}, "utf-7"},
	} {
		t.Run("requests.yaml: "+c.ten, func(t *testing.T) {
			y := "- id: x\n  method: POST\n  path: /api/v1/x\n  bodyB64: '" + c.than + "'\n"
			if len(c.h) > 0 {
				y += "  headers:\n"
				for k, v := range c.h {
					y += "    " + k + ": '" + v + "'\n"
				}
			}
			_, err := docYeuCauChup([]byte(y))
			if err == nil || !strings.Contains(err.Error(), c.loi) || !strings.Contains(err.Error(), "NB-058") {
				t.Fatalf("docYeuCauChup = %v, muốn lỗi chốt NB-058 chứa %q", err, c.loi)
			}
		})
		t.Run("golden offline: "+c.ten, func(t *testing.T) {
			var m map[string]any
			if err := json.Unmarshal([]byte(banGhiHopLe), &m); err != nil {
				t.Fatal(err)
			}
			req(m)["bodyB64"] = c.than
			for k, v := range c.h {
				req(m)["headers"].(map[string]any)[k] = v
			}
			raw, _ := json.Marshal(m)
			_, err := docAuthOffline(raw, "auth-off-thu")
			if err == nil || !strings.Contains(err.Error(), c.loi) || !strings.Contains(err.Error(), "NB-058") {
				t.Fatalf("docAuthOffline = %v, muốn lỗi chốt NB-058 chứa %q", err, c.loi)
			}
		})
	}
	// Đối chứng: thân sạch cùng dạng (gzip, utf-16) qua cả hai loader.
	t.Run("đối chứng: bản ghi hợp lệ có thân gzip sạch", func(t *testing.T) {
		var sach bytes.Buffer
		w := gzip.NewWriter(&sach)
		_, _ = w.Write([]byte(`{}`))
		_ = w.Close()
		var m map[string]any
		if err := json.Unmarshal([]byte(banGhiHopLe), &m); err != nil {
			t.Fatal(err)
		}
		req(m)["bodyB64"] = b64(sach.Bytes())
		req(m)["headers"].(map[string]any)["Content-Encoding"] = "gzip"
		raw, _ := json.Marshal(m)
		if _, err := docAuthOffline(raw, "auth-off-thu"); err != nil {
			t.Fatalf("docAuthOffline = %v, muốn qua", err)
		}
	})
}

// Golden hiện có mang thân nén hay mã hoá (Content-Encoding gzip, charset
// utf-16) nạp được và không bị chốt NB-058 đánh dấu nhầm; chốt thật sự giải
// chúng (bản giải là JSON hợp lệ). Đếm để thấy phủ: ≥ 8 mục gzip, ≥ 1 mục
// utf-16 (requests.yaml lúc viết: 10 gzip — một là gzip hỏng — và 1 utf-16).
func TestChotNB058_GoldenNenVaMaHoaKhongNhamLan(t *testing.T) {
	reqs, err := YeuCauChup()
	if err != nil {
		t.Fatal(err)
	}
	soGzip, soU16 := 0, 0
	for _, r := range reqs {
		if err := r.ChotNB058(); err != nil {
			t.Errorf("%s: %v", r.ID, err)
		}
		for k, v := range r.Headers {
			switch {
			case strings.EqualFold(k, "Content-Encoding") && strings.EqualFold(strings.TrimSpace(v), "gzip"):
				soGzip++
			case strings.EqualFold(k, "Content-Type") && strings.Contains(strings.ToLower(v), "utf-16"):
				soU16++
			}
		}
	}
	if soGzip < 8 || soU16 < 1 {
		t.Fatalf("requests.yaml có %d mục gzip, %d mục utf-16 — muốn ≥ 8 và ≥ 1 (đọc sai file?)", soGzip, soU16)
	}
	t.Logf("%d mục, %d gzip, %d utf-16: không mục nào bị chốt NB-058", len(reqs), soGzip, soU16)
}

// mucYAMLThat: khối YAML (một mục) của id trong requests.yaml của repo — để
// dựng ca sai từ một mục thật (thay một dòng).
func mucYAMLThat(t *testing.T, id string) string {
	t.Helper()
	raw, err := os.ReadFile(RequestsPath())
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	i := strings.Index(s, "\n- id: "+id+"\n")
	if i < 0 {
		t.Fatalf("requests.yaml không có %s", id)
	}
	s = s[i+1:]
	if j := strings.Index(s[1:], "\n- id: "); j >= 0 {
		s = s[:j+2]
	}
	return s
}

// T9-m4 của review lát 2c: roleJSON số chỉ nhận dạng chuẩn của JS
// (JSON.stringify(JSON.parse(x)) === x) — byte claim role Go dựng phải trùng
// byte Nest dựng lại từ cùng giá trị; null YAML trần (null, ~, rỗng) bị từ
// chối thay vì thành "không có roleJSON"; null JSON trong golden cũng vậy.
func TestRoleJSON_SoDangChuanVaNullTran(t *testing.T) {
	for _, c := range []struct {
		s  string
		ok bool
	}{
		{`""`, true}, {"null", true}, {"true", true}, {"false", true},
		{"5", true}, {"-5", true}, {"0", true}, {"0.1", true}, {"1000", true}, {"-1.5", true}, {"100", true},
		{"1e+21", true}, {"1e-7", true}, {"1.5e-7", true}, {"0.000001", true}, {"5e-324", true},
		{"123456789012345680000", true},
		{"5.0", false}, {"1e3", false}, {"-0", false}, {"1e21", false}, {"1E+21", false}, {"0.0000001", false},
		{"1e-6", false}, {"1.0", false}, {"2e0", false}, {"1e400", false}, {"1e-324", false},
		{"123456789012345678901", false}, {"9007199254740993", false}, {"0.1000000000000000055511151231257827", false},
		{"01", false}, {"+5", false}, {"NaN", false}, {`"x"`, false}, {"", false},
	} {
		if got := roleJSONHopLe(RoleJSONRaw(c.s)); got != c.ok {
			t.Errorf("roleJSONHopLe(%q) = %v, muốn %v", c.s, got, c.ok)
		}
	}
	goc := mucYAMLThat(t, "auth-off-anonymize-role-null")
	if !strings.Contains(goc, "    roleJSON: 'null'\n") {
		t.Fatal("mục role-null không còn dòng roleJSON: 'null'")
	}
	if _, err := docYeuCauChup([]byte(goc)); err != nil {
		t.Fatalf("mục thật role-null bị từ chối: %v", err)
	}
	for _, dong := range []string{"    roleJSON: null\n", "    roleJSON: ~\n", "    roleJSON:\n", "    roleJSON: 5.0\n"} {
		_, err := docYeuCauChup([]byte(strings.Replace(goc, "    roleJSON: 'null'\n", dong, 1)))
		if err == nil || !strings.Contains(err.Error(), "roleJSON") {
			t.Errorf("%q: docYeuCauChup = %v, muốn lỗi roleJSON", strings.TrimSpace(dong), err)
		}
	}
	var r RoleJSONRaw
	if err := json.Unmarshal([]byte(`null`), &r); err == nil {
		t.Errorf("RoleJSONRaw nhận null JSON (= %q) — phải lỗi, không thành \"không có roleJSON\"", string(r))
	}
}

// T9-I1, B2-M3 của review lát 2c (+ T9-m5 khongContentType): luật bản ghi
// golden offline anonymize — số dòng audit Nest (rec.Audit) bằng
// request.soAuditAnDanh; mục 201 có soAuditAnDanh 1 ⇒ dbSauAnDanh đúng một dòng
// và email đã scrub (deleted-…); khongContentType loại trừ header
// Content-Type ở MỌI mục probe auth-offline (như kiem_probe_auth_off của
// scripts/capture-golden.sh).
func TestDocAuthOffline_LuatAnonymize(t *testing.T) {
	const id = "auth-off-anonymize-ok"
	raw, err := os.ReadFile(filepath.Join(ResponsesDir(), id+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := docAuthOffline(raw, id); err != nil {
		t.Fatalf("golden thật %s: %v", id, err)
	}
	for _, c := range []struct {
		ten string
		sua func(m map[string]any)
		loi string
	}{
		{"audit 0 dòng mà soAuditAnDanh 1", func(m map[string]any) { m["audit"] = []any{} }, "soAuditAnDanh"},
		{"soAuditAnDanh 0 mà audit 1 dòng", func(m map[string]any) { req(m)["soAuditAnDanh"] = 0 }, "soAuditAnDanh"},
		{"audit 2 dòng", func(m map[string]any) { m["audit"] = append(m["audit"].([]any), m["audit"].([]any)[0]) }, "soAuditAnDanh"},
		{"201 mà dbSauAnDanh rỗng", func(m map[string]any) { m["dbSauAnDanh"] = []any{} }, "dbSauAnDanh"},
		{"201 mà nạn nhân chưa scrub", func(m map[string]any) {
			m["dbSauAnDanh"].([]any)[0].(map[string]any)["email"] = "sp2-anon-001@flashsale.test"
		}, "deleted-"},
		{"roleJSON null JSON", func(m map[string]any) { req(m)["token"].(map[string]any)["roleJSON"] = nil }, "roleJSON"},
		{"khongContentType kèm Content-Type", func(m map[string]any) {
			req(m)["khongContentType"] = true
			req(m)["headers"].(map[string]any)["content-type"] = "text/plain"
		}, "khongContentType"},
	} {
		t.Run(c.ten, func(t *testing.T) {
			var m map[string]any
			if err := json.Unmarshal(raw, &m); err != nil {
				t.Fatal(err)
			}
			c.sua(m)
			b, _ := json.Marshal(m)
			if _, err := docAuthOffline(b, id); err == nil || !strings.Contains(err.Error(), c.loi) {
				t.Errorf("docAuthOffline = %v, muốn lỗi chứa %q", err, c.loi)
			}
		})
	}
	t.Run("requests.yaml: khongContentType kèm Content-Type ở mục không anonymize", func(t *testing.T) {
		y := "- id: auth-off-thu\n" + strings.Replace(mucOffHopLe, "    X-Correlation-ID: golden-off-thu\n",
			"    X-Correlation-ID: golden-off-thu\n    Content-Type: text/plain\n", 1) + "  khongContentType: true\n"
		if _, err := docYeuCauChup([]byte(y)); err == nil || !strings.Contains(err.Error(), "khongContentType") {
			t.Errorf("docYeuCauChup = %v, muốn lỗi khongContentType", err)
		}
	})
}
