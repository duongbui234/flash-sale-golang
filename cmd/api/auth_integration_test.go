// cmd/api/auth_integration_test.go
//
// Integration test của POST /api/v1/auth/refresh và POST /api/v1/auth/logout
// trên router THẬT (buildRouter: middleware.Base, jsbody, guard, module
// iam/auth, audit, rbac), Postgres thật (database test: schema + fixture RBAC
// + ba user mẫu) và Redis thật logical DB 15 (testredis.DB15: khoá file,
// FLUSHDB đầu và cuối; vết bằng testredis.GhiVet). Đồng hồ và bộ sinh tiêm
// qua routerDeps (spec SP2 A34); secret là giá trị CI công khai. Skip khi
// -short.
//
// Khoá ở mức route (Review Focus 1, 4, 5 của plan 2a): vết lệnh Redis đầy đủ
// theo spec SP2 §4.3 (kể cả pipeline RateLimit và 2× GET của logout), mốc đọc
// đồng hồ đúng chỗ và đúng thứ tự, audit theo correlation_id, log
// auth.phat_phien, ID-028, role luôn từ DB, NB-032, NB-034, đuổi phiên, phiên
// ma, phiên JSON lạ (A38), hex hoa, user bị xoá, sub không phải uuid,
// context.WithoutCancel (A37). Hai refresh đồng thời (NB-031, bốn nhánh
// (a)–(d)) ở Task 12 (internal/iam/auth/dua_test.go).
package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

// Secret CI công khai (.github/workflows/ci.yml), user mẫu (chỉ trong database
// test), sid, hex XSRF và mốc đồng hồ gốc của test.
const (
	secretCIAccess  = "ci-secret"
	secretCIRefresh = "ci-refresh-secret"
	uidAuthUser     = "0199f9c0-0000-7000-8000-000000000001"
	uidAuthSeller   = "0199f9c0-0000-7000-8000-000000000002"
	uidAuthAdmin    = "0199f9c0-0000-7000-8000-000000000003"
	uidAuthVang     = "0199f9c0-0000-7000-8000-0000000000ff" // không có trong iam.users
	sidAuth         = "0199f9c0-0000-4000-8000-0000000000a1"
	hexAuth         = "9a8b7c6d5e4f30211203f4e5d6c7b8a99a8b7c6d5e4f30211203f4e5d6c7b8a9"
	msAuth          = int64(1791170430250) // 2026-10-05T03:20:30.250Z
	hanTuan         = 7 * 24 * time.Hour
	msgRLNest       = "Quá nhiều request. Vui lòng thử lại sau 60 giây."
)

// quyenUSERNest: 22 permissions của USER theo thứ tự Nest trả (spec SP2 §8.1,
// chụp sống).
var quyenUSERNest = []string{
	"product:read", "cart:read", "cart:create", "cart:update", "cart:delete", "order:read",
	"order:create", "payment:read", "payment:create", "flash-sale:join", "flash-sale:purchase",
	"notification:read", "notification:update", "notification_preference:manage",
	"review:create", "review:read:own", "review:update:own", "review:delete:own",
	"review:vote", "review:report", "voucher:read", "voucher:claim",
}

func msAuthCong(giay int) time.Time { return time.UnixMilli(msAuth + int64(giay)*1000).UTC() }

// dongHoAuth: đồng hồ tiêm vào routerDeps.Now. Lần đọc thứ i trả moc[i] (hết
// danh sách thì trả mốc cuối); đếm số lần đọc.
type dongHoAuth struct {
	mu  sync.Mutex
	moc []time.Time
	n   int
}

func (d *dongHoAuth) now() time.Time {
	d.mu.Lock()
	defer d.mu.Unlock()
	i := min(d.n, len(d.moc)-1)
	d.n++
	if i < 0 {
		return time.UnixMilli(msAuth).UTC()
	}
	return d.moc[i]
}

func (d *dongHoAuth) dat(moc ...time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.moc, d.n = moc, 0
}

func (d *dongHoAuth) soLan() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.n
}

// logAuth: slog.Handler của routerDeps.Logger, giữ message, attr và
// correlation id của ctx (log handler của platform/log thêm correlationId từ
// đúng ctx đó).
type logAuth struct {
	mu   sync.Mutex
	dong []dongLogAuth
}

type dongLogAuth struct {
	msg, corr string
	attr      map[string]string
}

func (g *logAuth) Enabled(context.Context, slog.Level) bool { return true }
func (g *logAuth) WithAttrs([]slog.Attr) slog.Handler       { return g }
func (g *logAuth) WithGroup(string) slog.Handler            { return g }
func (g *logAuth) Handle(ctx context.Context, r slog.Record) error {
	d := dongLogAuth{msg: r.Message, corr: middleware.CorrelationIDFrom(ctx), attr: map[string]string{}}
	r.Attrs(func(a slog.Attr) bool {
		d.attr[a.Key] = a.Value.String()
		return true
	})
	g.mu.Lock()
	defer g.mu.Unlock()
	g.dong = append(g.dong, d)
	return nil
}

func (g *logAuth) theoMsg(msg string) []dongLogAuth {
	g.mu.Lock()
	defer g.mu.Unlock()
	var ra []dongLogAuth
	for _, d := range g.dong {
		if d.msg == msg {
			ra = append(ra, d)
		}
	}
	return ra
}

// moiTruongAuth: router thật trên database test và Redis DB 15.
type moiTruongAuth struct {
	h      http.Handler
	rdb    *goredis.Client
	vet    *testredis.Vet
	pool   *pgxpool.Pool
	dongHo *dongHoAuth
	log    *logAuth
	cho    []func(context.Context) error
}

// moAuth dựng môi trường với cfg.Env = env (production ⇒ cookie Secure).
func moAuth(t *testing.T, env string) *moiTruongAuth {
	t.Helper()
	ctx := context.Background()
	db := testdb.TaoDatabaseCoSchema(t)
	testdb.NapSeed(t, db, "rbac.sql")
	for _, u := range [][2]string{{uidAuthUser, "USER"}, {uidAuthSeller, "SELLER"}, {uidAuthAdmin, "ADMIN"}} {
		// Thứ tự cột của db/schema.sql: id, email, mật khẩu (chuỗi giữ chỗ không
		// phải bcrypt), name, phone, avatar, role, status, deleted, created_at,
		// updated_at.
		if _, err := db.Conn.Exec(ctx, `INSERT INTO iam.users VALUES ($1::text::uuid, $2, 'khong-phai-bcrypt', NULL, NULL, NULL,
			$3::text::iam."Role", 1, 0, now(), now())`, u[0], u[0]+"@auth.test", u[1]); err != nil {
			t.Fatal(err)
		}
	}
	pool, err := pg.New(ctx, &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	// Đăng ký SAU cleanup DROP của testdb ⇒ chạy TRƯỚC nó.
	t.Cleanup(pool.Close)
	rdb := testredis.DB15(t)
	m := &moiTruongAuth{rdb: rdb, pool: pool, dongHo: &dongHoAuth{}, log: &logAuth{}}
	d := testDeps()
	cfg := *d.Cfg
	cfg.Env, cfg.JWTSecret, cfg.JWTRefreshSecret = env, secretCIAccess, secretCIRefresh
	d.Cfg, d.Pool, d.Redis, d.Now = &cfg, pool, rdb, m.dongHo.now
	d.SinhHex32 = func() string { return hexAuth }
	d.Logger = slog.New(m.log)
	d.ChoPha2 = func(_ string, f func(context.Context) error) { m.cho = append(m.cho, f) }
	m.h = buildRouter(d)
	m.vet = testredis.GhiVet(rdb)
	return m
}

func (m *moiTruongAuth) goi(t *testing.T, ctx context.Context, path string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, path, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	m.h.ServeHTTP(rec, req)
	return rec
}

// vetAuth: vết từ lần Xoa gần nhất, bỏ lệnh mức kết nối (spec SP2 §10.3);
// member ZADD của rate_limit thành "<ms>-*".
func (m *moiTruongAuth) vetAuth() []string {
	var ra []string
	for _, l := range m.vet.Lay() {
		switch l[0] {
		case "HELLO", "AUTH", "CLIENT", "SELECT", "PING":
			continue
		}
		if l[0] == "ZADD" && len(l) == 4 && strings.HasPrefix(l[1], "rate_limit:") {
			l[3] = l[3][:strings.IndexByte(l[3], '-')+1] + "*"
		}
		ra = append(ra, strings.Join(l, " "))
	}
	return ra
}

// lenhAuth thực thi lệnh dựng trạng thái (trước vet.Xoa).
func (m *moiTruongAuth) lenhAuth(t *testing.T, args ...any) {
	t.Helper()
	if err := m.rdb.Do(context.Background(), args...).Err(); err != nil {
		t.Fatalf("%v: %v", args, err)
	}
}

// phienNest ghi trạng thái một phiên như Nest login: session JSON, zset điểm
// ms, refresh_token = sha256 hex thường của refresh.
func (m *moiTruongAuth) phienNest(t *testing.T, uid, role, sid, refresh string, ms int64) {
	t.Helper()
	m.lenhAuth(t, "SET", "session:"+sid, fmt.Sprintf(`{"userId":%q,"role":%q,"createdAt":%d,"lastAuthAt":%d,"lastSeenAt":%d}`,
		uid, role, ms-5000, ms-2000, ms), "EX", "604800")
	m.lenhAuth(t, "ZADD", "user_sessions:"+uid, ms, sid)
	m.lenhAuth(t, "SET", "refresh_token:"+sid, bamHex(refresh), "EX", "604800")
}

func bamHex(s string) string {
	b := sha256.Sum256([]byte(s))
	return hex.EncodeToString(b[:])
}

func (m *moiTruongAuth) gia(t *testing.T, khoa string) (string, bool) {
	t.Helper()
	v, err := m.rdb.Get(context.Background(), khoa).Result()
	if err == goredis.Nil {
		return "", false
	}
	if err != nil {
		t.Fatal(err)
	}
	return v, true
}

func (m *moiTruongAuth) ttl(t *testing.T, khoa string) int64 {
	t.Helper()
	n, err := m.rdb.Do(context.Background(), "TTL", khoa).Int64()
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// dongAudit: "action|user_id|entity_id|new_value|ip|ua|created_at" của mọi dòng
// audit có correlation_id, sau khi chờ bộ ghi như pha 2 của lifecycle.
// new_value là text jsonb của PG.
func (m *moiTruongAuth) dongAudit(t *testing.T, corr string) []string {
	t.Helper()
	ctx, huy := context.WithTimeout(context.Background(), 5*time.Second)
	defer huy()
	for _, f := range m.cho {
		if err := f(ctx); err != nil {
			t.Fatalf("chờ bộ ghi audit: %v", err)
		}
	}
	rows, err := m.pool.Query(context.Background(), `SELECT action || '|' || coalesce(user_id::text, 'NULL') || '|' || entity_id
		|| '|' || coalesce(new_value::text, 'NULL') || '|' || ip_address || '|' || user_agent || '|'
		|| to_char(created_at, 'YYYY-MM-DD"T"HH24:MI:SS.MS') FROM platform.audit_logs WHERE correlation_id = $1 ORDER BY id`, corr)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ds []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		ds = append(ds, s)
	}
	return ds
}

func gioAudit(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000") }

// vetRL: pipeline RateLimit (spec SP2 §4.3) cho khoá và mốc ms.
func vetRL(khoa string, ms int64) []string {
	return []string{
		fmt.Sprintf("ZREMRANGEBYSCORE %s 0 %d", khoa, ms-60000),
		"ZCARD " + khoa,
		fmt.Sprintf("ZADD %s %d %d-*", khoa, ms, ms),
		"EXPIRE " + khoa + " 61",
	}
}

func soVetAuth(t *testing.T, got, muon []string) {
	t.Helper()
	if !slices.Equal(got, muon) {
		t.Errorf("vết lệnh Redis:\n  %s\nmuốn:\n  %s", strings.Join(got, "\n  "), strings.Join(muon, "\n  "))
	}
}

func ghep(ds ...[]string) []string { return slices.Concat(ds...) }

func refreshAuth(t *testing.T, sub, sid string, iat time.Time, han time.Duration) string {
	t.Helper()
	tok, err := testauth.MintRefresh(secretCIRefresh, sub, sid, iat, han)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func accessAuth(t *testing.T, sub, role, sid string, iat time.Time, han time.Duration) string {
	t.Helper()
	tok, err := testauth.MintAccess(secretCIAccess, sub, role, sid, iat, han)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// vetPhat: phần BoPhien của refresh thành công (đọc phiên, ghi phiên, ZADD,
// refresh_token, ZCARD) với JSON phiên mới, mốc ms và token refresh mới.
func vetPhat(uid, sid, phienMoi string, ts int64, refreshMoi string) []string {
	return []string{
		"GET session:" + sid,
		"SET session:" + sid + " " + phienMoi + " EX 604800",
		fmt.Sprintf("ZADD user_sessions:%s %d %s", uid, ts, sid),
		"SET refresh_token:" + sid + " " + bamHex(refreshMoi) + " EX 604800",
		"ZCARD user_sessions:" + uid,
	}
}

// vetDungLaiPerms: hụt cache perms:<role> ⇒ dựng lại bằng MULTI (ID-029) rồi
// SMEMBERS lần hai (spec SP2 §8.1).
func vetDungLaiPerms(role string, ds []string) []string {
	k := "perms:" + role
	return []string{"SMEMBERS " + k, "MULTI", "DEL " + k, "SADD " + k + " " + strings.Join(ds, " "),
		"EXPIRE " + k + " 3600", "EXEC", "SMEMBERS " + k}
}

func vetThuHoi(uid, sid string) []string {
	return []string{"DEL session:" + sid + " refresh_token:" + sid, "ZREM user_sessions:" + uid + " " + sid,
		"SET blocklist:sid:" + sid + " 1 EX 900"}
}

// payloadJWT giải đoạn payload của token.
func payloadJWT(t *testing.T, tok string) map[string]any {
	t.Helper()
	phan := strings.Split(tok, ".")
	if len(phan) != 3 {
		t.Fatalf("token không ba đoạn")
	}
	b, err := base64.RawURLEncoding.DecodeString(phan[1])
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

type thanPhat struct {
	Success bool `json:"success"`
	Data    struct {
		AccessToken string   `json:"accessToken"`
		Permissions []string `json:"permissions"`
	} `json:"data"`
	Msg string `json:"msg"`
}

var (
	reHex64       = regexp.MustCompile(`^[0-9a-f]{64}$`)
	reKhoaPhien   = regexp.MustCompile(`^\{"userId":"[^"]*","role":"[^"]*","createdAt":[^,]*,"lastAuthAt":[^,]*,"lastSeenAt":[0-9]+\}$`)
	roleHopLeNest = []string{"ADMIN", "SELLER", "USER"}
	thanLoiAuth   = func(msg string) string { return `{"success":false,"data":null,"msg":"` + msg + `"}` }
)

// kiemBatBien: bất biến state sau một refresh 201 (spec SP2 §10.1 "bất biến
// state", §4.3, §8.3): session đúng 5 key đúng thứ tự, lastSeenAt số nguyên
// ms; refresh_token 64 hex thường = sha256 của cookie mới; score zset của sid
// là số nguyên ms ≥ 10^12; access token có role ∈ {ADMIN, SELLER, USER}.
func (m *moiTruongAuth) kiemBatBien(t *testing.T, uid, sid, access, refresh string) {
	t.Helper()
	ph, _ := m.gia(t, "session:"+sid)
	if !reKhoaPhien.MatchString(ph) {
		t.Errorf("session:%s = %s, muốn 5 key đúng thứ tự, lastSeenAt số nguyên ms", sid, ph)
	}
	rt, _ := m.gia(t, "refresh_token:"+sid)
	if !reHex64.MatchString(rt) || rt != bamHex(refresh) {
		t.Errorf("refresh_token:%s = %q, muốn sha256 hex thường của cookie mới", sid, rt)
	}
	diem, err := m.rdb.ZScore(context.Background(), "user_sessions:"+uid, sid).Result()
	if err != nil || diem < 1e12 || diem != float64(int64(diem)) {
		t.Errorf("score user_sessions:%s/%s = %v (%v), muốn số nguyên ms", uid, sid, diem, err)
	}
	if r, _ := payloadJWT(t, access)["role"].(string); !slices.Contains(roleHopLeNest, r) {
		t.Errorf("access token role = %q, muốn ADMIN/SELLER/USER từ DB", r)
	}
}

// Refresh thành công trên router thật (spec SP2 §5.4, §4.3 "REFRESH (thành
// công)", §5.2; A34): vết lệnh đầy đủ — pipeline RateLimit 20/60 s theo IP,
// GET session, GETDEL, GET session, SET session, ZADD, SET refresh_token,
// ZCARD, rồi perms:USER vắng ⇒ dựng lại bằng MULTI — và TÁM lần đọc đồng hồ
// đúng thứ tự: RateLimit, DocRefresh, audit (created_at), ký access, ký
// refresh, mốc phiên, Expires refreshToken, Expires XSRF-TOKEN (mỗi lần một
// giây khác, nên mỗi lần đọc lộ ra ở đúng chỗ của nó). Cookie cũ hết hạn đúng
// ở lần đọc thứ ba: DocRefresh phải dùng lần đọc thứ hai. createdAt,
// lastAuthAt của phiên cũ giữ nguyên. Audit user.token.refreshed theo
// correlation_id; log auth.phat_phien. Production: Set-Cookie có Secure.
func TestAuthRefresh_RouterThat_VetVaDongHo(t *testing.T) {
	for _, env := range []string{"test", "production"} {
		t.Run(env, func(t *testing.T) {
			m := moAuth(t, env)
			ctx := context.Background()
			giay0 := msAuthCong(0).Unix()
			cu := refreshAuth(t, uidAuthUser, sidAuth, time.Unix(giay0+2, 0).Add(-hanTuan), hanTuan) // exp = giây của lần đọc 3
			m.phienNest(t, uidAuthUser, "USER", sidAuth, cu, msAuth-3_600_000)
			m.vet.Xoa()
			moc := []time.Time{msAuthCong(0), msAuthCong(1), msAuthCong(2), msAuthCong(3), msAuthCong(4), msAuthCong(5), msAuthCong(6), msAuthCong(7)}
			m.dongHo.dat(moc...)
			rec := m.goi(t, ctx, "/api/v1/auth/refresh", map[string]string{"Cookie": "refreshToken=" + cu,
				"X-Correlation-ID": "auth-it-refresh-" + env, "X-Forwarded-For": "10.121.200.1", "User-Agent": "ua-auth-it"})

			access := accessAuth(t, uidAuthUser, "USER", sidAuth, moc[3], 900*time.Second)
			moi := refreshAuth(t, uidAuthUser, sidAuth, moc[4], hanTuan)
			than := `{"success":true,"data":{"accessToken":"` + access + `","permissions":["` + strings.Join(quyenUSERNest, `","`) +
				`"]},"msg":"Làm mới token thành công"}`
			if rec.Code != http.StatusCreated || rec.Body.String() != than {
				t.Fatalf("= %d %s\nmuốn 201 %s", rec.Code, rec.Body, than)
			}
			secure := ""
			if env == "production" {
				secure = "; Secure"
			}
			muonCookie := []string{
				"refreshToken=" + moi + "; Max-Age=604800; Path=/api/v1/auth/refresh; Expires=" + moc[6].Add(hanTuan).Format(http.TimeFormat) +
					"; HttpOnly" + secure + "; SameSite=Lax",
				"XSRF-TOKEN=" + hexAuth + "; Max-Age=604800; Path=/; Expires=" + moc[7].Add(hanTuan).Format(http.TimeFormat) + secure + "; SameSite=Strict",
			}
			if sc := rec.Header().Values("Set-Cookie"); !slices.Equal(sc, muonCookie) {
				t.Errorf("Set-Cookie =\n  %q\nmuốn\n  %q", sc, muonCookie)
			}
			phienMoi := fmt.Sprintf(`{"userId":%q,"role":"USER","createdAt":%d,"lastAuthAt":%d,"lastSeenAt":%d}`,
				uidAuthUser, msAuth-3_605_000, msAuth-3_602_000, moc[5].UnixMilli())
			soVetAuth(t, m.vetAuth(), ghep(
				vetRL("rate_limit:10.121.200.1:/api/v1/auth/refresh", moc[0].UnixMilli()),
				[]string{"GET session:" + sidAuth, "GETDEL refresh_token:" + sidAuth},
				vetPhat(uidAuthUser, sidAuth, phienMoi, moc[5].UnixMilli(), moi),
				vetDungLaiPerms("USER", quyenUSERNest)))
			if n := m.dongHo.soLan(); n != 8 {
				t.Errorf("số lần đọc đồng hồ = %d, muốn 8", n)
			}
			if got, muon := m.dongAudit(t, "auth-it-refresh-"+env), []string{"user.token.refreshed|" + uidAuthUser + "|" + uidAuthUser +
				`|{"sid": "` + sidAuth + `"}|10.121.200.1|ua-auth-it|` + gioAudit(moc[2])}; !slices.Equal(got, muon) {
				t.Errorf("audit = %q\nmuốn %q", got, muon)
			}
			if ph, _ := m.gia(t, "session:"+sidAuth); ph != phienMoi {
				t.Errorf("session sau = %s, muốn %s", ph, phienMoi)
			}
			for _, k := range []string{"session:" + sidAuth, "refresh_token:" + sidAuth} {
				if n := m.ttl(t, k); n < 604795 || n > 604800 {
					t.Errorf("TTL %s = %d, muốn 604800", k, n)
				}
			}
			if n := m.ttl(t, "perms:USER"); n < 3595 || n > 3600 {
				t.Errorf("TTL perms:USER = %d, muốn 3600", n)
			}
			m.kiemBatBien(t, uidAuthUser, sidAuth, access, moi)
			logs := m.log.theoMsg("auth.phat_phien")
			if len(logs) != 1 || logs[0].corr != "auth-it-refresh-"+env ||
				fmt.Sprint(logs[0].attr) != fmt.Sprint(map[string]string{"sid": sidAuth, "userId": uidAuthUser}) {
				t.Errorf("log auth.phat_phien = %+v, muốn một dòng {sid, userId} với correlation của request", logs)
			}
		})
	}
}

// Nhánh lỗi của refresh trên router thật (spec SP2 §5.4 bảng lỗi, §4.3
// "REFRESH, phiên mất / dùng lại / user không còn"; Review Focus 1, 4, 5):
// từng vết lệnh, kết quả audit và trạng thái Redis sau. RateLimit luôn chạy
// trước (ZADD, kể cả 401 và 429). Không response lỗi nào có Set-Cookie.
func TestAuthRefresh_RouterThat_NhanhLoi(t *testing.T) {
	m := moAuth(t, "test")
	ctx := context.Background()
	giay := msAuthCong(0).Unix()
	cu := func(sub, sid string) string { return refreshAuth(t, sub, sid, msAuthCong(-60), hanTuan) }
	sidN := func(i int) string { return fmt.Sprintf("0199f9c0-0000-4000-8000-0000000001%02d", i) }
	ky := func(alg, payload string) string {
		tok, err := testauth.KyTho(alg, secretCIRefresh, []byte(`{"alg":"`+alg+`","typ":"JWT"}`), []byte(payload))
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	type ca struct {
		ten      string
		dung     func(sid string) string // dựng trạng thái, trả cookie (giá trị refreshToken)
		cookie   bool                    // false ⇒ không gửi cookie
		status   int
		msg      string
		vetSau   func(sid string) []string // vết sau pipeline RateLimit
		audit    func(sid string) []string // dòng audit "action|new_value"
		kiemSau  func(t *testing.T, sid string)
		dienRL20 bool // khoá rate_limit đã có 20 phần tử trong cửa sổ
	}
	cas := []ca{
		{ten: "dung-lai-hash-lech", cookie: true, status: 401, msg: "Refresh token không hợp lệ",
			dung: func(sid string) string {
				m.phienNest(t, uidAuthUser, "USER", sid, "token-khac", msAuth-60000)
				return cu(uidAuthUser, sid)
			},
			vetSau: func(sid string) []string {
				return ghep([]string{"GET session:" + sid, "GETDEL refresh_token:" + sid}, vetThuHoi(uidAuthUser, sid))
			},
			audit: func(sid string) []string {
				return []string{`user.refresh_token.reuse_detected|{"sid": "` + sid + `", "reason": "refresh_token_reuse_detected"}`}
			},
			kiemSau: func(t *testing.T, sid string) {
				if _, co := m.gia(t, "session:"+sid); co {
					t.Errorf("session còn sau thu hồi")
				}
				if n := m.ttl(t, "blocklist:sid:"+sid); n < 895 || n > 900 {
					t.Errorf("TTL blocklist = %d, muốn 900", n)
				}
			}},
		{ten: "refresh-token-vang", cookie: true, status: 401, msg: "Refresh token không hợp lệ",
			dung: func(sid string) string {
				m.lenhAuth(t, "SET", "session:"+sid, `{"userId":"x","role":"USER","createdAt":1,"lastAuthAt":1,"lastSeenAt":1}`, "EX", "604800")
				return cu(uidAuthUser, sid)
			},
			vetSau: func(sid string) []string {
				return ghep([]string{"GET session:" + sid, "GETDEL refresh_token:" + sid}, vetThuHoi(uidAuthUser, sid))
			},
			audit: func(sid string) []string {
				return []string{`user.refresh_token.reuse_detected|{"sid": "` + sid + `", "reason": "refresh_token_reuse_detected"}`}
			}},
		{ten: "sau-logout-blocklist-ve-900", cookie: true, status: 401, msg: "Phiên đăng nhập đã bị thu hồi",
			dung: func(sid string) string {
				m.lenhAuth(t, "SET", "blocklist:sid:"+sid, "1", "EX", "300")
				return cu(uidAuthUser, sid)
			},
			vetSau: func(sid string) []string { return ghep([]string{"GET session:" + sid}, vetThuHoi(uidAuthUser, sid)) },
			audit: func(sid string) []string {
				return []string{`user.refresh_token.reuse_detected|{"sid": "` + sid + `", "reason": "missing_session"}`}
			},
			kiemSau: func(t *testing.T, sid string) {
				if n := m.ttl(t, "blocklist:sid:"+sid); n < 895 || n > 900 {
					t.Errorf("TTL blocklist sau refresh-sau-logout = %d, muốn 900 (NB-034 ghi đè 300)", n)
				}
			}},
		{ten: "phien-chuoi-rong", cookie: true, status: 401, msg: "Phiên đăng nhập đã bị thu hồi",
			dung: func(sid string) string {
				m.lenhAuth(t, "SET", "session:"+sid, "", "EX", "604800")
				return cu(uidAuthUser, sid)
			},
			vetSau: func(sid string) []string { return ghep([]string{"GET session:" + sid}, vetThuHoi(uidAuthUser, sid)) },
			audit: func(sid string) []string {
				return []string{`user.refresh_token.reuse_detected|{"sid": "` + sid + `", "reason": "missing_session"}`}
			}},
		{ten: "user-bi-xoa", cookie: true, status: 401, msg: "User không tồn tại",
			dung: func(sid string) string {
				c := cu(uidAuthVang, sid)
				m.phienNest(t, uidAuthVang, "USER", sid, c, msAuth-60000)
				return c
			},
			vetSau: func(sid string) []string { return []string{"GET session:" + sid, "GETDEL refresh_token:" + sid} },
			kiemSau: func(t *testing.T, sid string) {
				if _, co := m.gia(t, "refresh_token:"+sid); co {
					t.Errorf("refresh_token còn, muốn đã mất (GETDEL)")
				}
				if _, co := m.gia(t, "session:"+sid); !co {
					t.Errorf("session mất, muốn còn (không thu hồi)")
				}
			}},
		{ten: "sub-khong-phai-uuid-500-sau-getdel", cookie: true, status: 500, msg: "Internal server error",
			dung: func(sid string) string {
				c := cu("abc", sid)
				m.phienNest(t, "abc", "USER", sid, c, msAuth-60000)
				return c
			},
			vetSau: func(sid string) []string { return []string{"GET session:" + sid, "GETDEL refresh_token:" + sid} },
			kiemSau: func(t *testing.T, sid string) {
				if _, co := m.gia(t, "refresh_token:"+sid); co {
					t.Errorf("refresh_token còn, muốn đã mất trước khi PG trả 22P02")
				}
			}},
		{ten: "thieu-sid-id028", cookie: true, status: 401, msg: "Phiên đăng nhập đã bị thu hồi",
			dung: func(string) string {
				return ky("HS256", fmt.Sprintf(`{"sub":%q,"tokenType":"refresh","iat":%d,"exp":%d}`, uidAuthUser, giay-60, giay+600))
			}},
		{ten: "thieu-sub-id028", cookie: true, status: 401, msg: "Phiên đăng nhập đã bị thu hồi",
			dung: func(sid string) string {
				m.phienNest(t, uidAuthUser, "USER", sid, "x", msAuth-60000)
				return ky("HS256", fmt.Sprintf(`{"sid":%q,"tokenType":"refresh","iat":%d,"exp":%d}`, sid, giay-60, giay+600))
			},
			kiemSau: func(t *testing.T, sid string) {
				if _, co := m.gia(t, "refresh_token:"+sid); !co {
					t.Errorf("refresh_token mất, muốn còn (ID-028: không chạm Redis)")
				}
			}},
		{ten: "hs512-token-access", cookie: true, status: 401, msg: "Refresh token không hợp lệ",
			dung: func(sid string) string {
				return ky("HS512", fmt.Sprintf(`{"sub":%q,"sid":%q,"tokenType":"access","iat":%d,"exp":%d}`, uidAuthUser, sid, giay-60, giay+600))
			}},
		{ten: "access-token-lam-cookie-500", cookie: true, status: 500, msg: "Internal server error",
			dung: func(sid string) string {
				return accessAuth(t, uidAuthUser, "USER", sid, msAuthCong(-60), 900*time.Second)
			}},
		{ten: "khong-cookie", cookie: false, status: 401, msg: "Không có refresh token",
			dung: func(string) string { return "" }},
		{ten: "luot-21-trong-60s", cookie: true, status: 429, msg: msgRLNest, dienRL20: true,
			dung: func(sid string) string { return cu(uidAuthUser, sid) }},
	}
	for i, c := range cas {
		t.Run(c.ten, func(t *testing.T) {
			sid := sidN(i)
			ip := fmt.Sprintf("10.121.201.%d", i+1)
			khoaRL := "rate_limit:" + ip + ":/api/v1/auth/refresh"
			cookie := c.dung(sid)
			if c.dienRL20 {
				for j := range 20 {
					m.lenhAuth(t, "ZADD", khoaRL, msAuth-1000-int64(j), fmt.Sprintf("%d-thu%02d", msAuth-1000-int64(j), j))
				}
			}
			m.vet.Xoa()
			m.dongHo.dat(msAuthCong(0))
			corr := "auth-it-loi-" + c.ten
			hdr := map[string]string{"X-Correlation-ID": corr, "X-Forwarded-For": ip}
			if c.cookie {
				hdr["Cookie"] = "refreshToken=" + cookie
			}
			rec := m.goi(t, ctx, "/api/v1/auth/refresh", hdr)
			if rec.Code != c.status || rec.Body.String() != thanLoiAuth(c.msg) {
				t.Errorf("= %d %s, muốn %d %s", rec.Code, rec.Body, c.status, thanLoiAuth(c.msg))
			}
			if sc := rec.Header().Values("Set-Cookie"); len(sc) != 0 {
				t.Errorf("Set-Cookie = %q, muốn không có", sc)
			}
			var sau []string
			if c.vetSau != nil {
				sau = c.vetSau(sid)
			}
			soVetAuth(t, m.vetAuth(), ghep(vetRL(khoaRL, msAuth), sau))
			var muonAudit []string
			if c.audit != nil {
				muonAudit = c.audit(sid)
			}
			var gotAudit []string
			for _, d := range m.dongAudit(t, corr) {
				p := strings.Split(d, "|")
				gotAudit = append(gotAudit, p[0]+"|"+p[3])
			}
			if !slices.Equal(gotAudit, muonAudit) {
				t.Errorf("audit = %q, muốn %q", gotAudit, muonAudit)
			}
			if c.kiemSau != nil {
				c.kiemSau(t, sid)
			}
		})
	}
}

// Refresh thành công khi state dùng chung bẩn hay đổi giữa chừng (Review Focus
// 5; spec SP2 §4.3 "Đọc phiên", §8.1, §8.3; A21, A38, NB-031, NB-055): role
// trong DB khác role của phiên ⇒ token, phiên và permissions theo DB; ADMIN 62
// quyền; perms:USER có sẵn ⇒ trả đúng thứ tự Redis, không dựng lại; phiên là
// JSON hỏng hay "5" ⇒ coi như chưa có (createdAt = lastAuthAt = mốc mới);
// createdAt là chuỗi ⇒ giữ nguyên chuỗi, lastAuthAt null rơi về createdAt;
// refresh_token lưu hex HOA ⇒ vẫn khớp; phiên ma (phiên còn + blocklist) ⇒
// vẫn 201, blocklist không đổi; user bị khoá và xoá mềm (status 0, deleted 1)
// vẫn refresh được (NB-036).
func TestAuthRefresh_RouterThat_TrangThaiBan(t *testing.T) {
	m := moAuth(t, "test")
	ctx := context.Background()
	ts := msAuthCong(0)
	type ca struct {
		ten, uid, role string
		dung           func(sid, cookie string)
		phienMoi       func(sid string) string // JSON phiên sau; "" ⇒ không so
		quyen          func(t *testing.T) []string
		kiem           func(t *testing.T, sid string, ds []string)
	}
	phienTu := func(uid, role, c, l string) string {
		return fmt.Sprintf(`{"userId":%q,"role":%q,"createdAt":%s,"lastAuthAt":%s,"lastSeenAt":%d}`, uid, role, c, l, ts.UnixMilli())
	}
	soMs := strconv.FormatInt(ts.UnixMilli(), 10)
	cas := []ca{
		{ten: "role-doi-trong-db-seller", uid: uidAuthSeller, role: "SELLER",
			dung: func(sid, c string) { m.phienNest(t, uidAuthSeller, "USER", sid, c, msAuth-60000) },
			phienMoi: func(string) string {
				return phienTu(uidAuthSeller, "SELLER", strconv.FormatInt(msAuth-65000, 10), strconv.FormatInt(msAuth-62000, 10))
			},
			kiem: func(t *testing.T, _ string, ds []string) {
				if len(ds) != 34 || !slices.Contains(ds, "product:read") {
					t.Errorf("permissions SELLER có %d quyền, muốn 34 (17 SELLER + 17 USER còn thiếu)", len(ds))
				}
			}},
		{ten: "admin-62-quyen", uid: uidAuthAdmin, role: "ADMIN",
			dung: func(sid, c string) { m.phienNest(t, uidAuthAdmin, "ADMIN", sid, c, msAuth-60000) },
			kiem: func(t *testing.T, _ string, ds []string) {
				if len(ds) != 62 {
					t.Errorf("permissions ADMIN có %d quyền, muốn 62", len(ds))
				}
			}},
		{ten: "perms-co-san-khong-dung-lai", uid: uidAuthUser, role: "USER",
			dung: func(sid, c string) {
				m.phienNest(t, uidAuthUser, "USER", sid, c, msAuth-60000)
				m.lenhAuth(t, "SADD", "perms:USER", "z:moi", "a:cu")
			},
			quyen: func(t *testing.T) []string {
				ds, err := m.rdb.SMembers(ctx, "perms:USER").Result()
				if err != nil {
					t.Fatal(err)
				}
				return ds
			}},
		{ten: "phien-json-hong", uid: uidAuthUser, role: "USER",
			dung: func(sid, c string) {
				m.phienNest(t, uidAuthUser, "USER", sid, c, msAuth-60000)
				m.lenhAuth(t, "SET", "session:"+sid, "{", "EX", "604800")
			},
			phienMoi: func(string) string { return phienTu(uidAuthUser, "USER", soMs, soMs) }},
		{ten: "phien-la-so-5", uid: uidAuthUser, role: "USER",
			dung: func(sid, c string) {
				m.phienNest(t, uidAuthUser, "USER", sid, c, msAuth-60000)
				m.lenhAuth(t, "SET", "session:"+sid, "5", "EX", "604800")
			},
			phienMoi: func(string) string { return phienTu(uidAuthUser, "USER", soMs, soMs) }},
		{ten: "createdAt-chuoi-lastAuthAt-null", uid: uidAuthUser, role: "USER",
			dung: func(sid, c string) {
				m.phienNest(t, uidAuthUser, "USER", sid, c, msAuth-60000)
				m.lenhAuth(t, "SET", "session:"+sid, `{"userId":"x","role":"USER","createdAt":"abc","lastAuthAt":null,"lastSeenAt":1}`, "EX", "604800")
			},
			phienMoi: func(string) string { return phienTu(uidAuthUser, "USER", `"abc"`, `"abc"`) }},
		{ten: "refresh-token-hex-hoa", uid: uidAuthUser, role: "USER",
			dung: func(sid, c string) {
				m.phienNest(t, uidAuthUser, "USER", sid, c, msAuth-60000)
				m.lenhAuth(t, "SET", "refresh_token:"+sid, strings.ToUpper(bamHex(c)), "EX", "604800")
			}},
		{ten: "phien-ma-van-phat", uid: uidAuthUser, role: "USER",
			dung: func(sid, c string) {
				m.phienNest(t, uidAuthUser, "USER", sid, c, msAuth-60000)
				m.lenhAuth(t, "SET", "blocklist:sid:"+sid, "1", "EX", "900")
			},
			kiem: func(t *testing.T, sid string, _ []string) {
				if v, co := m.gia(t, "blocklist:sid:"+sid); !co || v != "1" {
					t.Errorf("blocklist sau refresh = (%q, %v), muốn còn \"1\" (refresh không đọc blocklist)", v, co)
				}
			}},
		// Ca cuối: đổi hẳn status, deleted của uidAuthUser trong database của test này.
		{ten: "user-bi-khoa-xoa-mem-van-refresh", uid: uidAuthUser, role: "USER",
			dung: func(sid, c string) {
				m.phienNest(t, uidAuthUser, "USER", sid, c, msAuth-60000)
				if _, err := m.pool.Exec(ctx, `UPDATE iam.users SET status = 0, deleted = 1 WHERE id = $1::text::uuid`, uidAuthUser); err != nil {
					t.Fatal(err)
				}
			}},
	}
	for i, c := range cas {
		t.Run(c.ten, func(t *testing.T) {
			sid := fmt.Sprintf("0199f9c0-0000-4000-8000-0000000002%02d", i)
			ip := fmt.Sprintf("10.121.202.%d", i+1)
			cookie := refreshAuth(t, c.uid, sid, msAuthCong(-60), hanTuan)
			m.lenhAuth(t, "DEL", "perms:USER", "perms:SELLER", "perms:ADMIN")
			c.dung(sid, cookie)
			var muonQuyen []string
			if c.quyen != nil {
				muonQuyen = c.quyen(t)
			}
			m.vet.Xoa()
			m.dongHo.dat(ts)
			rec := m.goi(t, ctx, "/api/v1/auth/refresh", map[string]string{"Cookie": "refreshToken=" + cookie,
				"X-Forwarded-For": ip, "X-Correlation-ID": "auth-it-ban-" + c.ten})
			var than thanPhat
			if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &than) != nil || than.Msg != "Làm mới token thành công" {
				t.Fatalf("= %d %s, muốn 201", rec.Code, rec.Body)
			}
			moi := refreshAuth(t, c.uid, sid, ts, hanTuan)
			if access := accessAuth(t, c.uid, c.role, sid, ts, 900*time.Second); than.Data.AccessToken != access {
				t.Errorf("accessToken khác token Nest ký với role %s từ DB", c.role)
			}
			if c.phienMoi != nil {
				if ph, _ := m.gia(t, "session:"+sid); ph != c.phienMoi(sid) {
					t.Errorf("session sau = %s\nmuốn %s", ph, c.phienMoi(sid))
				}
			}
			if ph, _ := m.gia(t, "session:"+sid); !strings.Contains(ph, `"role":"`+c.role+`"`) {
				t.Errorf("session sau = %s, muốn role %s từ DB", ph, c.role)
			}
			sm, err := m.rdb.SMembers(ctx, "perms:"+c.role).Result()
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(than.Data.Permissions, sm) {
				t.Errorf("permissions = %v, muốn đúng thứ tự SMEMBERS perms:%s = %v", than.Data.Permissions, c.role, sm)
			}
			if muonQuyen != nil {
				if !slices.Equal(than.Data.Permissions, muonQuyen) {
					t.Errorf("permissions = %v, muốn perms có sẵn %v", than.Data.Permissions, muonQuyen)
				}
				if v := m.vetAuth(); slices.Contains(v, "MULTI") {
					t.Errorf("perms có sẵn mà vẫn dựng lại: %v", v)
				}
			}
			if c.kiem != nil {
				c.kiem(t, sid, than.Data.Permissions)
			}
			m.kiemBatBien(t, c.uid, sid, than.Data.AccessToken, moi)
		})
	}
}

// NB-032 trên router thật (spec SP2 §5.4 "Hành vi port nguyên"; DN-C4): lượt
// phát cùng sid trong CÙNG giây iat ra token trùng byte token cũ, refresh_token
// giữ hash cũ, nên dùng lại tuần tự cookie đó trong giây ấy không bị phát hiện;
// sang giây khác thì token đổi và cookie cũ thành dùng lại (401 + thu hồi).
func TestAuthRefresh_RouterThat_CungGiayTrungByte(t *testing.T) {
	m := moAuth(t, "test")
	ctx := context.Background()
	r0 := refreshAuth(t, uidAuthUser, sidAuth, msAuthCong(-30), hanTuan)
	m.phienNest(t, uidAuthUser, "USER", sidAuth, r0, msAuth-30000)
	goi := func(cookie string, ts time.Time) *httptest.ResponseRecorder {
		m.dongHo.dat(ts)
		return m.goi(t, ctx, "/api/v1/auth/refresh", map[string]string{"Cookie": "refreshToken=" + cookie, "X-Forwarded-For": "10.121.203.1"})
	}
	cookieMoi := func(rec *httptest.ResponseRecorder) string {
		v, _, _ := strings.Cut(strings.TrimPrefix(rec.Header().Values("Set-Cookie")[0], "refreshToken="), ";")
		return v
	}
	r1rec := goi(r0, msAuthCong(0))
	if r1rec.Code != 201 {
		t.Fatalf("lượt 1 = %d %s", r1rec.Code, r1rec.Body)
	}
	r1 := cookieMoi(r1rec)
	for i, ts := range []time.Time{msAuthCong(0).Add(300 * time.Millisecond), msAuthCong(0).Add(600 * time.Millisecond)} {
		rec := goi(r1, ts)
		if rec.Code != 201 || cookieMoi(rec) != r1 || rec.Body.String() != r1rec.Body.String() {
			t.Errorf("lượt %d cùng giây: = %d, cookie trùng %v, thân trùng %v; muốn 201 trùng byte", i+2, rec.Code, cookieMoi(rec) == r1, rec.Body.String() == r1rec.Body.String())
		}
		if rt, _ := m.gia(t, "refresh_token:"+sidAuth); rt != bamHex(r1) {
			t.Errorf("lượt %d: refresh_token đổi, muốn giữ sha256 của cookie cũ", i+2)
		}
	}
	r4rec := goi(r1, msAuthCong(1))
	if r4rec.Code != 201 || cookieMoi(r4rec) == r1 {
		t.Fatalf("sang giây khác: = %d, cookie đổi %v; muốn 201 token mới", r4rec.Code, cookieMoi(r4rec) != r1)
	}
	rec := goi(r1, msAuthCong(1))
	if rec.Code != 401 || rec.Body.String() != thanLoiAuth("Refresh token không hợp lệ") {
		t.Errorf("dùng lại cookie cũ sau khi xoay khác giây = %d %s, muốn 401 Refresh token không hợp lệ", rec.Code, rec.Body)
	}
}

// Đuổi phiên khi zset có 6 sid (spec SP2 §4.3, TranPhien 5; NB-037): phiên
// đang refresh nhận score mới nhất; sid có score nhỏ nhất bị ZREM, DEL
// session + refresh_token, SET blocklist 1 EX 900 — tuần tự, sau ZCARD, trước
// SMEMBERS perms.
func TestAuthRefresh_RouterThat_DuoiPhien(t *testing.T) {
	m := moAuth(t, "test")
	ctx := context.Background()
	cu := refreshAuth(t, uidAuthUser, sidAuth, msAuthCong(-60), hanTuan)
	m.phienNest(t, uidAuthUser, "USER", sidAuth, cu, msAuth-50000)
	khac := make([]string, 5)
	for i := range khac {
		khac[i] = fmt.Sprintf("0199f9c0-0000-4000-8000-0000000003%02d", i)
		m.phienNest(t, uidAuthUser, "USER", khac[i], "r"+khac[i], msAuth-90000+int64(i)*1000)
	}
	m.lenhAuth(t, "SADD", "perms:USER", "product:read")
	m.vet.Xoa()
	m.dongHo.dat(msAuthCong(0))
	rec := m.goi(t, ctx, "/api/v1/auth/refresh", map[string]string{"Cookie": "refreshToken=" + cu, "X-Forwarded-For": "10.121.204.1"})
	if rec.Code != 201 {
		t.Fatalf("= %d %s", rec.Code, rec.Body)
	}
	moi := refreshAuth(t, uidAuthUser, sidAuth, msAuthCong(0), hanTuan)
	phienMoi := fmt.Sprintf(`{"userId":%q,"role":"USER","createdAt":%d,"lastAuthAt":%d,"lastSeenAt":%d}`, uidAuthUser, msAuth-55000, msAuth-52000, msAuth)
	soVetAuth(t, m.vetAuth(), ghep(
		vetRL("rate_limit:10.121.204.1:/api/v1/auth/refresh", msAuth),
		[]string{"GET session:" + sidAuth, "GETDEL refresh_token:" + sidAuth},
		vetPhat(uidAuthUser, sidAuth, phienMoi, msAuth, moi),
		[]string{"ZRANGE user_sessions:" + uidAuthUser + " 0 0", "ZREM user_sessions:" + uidAuthUser + " " + khac[0],
			"DEL session:" + khac[0] + " refresh_token:" + khac[0], "SET blocklist:sid:" + khac[0] + " 1 EX 900",
			"SMEMBERS perms:USER"}))
	if n, err := m.rdb.ZCard(ctx, "user_sessions:"+uidAuthUser).Result(); err != nil || n != 5 {
		t.Errorf("ZCARD sau = (%d, %v), muốn 5", n, err)
	}
}

// hookHuySauGETDEL huỷ ctx của request ngay sau GETDEL (client ngắt giữa
// chừng).
type hookHuySauGETDEL struct{ huy context.CancelFunc }

func (h hookHuySauGETDEL) DialHook(next goredis.DialHook) goredis.DialHook { return next }
func (h hookHuySauGETDEL) ProcessHook(next goredis.ProcessHook) goredis.ProcessHook {
	return func(ctx context.Context, cmd goredis.Cmder) error {
		err := next(ctx, cmd)
		if cmd.Name() == "getdel" {
			h.huy()
		}
		return err
	}
}
func (h hookHuySauGETDEL) ProcessPipelineHook(next goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return next
}

// A37 (spec SP2 §11.3): service chạy dưới context.WithoutCancel — client ngắt
// sau GETDEL (ctx của request bị huỷ) thì SQL, audit, ghi phiên và perms vẫn
// chạy hết như Node; phiên đã xoay, dòng audit có.
func TestAuthRefresh_RouterThat_ClientNgat_VanXoay(t *testing.T) {
	m := moAuth(t, "test")
	cu := refreshAuth(t, uidAuthUser, sidAuth, msAuthCong(-60), hanTuan)
	m.phienNest(t, uidAuthUser, "USER", sidAuth, cu, msAuth-60000)
	ctx, huy := context.WithCancel(context.Background())
	defer huy()
	m.rdb.AddHook(hookHuySauGETDEL{huy: huy})
	m.dongHo.dat(msAuthCong(0))
	rec := m.goi(t, ctx, "/api/v1/auth/refresh", map[string]string{"Cookie": "refreshToken=" + cu,
		"X-Forwarded-For": "10.121.205.1", "X-Correlation-ID": "auth-it-client-ngat"})
	if ctx.Err() == nil {
		t.Fatal("ctx của request chưa bị huỷ: hook không chạy")
	}
	if rec.Code != 201 {
		t.Fatalf("= %d %s, muốn 201 dù client ngắt", rec.Code, rec.Body)
	}
	moi := refreshAuth(t, uidAuthUser, sidAuth, msAuthCong(0), hanTuan)
	if rt, _ := m.gia(t, "refresh_token:"+sidAuth); rt != bamHex(moi) {
		t.Errorf("refresh_token chưa xoay sau khi client ngắt")
	}
	if ds := m.dongAudit(t, "auth-it-client-ngat"); len(ds) != 1 || !strings.HasPrefix(ds[0], "user.token.refreshed|") {
		t.Errorf("audit = %q, muốn một dòng user.token.refreshed", ds)
	}
	if n, err := m.rdb.SCard(context.Background(), "perms:USER").Result(); err != nil || n != 22 {
		t.Errorf("perms:USER = (%d, %v), muốn đã dựng lại 22 quyền", n, err)
	}
}

// ctxDaHuy: ctx của request đã bị huỷ TRƯỚC khi router nhận — client ngắt ngay
// sau khi gửi xong, trước cả chuỗi guard.
func ctxDaHuy() context.Context {
	ctx, huy := context.WithCancel(context.Background())
	huy()
	return ctx
}

// A37 mức guard (spec SP2 §18 mục 10): client ngắt TRƯỚC chuỗi guard thì Nest
// vẫn chạy hết RateLimit và handler; Go bọc context.WithoutCancel trước chuỗi
// guard của route auth ⇒ refresh vẫn ZADD rate_limit và vẫn xoay phiên, cùng
// vết lệnh như khi client không ngắt.
func TestAuthRefresh_RouterThat_ClientNgatTruocGuard_VanXoay(t *testing.T) {
	m := moAuth(t, "test")
	cu := refreshAuth(t, uidAuthUser, sidAuth, msAuthCong(-60), hanTuan)
	m.phienNest(t, uidAuthUser, "USER", sidAuth, cu, msAuth-60000)
	m.vet.Xoa()
	m.dongHo.dat(msAuthCong(0))
	rec := m.goi(t, ctxDaHuy(), "/api/v1/auth/refresh", map[string]string{"Cookie": "refreshToken=" + cu,
		"X-Forwarded-For": "10.121.207.1", "X-Correlation-ID": "auth-it-ngat-truoc-guard-refresh"})
	if rec.Code != 201 {
		t.Fatalf("= %d %s, muốn 201 dù client ngắt trước guard", rec.Code, rec.Body)
	}
	moi := refreshAuth(t, uidAuthUser, sidAuth, msAuthCong(0), hanTuan)
	phienMoi := fmt.Sprintf(`{"userId":%q,"role":"USER","createdAt":%d,"lastAuthAt":%d,"lastSeenAt":%d}`,
		uidAuthUser, msAuth-65000, msAuth-62000, msAuth)
	khoaRL := "rate_limit:10.121.207.1:/api/v1/auth/refresh"
	soVetAuth(t, m.vetAuth(), ghep(vetRL(khoaRL, msAuth),
		[]string{"GET session:" + sidAuth, "GETDEL refresh_token:" + sidAuth},
		vetPhat(uidAuthUser, sidAuth, phienMoi, msAuth, moi),
		vetDungLaiPerms("USER", quyenUSERNest)))
	if n, err := m.rdb.ZCard(context.Background(), khoaRL).Result(); err != nil || n != 1 {
		t.Errorf("ZCARD %s = (%d, %v), muốn 1 (RateLimit đã ZADD)", khoaRL, n, err)
	}
	if rt, _ := m.gia(t, "refresh_token:"+sidAuth); rt != bamHex(moi) {
		t.Errorf("refresh_token chưa xoay sau khi client ngắt trước guard")
	}
	if ds := m.dongAudit(t, "auth-it-ngat-truoc-guard-refresh"); len(ds) != 1 || !strings.HasPrefix(ds[0], "user.token.refreshed|") {
		t.Errorf("audit = %q, muốn một dòng user.token.refreshed", ds)
	}
}

// A37 mức guard (spec SP2 §18 mục 10): client ngắt TRƯỚC chuỗi guard của
// logout (JWT → RateLimit → CSRF → JWT lượt hai) thì Nest vẫn thu hồi phiên;
// Go phải đi hết luồng — DEL session/refresh_token, ZREM, SET blocklist, một
// dòng audit — chứ không 500 với phiên còn nguyên.
func TestAuthLogout_RouterThat_ClientNgatTruocGuard_VanThuHoi(t *testing.T) {
	m := moAuth(t, "test")
	iat := msAuthCong(-10)
	access := accessAuth(t, uidAuthUser, "USER", sidAuth, iat, 900*time.Second)
	m.phienNest(t, uidAuthUser, "USER", sidAuth, "r-cu", msAuth-100000)
	m.vet.Xoa()
	m.dongHo.dat(msAuthCong(0))
	rec := m.goi(t, ctxDaHuy(), "/api/v1/auth/logout", map[string]string{"Authorization": "Bearer " + access,
		"Cookie": "XSRF-TOKEN=" + hexAuth, "X-XSRF-TOKEN": hexAuth, "X-Correlation-ID": "auth-it-ngat-truoc-guard-logout",
		"X-Forwarded-For": "10.121.207.2"})
	if rec.Code != http.StatusCreated || rec.Body.String() != `{"success":true,"msg":"Đăng xuất thành công"}` {
		t.Fatalf("= %d %s, muốn 201 dù client ngắt trước guard", rec.Code, rec.Body)
	}
	luot := []string{"GET session:" + sidAuth, "GET blocklist:sid:" + sidAuth}
	ttlBL := iat.Unix() + 900 - msAuthCong(0).Unix()
	soVetAuth(t, m.vetAuth(), ghep(luot, vetRL("rate_limit:"+uidAuthUser+":/api/v1/auth/logout", msAuth), luot,
		vetThuHoi(uidAuthUser, sidAuth)[:2], []string{fmt.Sprintf("SET blocklist:sid:%s 1 EX %d", sidAuth, ttlBL)}))
	for _, k := range []string{"session:" + sidAuth, "refresh_token:" + sidAuth} {
		if _, co := m.gia(t, k); co {
			t.Errorf("%s còn sau logout", k)
		}
	}
	if _, err := m.rdb.ZScore(context.Background(), "user_sessions:"+uidAuthUser, sidAuth).Result(); err != goredis.Nil {
		t.Errorf("ZSCORE user_sessions:%s %s: err = %v, muốn đã ZREM", uidAuthUser, sidAuth, err)
	}
	if _, co := m.gia(t, "blocklist:sid:"+sidAuth); !co {
		t.Errorf("blocklist:sid:%s vắng, muốn đã SET", sidAuth)
	}
	if ds := m.dongAudit(t, "auth-it-ngat-truoc-guard-logout"); len(ds) != 1 || !strings.HasPrefix(ds[0], "user.logout|") {
		t.Errorf("audit = %q, muốn một dòng user.logout", ds)
	}
}

// Logout thành công trên router thật (spec SP2 §5.5, §4.3 "LOGOUT"; A35):
// vết JwtAuthGuard (GET session, GET blocklist) → RateLimit 100/60 s theo uid
// → CSRF → JwtAuthGuard lượt hai → DEL, ZREM, SET blocklist EX exp − giây
// hiện tại; NĂM lần đọc đồng hồ đúng thứ tự: Verifier, RateLimit, Verifier,
// DangXuat (TTL blocklist), audit (created_at). 201 thân không data, hai
// Set-Cookie xoá. Phiên còn trong zset của user khác không bị đụng.
func TestAuthLogout_RouterThat_VetVaDongHo(t *testing.T) {
	m := moAuth(t, "test")
	ctx := context.Background()
	giay0 := msAuthCong(0).Unix()
	access := accessAuth(t, uidAuthUser, "USER", sidAuth, time.Unix(giay0-100, 0), 900*time.Second) // exp = giay0 + 800
	m.phienNest(t, uidAuthUser, "USER", sidAuth, "r-cu", msAuth-100000)
	m.vet.Xoa()
	moc := []time.Time{msAuthCong(0), msAuthCong(1), msAuthCong(2), msAuthCong(3), msAuthCong(4)}
	m.dongHo.dat(moc...)
	rec := m.goi(t, ctx, "/api/v1/auth/logout", map[string]string{"Authorization": "Bearer " + access,
		"Cookie": "XSRF-TOKEN=" + hexAuth, "X-XSRF-TOKEN": hexAuth, "X-Correlation-ID": "auth-it-logout", "X-Forwarded-For": "10.121.206.1"})
	if rec.Code != http.StatusCreated || rec.Body.String() != `{"success":true,"msg":"Đăng xuất thành công"}` {
		t.Fatalf("= %d %s, muốn 201 không data", rec.Code, rec.Body)
	}
	muonCookie := []string{
		"refreshToken=; Path=/api/v1/auth/refresh; Expires=Thu, 01 Jan 1970 00:00:00 GMT; HttpOnly; SameSite=Lax",
		"XSRF-TOKEN=; Path=/; Expires=Thu, 01 Jan 1970 00:00:00 GMT",
	}
	if sc := rec.Header().Values("Set-Cookie"); !slices.Equal(sc, muonCookie) {
		t.Errorf("Set-Cookie =\n  %q\nmuốn\n  %q", sc, muonCookie)
	}
	luot := []string{"GET session:" + sidAuth, "GET blocklist:sid:" + sidAuth}
	soVetAuth(t, m.vetAuth(), ghep(luot, vetRL("rate_limit:"+uidAuthUser+":/api/v1/auth/logout", moc[1].UnixMilli()), luot,
		[]string{"DEL session:" + sidAuth + " refresh_token:" + sidAuth, "ZREM user_sessions:" + uidAuthUser + " " + sidAuth,
			"SET blocklist:sid:" + sidAuth + " 1 EX 797"}))
	if n := m.dongHo.soLan(); n != 5 {
		t.Errorf("số lần đọc đồng hồ = %d, muốn 5", n)
	}
	if got, muon := m.dongAudit(t, "auth-it-logout"), []string{"user.logout|" + uidAuthUser + "|" + uidAuthUser +
		`|{"sid": "` + sidAuth + `"}|10.121.206.1|unknown|` + gioAudit(moc[4])}; !slices.Equal(got, muon) {
		t.Errorf("audit = %q\nmuốn %q", got, muon)
	}
	if n := m.ttl(t, "blocklist:sid:"+sidAuth); n < 792 || n > 797 {
		t.Errorf("TTL blocklist = %d, muốn 797", n)
	}
	for _, k := range []string{"session:" + sidAuth, "refresh_token:" + sidAuth} {
		if _, co := m.gia(t, k); co {
			t.Errorf("%s còn sau logout", k)
		}
	}
}

// Nhánh biên của logout trên router thật (spec SP2 §5.5 bảng lỗi; Review
// Focus 1): token hết hạn ĐÚNG lúc giữa lượt JWT hai và DangXuat (ttl = 0 ⇒
// không SET blocklist), token không exp (không SET), phiên ma (401 "Token /
// Phiên…" ở lượt một, không ZADD), logout lần hai (401 "Phiên…"), thiếu CSRF
// (403 sau ZADD), refresh token làm Bearer (401 "Token không hợp lệ", không
// lệnh Redis nào).
func TestAuthLogout_RouterThat_NhanhBien(t *testing.T) {
	m := moAuth(t, "test")
	ctx := context.Background()
	giay0 := msAuthCong(0).Unix()
	khongExp := func(sid string) string {
		tok, err := testauth.KyTho("HS256", secretCIAccess, []byte(`{"alg":"HS256","typ":"JWT"}`),
			[]byte(fmt.Sprintf(`{"sub":%q,"role":"USER","sid":%q,"tokenType":"access","iat":%d}`, uidAuthUser, sid, giay0-10)))
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	type ca struct {
		ten    string
		tok    func(sid string) string
		dung   func(sid string)
		csrf   bool
		moc    []time.Time
		status int
		than   string
		vet    func(sid, khoaRL string) []string
		audit  int
	}
	luot := func(sid string) []string { return []string{"GET session:" + sid, "GET blocklist:sid:" + sid} }
	ok := `{"success":true,"msg":"Đăng xuất thành công"}`
	cas := []ca{
		{ten: "het-han-giua-luot-hai-va-dangxuat", csrf: true, status: 201, than: ok, audit: 1,
			tok: func(sid string) string {
				return accessAuth(t, uidAuthUser, "USER", sid, time.Unix(giay0+3-900, 0), 900*time.Second)
			},
			moc: []time.Time{msAuthCong(0), msAuthCong(1), msAuthCong(2), msAuthCong(3), msAuthCong(4)},
			vet: func(sid, k string) []string {
				return ghep(luot(sid), vetRL(k, msAuth+1000), luot(sid), []string{"DEL session:" + sid + " refresh_token:" + sid,
					"ZREM user_sessions:" + uidAuthUser + " " + sid})
			}},
		{ten: "token-khong-exp", csrf: true, status: 201, than: ok, audit: 1, tok: khongExp,
			vet: func(sid, k string) []string {
				return ghep(luot(sid), vetRL(k, msAuth), luot(sid), []string{"DEL session:" + sid + " refresh_token:" + sid,
					"ZREM user_sessions:" + uidAuthUser + " " + sid})
			}},
		{ten: "phien-ma", csrf: true, status: 401, than: thanLoiAuth("Token / Phiên đăng nhập đã bị thu hồi"),
			dung: func(sid string) { m.lenhAuth(t, "SET", "blocklist:sid:"+sid, "1", "EX", "900") },
			vet:  func(sid, _ string) []string { return luot(sid) }},
		{ten: "thieu-csrf-403-sau-zadd", csrf: false, status: 403, than: thanLoiAuth("CSRF token invalid or missing"),
			vet: func(sid, k string) []string { return ghep(luot(sid), vetRL(k, msAuth)) }},
		{ten: "refresh-token-lam-bearer", csrf: true, status: 401, than: thanLoiAuth("Token không hợp lệ"),
			tok: func(sid string) string { return refreshAuth(t, uidAuthUser, sid, msAuthCong(-10), hanTuan) },
			vet: func(string, string) []string { return nil }},
	}
	for i, c := range cas {
		t.Run(c.ten, func(t *testing.T) {
			sid := fmt.Sprintf("0199f9c0-0000-4000-8000-0000000004%02d", i)
			tok := accessAuth(t, uidAuthUser, "USER", sid, msAuthCong(-10), 900*time.Second)
			if c.tok != nil {
				tok = c.tok(sid)
			}
			m.phienNest(t, uidAuthUser, "USER", sid, "r-"+sid, msAuth-60000)
			if c.dung != nil {
				c.dung(sid)
			}
			m.lenhAuth(t, "DEL", "rate_limit:"+uidAuthUser+":/api/v1/auth/logout")
			m.vet.Xoa()
			if c.moc != nil {
				m.dongHo.dat(c.moc...)
			} else {
				m.dongHo.dat(msAuthCong(0))
			}
			corr := "auth-it-logout-" + c.ten
			hdr := map[string]string{"Authorization": "Bearer " + tok, "X-Correlation-ID": corr}
			if c.csrf {
				hdr["Cookie"], hdr["X-XSRF-TOKEN"] = "XSRF-TOKEN="+hexAuth, hexAuth
			}
			rec := m.goi(t, ctx, "/api/v1/auth/logout", hdr)
			if rec.Code != c.status || rec.Body.String() != c.than {
				t.Errorf("= %d %s, muốn %d %s", rec.Code, rec.Body, c.status, c.than)
			}
			if c.status != 201 && len(rec.Header().Values("Set-Cookie")) != 0 {
				t.Errorf("response lỗi có Set-Cookie %q", rec.Header().Values("Set-Cookie"))
			}
			soVetAuth(t, m.vetAuth(), c.vet(sid, "rate_limit:"+uidAuthUser+":/api/v1/auth/logout"))
			if _, co := m.gia(t, "blocklist:sid:"+sid); c.status == 201 && co {
				t.Errorf("blocklist:sid:%s có, muốn không ghi (ttl ≤ 0 hay exp vắng)", sid)
			}
			if n := len(m.dongAudit(t, corr)); n != c.audit {
				t.Errorf("số dòng audit = %d, muốn %d", n, c.audit)
			}
		})
	}
	t.Run("lan-hai", func(t *testing.T) {
		sid := "0199f9c0-0000-4000-8000-000000000499"
		tok := accessAuth(t, uidAuthUser, "USER", sid, msAuthCong(-10), 900*time.Second)
		m.phienNest(t, uidAuthUser, "USER", sid, "r-"+sid, msAuth-60000)
		hdr := map[string]string{"Authorization": "Bearer " + tok, "Cookie": "XSRF-TOKEN=" + hexAuth, "X-XSRF-TOKEN": hexAuth}
		m.dongHo.dat(msAuthCong(0))
		if rec := m.goi(t, ctx, "/api/v1/auth/logout", hdr); rec.Code != 201 {
			t.Fatalf("lần một = %d %s", rec.Code, rec.Body)
		}
		m.vet.Xoa()
		rec := m.goi(t, ctx, "/api/v1/auth/logout", hdr)
		if rec.Code != 401 || rec.Body.String() != thanLoiAuth("Phiên đăng nhập đã bị thu hồi") {
			t.Errorf("lần hai = %d %s, muốn 401 Phiên đăng nhập đã bị thu hồi", rec.Code, rec.Body)
		}
		soVetAuth(t, m.vetAuth(), []string{"GET session:" + sid})
	})
}

// hookXoaPhienSauRL: ngay sau pipeline RateLimit, client KHÁC (không hook, không
// vết) xoá session:<sid> — phiên bị xoá giữa lượt JWT một và lượt hai.
type hookXoaPhienSauRL struct {
	khac *goredis.Client
	sid  string
}

func (h hookXoaPhienSauRL) DialHook(next goredis.DialHook) goredis.DialHook { return next }
func (h hookXoaPhienSauRL) ProcessHook(next goredis.ProcessHook) goredis.ProcessHook {
	return next
}
func (h hookXoaPhienSauRL) ProcessPipelineHook(next goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return func(ctx context.Context, cmds []goredis.Cmder) error {
		err := next(ctx, cmds)
		if len(cmds) > 0 && cmds[0].Name() == "zremrangebyscore" {
			if e := h.khac.Del(context.Background(), "session:"+h.sid).Err(); e != nil {
				return e
			}
		}
		return err
	}
}

// A35 (spec SP2 §5.5 bảng lỗi "JWT lượt hai từ chối"): phiên bị xoá giữa hai
// lượt Verifier ⇒ lượt hai 401 "Phiên đăng nhập đã bị thu hồi" SAU ZADD; vết
// dừng ở GET session của lượt hai (không đọc blocklist); không DEL, không
// audit.
func TestAuthLogout_RouterThat_PhienBiXoaGiuaHaiLuot(t *testing.T) {
	m := moAuth(t, "test")
	ctx := context.Background()
	o := *m.rdb.Options()
	khac := goredis.NewClient(&o)
	t.Cleanup(func() { _ = khac.Close() })
	m.phienNest(t, uidAuthUser, "USER", sidAuth, "r-cu", msAuth-60000)
	m.rdb.AddHook(hookXoaPhienSauRL{khac: khac, sid: sidAuth})
	tok := accessAuth(t, uidAuthUser, "USER", sidAuth, msAuthCong(-10), 900*time.Second)
	m.vet.Xoa()
	m.dongHo.dat(msAuthCong(0))
	rec := m.goi(t, ctx, "/api/v1/auth/logout", map[string]string{"Authorization": "Bearer " + tok,
		"Cookie": "XSRF-TOKEN=" + hexAuth, "X-XSRF-TOKEN": hexAuth, "X-Correlation-ID": "auth-it-xoa-giua"})
	if rec.Code != 401 || rec.Body.String() != thanLoiAuth("Phiên đăng nhập đã bị thu hồi") {
		t.Fatalf("= %d %s, muốn 401 Phiên đăng nhập đã bị thu hồi", rec.Code, rec.Body)
	}
	khoaRL := "rate_limit:" + uidAuthUser + ":/api/v1/auth/logout"
	soVetAuth(t, m.vetAuth(), ghep([]string{"GET session:" + sidAuth, "GET blocklist:sid:" + sidAuth}, vetRL(khoaRL, msAuth),
		[]string{"GET session:" + sidAuth}))
	if n, err := m.rdb.ZCard(ctx, khoaRL).Result(); err != nil || n != 1 {
		t.Errorf("ZCARD %s = (%d, %v), muốn 1 (lượt hai từ chối SAU ZADD)", khoaRL, n, err)
	}
	if ds := m.dongAudit(t, "auth-it-xoa-giua"); len(ds) != 0 {
		t.Errorf("audit = %q, muốn không có", ds)
	}
}
