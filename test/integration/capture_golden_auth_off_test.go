package integration

// scripts/capture-golden.sh với mục `probe: auth-offline` (SP2 lát 2a Task 11,
// spec SP2 §10.2(b)): như capture_golden_authn_test.go, chạy CHÍNH script với
// NestJS giả và probe Node thay bằng script Python giả (LENH_AUTH_OFF) — không
// cần repo NestJS, không chạm Redis hay DB nào. Khoá:
//   - mục auth-off-* chụp sau mục sống, sau MỘT lần --kiem; không login, không
//     gọi Nest sống; golden ghi nguon, bảy trường thêm và token.sha256 của
//     probe; Set-Cookie (201) không chặn mục probe;
//   - probe nhận secret CI công khai dù môi trường có secret dev, NODE_ENV
//     production chỉ cho auth-off-prod-*, PROBE_KHOA_DB15=da-giu (script giữ
//     khoá file chung ở $TMPDIR);
//   - --kiem hay --chup hỏng, hay thân còn chuỗi dạng JWT ⇒ không ghi;
//   - khai sai ⇒ exit 2 trước khi gọi mạng hay probe;
//   - lát 2b: mục login, register, năm bước dựng mới, id hậu tố -khong-xff
//     không XFF; golden ghi bcryptRounds, dbSau và GIỮ x-ratelimit-remaining,
//     x-ratelimit-reset, retry-after (không volatile); probe thiếu trường ⇒
//     không ghi; dấu thay mật khẩu ngoài body ⇒ exit 2.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/test/golden"
)

// Probe auth-offline giả: ghi mỗi lần gọi (kèm môi trường nó nhận) vào
// STUB_LOG; --chup trả một bản ghi đủ trường như p-auth-offline.mjs.
const stubAuthOff = `import json, os, sys, time
log = open(os.environ['STUB_LOG'], 'a', encoding='utf-8')
moi = ' '.join(f"{k}={os.environ.get(k, '')}" for k in ('JWT_SECRET', 'JWT_REFRESH_SECRET', 'NODE_ENV', 'PROBE_KHOA_DB15'))
# STUB_AUTHOFF_NGU_KIEM, STUB_AUTHOFF_NGU_CHUP: ngủ (giây) trước khi làm — cho hạn subprocess của script.
time.sleep(float(os.environ.get('STUB_AUTHOFF_NGU_' + sys.argv[1].lstrip('-').upper(), '0')))
if sys.argv[1] == '--kiem':
    log.write('authoff-kiem GOLDEN_DIR=' + os.environ.get('GOLDEN_DIR', '') + ' ' + moi + '\n')
    print('KHỚP (giả)')
    sys.exit(int(os.environ.get('STUB_AUTHOFF_KIEM_EXIT', '0')))
vao = json.load(open(sys.argv[2], encoding='utf-8'))
log.write('authoff-chup ' + vao['muc']['id'] + ' ' + moi + '\n')
if os.environ.get('STUB_AUTHOFF_CHUP_EXIT'):
    print('LỖI giả', file=sys.stderr)
    sys.exit(int(os.environ['STUB_AUTHOFF_CHUP_EXIT']))
tok = {'$jwt': {'header': {'alg': 'HS256', 'typ': 'JWT'}, 'payload': {'sub': 'u'}, 'sha256': 'ab' * 32}}
if os.environ.get('STUB_AUTHOFF_JWT_THO'):
    # Chuỗi dạng JWT ghép lúc chạy: file test không chứa literal dạng token
    # (quét bí mật của hợp đồng 2a §0 tìm eyJ….eyJ trong mọi file).
    tok = 'eyJ' + 'hbGciOiJIUzI1NiJ9.' + 'eyJ' + 'zdWIiOiJ1In0x.c2lnbmF0dXJlMDEy'
body = json.dumps({'success': True, 'data': {'accessToken': tok, 'permissions': []}, 'msg': 'ok'}, ensure_ascii=False)
print('dòng log trước dòng JSON cuối')
ra = {'status': 201, 'body': body, 'thanSha256': 'cd' * 32,
                  'headers': [['Content-Type', 'application/json; charset=utf-8'], ['X-Correlation-ID', 'x'],
                              ['Set-Cookie', '<setCookie>'], ['Set-Cookie', '<setCookie>'], ['Vary', 'Origin'],
                              ['X-RateLimit-Limit', '5'], ['X-RateLimit-Remaining', '4'], ['X-RateLimit-Reset', '1791170553'],
                              ['Retry-After', '12'], ['Date', 'x']],
                  'setCookie': [{'ten': 'refreshToken', 'giaTri': 'jwt:refresh:' + 'ef' * 32, 'thuocTinh': ['Path=/']}],
                  'vetRedis': [['GET', 'session:s']], 'redisTruoc': [], 'dbTruoc': ['xoaUser 5b2c0000-0000-7000-8000-000000049941'],
                  'redisSau': [{'key': 'session:s', 'kieu': 'string', 'giaTri': '{}', 'ttlMs': -1}],
                  'audit': [], 'tokenSha256': '12' * 32, 'tokenKhopBuoc': 0, 'buocTruoc': ['login giả 201'],
                  'bcryptRounds': 10,
                  'dbSau': [{'id': 'u', 'email': 'a@b.co', 'name': None, 'role': 'USER', 'status': 1, 'deleted': 0,
                             'matKhau': {'phienBan': '2b', 'cost': 10, 'khopMatKhauThu': True, 'khop72Dau': True},
                             'createdAt': '2026-10-05T00:00:00.000Z', 'updatedAt': '2026-10-05T00:00:00.000Z'}],
                  'dbSauAnDanh': []}
if os.environ.get('STUB_AUTHOFF_THIEU'):
    del ra[os.environ['STUB_AUTHOFF_THIEU']]
# STUB_AUTHOFF_RA (lát 2c): JSON đè lên bản ghi trả về (status, audit, dbSauAnDanh…).
ra.update(json.loads(os.environ.get('STUB_AUTHOFF_RA', '{}')))
print(json.dumps(ra, ensure_ascii=False))
`

type moiTruongAuthOff struct {
	n      *nestGia
	log    string
	tmpdir string
	env    []string
}

func taoMoiTruongAuthOff(t *testing.T) *moiTruongAuthOff {
	t.Helper()
	f := filepath.Join(t.TempDir(), "authoff.py")
	if err := os.WriteFile(f, []byte(stubAuthOff), 0o600); err != nil {
		t.Fatal(err)
	}
	m := &moiTruongAuthOff{n: taoNestGia(t), log: filepath.Join(t.TempDir(), "stub.log"), tmpdir: t.TempDir()}
	m.env = []string{"LENH_AUTH_OFF=python3 " + f, "STUB_LOG=" + m.log,
		// Khoá DB 15 của lượt nằm ở TMPDIR riêng: không chờ test Go đang giữ khoá thật.
		"TMPDIR=" + m.tmpdir,
		// Secret dev giả trong môi trường: probe phải nhận secret CI thay vào.
		"JWT_SECRET=secret-dev-gia", "JWT_REFRESH_SECRET=refresh-dev-gia", "NODE_ENV=development",
		"REDIS_HOST=127.0.0.1", "REDIS_PORT=9", "ES_URL=http://127.0.0.1:9"}
	return m
}

func (m *moiTruongAuthOff) chay(t *testing.T, yamlReqs string, env ...string) (string, int, string) {
	t.Helper()
	return chayCapture(t, m.n, yamlReqs, append(slices.Clone(m.env), env...)...)
}

func (m *moiTruongAuthOff) nhatKyStub(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile(m.log)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
}

func mucAuthOff(id, path, xff string, them string) string {
	return "- id: " + id + "\n  method: POST\n  path: " + path + "\n  probe: auth-offline\n  headers:\n" +
		"    X-Forwarded-For: '" + xff + "'\n    X-Correlation-ID: golden-" + id + "\n  dongHo: 1791170432250\n" + them
}

const tokenAuthOffThu = "  token:\n    noi: cookie\n    loai: refresh\n    sub: u\n    sid: s\n    tokenType: refresh\n" +
	"    ky: refresh\n    alg: HS256\n    iat: 1791170430\n    exp: 1791775230\n"

func TestCaptureGolden_ProbeAuthOffline(t *testing.T) {
	canPythonYAML(t)
	const env = " JWT_SECRET=ci-secret JWT_REFRESH_SECRET=ci-refresh-secret NODE_ENV="

	t.Run("không login, chụp sau mục sống và một lần --kiem; secret CI, NODE_ENV theo id; golden ghi trường thêm", func(t *testing.T) {
		t.Parallel()
		m := taoMoiTruongAuthOff(t)
		out, code, dir := m.chay(t, mucAuthOff("auth-off-refresh-a", golden.PathAuthRefresh, "10.121.0.1", tokenAuthOffThu)+
			"- id: mo\n  method: GET\n  path: /api/v1/thu/mo\n"+
			mucAuthOff("auth-off-prod-logout-b", golden.PathAuthLogout, "10.121.0.2", ""))
		if code != 0 {
			t.Fatalf("exit=%d:\n%s", code, out)
		}
		if got := m.n.cacSuKien(); !slices.Equal(got, []string{"GET /api/v1/thu/mo"}) {
			t.Errorf("NestJS giả nhận %q, muốn chỉ mục sống", got)
		}
		muon := []string{
			"authoff-kiem GOLDEN_DIR=" + dir + env + "development PROBE_KHOA_DB15=da-giu",
			"authoff-chup auth-off-refresh-a" + env + "development PROBE_KHOA_DB15=da-giu",
			"authoff-chup auth-off-prod-logout-b" + env + "production PROBE_KHOA_DB15=da-giu",
		}
		if got := m.nhatKyStub(t); !slices.Equal(got, muon) {
			t.Errorf("lời gọi probe:\n  có   %q\n  muốn %q", got, muon)
		}
		if _, err := os.Stat(filepath.Join(m.tmpdir, "flash-sale-golang-redis-db15.lock")); err != nil {
			t.Errorf("script không giữ khoá file DB 15 ở TMPDIR: %v", err)
		}
		g := docGoldenTam(t, dir, "auth-off-refresh-a")
		if g.Nguon != golden.NguonCuaProbe(golden.ProbeAuthOffline) || g.Status != 201 || g.ThanSha256 != strings.Repeat("cd", 32) ||
			len(g.SetCookie) != 1 || len(g.VetRedis) != 1 || len(g.RedisSau) != 1 || !slices.Equal(g.DbTruoc, []string{"xoaUser 5b2c0000-0000-7000-8000-000000049941"}) ||
			g.Request.Token == nil || g.Request.Token.Sha256 != strings.Repeat("12", 32) || g.Request.DongHo != 1791170432250 {
			t.Errorf("golden auth-off-refresh-a ghi thiếu: %+v", g)
		}
		if !slices.Contains(g.VolatileHeaders, "set-cookie") || g.Headers["vary"] != "Origin" {
			t.Errorf("headers %v, volatile %v", g.Headers, g.VolatileHeaders)
		}
		// Lát 2b: ba header TokenBucket giữ tuyệt đối ở golden offline; bcryptRounds,
		// dbSau của probe vào golden.
		if g.Headers["x-ratelimit-remaining"] != "4" || g.Headers["x-ratelimit-reset"] != "1791170553" || g.Headers["retry-after"] != "12" ||
			!slices.Equal(g.VolatileHeaders, []string{"date", "set-cookie", "x-correlation-id"}) {
			t.Errorf("golden offline phải giữ X-RateLimit-Remaining, -Reset, Retry-After: headers %v, volatile %v", g.Headers, g.VolatileHeaders)
		}
		if g.BcryptRounds != 10 || len(g.DbSau) != 1 || g.DbSau[0].MatKhau.Cost != 10 {
			t.Errorf("golden ghi bcryptRounds %d, dbSau %+v", g.BcryptRounds, g.DbSau)
		}
		if b := docGoldenTam(t, dir, "auth-off-prod-logout-b"); b.Request.Token != nil || b.Status != 201 {
			t.Errorf("golden auth-off-prod-logout-b: %+v", b)
		}
		raw, err := os.ReadFile(filepath.Join(dir, "responses", "auth-off-refresh-a.json"))
		if err != nil || strings.Contains(string(raw), "secret") {
			t.Errorf("golden chứa secret hay không đọc được: %v", err)
		}
	})

	t.Run("lát 2b: login, register, bước mới, -khong-xff không XFF", func(t *testing.T) {
		t.Parallel()
		m := taoMoiTruongAuthOff(t)
		buoc := "  body: '{\"email\":\"user_049941@flashsale.com\",\"password\":\"«matkhau»\"}'\n  truoc:\n" +
			"    - redisLenh: [SET, k, '5']\n    - suaUser: {id: 5b2c0000-0000-7000-8000-000000049941, status: 0}\n" +
			"    - idUserMoi: 5b2c0000-0000-7000-8000-00000000b201\n    - commitLoi: true\n" +
			"    - loginSai: {email: user_049941@flashsale.com, lap: 2}\n"
		khongXFF := strings.Replace(mucAuthOff("auth-off-login-khong-xff", golden.PathAuthLogin, "10.121.0.9", ""),
			"    X-Forwarded-For: '10.121.0.9'\n", "", 1)
		out, code, dir := m.chay(t, mucAuthOff("auth-off-login-a", golden.PathAuthLogin, "10.121.0.1", buoc)+
			mucAuthOff("auth-off-register-b", golden.PathAuthRegister, "10.121.0.2", "")+khongXFF)
		if code != 0 {
			t.Fatalf("exit=%d:\n%s", code, out)
		}
		for _, id := range []string{"auth-off-login-a", "auth-off-register-b", "auth-off-login-khong-xff"} {
			if g := docGoldenTam(t, dir, id); g.BcryptRounds != 10 || g.Request.Path == "" {
				t.Errorf("golden %s: %+v", id, g)
			}
		}
	})

	t.Run("probe thiếu bcryptRounds hay dbSau: không ghi", func(t *testing.T) {
		t.Parallel()
		for _, thieu := range []string{"bcryptRounds", "dbSau"} {
			m := taoMoiTruongAuthOff(t)
			out, code, dir := m.chay(t, mucAuthOff("auth-off-login-a", golden.PathAuthLogin, "10.121.0.1", ""), "STUB_AUTHOFF_THIEU="+thieu)
			if code != 1 || !strings.Contains(out, "--chup không trả ['"+thieu+"']") {
				t.Fatalf("thiếu %s: exit=%d, muốn 1:\n%s", thieu, code, out)
			}
			khongCoGolden(t, dir, "auth-off-login-a")
		}
	})

	t.Run("--kiem hỏng: không ghi golden offline nào, mục sống vẫn ghi", func(t *testing.T) {
		t.Parallel()
		m := taoMoiTruongAuthOff(t)
		out, code, dir := m.chay(t, mucAuthOff("auth-off-a", golden.PathAuthRefresh, "10.121.0.1", "")+
			"- id: mo\n  method: GET\n  path: /api/v1/thu/mo\n", "STUB_AUTHOFF_KIEM_EXIT=1")
		if code != 1 || !strings.Contains(out, "app Nest offline auth chưa trung thực") {
			t.Fatalf("exit=%d, muốn 1:\n%s", code, out)
		}
		docGoldenTam(t, dir, "mo")
		khongCoGolden(t, dir, "auth-off-a")
		for _, l := range m.nhatKyStub(t) {
			if strings.HasPrefix(l, "authoff-chup ") {
				t.Errorf("--kiem hỏng mà vẫn --chup: %s", l)
			}
		}
	})

	t.Run("--chup hỏng: dừng, không ghi", func(t *testing.T) {
		t.Parallel()
		m := taoMoiTruongAuthOff(t)
		out, code, dir := m.chay(t, mucAuthOff("auth-off-a", golden.PathAuthRefresh, "10.121.0.1", "")+
			mucAuthOff("auth-off-b", golden.PathAuthRefresh, "10.121.0.2", ""), "STUB_AUTHOFF_CHUP_EXIT=3")
		if code != 1 || !strings.Contains(out, "auth-off-a: ") || !strings.Contains(out, "--chup exit 3") {
			t.Fatalf("exit=%d, muốn 1:\n%s", code, out)
		}
		khongCoGolden(t, dir, "auth-off-a", "auth-off-b")
	})

	t.Run("thân còn chuỗi dạng JWT: không ghi", func(t *testing.T) {
		t.Parallel()
		m := taoMoiTruongAuthOff(t)
		out, code, dir := m.chay(t, mucAuthOff("auth-off-a", golden.PathAuthRefresh, "10.121.0.1", ""), "STUB_AUTHOFF_JWT_THO=1")
		if code != 1 || !strings.Contains(out, "chuỗi dạng JWT") {
			t.Fatalf("exit=%d, muốn 1:\n%s", code, out)
		}
		khongCoGolden(t, dir, "auth-off-a")
	})

	for _, tc := range []struct{ name, yaml, loi string }{
		{"tiền tố auth-off- không probe", "- id: auth-off-a\n  method: POST\n  path: /api/v1/auth/refresh\n" +
			"  headers:\n    X-Forwarded-For: '10.120.5.1'\n",
			"id tiền tố 'auth-off-' cần probe 'auth-offline'"},
		{"probe không tiền tố", strings.Replace(mucAuthOff("auth-off-a", golden.PathAuthRefresh, "10.121.0.1", ""), "auth-off-a", "auth-a", 1),
			"id phải bắt đầu bằng 'auth-off-'"},
		{"path ngoài bốn route auth", mucAuthOff("auth-off-a", "/api/v1/auth/me", "10.121.0.1", ""), "chỉ chụp POST"},
		{"-khong-xff mà có XFF", mucAuthOff("auth-off-login-khong-xff", golden.PathAuthLogin, "10.121.0.1", ""),
			"hậu tố '-khong-xff' không được khai X-Forwarded-For"},
		{"thiếu XFF mà không hậu tố -khong-xff", strings.Replace(mucAuthOff("auth-off-login-a", golden.PathAuthLogin, "10.121.0.1", ""),
			"    X-Forwarded-For: '10.121.0.1'\n", "", 1), "10.121.0.<n>"},
		{"dấu mật khẩu trong header", strings.Replace(mucAuthOff("auth-off-login-a", golden.PathAuthLogin, "10.121.0.1", ""),
			"  headers:\n", "  headers:\n    X-Thu: '«matkhau»'\n", 1), "dấu thay mật khẩu chỉ được nằm trong body văn bản, có trong header"},
		{"dấu mật khẩu trong bước dựng", mucAuthOff("auth-off-login-a", golden.PathAuthLogin, "10.121.0.1",
			"  truoc:\n    - loginSai: {email: '«matkhau-dai»'}\n"), "có trong truoc"},
		{"bước lạ", mucAuthOff("auth-off-login-a", golden.PathAuthLogin, "10.121.0.1", "  truoc:\n    - dangKy: {email: a}\n"),
			"truoc[0]: cần đúng một trường"},
		{"thiếu dongHo", strings.Replace(mucAuthOff("auth-off-a", golden.PathAuthRefresh, "10.121.0.1", ""), "  dongHo: 1791170432250\n", "", 1),
			"dongHo"},
		{"thiếu X-Correlation-ID", strings.Replace(mucAuthOff("auth-off-a", golden.PathAuthRefresh, "10.121.0.1", ""),
			"    X-Correlation-ID: golden-auth-off-a\n", "", 1), "X-Correlation-ID"},
		{"XFF ngoài 10.121.0", mucAuthOff("auth-off-a", golden.PathAuthRefresh, "10.121.1.1", ""), "10.121.0.<n>"},
		{"XFF 10.121.0 ở mục không probe", "- id: mo\n  method: GET\n  path: /x\n  headers:\n    X-Forwarded-For: 10.121.0.3\n",
			"thuộc dải 10.121.0.0/24"},
		{"bước hai trường", mucAuthOff("auth-off-a", golden.PathAuthRefresh, "10.121.0.1",
			"  truoc:\n    - {redisDel: {key: a}, tienDongHo: 5}\n"), "truoc[0]: cần đúng một trường"},
		// Lệnh cấm dạng nguy hiểm thật: an toàn chỉ vì môi trường này không có
		// Redis thật (probe giả, REDIS 127.0.0.1:9) — chốt thiếu thì probe giả
		// được gọi và ca đỏ vì exit 0.
		{"redisLenh SWAPDB", mucAuthOff("auth-off-login-a", golden.PathAuthLogin, "10.121.0.1",
			"  truoc:\n    - redisLenh: [SET, k, '1']\n    - redisLenh: [SWAPDB, '15', '0']\n"), "truoc[1].redisLenh: lệnh 'SWAPDB' không thuộc"},
		{"redisLenh FLUSHALL", mucAuthOff("auth-off-login-a", golden.PathAuthLogin, "10.121.0.1",
			"  truoc:\n    - redisLenh: [FLUSHALL]\n"), "truoc[0].redisLenh: lệnh 'FLUSHALL' không thuộc"},
		{"redisLenh CONFIG", mucAuthOff("auth-off-login-a", golden.PathAuthLogin, "10.121.0.1",
			"  truoc:\n    - redisLenh: [CONFIG, SET, dir, /tmp]\n"), "truoc[0].redisLenh: lệnh 'CONFIG' không thuộc"},
		{"redisLenh rỗng", mucAuthOff("auth-off-login-a", golden.PathAuthLogin, "10.121.0.1",
			"  truoc:\n    - redisLenh: []\n"), "truoc[0].redisLenh: cần [tên lệnh"},
		{"token khai sha256", mucAuthOff("auth-off-a", golden.PathAuthRefresh, "10.121.0.1", tokenAuthOffThu+"    sha256: abc\n"),
			"token.sha256 do lượt chụp ghi"},
		{"token cookie kèm header Cookie", strings.Replace(mucAuthOff("auth-off-a", golden.PathAuthRefresh, "10.121.0.1", tokenAuthOffThu),
			"  headers:\n", "  headers:\n    Cookie: a=b\n", 1), "headers không được khai cookie"},
		{"dongHo ở mục không probe", "- id: mo\n  method: GET\n  path: /x\n  dongHo: 5\n", "dongHo chỉ đi cùng probe 'auth-offline'"},
	} {
		t.Run("exit 2: "+tc.name, func(t *testing.T) {
			t.Parallel()
			m := taoMoiTruongAuthOff(t)
			out, code, dir := m.chay(t, tc.yaml)
			if code != 2 || !strings.Contains(out, tc.loi) {
				t.Fatalf("exit=%d, muốn 2 với %q:\n%s", code, tc.loi, out)
			}
			if ev := m.n.cacSuKien(); len(ev) > 0 {
				t.Errorf("khai sai mà vẫn gọi NestJS: %q", ev)
			}
			if l := m.nhatKyStub(t); len(l) > 0 {
				t.Errorf("khai sai mà vẫn gọi probe: %q", l)
			}
			entries, _ := os.ReadDir(filepath.Join(dir, "responses"))
			if len(entries) > 0 {
				t.Errorf("khai sai mà vẫn ghi %d golden", len(entries))
			}
		})
	}
}

// giuKhoaThu giữ flock LOCK_EX trên duong (khoá DB 15 của một TMPDIR riêng của
// test) cho tới khi gọi nha() hay test xong.
func giuKhoaThu(t *testing.T, duong string) (nha func()) {
	t.Helper()
	f, err := os.OpenFile(duong, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	var mot sync.Once
	nha = func() {
		mot.Do(func() {
			_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
			_ = f.Close()
		})
	}
	t.Cleanup(nha)
	return nha
}

// Khoá DB 15 và hạn của probe (B1-5, đợt sửa cuối lát 2b): script thử khoá
// không chờ trước, phải chờ thì in "chờ khoá DB 15" và chờ tối đa
// CHO_KHOA_DB15_TOI_DA giây (hết ⇒ exit 1, không gọi probe); mỗi lần chạy
// probe auth-offline có hạn HAN_PROBE_AUTH_OFF giây (quá ⇒ dừng probe, exit 1,
// không ghi). TMPDIR riêng của test: khoá thật của test Go không liên quan.
func TestCaptureGolden_AuthOff_KhoaVaHan(t *testing.T) {
	canPythonYAML(t)
	muc := mucAuthOff("auth-off-login-a", golden.PathAuthLogin, "10.121.0.1", "")

	t.Run("khoá bận rồi nhả: in chờ khoá, chụp", func(t *testing.T) {
		t.Parallel()
		m := taoMoiTruongAuthOff(t)
		nha := giuKhoaThu(t, filepath.Join(m.tmpdir, "flash-sale-golang-redis-db15.lock"))
		go func() { time.Sleep(1500 * time.Millisecond); nha() }()
		out, code, dir := m.chay(t, muc, "CHO_KHOA_DB15_TOI_DA=60")
		if code != 0 || !strings.Contains(out, "chờ khoá DB 15") {
			t.Fatalf("exit=%d, muốn 0 và in chờ khoá DB 15:\n%s", code, out)
		}
		docGoldenTam(t, dir, "auth-off-login-a")
	})

	t.Run("khoá bận quá CHO_KHOA_DB15_TOI_DA: exit 1, không gọi probe", func(t *testing.T) {
		t.Parallel()
		m := taoMoiTruongAuthOff(t)
		giuKhoaThu(t, filepath.Join(m.tmpdir, "flash-sale-golang-redis-db15.lock"))
		out, code, dir := m.chay(t, muc, "CHO_KHOA_DB15_TOI_DA=1")
		if code != 1 || !strings.Contains(out, "chờ khoá DB 15") || !strings.Contains(out, "hết 1 s chờ khoá DB 15") {
			t.Fatalf("exit=%d, muốn 1 và báo hết giờ chờ khoá:\n%s", code, out)
		}
		if l := m.nhatKyStub(t); len(l) != 0 {
			t.Errorf("không giữ được khoá mà vẫn gọi probe: %q", l)
		}
		khongCoGolden(t, dir, "auth-off-login-a")
	})

	for _, buoc := range []string{"KIEM", "CHUP"} {
		t.Run("--"+strings.ToLower(buoc)+" quá HAN_PROBE_AUTH_OFF: dừng probe, exit 1, không ghi", func(t *testing.T) {
			t.Parallel()
			m := taoMoiTruongAuthOff(t)
			bat := time.Now()
			out, code, dir := m.chay(t, muc, "HAN_PROBE_AUTH_OFF=1", "STUB_AUTHOFF_NGU_"+buoc+"=20")
			if code != 1 || !strings.Contains(out, "quá hạn 1 s") {
				t.Fatalf("exit=%d, muốn 1 và báo quá hạn:\n%s", code, out)
			}
			if d := time.Since(bat); d > 15*time.Second {
				t.Errorf("script chờ probe %v — hạn 1 s không áp", d)
			}
			khongCoGolden(t, dir, "auth-off-login-a")
		})
	}
}

// Mục anonymize của lượt chụp offline (lát 2c, đợt sửa cuối F2) — script với
// probe giả (STUB_AUTHOFF_RA đè bản ghi):
//   - T9-I1: số dòng audit probe trả khác soAuditAnDanh của mục ⇒ exit 1,
//     KHÔNG ghi golden;
//   - B2-M3: 201 với soAuditAnDanh 1 mà dbSauAnDanh không đúng một dòng nạn
//     nhân đã scrub (email deleted-…) ⇒ exit 1, không ghi;
//   - T9-m4: token.roleJSON số không chuẩn JS hay null YAML trần ⇒ exit 2
//     trước mọi probe.
func TestCaptureGolden_AuthOff_Anonymize(t *testing.T) {
	canPythonYAML(t)
	const uuidNan = "5b2c0000-0000-7000-8000-00000000b001"
	muc := func(soAudit, roleJSON string) string {
		tk := "  token:\n    noi: bearer\n    loai: access\n    sub: u\n" + roleJSON + "    sid: s\n    tokenType: access\n" +
			"    ky: access\n    alg: HS256\n    iat: 1791170430\n    exp: 1791171330\n"
		return mucAuthOff("auth-off-anonymize-thu", "/api/v1/auth/"+uuidNan+"/anonymize", "10.121.0.3",
			"  body: '{}'\n  nanNhan: '"+uuidNan+"'\n  soAuditAnDanh: "+soAudit+"\n"+tk)
	}
	const role = "    role: ADMIN\n"
	dongAudit := `[{"userId": null, "action": "user.anonymized", "entityType": "User", "entityId": "` + uuidNan +
		`", "newValue": {}, "ipAddress": "10.121.0.3", "userAgent": "unknown", "correlationId": null, ` +
		`"createdAt": "2026-10-05T03:20:32.250Z"}]`
	nanNhan := func(email string) string {
		return `[{"id": "` + uuidNan + `", "email": "` + email + `", "name": null, "role": "USER", "status": 0, "deleted": 1, ` +
			`"matKhau": {"phienBan": "anonymized", "cost": 0, "khopMatKhauThu": false, "khop72Dau": false}, ` +
			`"createdAt": "2026-10-05T00:00:00.000Z", "updatedAt": "2026-10-05T00:00:00.000Z", "phone": null, "avatar": null}]`
	}
	ra := func(audit, dbSau string) string {
		return "STUB_AUTHOFF_RA={\"setCookie\": [], \"headers\": [[\"Content-Type\", \"application/json\"]], " +
			"\"dbSau\": [], \"audit\": " + audit + ", \"dbSauAnDanh\": " + dbSau + "}"
	}
	for _, c := range []struct {
		ten, yaml, ra string
		exit          int
		loi           string
	}{
		{"đúng: một audit, nạn nhân đã scrub", muc("1", role), ra(dongAudit, nanNhan("deleted-0123456789abcdef@anonymized.local")), 0, ""},
		{"khai 1, Nest 0 dòng audit", muc("1", role), ra("[]", nanNhan("deleted-x@anonymized.local")), 1, "soAuditAnDanh"},
		{"khai 0, Nest 1 dòng audit", muc("0", role), ra(dongAudit, nanNhan("deleted-x@anonymized.local")), 1, "soAuditAnDanh"},
		{"201 có audit, dbSauAnDanh rỗng", muc("1", role), ra(dongAudit, "[]"), 1, "dbSauAnDanh"},
		{"201 có audit, nạn nhân chưa scrub", muc("1", role), ra(dongAudit, nanNhan("sp2-anon-001@flashsale.test")), 1, "deleted-"},
		{"roleJSON 5.0 (không chuẩn JS)", muc("1", "    roleJSON: '5.0'\n"), "", 2, "roleJSON"},
		{"roleJSON 1e3", muc("1", "    roleJSON: '1e3'\n"), "", 2, "roleJSON"},
		{"roleJSON null YAML trần", muc("1", "    roleJSON: null\n"), "", 2, "roleJSON"},
		{"roleJSON số trần", muc("1", "    roleJSON: 5\n"), "", 2, "roleJSON"},
	} {
		t.Run(c.ten, func(t *testing.T) {
			t.Parallel()
			m := taoMoiTruongAuthOff(t)
			env := []string{}
			if c.ra != "" {
				env = append(env, c.ra)
			}
			out, code, dir := m.chay(t, c.yaml, env...)
			if code != c.exit || !strings.Contains(out, c.loi) {
				t.Fatalf("exit=%d, muốn %d với %q:\n%s", code, c.exit, c.loi, out)
			}
			if c.exit == 0 {
				docGoldenTam(t, dir, "auth-off-anonymize-thu")
				return
			}
			khongCoGolden(t, dir, "auth-off-anonymize-thu")
			if c.exit == 2 && len(m.nhatKyStub(t)) != 0 {
				t.Errorf("probe đã chạy %q — khai sai phải dừng trước", m.nhatKyStub(t))
			}
		})
	}
}
