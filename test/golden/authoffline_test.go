package golden

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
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
		{"path khác", "auth-off-thu", thay("path: /api/v1/auth/refresh", "path: /api/v1/auth/login"), "chỉ chụp POST"},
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

// KhoaKyKhac (secret của token.ky "khac") có hai bản: ở đây và ở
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
	} {
		if !slices.Contains(dong, muon) {
			t.Errorf("%s không có dòng %q — hằng hai bên đã lệch", p, muon)
		}
	}
}
