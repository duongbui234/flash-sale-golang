// cmd/api/auth_integration_test.go
//
// Integration test của POST /api/v1/auth/refresh, POST /api/v1/auth/logout và
// (lát 2b) POST /api/v1/auth/login trên router THẬT (buildRouter: middleware.Base, jsbody, guard, module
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
//
// Login (lát 2b, spec SP2 §12.2, §4.3 các khối LOGIN; hợp đồng 2b §4): vết
// lệnh và CHÍN lần đọc đồng hồ của 201, vết và số lần đọc của từng nhánh lỗi
// (khoá, sai, không user, DTO, surrogate, độ sâu, urlencoded, INCR lỗi, 429
// RateLimit, 429 TokenBucket, IP latin1, không XFF), A37 trước guard, role và
// trạng thái user từ DB, đuổi phiên. Mật khẩu của user mẫu là bcrypt cost 4
// của một mật khẩu sinh mỗi lượt (datMatKhauAuth), không vào repo.
//
// Register (lát 2b, spec SP2 §12.3, §4.3 các khối REGISTER; hợp đồng 2b §4):
// vết lệnh và TÁM lần đọc đồng hồ của 201, câu SQL của router (tracer
// vetSQLAuth trên pool: BEGIN, tra email, INSERT, COMMIT/ROLLBACK), 409 không
// băm, name có NUL ⇒ 22021 ⇒ ROLLBACK, nhánh lỗi DTO/429/body-parser, cột
// iam.users và audit đã mask, A37 trước guard (vẫn COMMIT). Thời hạn tx, đua
// P2002 và COMMIT lỗi ở internal/iam/auth (dangky_integration_test.go).
package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit"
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

// quyenUSERNest: 23 permissions của USER theo thứ tự Nest trả (spec SP2 §8.1,
// chụp sống; Nest 48d6b38 thêm order:update, rp.id mới nhất nên đứng cuối).
var quyenUSERNest = []string{
	"product:read", "cart:read", "cart:create", "cart:update", "cart:delete", "order:read",
	"order:create", "payment:read", "payment:create", "flash-sale:join", "flash-sale:purchase",
	"notification:read", "notification:update", "notification_preference:manage",
	"review:create", "review:read:own", "review:update:own", "review:delete:own",
	"review:vote", "review:report", "voucher:read", "voucher:claim", "order:update",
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

// sinhSIDAuth: bộ sinh sid tiêm vào routerDeps.SinhSID (login, lát 2b) — trả
// lần lượt các sid đã đặt, hết thì sid ngẫu nhiên như production. Refresh giữ
// sid cũ nên không gọi.
type sinhSIDAuth struct {
	mu sync.Mutex
	ds []string
}

func (s *sinhSIDAuth) sinh() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.ds) == 0 {
		return authn.SIDNgauNhien()
	}
	sid := s.ds[0]
	s.ds = s.ds[1:]
	return sid
}

func (s *sinhSIDAuth) dat(ds ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ds = ds
}

// moiTruongAuth: router thật trên database test và Redis DB 15.
type moiTruongAuth struct {
	h      http.Handler
	rdb    *goredis.Client
	vet    *testredis.Vet
	sql    *vetSQLAuth
	pool   *pgxpool.Pool
	dongHo *dongHoAuth
	sid    *sinhSIDAuth
	log    *logAuth
	cho    []func(context.Context) error
}

// moAuth dựng môi trường với cfg.Env = env (production ⇒ cookie Secure).
func moAuth(t *testing.T, env string) *moiTruongAuth {
	t.Helper()
	return moAuthVoi(t, env, nil)
}

// moAuthVoi như moAuth; sua (nếu có) sửa routerDeps — Cfg đã là bản sao riêng
// của lượt — ngay trước buildRouter. Pool có tracer vetSQLAuth (m.sql: câu
// SQL của router theo thứ tự xong; lát 2b).
func moAuthVoi(t *testing.T, env string, sua func(*routerDeps)) *moiTruongAuth {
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
	goc, err := pg.New(ctx, &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	// Cùng cấu hình pg.New (AfterConnect nạp enum, CacheDescribe, hạn nối),
	// thêm tracer.
	pcfg := goc.Config()
	goc.Close()
	sql := &vetSQLAuth{}
	pcfg.ConnConfig.Tracer = sql
	pool, err := pgxpool.NewWithConfig(ctx, pcfg)
	if err != nil {
		t.Fatal(err)
	}
	// Đăng ký SAU cleanup DROP của testdb ⇒ chạy TRƯỚC nó.
	t.Cleanup(pool.Close)
	rdb := testredis.DB15(t)
	m := &moiTruongAuth{rdb: rdb, sql: sql, pool: pool, dongHo: &dongHoAuth{}, sid: &sinhSIDAuth{}, log: &logAuth{}}
	d := testDeps()
	cfg := *d.Cfg
	cfg.Env, cfg.JWTSecret, cfg.JWTRefreshSecret = env, secretCIAccess, secretCIRefresh
	d.Cfg, d.Pool, d.Redis, d.Now, d.SinhSID = &cfg, pool, rdb, m.dongHo.now, m.sid.sinh
	d.SinhHex32 = func() string { return hexAuth }
	d.Logger = slog.New(m.log)
	d.ChoPha2 = func(_ string, f func(context.Context) error) { m.cho = append(m.cho, f) }
	if sua != nil {
		sua(&d)
	}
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
			if rec.Code != http.StatusCreated || !httpxtest.Khop(rec.Body.String(), than) {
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
			if rec.Code != c.status || !httpxtest.Khop(rec.Body.String(), thanLoiAuth(c.msg)) {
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
// trong DB khác role của phiên ⇒ token, phiên và permissions theo DB; ADMIN 63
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
		{ten: "admin-63-quyen", uid: uidAuthAdmin, role: "ADMIN",
			dung: func(sid, c string) { m.phienNest(t, uidAuthAdmin, "ADMIN", sid, c, msAuth-60000) },
			kiem: func(t *testing.T, _ string, ds []string) {
				if len(ds) != 63 {
					t.Errorf("permissions ADMIN có %d quyền, muốn 63", len(ds))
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
		if rec.Code != 201 || cookieMoi(rec) != r1 || !httpxtest.Khop(rec.Body.String(), r1rec.Body.String()) {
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
	if rec.Code != 401 || !httpxtest.Khop(rec.Body.String(), thanLoiAuth("Refresh token không hợp lệ")) {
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
	if n, err := m.rdb.SCard(context.Background(), "perms:USER").Result(); err != nil || n != 23 {
		t.Errorf("perms:USER = (%d, %v), muốn đã dựng lại 23 quyền", n, err)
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
	if rec.Code != http.StatusCreated || !httpxtest.Khop(rec.Body.String(), `{"success":true,"msg":"Đăng xuất thành công"}`) {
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
	if rec.Code != http.StatusCreated || !httpxtest.Khop(rec.Body.String(), `{"success":true,"msg":"Đăng xuất thành công"}`) {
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
			if rec.Code != c.status || !httpxtest.Khop(rec.Body.String(), c.than) {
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
		if rec.Code != 401 || !httpxtest.Khop(rec.Body.String(), thanLoiAuth("Phiên đăng nhập đã bị thu hồi")) {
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
	if rec.Code != 401 || !httpxtest.Khop(rec.Body.String(), thanLoiAuth("Phiên đăng nhập đã bị thu hồi")) {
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

// ---------------------------------------------------------------------------
// Login (lát 2b)

const (
	pathLoginAuth = "/api/v1/auth/login"
	// saiMatKhauAuth: mật khẩu sai cố định (hợp đồng 2b §0) — công khai, qua
	// Matches của DTO, không thể trùng mật khẩu lượt "P<64 hex>1".
	saiMatKhauAuth    = "SaiMatKhau1"
	msgSaiMatKhauNest = "Email hoặc mật khẩu không chính xác"
	msgKhoaEmailNest  = "Tài khoản bị tạm khóa do sai quá 5 lần. Vui lòng thử lại sau 15 phút."
	msgKhoaIPNest     = "IP bị tạm khóa do sai quá nhiều lần. Vui lòng thử lại sau 1 giờ."
	msgTBLoginNest    = "Rate limit exceeded for 'login'. Retry after 13s."
)

// napLuaTB nạp token_bucket.lua (SCRIPT LOAD) như onModuleInit của
// TokenBucketRedisStore (token-bucket-redis.store.ts:27-34) và kiểm SHA =
// ratelimit.ShaLuaTokenBucket: vết của request có đúng MỘT EVALSHA, không
// thêm EVAL khi Redis (CI) chưa có script. Script cache sống qua FLUSHDB.
// Task 10 (replay golden offline) dùng lại.
func napLuaTB(t *testing.T, rdb *goredis.Client) {
	t.Helper()
	b, err := os.ReadFile("../../internal/platform/ratelimit/token_bucket.lua")
	if err != nil {
		t.Fatal(err)
	}
	sha, err := rdb.ScriptLoad(context.Background(), string(b)).Result()
	if err != nil || sha != ratelimit.ShaLuaTokenBucket {
		t.Fatalf("SCRIPT LOAD = (%s, %v), muốn %s", sha, err, ratelimit.ShaLuaTokenBucket)
	}
}

// emailAuth: email của user mẫu uid (moAuth).
func emailAuth(uid string) string { return uid + "@auth.test" }

// datMatKhauAuth: cột password của ba user mẫu = bcrypt cost 4 (chữ phụ 2b)
// của MỘT mật khẩu sinh mỗi lượt ("P" + 64 hex + "1", qua Matches); trả mật
// khẩu đó. Không in, không ghi ra ngoài database test.
func (m *moiTruongAuth) datMatKhauAuth(t *testing.T) string {
	t.Helper()
	pw := "P" + authn.Hex32NgauNhien() + "1"
	if _, err := m.pool.Exec(context.Background(), `UPDATE iam.users SET password = $1`, bcrypt2bThu(pw)); err != nil {
		t.Fatal(err)
	}
	return pw
}

func thanLogin(email, pw string) string { return fmt.Sprintf(`{"email":%q,"password":%q}`, email, pw) }

// goiLogin gửi POST /api/v1/auth/login với thân than, Content-Type
// application/json (hdr đè được) và header hdr.
func (m *moiTruongAuth) goiLogin(t *testing.T, ctx context.Context, than string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, pathLoginAuth, strings.NewReader(than))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	m.h.ServeHTTP(rec, req)
	return rec
}

// khoaRLLogin: key RateLimit của login theo subject IP.
func khoaRLLogin(ip string) string { return "rate_limit:" + ip + ":" + pathLoginAuth }

// vetLuaLogin: lệnh TokenBucket login (spec SP2 §4.3): KEYS tb:login:<ip>,
// ARGV capacity 5, rate 0.083, cost 1, mốc ms.
func vetLuaLogin(ip string, ms int64) string {
	return fmt.Sprintf("EVALSHA %s 1 tb:login:%s 5 0.083 1 %d", ratelimit.ShaLuaTokenBucket, ip, ms)
}

// vetGuardLogin: pipeline RateLimit 5/60 s rồi EVALSHA, cùng mốc ms.
func vetGuardLogin(ip string, ms int64) []string {
	return ghep(vetRL(khoaRLLogin(ip), ms), []string{vetLuaLogin(ip, ms)})
}

// vetGetDem: hai GET của docDem (email rồi ip).
func vetGetDem(email, ip string) []string {
	return []string{"GET login_attempts:email:" + email, "GET login_attempts:ip:" + ip}
}

// vetTangDem: tangDem — INCR email, EXPIRE 900 khi INCR = 1, INCR ip, EXPIRE
// 3600 khi INCR = 1.
func vetTangDem(email, ip string, expireEmail, expireIP bool) []string {
	ra := []string{"INCR login_attempts:email:" + email}
	if expireEmail {
		ra = append(ra, "EXPIRE login_attempts:email:"+email+" 900")
	}
	ra = append(ra, "INCR login_attempts:ip:"+ip)
	if expireIP {
		ra = append(ra, "EXPIRE login_attempts:ip:"+ip+" 3600")
	}
	return ra
}

// vetPhatMoi: phần BoPhien của login (sid mới, không đọc phiên cũ): SET
// session, ZADD, SET refresh_token, ZCARD.
func vetPhatMoi(uid, sid, phien string, ts int64, refresh string) []string {
	return []string{
		"SET session:" + sid + " " + phien + " EX 604800",
		fmt.Sprintf("ZADD user_sessions:%s %d %s", uid, ts, sid),
		"SET refresh_token:" + sid + " " + bamHex(refresh) + " EX 604800",
		"ZCARD user_sessions:" + uid,
	}
}

// phienLogin: JSON phiên mới của login — ba mốc cùng là ts (số nguyên ms).
func phienLogin(uid, role string, ts int64) string {
	return fmt.Sprintf(`{"userId":%q,"role":%q,"createdAt":%d,"lastAuthAt":%d,"lastSeenAt":%d}`, uid, role, ts, ts, ts)
}

// kiemHeaderTB: header của TokenBucket login — conLai "" ⇒ không có
// X-RateLimit-* nào (429 của RateLimit, lỗi body-parser); retry "" ⇒ không có
// Retry-After.
func kiemHeaderTB(t *testing.T, h http.Header, conLai string, reset int64, retry string) {
	t.Helper()
	muon := map[string][]string{}
	if conLai != "" {
		muon["X-RateLimit-Limit"] = []string{"5"}
		muon["X-RateLimit-Remaining"] = []string{conLai}
		muon["X-RateLimit-Reset"] = []string{strconv.FormatInt(reset, 10)}
	}
	if retry != "" {
		muon["Retry-After"] = []string{retry}
	}
	for _, k := range []string{"X-RateLimit-Limit", "X-RateLimit-Remaining", "X-RateLimit-Reset", "Retry-After"} {
		if got := h[k]; !slices.Equal(got, muon[k]) {
			t.Errorf("header %s = %q, muốn %q", k, got, muon[k])
		}
	}
}

// Login thành công trên router thật (spec SP2 §12.2, §4.3 "LOGIN (thành
// công)", §5.2; A34; hợp đồng 2b §4 dòng 5): vết lệnh đầy đủ — pipeline
// RateLimit 5/60 s theo IP, EVALSHA tb:login, GET email, GET ip, DEL hai key
// của request (bộ đếm cũ email = 3, ip = 7), SET session (sid MỚI), ZADD, SET
// refresh_token, ZCARD, rồi perms:USER vắng ⇒ dựng lại bằng MULTI (ID-029) —
// và CHÍN lần đọc đồng hồ đúng thứ tự: RateLimit, TokenBucket (ARGV Lua),
// TokenBucket (X-RateLimit-Reset), audit login.success (created_at, TRƯỚC
// PhatHanh), ký access, ký refresh, mốc phiên, Expires refreshToken, Expires
// XSRF-TOKEN (mỗi lần một giây khác, nên mỗi lần đọc lộ ra ở đúng chỗ của
// nó). 201 có X-RateLimit-* (Remaining 4), không Retry-After; Set-Cookie
// refreshToken rồi XSRF-TOKEN (production: Secure). Bất biến 2a: token có
// role hợp lệ, mốc phiên số nguyên ms, refresh_token 64 hex thường. Log
// auth.phat_phien.
func TestAuthLogin_RouterThat_VetVaDongHo(t *testing.T) {
	for _, env := range []string{"test", "production"} {
		t.Run(env, func(t *testing.T) {
			m := moAuth(t, env)
			ctx := context.Background()
			pw := m.datMatKhauAuth(t)
			napLuaTB(t, m.rdb)
			const ip, sidMoi = "10.121.220.1", "0199f9c0-0000-4000-8000-0000000004a1"
			email := emailAuth(uidAuthUser)
			kE, kI := "login_attempts:email:"+email, "login_attempts:ip:"+ip
			m.lenhAuth(t, "SET", kE, "3", "EX", "900")
			m.lenhAuth(t, "SET", kI, "7", "EX", "3600")
			m.sid.dat(sidMoi)
			m.vet.Xoa()
			moc := make([]time.Time, 9)
			for i := range moc {
				moc[i] = msAuthCong(i)
			}
			m.dongHo.dat(moc...)
			corr := "auth-it-login-" + env
			rec := m.goiLogin(t, ctx, thanLogin(email, pw), map[string]string{"X-Correlation-ID": corr,
				"X-Forwarded-For": ip, "User-Agent": "ua-auth-it"})

			access := accessAuth(t, uidAuthUser, "USER", sidMoi, moc[4], 900*time.Second)
			refresh := refreshAuth(t, uidAuthUser, sidMoi, moc[5], hanTuan)
			than := `{"success":true,"data":{"accessToken":"` + access + `","permissions":["` + strings.Join(quyenUSERNest, `","`) +
				`"]},"msg":"Đăng nhập thành công"}`
			if rec.Code != http.StatusCreated || !httpxtest.Khop(rec.Body.String(), than) {
				t.Fatalf("= %d %s\nmuốn 201 %s", rec.Code, rec.Body, than)
			}
			secure := ""
			if env == "production" {
				secure = "; Secure"
			}
			muonCookie := []string{
				"refreshToken=" + refresh + "; Max-Age=604800; Path=/api/v1/auth/refresh; Expires=" + moc[7].Add(hanTuan).Format(http.TimeFormat) +
					"; HttpOnly" + secure + "; SameSite=Lax",
				"XSRF-TOKEN=" + hexAuth + "; Max-Age=604800; Path=/; Expires=" + moc[8].Add(hanTuan).Format(http.TimeFormat) + secure + "; SameSite=Strict",
			}
			if sc := rec.Header().Values("Set-Cookie"); !slices.Equal(sc, muonCookie) {
				t.Errorf("Set-Cookie =\n  %q\nmuốn\n  %q", sc, muonCookie)
			}
			kiemHeaderTB(t, rec.Header(), "4", (moc[2].UnixMilli()+999)/1000, "")
			ts := moc[6].UnixMilli()
			soVetAuth(t, m.vetAuth(), ghep(
				vetRL(khoaRLLogin(ip), moc[0].UnixMilli()),
				[]string{vetLuaLogin(ip, moc[1].UnixMilli())},
				vetGetDem(email, ip),
				[]string{"DEL " + kE + " " + kI},
				vetPhatMoi(uidAuthUser, sidMoi, phienLogin(uidAuthUser, "USER", ts), ts, refresh),
				vetDungLaiPerms("USER", quyenUSERNest)))
			if n := m.dongHo.soLan(); n != 9 {
				t.Errorf("số lần đọc đồng hồ = %d, muốn 9", n)
			}
			if got, muon := m.dongAudit(t, corr), []string{"user.login.success|" + uidAuthUser + "|" + uidAuthUser +
				`|{"ip": "` + ip + `"}|` + ip + "|ua-auth-it|" + gioAudit(moc[3])}; !slices.Equal(got, muon) {
				t.Errorf("audit = %q\nmuốn %q", got, muon)
			}
			for _, k := range []string{kE, kI} {
				if _, co := m.gia(t, k); co {
					t.Errorf("%s còn sau login đúng", k)
				}
			}
			for _, k := range []string{"session:" + sidMoi, "refresh_token:" + sidMoi} {
				if n := m.ttl(t, k); n < 604795 || n > 604800 {
					t.Errorf("TTL %s = %d, muốn 604800", k, n)
				}
			}
			m.kiemBatBien(t, uidAuthUser, sidMoi, access, refresh)
			logs := m.log.theoMsg("auth.phat_phien")
			if len(logs) != 1 || logs[0].corr != corr ||
				fmt.Sprint(logs[0].attr) != fmt.Sprint(map[string]string{"sid": sidMoi, "userId": uidAuthUser}) {
				t.Errorf("log auth.phat_phien = %+v, muốn một dòng {sid, userId} với correlation của request", logs)
			}
		})
	}
}

// mangSauLogin, objectSauLogin: thân lồng n tầng (tính cả gốc), như mangSau,
// objectSau của jsquery.
func mangSauLogin(n int) string { return strings.Repeat("[", n) + strings.Repeat("]", n) }
func objectSauLogin(n int) string {
	return strings.Repeat(`{"a":`, n-1) + "{}" + strings.Repeat("}", n-1)
}

// Nhánh lỗi của login trên router thật (spec SP2 §12.2 bảng lỗi, bảng "Mốc
// đồng hồ", §4.3 các khối LOGIN SAI / BỊ KHOÁ / 400-500 DTO / 429; hợp đồng
// 2b §4 dòng 1, 2, 5): mỗi ca một IP (XFF), Redis DB 15 thật, Lua đã nạp.
//   - Bị khoá (email ≥ 5, ip ≥ 20, ip "0x14", cả hai ⇒ thắng email): vết dừng
//     sau hai GET (bcrypt chạy nhưng không lệnh nào nữa), 3 lần đọc đồng hồ,
//     không INCR, không audit, bộ đếm giữ nguyên.
//   - Sai mật khẩu, không có user, email khác hoa (NB-041), IP latin1 (byte
//     E9 ⇒ C3 A9 ở mọi key và cột audit), không XFF (ID-005: Go lấy RemoteAddr),
//     thân có __proto__ lồng 4000 tầng (stripProtoKeys xoá, qua DTO): INCR,
//     EXPIRE khi = 1 (sai-dem-4: INCR = 5 không EXPIRE, giữ TTL), audit
//     user.login.failed (user_id NULL, entity_id = email như gửi), 4 lần đọc.
//   - INCR lên "abc" ⇒ 500, không audit, 3 lần đọc.
//   - DTO: {} ⇒ 400, key surrogate lẻ ⇒ 400 msg ghi như JSON.stringify, email
//     surrogate kèm key lạ ⇒ 500 (đè lỗi whitelist), T−1 ⇒ 400, T ⇒ 500, 4000
//     tầng ⇒ 500 trước whitelist, urlencoded ⇒ 400 "Email không được để trống"
//     (ID-023): vết chỉ RateLimit + EVALSHA (không GET), 3 lần đọc, có
//     X-RateLimit-*.
//   - Lượt 6 cùng IP ⇒ 429 RateLimit: chỉ pipeline (ZADD vẫn ghi), không
//     EVALSHA, không X-RateLimit-*, 1 lần đọc. TokenBucket cạn ⇒ 429 + Retry-After
//     13, Remaining 0, 3 lần đọc.
//   - Thân "{" ⇒ 400 thông điệp V8 của body-parser TRƯỚC mọi guard: không lệnh
//     Redis nào, 0 lần đọc, không X-RateLimit-*, không X-Correlation-ID.
//
// Mọi response lỗi không có Set-Cookie và không tạo phiên; X-Correlation-ID
// của client được echo (trừ lỗi body-parser).
func TestAuthLogin_RouterThat_NhanhLoi(t *testing.T) {
	m := moAuth(t, "test")
	ctx := context.Background()
	pw := m.datMatKhauAuth(t)
	napLuaTB(t, m.rdb)
	email := emailAuth(uidAuthUser)
	kE := "login_attempts:email:" + email
	tron := fmt.Sprintf("%cud800", '\\') // escape của surrogate lẻ trong văn bản JSON
	resetCho := (msAuth + 999) / 1000
	type ca struct {
		ten         string
		truocGuard  bool   // lỗi body-parser: không guard nào chạy
		xff, ip     string // xff: header gửi ("" ⇒ không gửi); ip: subject Go thấy
		email       string // email trong key login_attempts và audit
		than, ct    string
		truoc       [][]any
		status      int
		thanRa      string
		vetSau      []string // sau pipeline RateLimit (nil ⇒ chỉ pipeline: 429 RateLimit)
		soDoc       int
		conLai      string // X-RateLimit-Remaining; "" ⇒ không header TokenBucket
		retry       string
		lyDo        string // reason của audit user.login.failed; "" ⇒ không audit
		giuNguyen   map[string]string
		kiemTTLMail [2]int64 // khoảng TTL của key email sau request; {0,0} ⇒ không kiểm
	}
	ip := func(n int) string { return fmt.Sprintf("10.121.221.%d", n) }
	kI := func(ip string) string { return "login_attempts:ip:" + ip }
	luaVa := func(ip string, sau ...[]string) []string {
		return ghep(append([][]string{{vetLuaLogin(ip, msAuth)}}, sau...)...)
	}
	sai := func(ip, email string) []string {
		return luaVa(ip, vetGetDem(email, ip), vetTangDem(email, ip, true, true))
	}
	khoa := func(ip, email string) []string { return luaVa(ip, vetGetDem(email, ip)) }
	ipLatin1 := "10.121.221.20" + "\xc3\xa9"
	emailHoa := strings.ToUpper(email)
	cas := []ca{
		{ten: "khoa-email", xff: ip(1), ip: ip(1), email: email, than: thanLogin(email, pw), truoc: [][]any{{"SET", kE, "5", "EX", "900"}},
			status: 401, thanRa: thanLoiAuth(msgKhoaEmailNest), vetSau: khoa(ip(1), email), soDoc: 3, conLai: "4",
			giuNguyen: map[string]string{kE: "5"}},
		{ten: "khoa-ip", xff: ip(2), ip: ip(2), email: email, than: thanLogin(email, saiMatKhauAuth), truoc: [][]any{{"SET", kI(ip(2)), "20", "EX", "3600"}},
			status: 401, thanRa: thanLoiAuth(msgKhoaIPNest), vetSau: khoa(ip(2), email), soDoc: 3, conLai: "4",
			giuNguyen: map[string]string{kI(ip(2)): "20"}},
		{ten: "khoa-ip-hex", xff: ip(3), ip: ip(3), email: email, than: thanLogin(email, pw), truoc: [][]any{{"SET", kI(ip(3)), "0x14"}},
			status: 401, thanRa: thanLoiAuth(msgKhoaIPNest), vetSau: khoa(ip(3), email), soDoc: 3, conLai: "4",
			giuNguyen: map[string]string{kI(ip(3)): "0x14"}},
		{ten: "khoa-ca-hai", xff: ip(4), ip: ip(4), email: email, than: thanLogin(email, pw),
			truoc:  [][]any{{"SET", kE, "5", "EX", "900"}, {"SET", kI(ip(4)), "20", "EX", "3600"}},
			status: 401, thanRa: thanLoiAuth(msgKhoaEmailNest), vetSau: khoa(ip(4), email), soDoc: 3, conLai: "4",
			giuNguyen: map[string]string{kE: "5", kI(ip(4)): "20"}},
		{ten: "sai-mat-khau", xff: ip(5), ip: ip(5), email: email, than: thanLogin(email, saiMatKhauAuth),
			status: 401, thanRa: thanLoiAuth(msgSaiMatKhauNest), vetSau: sai(ip(5), email), soDoc: 4, conLai: "4", lyDo: "wrong_password",
			giuNguyen: map[string]string{kE: "1", kI(ip(5)): "1"}, kiemTTLMail: [2]int64{895, 900}},
		{ten: "sai-dem-4", xff: ip(6), ip: ip(6), email: email, than: thanLogin(email, saiMatKhauAuth), truoc: [][]any{{"SET", kE, "4", "EX", "500"}},
			status: 401, thanRa: thanLoiAuth(msgSaiMatKhauNest), vetSau: luaVa(ip(6), vetGetDem(email, ip(6)), vetTangDem(email, ip(6), false, true)),
			soDoc: 4, conLai: "4", lyDo: "wrong_password", giuNguyen: map[string]string{kE: "5", kI(ip(6)): "1"}, kiemTTLMail: [2]int64{490, 500}},
		{ten: "khong-co-user", xff: ip(7), ip: ip(7), email: "khong-co-user@auth.test", than: thanLogin("khong-co-user@auth.test", pw),
			status: 401, thanRa: thanLoiAuth(msgSaiMatKhauNest), vetSau: sai(ip(7), "khong-co-user@auth.test"), soDoc: 4, conLai: "4", lyDo: "user_not_found"},
		{ten: "email-khac-hoa", xff: ip(8), ip: ip(8), email: emailHoa, than: thanLogin(emailHoa, pw),
			status: 401, thanRa: thanLoiAuth(msgSaiMatKhauNest), vetSau: sai(ip(8), emailHoa), soDoc: 4, conLai: "4", lyDo: "user_not_found",
			giuNguyen: map[string]string{"login_attempts:email:" + emailHoa: "1"}},
		{ten: "dem-la-500", xff: ip(9), ip: ip(9), email: email, than: thanLogin(email, saiMatKhauAuth), truoc: [][]any{{"SET", kE, "abc"}},
			status: 500, thanRa: thanLoiAuth("Internal server error"), vetSau: luaVa(ip(9), vetGetDem(email, ip(9)), []string{"INCR " + kE}),
			soDoc: 3, conLai: "4", giuNguyen: map[string]string{kE: "abc"}},
		{ten: "dto-400", xff: ip(10), ip: ip(10), than: "{}",
			status: 400, thanRa: thanLoiAuth("Email không được để trống"), vetSau: luaVa(ip(10)), soDoc: 3, conLai: "4"},
		{ten: "dto-key-surrogate-400", xff: ip(11), ip: ip(11), than: `{"` + tron + `":1,"email":"` + email + `","password":"` + pw + `"}`,
			status: 400, thanRa: `{"success":false,"data":null,"msg":"property ` + tron + ` should not exist"}`, vetSau: luaVa(ip(11)), soDoc: 3, conLai: "4"},
		{ten: "email-surrogate-500", xff: ip(12), ip: ip(12), than: `{"x":1,"email":"a` + tron + `@x.co","password":"` + pw + `"}`,
			status: 500, thanRa: thanLoiAuth("Internal server error"), vetSau: luaVa(ip(12)), soDoc: 3, conLai: "4"},
		{ten: "sau-T-1", xff: ip(13), ip: ip(13), than: mangSauLogin(jsquery.DoSauToiDa - 1),
			status: 400, thanRa: thanLoiAuth("property 0 should not exist"), vetSau: luaVa(ip(13)), soDoc: 3, conLai: "4"},
		{ten: "sau-T", xff: ip(14), ip: ip(14), than: mangSauLogin(jsquery.DoSauToiDa),
			status: 500, thanRa: thanLoiAuth("Internal server error"), vetSau: luaVa(ip(14)), soDoc: 3, conLai: "4"},
		{ten: "sau-4000-truoc-whitelist", xff: ip(15), ip: ip(15), than: `{"x":` + objectSauLogin(3999) + `}`,
			status: 500, thanRa: thanLoiAuth("Internal server error"), vetSau: luaVa(ip(15)), soDoc: 3, conLai: "4"},
		{ten: "proto-sau-qua-dto", xff: ip(16), ip: ip(16), email: email,
			than:   `{"__proto__":` + mangSauLogin(4000) + `,"email":"` + email + `","password":"` + saiMatKhauAuth + `"}`,
			status: 401, thanRa: thanLoiAuth(msgSaiMatKhauNest), vetSau: sai(ip(16), email), soDoc: 4, conLai: "4", lyDo: "wrong_password"},
		{ten: "urlencoded", xff: ip(17), ip: ip(17), than: "email=" + email + "&password=" + pw, ct: "application/x-www-form-urlencoded",
			status: 400, thanRa: thanLoiAuth("Email không được để trống"), vetSau: luaVa(ip(17)), soDoc: 3, conLai: "4"},
		{ten: "429-ratelimit", xff: ip(18), ip: ip(18), email: email, than: thanLogin(email, pw),
			truoc:  [][]any{{"ZADD", khoaRLLogin(ip(18)), msAuth - 5000, "a", msAuth - 4000, "b", msAuth - 3000, "c", msAuth - 2000, "d", msAuth - 1000, "e"}},
			status: 429, thanRa: thanLoiAuth(msgRLNest), soDoc: 1},
		{ten: "429-tokenbucket", xff: ip(19), ip: ip(19), email: email, than: thanLogin(email, pw),
			truoc:  [][]any{{"HSET", "tb:login:" + ip(19), "tokens", "0", "updated", strconv.FormatInt(msAuth, 10)}},
			status: 429, thanRa: thanLoiAuth(msgTBLoginNest), vetSau: luaVa(ip(19)), soDoc: 3, conLai: "0", retry: "13"},
		{ten: "ip-latin1", xff: "10.121.221.20\xe9", ip: ipLatin1, email: email, than: thanLogin(email, saiMatKhauAuth),
			status: 401, thanRa: thanLoiAuth(msgSaiMatKhauNest), vetSau: sai(ipLatin1, email), soDoc: 4, conLai: "4", lyDo: "wrong_password",
			giuNguyen: map[string]string{kI(ipLatin1): "1"}},
		{ten: "khong-xff", ip: "192.0.2.1", email: email, than: thanLogin(email, saiMatKhauAuth),
			status: 401, thanRa: thanLoiAuth(msgSaiMatKhauNest), vetSau: sai("192.0.2.1", email), soDoc: 4, conLai: "4", lyDo: "wrong_password",
			giuNguyen: map[string]string{kI("192.0.2.1"): "1"}},
		{ten: "than-ngoac", truocGuard: true, xff: ip(21), ip: ip(21), than: "{",
			status: 400, thanRa: httpxtest.Loi(400, "Expected property name or '}' in JSON at position 1 (line 1 column 2)")},
	}
	for _, c := range cas {
		t.Run(c.ten, func(t *testing.T) {
			for _, k := range []string{kE, "login_attempts:email:" + emailHoa, "login_attempts:email:khong-co-user@auth.test"} {
				m.lenhAuth(t, "DEL", k)
			}
			for _, l := range c.truoc {
				m.lenhAuth(t, l...)
			}
			m.vet.Xoa()
			m.dongHo.dat(msAuthCong(0))
			corr := "auth-it-login-" + c.ten
			hdr := map[string]string{"X-Correlation-ID": corr, "User-Agent": "ua-login"}
			if c.xff != "" {
				hdr["X-Forwarded-For"] = c.xff
			}
			if c.ct != "" {
				hdr["Content-Type"] = c.ct
			}
			rec := m.goiLogin(t, ctx, c.than, hdr)
			if rec.Code != c.status || !httpxtest.Khop(rec.Body.String(), c.thanRa) {
				t.Errorf("= %d %s\nmuốn %d %s", rec.Code, rec.Body, c.status, c.thanRa)
			}
			if sc := rec.Header().Values("Set-Cookie"); len(sc) != 0 {
				t.Errorf("Set-Cookie = %q, muốn không có", sc)
			}
			reset := resetCho
			if c.retry != "" {
				reset = (msAuth + 12049 + 999) / 1000
			}
			kiemHeaderTB(t, rec.Header(), c.conLai, reset, c.retry)
			muonCorr, muonVet := corr, ghep(vetRL(khoaRLLogin(c.ip), msAuth), c.vetSau)
			if c.truocGuard {
				muonCorr, muonVet = "", nil
			}
			if got := rec.Header().Get("X-Correlation-ID"); got != muonCorr {
				t.Errorf("X-Correlation-ID = %q, muốn %q", got, muonCorr)
			}
			soVetAuth(t, m.vetAuth(), muonVet)
			if n := m.dongHo.soLan(); n != c.soDoc {
				t.Errorf("số lần đọc đồng hồ = %d, muốn %d", n, c.soDoc)
			}
			var muonAudit []string
			if c.lyDo != "" {
				muonAudit = []string{"user.login.failed|NULL|" + c.email + `|{"ip": "` + c.ip + `", "reason": "` + c.lyDo + `"}|` +
					c.ip + "|ua-login|" + gioAudit(msAuthCong(0))}
			}
			if got := m.dongAudit(t, corr); !slices.Equal(got, muonAudit) {
				t.Errorf("audit = %q\nmuốn %q", got, muonAudit)
			}
			for k, v := range c.giuNguyen {
				if got, _ := m.gia(t, k); got != v {
					t.Errorf("%s = %q, muốn %q", k, got, v)
				}
			}
			if c.kiemTTLMail != [2]int64{} {
				if n := m.ttl(t, kE); n < c.kiemTTLMail[0] || n > c.kiemTTLMail[1] {
					t.Errorf("TTL %s = %d, muốn trong [%d, %d]", kE, n, c.kiemTTLMail[0], c.kiemTTLMail[1])
				}
			}
			if n, err := m.rdb.ZCard(ctx, "user_sessions:"+uidAuthUser).Result(); err != nil || n != 0 {
				t.Errorf("ZCARD user_sessions = (%d, %v), muốn 0 (lỗi không tạo phiên)", n, err)
			}
			if c.status == http.StatusTooManyRequests && c.retry == "" {
				if n, err := m.rdb.ZCard(ctx, khoaRLLogin(c.ip)).Result(); err != nil || n != 6 {
					t.Errorf("ZCARD %s = (%d, %v), muốn 6 (lượt 429 vẫn ZADD)", khoaRLLogin(c.ip), n, err)
				}
				if n, err := m.rdb.Exists(ctx, "tb:login:"+c.ip).Result(); err != nil || n != 0 {
					t.Errorf("tb:login:%s có (%d, %v), muốn vắng (429 RateLimit không chạm TokenBucket)", c.ip, n, err)
				}
			}
		})
	}
}

// A37 mức guard (spec SP2 §12.5 "Bài học 2a", §18 mục 10; hợp đồng 2b §4
// dòng 5): client ngắt TRƯỚC chuỗi guard (ctx đã huỷ) thì login vẫn chạy hết
// như Nest — RateLimit ZADD, Lua TokenBucket, GET, sai mật khẩu vẫn INCR và
// EXPIRE, audit user.login.failed vẫn ghi — cùng vết lệnh như khi client
// không ngắt.
func TestAuthLogin_RouterThat_ClientNgatTruocGuard_VanDem(t *testing.T) {
	m := moAuth(t, "test")
	m.datMatKhauAuth(t)
	napLuaTB(t, m.rdb)
	const ip = "10.121.222.1"
	email := emailAuth(uidAuthUser)
	m.vet.Xoa()
	m.dongHo.dat(msAuthCong(0))
	rec := m.goiLogin(t, ctxDaHuy(), thanLogin(email, saiMatKhauAuth), map[string]string{"X-Forwarded-For": ip,
		"X-Correlation-ID": "auth-it-ngat-truoc-guard-login"})
	if rec.Code != http.StatusUnauthorized || !httpxtest.Khop(rec.Body.String(), thanLoiAuth(msgSaiMatKhauNest)) {
		t.Fatalf("= %d %s, muốn 401 %s dù client ngắt trước guard", rec.Code, rec.Body, msgSaiMatKhauNest)
	}
	soVetAuth(t, m.vetAuth(), ghep(vetGuardLogin(ip, msAuth), vetGetDem(email, ip), vetTangDem(email, ip, true, true)))
	ctx := context.Background()
	if n, err := m.rdb.ZCard(ctx, khoaRLLogin(ip)).Result(); err != nil || n != 1 {
		t.Errorf("ZCARD %s = (%d, %v), muốn 1 (RateLimit đã ZADD)", khoaRLLogin(ip), n, err)
	}
	if v, err := m.rdb.HGet(ctx, "tb:login:"+ip, "tokens").Result(); err != nil || v == "" {
		t.Errorf("tb:login:%s tokens = (%q, %v), muốn Lua đã ghi", ip, v, err)
	}
	for _, k := range []string{"login_attempts:email:" + email, "login_attempts:ip:" + ip} {
		if v, _ := m.gia(t, k); v != "1" {
			t.Errorf("%s = %q, muốn 1 (vẫn INCR)", k, v)
		}
	}
	if ds := m.dongAudit(t, "auth-it-ngat-truoc-guard-login"); len(ds) != 1 || !strings.HasPrefix(ds[0], "user.login.failed|NULL|") {
		t.Errorf("audit = %q, muốn một dòng user.login.failed", ds)
	}
}

// Role và trạng thái user lấy từ DB (spec SP2 §12.2 bước 10, A21; NB-036;
// hợp đồng 2b §4 dòng 5): SELLER ⇒ 34 quyền, ADMIN ⇒ 63 (dựng lại perms:<role>
// từ rbac.sql), user có status 0, deleted 1 vẫn 201 (login không kiểm hai cột
// đó). Token, JSON phiên và mảng permissions mang role của DB; bất biến 2a
// của phiên giữ.
func TestAuthLogin_RouterThat_RoleVaTrangThaiUser(t *testing.T) {
	m := moAuth(t, "test")
	ctx := context.Background()
	pw := m.datMatKhauAuth(t)
	napLuaTB(t, m.rdb)
	if _, err := m.pool.Exec(ctx, `UPDATE iam.users SET status = 0, deleted = 1 WHERE id = $1::text::uuid`, uidAuthUser); err != nil {
		t.Fatal(err)
	}
	for i, c := range []struct {
		uid, role string
		soQuyen   int
	}{{uidAuthSeller, "SELLER", 34}, {uidAuthAdmin, "ADMIN", 63}, {uidAuthUser, "USER", 23}} {
		t.Run(c.role, func(t *testing.T) {
			sid := fmt.Sprintf("0199f9c0-0000-4000-8000-0000000006%02d", i)
			m.sid.dat(sid)
			moc := msAuthCong(10 * i)
			m.dongHo.dat(moc)
			rec := m.goiLogin(t, ctx, thanLogin(emailAuth(c.uid), pw), map[string]string{"X-Forwarded-For": fmt.Sprintf("10.121.223.%d", i+1)})
			if rec.Code != http.StatusCreated {
				t.Fatalf("= %d %s, muốn 201", rec.Code, rec.Body)
			}
			var tp thanPhat
			if err := json.Unmarshal(rec.Body.Bytes(), &tp); err != nil || !tp.Success || tp.Msg != "Đăng nhập thành công" {
				t.Fatalf("thân = %s (%v)", rec.Body, err)
			}
			if len(tp.Data.Permissions) != c.soQuyen {
				t.Errorf("permissions có %d quyền, muốn %d của %s", len(tp.Data.Permissions), c.soQuyen, c.role)
			}
			if r, _ := payloadJWT(t, tp.Data.AccessToken)["role"].(string); r != c.role {
				t.Errorf("access token role = %q, muốn %q", r, c.role)
			}
			if ph, _ := m.gia(t, "session:"+sid); ph != phienLogin(c.uid, c.role, moc.UnixMilli()) {
				t.Errorf("session:%s = %s, muốn %s", sid, ph, phienLogin(c.uid, c.role, moc.UnixMilli()))
			}
			refresh, _, _ := strings.Cut(strings.TrimPrefix(rec.Header().Values("Set-Cookie")[0], "refreshToken="), ";")
			m.kiemBatBien(t, c.uid, sid, tp.Data.AccessToken, refresh)
			if n, err := m.rdb.SCard(ctx, "perms:"+c.role).Result(); err != nil || n != int64(c.soQuyen) {
				t.Errorf("SCARD perms:%s = (%d, %v), muốn %d (đã dựng lại)", c.role, n, err, c.soQuyen)
			}
		})
	}
}

// Đuổi phiên ở login thứ 6 (spec SP2 §4.3 "LOGIN (thành công)", TranPhien 5;
// NB-037; hợp đồng 2b §4 dòng 5): zset đã có 5 phiên ⇒ login thêm sid MỚI
// (khác mọi sid cũ), ZCARD = 6 ⇒ ZRANGE 0 0, ZREM sid cũ nhất, DEL session +
// refresh_token của nó, SET blocklist 1 EX 900 — tuần tự, sau ZCARD, trước
// SMEMBERS perms (perms:USER có sẵn: không dựng lại, permissions là đúng tập
// đang cache).
func TestAuthLogin_RouterThat_DuoiPhien(t *testing.T) {
	m := moAuth(t, "test")
	ctx := context.Background()
	pw := m.datMatKhauAuth(t)
	napLuaTB(t, m.rdb)
	khac := make([]string, 5)
	for i := range khac {
		khac[i] = fmt.Sprintf("0199f9c0-0000-4000-8000-0000000005%02d", i)
		m.phienNest(t, uidAuthUser, "USER", khac[i], "r"+khac[i], msAuth-90000+int64(i)*1000)
	}
	m.lenhAuth(t, "SADD", "perms:USER", "product:read")
	const ip, sidMoi = "10.121.224.1", "0199f9c0-0000-4000-8000-0000000005a1"
	email := emailAuth(uidAuthUser)
	m.sid.dat(sidMoi)
	m.vet.Xoa()
	m.dongHo.dat(msAuthCong(0))
	rec := m.goiLogin(t, ctx, thanLogin(email, pw), map[string]string{"X-Forwarded-For": ip})
	access := accessAuth(t, uidAuthUser, "USER", sidMoi, msAuthCong(0), 900*time.Second)
	if than := `{"success":true,"data":{"accessToken":"` + access + `","permissions":["product:read"]},"msg":"Đăng nhập thành công"}`; rec.Code != http.StatusCreated || !httpxtest.Khop(rec.Body.String(), than) {
		t.Fatalf("= %d %s\nmuốn 201 %s", rec.Code, rec.Body, than)
	}
	refresh := refreshAuth(t, uidAuthUser, sidMoi, msAuthCong(0), hanTuan)
	soVetAuth(t, m.vetAuth(), ghep(
		vetGuardLogin(ip, msAuth), vetGetDem(email, ip),
		[]string{"DEL login_attempts:email:" + email + " login_attempts:ip:" + ip},
		vetPhatMoi(uidAuthUser, sidMoi, phienLogin(uidAuthUser, "USER", msAuth), msAuth, refresh),
		[]string{"ZRANGE user_sessions:" + uidAuthUser + " 0 0", "ZREM user_sessions:" + uidAuthUser + " " + khac[0],
			"DEL session:" + khac[0] + " refresh_token:" + khac[0], "SET blocklist:sid:" + khac[0] + " 1 EX 900",
			"SMEMBERS perms:USER"}))
	if n, err := m.rdb.ZCard(ctx, "user_sessions:"+uidAuthUser).Result(); err != nil || n != 5 {
		t.Errorf("ZCARD sau = (%d, %v), muốn 5", n, err)
	}
	if n := m.ttl(t, "blocklist:sid:"+khac[0]); n < 895 || n > 900 {
		t.Errorf("TTL blocklist:sid:%s = %d, muốn 900", khac[0], n)
	}
}

// ---------------------------------------------------------------------------
// Register (lát 2b)

const (
	pathRegisterAuth   = "/api/v1/auth/register"
	msgEmailTonTaiNest = "Email đã tồn tại"
)

// khoaNhanSQLAuth: khoá ctx mang nhãn câu từ TraceQueryStart sang
// TraceQueryEnd.
type khoaNhanSQLAuth struct{}

// vetSQLAuth: pgx.QueryTracer của pool router (moAuthVoi) — ghi câu theo thứ
// tự XONG: "begin", "commit", "rollback" (lệnh của pgx.Tx) và tên câu sqlc
// (dòng "-- name: X"); câu lỗi PG thêm "/<SQLSTATE>". Câu khác (nạp kiểu của
// kết nối mới, câu dựng trạng thái của test) bỏ.
type vetSQLAuth struct {
	mu  sync.Mutex
	cau []string
}

func nhanSQLAuth(sql string) string {
	s := strings.TrimSpace(sql)
	switch l := strings.ToLower(s); {
	case l == "begin" || l == "commit" || l == "rollback":
		return l
	case strings.HasPrefix(s, "-- name: "):
		return strings.Fields(strings.TrimPrefix(s, "-- name: "))[0]
	}
	return ""
}

func (v *vetSQLAuth) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	return context.WithValue(ctx, khoaNhanSQLAuth{}, nhanSQLAuth(d.SQL))
}

func (v *vetSQLAuth) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryEndData) {
	nhan, _ := ctx.Value(khoaNhanSQLAuth{}).(string)
	if nhan == "" {
		return
	}
	var pe *pgconn.PgError
	if errors.As(d.Err, &pe) {
		nhan += "/" + pe.Code
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.cau = append(v.cau, nhan)
}

// Lay trả bản sao các câu đã ghi; Xoa bỏ hết.
func (v *vetSQLAuth) Lay() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return slices.Clone(v.cau)
}

func (v *vetSQLAuth) Xoa() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.cau = nil
}

func thanRegister(email, pw, ten string) string {
	return fmt.Sprintf(`{"email":%q,"password":%q,"name":%q}`, email, pw, ten)
}

// goiRegister gửi POST /api/v1/auth/register với thân than, Content-Type
// application/json (hdr đè được) và header hdr.
func (m *moiTruongAuth) goiRegister(t *testing.T, ctx context.Context, than string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, pathRegisterAuth, strings.NewReader(than))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	m.h.ServeHTTP(rec, req)
	return rec
}

// khoaRLRegister: key RateLimit của register theo subject IP.
func khoaRLRegister(ip string) string { return "rate_limit:" + ip + ":" + pathRegisterAuth }

// matKhauRegister: mật khẩu sinh mỗi lượt ("P" + 64 hex + "1", qua Matches);
// không in, không ghi ra ngoài database test.
func matKhauRegister() string { return "P" + authn.Hex32NgauNhien() + "1" }

// dongUserAuth: một dòng iam.users đọc theo email (password giữ để so, không
// in).
type dongUserAuth struct {
	id, role        string
	ten             *string
	status, deleted int
	taoLuc, suaLuc  time.Time
	matKhau         string
}

func (m *moiTruongAuth) userTheoEmailAuth(t *testing.T, email string) (dongUserAuth, bool) {
	t.Helper()
	var u dongUserAuth
	err := m.pool.QueryRow(context.Background(), `SELECT id::text, role::text, name, status, deleted, created_at, `+
		`updated_at, password FROM iam.users WHERE email = $1`, email).
		Scan(&u.id, &u.role, &u.ten, &u.status, &u.deleted, &u.taoLuc, &u.suaLuc, &u.matKhau)
	if errors.Is(err, pgx.ErrNoRows) {
		return u, false
	}
	if err != nil {
		t.Fatal(err)
	}
	return u, true
}

func (m *moiTruongAuth) soUserAuth(t *testing.T) int {
	t.Helper()
	var n int
	if err := m.pool.QueryRow(context.Background(), `SELECT count(*) FROM iam.users`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// kiemMatKhauRegister: cột password là bcrypt chữ phụ 2b, cost 4 (BCRYPT_ROUNDS
// của testDeps), khớp pw. Không in hash.
func kiemMatKhauRegister(t *testing.T, hash, pw string) {
	t.Helper()
	cost, err := bcrypt.Cost([]byte(hash))
	if len(hash) != 60 || hash[:4] != "$2b"+"$" || err != nil || cost != 4 ||
		bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) != nil {
		t.Errorf("password: dài %d, chữ phụ 2b %v, cost %d (%v), khớp mật khẩu %v; muốn 60, 2b, 4, khớp", len(hash),
			len(hash) > 4 && hash[:4] == "$2b"+"$", cost, err, bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) == nil)
	}
}

// Register thành công trên router thật (spec SP2 §12.3, §4.3 "REGISTER (thành
// công)", §5.2; A34, A48; hợp đồng 2b §4 dòng 3, 4, 5): vết lệnh — pipeline
// RateLimit 10/60 s theo IP, SET session (sid MỚI), ZADD, SET refresh_token,
// ZCARD (= 1), rồi perms:USER vắng ⇒ dựng lại bằng MULTI (ID-029) —, câu SQL
// của router — BEGIN, UserTheoEmail, TaoUser, KhoaQuyenCuaRole (kết nối khác,
// TRƯỚC COMMIT), COMMIT, rồi GhiAudit — và TÁM lần đọc đồng hồ đúng thứ tự:
// RateLimit, luc của TaoUser, ký access, ký refresh, mốc phiên, audit
// user.registered (SAU COMMIT), Expires refreshToken, Expires XSRF-TOKEN. 201
// không có X-RateLimit-* (register không có TokenBucket); Set-Cookie
// refreshToken rồi XSRF-TOKEN (production: Secure). Dòng iam.users: email, name
// như gửi, USER, status 1, deleted 0, created_at = updated_at = lần đọc thứ hai
// (ms, UTC), password bcrypt 2b cost BCRYPT_ROUNDS khớp mật khẩu. Audit
// new_value đã mask ({"email": "da***@auth.test"}). Bất biến 2a của phiên; log
// auth.phat_phien.
func TestAuthRegister_RouterThat_VetVaDongHo(t *testing.T) {
	for i, env := range []string{"test", "production"} {
		t.Run(env, func(t *testing.T) {
			m := moAuth(t, env)
			ctx := context.Background()
			pw := matKhauRegister()
			ip, sidMoi := fmt.Sprintf("10.121.225.%d", i+1), fmt.Sprintf("0199f9c0-0000-4000-8000-0000000007a%d", i)
			email := "dang-ky-moi-" + env + "@auth.test"
			m.sid.dat(sidMoi)
			m.vet.Xoa()
			m.sql.Xoa()
			moc := make([]time.Time, 8)
			for i := range moc {
				moc[i] = msAuthCong(i)
			}
			m.dongHo.dat(moc...)
			corr := "auth-it-register-" + env
			rec := m.goiRegister(t, ctx, thanRegister(email, pw, "Người Mới"), map[string]string{"X-Correlation-ID": corr,
				"X-Forwarded-For": ip, "User-Agent": "ua-auth-it"})
			u, co := m.userTheoEmailAuth(t, email)
			if !co {
				t.Fatalf("= %d %s; không có dòng iam.users của %s", rec.Code, rec.Body, email)
			}
			access := accessAuth(t, u.id, "USER", sidMoi, moc[2], 900*time.Second)
			refresh := refreshAuth(t, u.id, sidMoi, moc[3], hanTuan)
			than := `{"success":true,"data":{"accessToken":"` + access + `","permissions":["` + strings.Join(quyenUSERNest, `","`) +
				`"]},"msg":"Đăng ký thành công"}`
			if rec.Code != http.StatusCreated || !httpxtest.Khop(rec.Body.String(), than) {
				t.Fatalf("= %d %s\nmuốn 201 %s", rec.Code, rec.Body, than)
			}
			secure := ""
			if env == "production" {
				secure = "; Secure"
			}
			muonCookie := []string{
				"refreshToken=" + refresh + "; Max-Age=604800; Path=/api/v1/auth/refresh; Expires=" + moc[6].Add(hanTuan).Format(http.TimeFormat) +
					"; HttpOnly" + secure + "; SameSite=Lax",
				"XSRF-TOKEN=" + hexAuth + "; Max-Age=604800; Path=/; Expires=" + moc[7].Add(hanTuan).Format(http.TimeFormat) + secure + "; SameSite=Strict",
			}
			if sc := rec.Header().Values("Set-Cookie"); !slices.Equal(sc, muonCookie) {
				t.Errorf("Set-Cookie =\n  %q\nmuốn\n  %q", sc, muonCookie)
			}
			kiemHeaderTB(t, rec.Header(), "", 0, "")
			ts := moc[4].UnixMilli()
			soVetAuth(t, m.vetAuth(), ghep(
				vetRL(khoaRLRegister(ip), moc[0].UnixMilli()),
				vetPhatMoi(u.id, sidMoi, phienLogin(u.id, "USER", ts), ts, refresh),
				vetDungLaiPerms("USER", quyenUSERNest)))
			if n := m.dongHo.soLan(); n != 8 {
				t.Errorf("số lần đọc đồng hồ = %d, muốn 8", n)
			}
			if got, muon := m.dongAudit(t, corr), []string{"user.registered|" + u.id + "|" + u.id +
				`|{"email": "da***@auth.test"}|` + ip + "|ua-auth-it|" + gioAudit(moc[5])}; !slices.Equal(got, muon) {
				t.Errorf("audit = %q\nmuốn %q", got, muon)
			}
			if got, muon := m.sql.Lay(), []string{"begin", "UserTheoEmail", "TaoUser", "KhoaQuyenCuaRole", "commit",
				"GhiAudit"}; !slices.Equal(got, muon) {
				t.Errorf("câu SQL = %q, muốn %q", got, muon)
			}
			luc := moc[1].Truncate(time.Millisecond)
			if u.role != "USER" || u.ten == nil || *u.ten != "Người Mới" || u.status != 1 || u.deleted != 0 ||
				!u.taoLuc.Equal(luc) || !u.suaLuc.Equal(luc) {
				t.Errorf("dòng iam.users: role %s, name %v, status %d, deleted %d, created_at %v, updated_at %v; muốn USER, "+
					"Người Mới, 1, 0, %v", u.role, u.ten, u.status, u.deleted, u.taoLuc, u.suaLuc, luc)
			}
			kiemMatKhauRegister(t, u.matKhau, pw)
			for _, k := range []string{"session:" + sidMoi, "refresh_token:" + sidMoi} {
				if n := m.ttl(t, k); n < 604795 || n > 604800 {
					t.Errorf("TTL %s = %d, muốn 604800", k, n)
				}
			}
			m.kiemBatBien(t, u.id, sidMoi, access, refresh)
			logs := m.log.theoMsg("auth.phat_phien")
			if len(logs) != 1 || logs[0].corr != corr ||
				fmt.Sprint(logs[0].attr) != fmt.Sprint(map[string]string{"sid": sidMoi, "userId": u.id}) {
				t.Errorf("log auth.phat_phien = %+v, muốn một dòng {sid, userId} với correlation của request", logs)
			}
		})
	}
}

// 409 không băm (spec SP2 §12.3 bước 5, §4.3 "REGISTER 409"; hợp đồng 2b §4
// dòng 3): router dựng với BCRYPT_ROUNDS 32 — ngoài khoảng của bcrypt, nên
// MỌI phép băm lỗi ngay ⇒ 500. Email của user mẫu ⇒ 409 "Email đã tồn tại"
// (tức là không băm), câu SQL BEGIN, UserTheoEmail, ROLLBACK, vết chỉ
// pipeline RateLimit (không lệnh Redis nào nữa), MỘT lần đọc đồng hồ, không
// Set-Cookie, không X-RateLimit-*, không audit, không dòng mới. Đối chứng trên
// cùng router: email mới ⇒ băm lỗi ⇒ 500 sau UserTheoEmail, ROLLBACK, vẫn một
// lần đọc (luc đọc SAU băm).
func TestAuthRegister_RouterThat_409KhongBcrypt(t *testing.T) {
	m := moAuthVoi(t, "test", func(d *routerDeps) { d.Cfg.BcryptRounds = 32 })
	ctx := context.Background()
	pw := matKhauRegister()
	for _, c := range []struct {
		ten, email, ip string
		status         int
		msg            string
	}{
		{"409", emailAuth(uidAuthUser), "10.121.226.1", http.StatusConflict, msgEmailTonTaiNest},
		{"doi-chung-email-moi", "doi-chung-409@auth.test", "10.121.226.2", http.StatusInternalServerError, "Internal server error"},
	} {
		t.Run(c.ten, func(t *testing.T) {
			m.vet.Xoa()
			m.sql.Xoa()
			m.dongHo.dat(msAuthCong(0))
			corr := "auth-it-register-" + c.ten
			rec := m.goiRegister(t, ctx, thanRegister(c.email, pw, "Trùng"), map[string]string{"X-Correlation-ID": corr,
				"X-Forwarded-For": c.ip})
			if rec.Code != c.status || !httpxtest.Khop(rec.Body.String(), thanLoiAuth(c.msg)) {
				t.Errorf("= %d %s, muốn %d %s", rec.Code, rec.Body, c.status, thanLoiAuth(c.msg))
			}
			if sc := rec.Header().Values("Set-Cookie"); len(sc) != 0 {
				t.Errorf("Set-Cookie = %q, muốn không có", sc)
			}
			kiemHeaderTB(t, rec.Header(), "", 0, "")
			soVetAuth(t, m.vetAuth(), vetRL(khoaRLRegister(c.ip), msAuth))
			if n := m.dongHo.soLan(); n != 1 {
				t.Errorf("số lần đọc đồng hồ = %d, muốn 1", n)
			}
			if got, muon := m.sql.Lay(), []string{"begin", "UserTheoEmail", "rollback"}; !slices.Equal(got, muon) {
				t.Errorf("câu SQL = %q, muốn %q", got, muon)
			}
			if ds := m.dongAudit(t, corr); len(ds) != 0 {
				t.Errorf("audit = %q, muốn không có", ds)
			}
			if n := m.soUserAuth(t); n != 3 {
				t.Errorf("iam.users có %d dòng, muốn 3 (không dòng mới)", n)
			}
		})
	}
}

// A37 mức guard (spec SP2 §12.5 "Bài học 2a", §18 mục 10; hợp đồng 2b §4
// dòng 5): client ngắt TRƯỚC chuỗi guard (ctx đã huỷ) thì register vẫn chạy
// hết như Nest — RateLimit ZADD, BEGIN … COMMIT, lệnh phiên, audit — cùng vết
// lệnh như khi client không ngắt.
func TestAuthRegister_RouterThat_ClientNgatTruocGuard_VanCommit(t *testing.T) {
	m := moAuth(t, "test")
	pw := matKhauRegister()
	const ip, sidMoi, email = "10.121.227.1", "0199f9c0-0000-4000-8000-0000000008a1", "ngat-truoc-guard@auth.test"
	m.sid.dat(sidMoi)
	m.vet.Xoa()
	m.sql.Xoa()
	m.dongHo.dat(msAuthCong(0))
	corr := "auth-it-ngat-truoc-guard-register"
	rec := m.goiRegister(t, ctxDaHuy(), thanRegister(email, pw, "Ngắt"), map[string]string{"X-Forwarded-For": ip,
		"X-Correlation-ID": corr})
	if rec.Code != http.StatusCreated {
		t.Fatalf("= %d %s, muốn 201 dù client ngắt trước guard", rec.Code, rec.Body)
	}
	u, co := m.userTheoEmailAuth(t, email)
	if !co {
		t.Fatal("không có dòng iam.users: transaction không COMMIT")
	}
	refresh := refreshAuth(t, u.id, sidMoi, msAuthCong(0), hanTuan)
	soVetAuth(t, m.vetAuth(), ghep(vetRL(khoaRLRegister(ip), msAuth),
		vetPhatMoi(u.id, sidMoi, phienLogin(u.id, "USER", msAuth), msAuth, refresh), vetDungLaiPerms("USER", quyenUSERNest)))
	if ds := m.dongAudit(t, corr); len(ds) != 1 || !strings.HasPrefix(ds[0], "user.registered|"+u.id+"|") {
		t.Errorf("audit = %q, muốn một dòng user.registered", ds)
	}
	if got := m.sql.Lay(); !slices.Contains(got, "commit") {
		t.Errorf("câu SQL = %q, muốn có COMMIT", got)
	}
	if n, err := m.rdb.ZCard(context.Background(), khoaRLRegister(ip)).Result(); err != nil || n != 1 {
		t.Errorf("ZCARD %s = (%d, %v), muốn 1 (RateLimit đã ZADD)", khoaRLRegister(ip), n, err)
	}
}

// name có NUL (spec SP2 §12.3 bước 7, bảng lỗi "name chứa NUL"; hợp đồng 2b §4
// dòng 3): DTO cho qua (IsString, IsNotEmpty), INSERT ⇒ 22021 ⇒ ROLLBACK, 500
// "Internal server error". Câu SQL BEGIN, UserTheoEmail, TaoUser/22021,
// ROLLBACK; vết chỉ RateLimit (không lệnh phiên); HAI lần đọc đồng hồ
// (RateLimit, luc); không audit, không dòng mới, không Set-Cookie.
func TestAuthRegister_TenNul_500Rollback(t *testing.T) {
	m := moAuth(t, "test")
	pw := matKhauRegister()
	nul := fmt.Sprintf("%cu0000", '\\') // escape của U+0000 trong văn bản JSON
	const ip, email = "10.121.228.1", "ten-nul@auth.test"
	m.vet.Xoa()
	m.sql.Xoa()
	m.dongHo.dat(msAuthCong(0))
	corr := "auth-it-register-ten-nul"
	rec := m.goiRegister(t, context.Background(), `{"email":"`+email+`","password":"`+pw+`","name":"a`+nul+`b"}`,
		map[string]string{"X-Forwarded-For": ip, "X-Correlation-ID": corr})
	if rec.Code != http.StatusInternalServerError || !httpxtest.Khop(rec.Body.String(), thanLoiAuth("Internal server error")) {
		t.Errorf("= %d %s, muốn 500", rec.Code, rec.Body)
	}
	if sc := rec.Header().Values("Set-Cookie"); len(sc) != 0 {
		t.Errorf("Set-Cookie = %q, muốn không có", sc)
	}
	if got, muon := m.sql.Lay(), []string{"begin", "UserTheoEmail", "TaoUser/22021", "rollback"}; !slices.Equal(got, muon) {
		t.Errorf("câu SQL = %q, muốn %q", got, muon)
	}
	soVetAuth(t, m.vetAuth(), vetRL(khoaRLRegister(ip), msAuth))
	if n := m.dongHo.soLan(); n != 2 {
		t.Errorf("số lần đọc đồng hồ = %d, muốn 2 (RateLimit, luc)", n)
	}
	if ds := m.dongAudit(t, corr); len(ds) != 0 {
		t.Errorf("audit = %q, muốn không có", ds)
	}
	if _, co := m.userTheoEmailAuth(t, email); co {
		t.Error("có dòng iam.users sau INSERT lỗi")
	}
}

// Nhánh lỗi trước transaction (spec SP2 §12.3 bảng lỗi, bước 1–2; §4.3
// "REGISTER 400 / 500 DTO"; hợp đồng 2b §4 dòng 1, 5): mỗi ca một IP.
//   - DTO (thứ tự field email → password → name; name thiếu/rỗng/số, key lạ,
//     email sai, password không số, mảng sâu T−1) ⇒ 400 msg của
//     ValidationPipe; email có surrogate lẻ, thân sâu T ⇒ 500; urlencoded ⇒
//     400 "Email không được để trống" (ID-023): vết chỉ pipeline RateLimit,
//     MỘT lần đọc đồng hồ, không câu SQL nào (không BEGIN).
//   - Lượt 10 cùng IP vẫn qua RateLimit (ngưỡng 10/60 s, không phải 5 của
//     login); lượt 11 ⇒ 429 RateLimit (ZADD vẫn ghi, ZCARD 11).
//   - Thân "{" ⇒ 400 thông điệp V8 của body-parser TRƯỚC guard: không lệnh
//     Redis, không đọc đồng hồ, không X-Correlation-ID.
//   - Không XFF (ID-005): key RateLimit theo RemoteAddr (Go 192.0.2.1 của
//     httptest; Nest ::ffff:127.0.0.1).
//
// Không ca nào có X-RateLimit-* (register không có TokenBucket), Set-Cookie,
// audit hay dòng iam.users mới.
func TestAuthRegister_RouterThat_NhanhLoi(t *testing.T) {
	m := moAuth(t, "test")
	ctx := context.Background()
	pw := matKhauRegister()
	tron := fmt.Sprintf("%cud800", '\\') // escape của surrogate lẻ trong văn bản JSON
	const email = "nhanh-loi@auth.test"
	ip := func(n int) string { return fmt.Sprintf("10.121.229.%d", n) }
	// daCo: ZADD n lượt trước (trong 60 s) vào key RateLimit của IP thứ ca.
	daCo := func(ca, n int) []any {
		l := []any{"ZADD", khoaRLRegister(ip(ca))}
		for i := range n {
			l = append(l, msAuth-int64(n-i)*1000, fmt.Sprintf("m%d", i))
		}
		return l
	}
	for i, c := range []struct {
		ten, than, ct string
		truocGuard    bool
		khongXFF      bool
		truoc         []any
		status        int
		thanRa        string
	}{
		{ten: "dto-400", than: "{}", status: 400, thanRa: thanLoiAuth("Email không được để trống")},
		{ten: "thieu-name", than: `{"email":"` + email + `","password":"` + pw + `"}`, status: 400,
			thanRa: thanLoiAuth("Tên không được để trống")},
		{ten: "name-rong", than: thanRegister(email, pw, ""), status: 400, thanRa: thanLoiAuth("Tên không được để trống")},
		{ten: "name-so", than: `{"email":"` + email + `","password":"` + pw + `","name":5}`, status: 400,
			thanRa: thanLoiAuth("name must be a string")},
		{ten: "key-role", than: `{"email":"` + email + `","password":"` + pw + `","name":"x","role":"ADMIN"}`, status: 400,
			thanRa: thanLoiAuth("property role should not exist")},
		{ten: "email-sai", than: thanRegister("khong-phai-email", pw, "x"), status: 400, thanRa: thanLoiAuth("Email không hợp lệ")},
		{ten: "password-khong-so", than: thanRegister(email, "abcdefgh", "x"), status: 400,
			thanRa: thanLoiAuth("Mật khẩu phải có ít nhất 8 ký tự, chứa cả chữ lẫn số")},
		{ten: "email-surrogate-500", than: `{"email":"a` + tron + `@x.co","password":"` + pw + `","name":"x"}`, status: 500,
			thanRa: thanLoiAuth("Internal server error")},
		{ten: "sau-T-1", than: mangSauLogin(jsquery.DoSauToiDa - 1), status: 400, thanRa: thanLoiAuth("property 0 should not exist")},
		{ten: "sau-T", than: mangSauLogin(jsquery.DoSauToiDa), status: 500, thanRa: thanLoiAuth("Internal server error")},
		{ten: "urlencoded", than: "email=" + email + "&password=" + pw + "&name=x", ct: "application/x-www-form-urlencoded",
			status: 400, thanRa: thanLoiAuth("Email không được để trống")},
		{ten: "luot-10-van-qua", than: "{}", truoc: daCo(12, 9), status: 400, thanRa: thanLoiAuth("Email không được để trống")},
		{ten: "429-luot-11", than: thanRegister(email, pw, "x"), truoc: daCo(13, 10), status: 429, thanRa: thanLoiAuth(msgRLNest)},
		{ten: "than-ngoac", than: "{", truocGuard: true, status: 400,
			thanRa: httpxtest.Loi(400, "Expected property name or '}' in JSON at position 1 (line 1 column 2)")},
		{ten: "khong-xff", than: "{}", khongXFF: true, status: 400, thanRa: thanLoiAuth("Email không được để trống")},
	} {
		t.Run(c.ten, func(t *testing.T) {
			n := i + 1
			if c.truoc != nil {
				m.lenhAuth(t, c.truoc...)
			}
			m.vet.Xoa()
			m.sql.Xoa()
			m.dongHo.dat(msAuthCong(0))
			corr := "auth-it-register-" + c.ten
			hdr := map[string]string{"X-Correlation-ID": corr, "X-Forwarded-For": ip(n)}
			subject := ip(n)
			if c.khongXFF {
				delete(hdr, "X-Forwarded-For")
				subject = "192.0.2.1"
			}
			if c.ct != "" {
				hdr["Content-Type"] = c.ct
			}
			rec := m.goiRegister(t, ctx, c.than, hdr)
			if rec.Code != c.status || !httpxtest.Khop(rec.Body.String(), c.thanRa) {
				t.Errorf("= %d %s\nmuốn %d %s", rec.Code, rec.Body, c.status, c.thanRa)
			}
			if sc := rec.Header().Values("Set-Cookie"); len(sc) != 0 {
				t.Errorf("Set-Cookie = %q, muốn không có", sc)
			}
			kiemHeaderTB(t, rec.Header(), "", 0, "")
			muonCorr, muonVet, muonDoc := corr, vetRL(khoaRLRegister(subject), msAuth), 1
			if c.truocGuard {
				muonCorr, muonVet, muonDoc = "", nil, 0
			}
			if got := rec.Header().Get("X-Correlation-ID"); got != muonCorr {
				t.Errorf("X-Correlation-ID = %q, muốn %q", got, muonCorr)
			}
			soVetAuth(t, m.vetAuth(), muonVet)
			if got := m.dongHo.soLan(); got != muonDoc {
				t.Errorf("số lần đọc đồng hồ = %d, muốn %d", got, muonDoc)
			}
			if got := m.sql.Lay(); len(got) != 0 {
				t.Errorf("câu SQL = %q, muốn không câu nào", got)
			}
			if ds := m.dongAudit(t, corr); len(ds) != 0 {
				t.Errorf("audit = %q, muốn không có", ds)
			}
			if got := m.soUserAuth(t); got != 3 {
				t.Errorf("iam.users có %d dòng, muốn 3", got)
			}
			if c.truoc != nil {
				muon := int64(len(c.truoc)-2)/2 + 1
				if got, err := m.rdb.ZCard(ctx, khoaRLRegister(ip(n))).Result(); err != nil || got != muon {
					t.Errorf("ZCARD %s = (%d, %v), muốn %d (lượt này vẫn ZADD)", khoaRLRegister(ip(n)), got, err, muon)
				}
			}
		})
	}
}

// Cột iam.users và audit đã mask của register 201 trên router thật (spec SP2
// §12.3 "email và name ghi DB bằng ChuoiUTF8", §12.1 M6, §4.5; NB-041; hợp
// đồng 2b §4 dòng 1, 3): name có surrogate lẻ ⇒ DB nhận U+FFFD (EF BF BD) như
// pg của Nest; name "   " hợp lệ, không trim; email có user trong nháy kép
// chứa @ ⇒ mask "\"a***@b\""; email unicode ⇒ 2 đơn vị UTF-16 đầu; email có
// cặp surrogate ở domain ⇒ 4 byte UTF-8; email của user mẫu viết HOA ⇒ 201,
// dòng mới (so phân biệt hoa thường, NB-041); không XFF ⇒ ip_address là
// RemoteAddr (ID-005: Go 192.0.2.1 của httptest, Nest ::ffff:127.0.0.1).
func TestAuthRegister_RouterThat_DuLieuDBVaMask(t *testing.T) {
	m := moAuth(t, "test")
	ctx := context.Background()
	pw := matKhauRegister()
	tron := fmt.Sprintf("%cud800", '\\')
	emoji := string(rune(0x1f600))
	hoa := strings.ToUpper(emailAuth(uidAuthUser))
	for i, c := range []struct {
		ten, emailJSON, tenJSON string // giá trị JSON (đã có nháy) trong thân
		email, tenDB, mask      string
		khongXFF                bool
	}{
		{"ten-surrogate", `"ten-surrogate@auth.test"`, `"a` + tron + `b"`, "ten-surrogate@auth.test", "a\xef\xbf\xbdb",
			`"te***@auth.test"`, false},
		{"ten-khoang-trang", `"ten-trang@auth.test"`, `"   "`, "ten-trang@auth.test", "   ", `"te***@auth.test"`, false},
		{"email-quoted", `"\"a@b\"@auth.test"`, `"Nháy"`, `"a@b"@auth.test`, "Nháy", `"\"a***@b\""`, false},
		{"email-unicode", `"nguyễn@auth.test"`, `"Nguyễn"`, "nguyễn@auth.test", "Nguyễn", `"ng***@auth.test"`, false},
		{"email-emoji-domain", `"a@` + emoji + `.com"`, `"Emoji"`, "a@" + emoji + ".com", "Emoji", `"a***@` + emoji + `.com"`,
			false},
		{"email-hoa-seed", `"` + hoa + `"`, `"Hoa"`, hoa, "Hoa", `"01***@AUTH.TEST"`, false},
		{"khong-xff", `"khong-xff@auth.test"`, `"Không XFF"`, "khong-xff@auth.test", "Không XFF", `"kh***@auth.test"`, true},
	} {
		t.Run(c.ten, func(t *testing.T) {
			m.dongHo.dat(msAuthCong(0))
			corr := "auth-it-register-db-" + c.ten
			ip := fmt.Sprintf("10.121.230.%d", i+1)
			hdr := map[string]string{"X-Forwarded-For": ip, "X-Correlation-ID": corr, "User-Agent": "ua"}
			if c.khongXFF {
				delete(hdr, "X-Forwarded-For")
				ip = "192.0.2.1"
			}
			rec := m.goiRegister(t, ctx, `{"email":`+c.emailJSON+`,"password":"`+pw+`","name":`+c.tenJSON+`}`, hdr)
			if rec.Code != http.StatusCreated {
				t.Fatalf("= %d %s, muốn 201", rec.Code, rec.Body)
			}
			u, co := m.userTheoEmailAuth(t, c.email)
			if !co || u.ten == nil || *u.ten != c.tenDB {
				ten := "<NULL>"
				if u.ten != nil {
					ten = *u.ten
				}
				t.Fatalf("dòng iam.users theo email %q: có %v, name %q; muốn name %q", c.email, co, ten, c.tenDB)
			}
			kiemMatKhauRegister(t, u.matKhau, pw)
			if got, muon := m.dongAudit(t, corr), []string{"user.registered|" + u.id + "|" + u.id + `|{"email": ` + c.mask +
				"}|" + ip + "|ua|" + gioAudit(msAuthCong(0))}; !slices.Equal(got, muon) {
				t.Errorf("audit = %q\nmuốn %q", got, muon)
			}
		})
	}
	if n := m.soUserAuth(t); n != 3+7 {
		t.Errorf("iam.users có %d dòng, muốn 10 (3 mẫu + 7 mới; email HOA là dòng riêng)", n)
	}
}
