// cmd/api/auth_anonymize_integration_test.go
//
// Integration test của POST /api/v1/auth/:userId/anonymize (lát 2c; spec SP2
// §13.2, §13.4.6; hợp đồng soạn plan 2c §2 Task 7, §4 dòng 4) trên router THẬT
// (buildRouter: middleware.Base, jsbody, DecodeSegments, RoutePath, guard,
// iam/auth) với rbac THẬT (routerDeps.Quyen = nil ⇒ buildMux dùng rbac.Module
// trên Redis DB 15 và database test nạp rbac.sql), Postgres thật (database
// test, vết câu SQL qua vetSQLAuth) và Redis thật logical DB 15
// (testredis.DB15; vết bằng testredis.GhiVet). Harness moAuthVoi của
// auth_integration_test.go: đồng hồ dongHoAuth đếm lần đọc, logAuth, secret CI
// công khai. Nạn nhân chèn bằng chenNanNhanAnon (kiểm tên database thử trước
// khi ghi). Skip khi -short.
//
// Khoá: vết lệnh Redis theo khối §13.2 (Policies so với oracle
// internal/iam/rbac/testdata/coquyen-nest.jsonl của Task 2(d), MULTI/EXEC của
// Go bọc DEL…EXPIRE — ID-029), câu SQL (BEGIN … COMMIT/ROLLBACK), số lần và
// chỗ đọc đồng hồ (6 lần ở 201: Verifier, RateLimit, Verifier, updated_at,
// anonymizedAt, created_at), cột iam.users và audit theo (action, entity_id),
// mọi nhánh lỗi của bảng §13.2 (thân, userId, Prisma, độ sâu, ID-036, 23505,
// NUL, surrogate, String(reason), deleted = 1, 403 Policies/CSRF, 429, 401),
// thân vắng thật qua socket thô, A37 trước guard, ID-025, ID-028, GET/HEAD.
// Không request nào tới Nest; ca treo NB-058 không có ở đây. XFF 10.121.240.n
// … 10.121.249.n (hợp đồng 2c §0).
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/iam/rbac"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
)

const (
	// uuidDichAnon: uuid đích không tồn tại của lát 2c (hợp đồng 2c §0 "Tài
	// khoản", UUID_DICH_ANON).
	uuidDichAnon = "5b2c0000-0000-7000-8000-00000000dead"
	// fileCoQuyenNest: oracle vết CoQuyen của Task 2(d) (p-auth-offline.mjs
	// --vet-policies, app Nest offline thật trên Redis DB 15).
	fileCoQuyenNest = "../../internal/iam/rbac/testdata/coquyen-nest.jsonl"
	dauCoQuyenNest  = `{"_dau":{"node":"v24.15.0","script":"scripts/probe/p-auth-offline.mjs","ghiChu":"Sinh từ Node — KHÔNG sửa tay"}}`
	// sid của phiên ADMIN, USER, SELLER gửi request.
	sidAnonAdmin  = "0199f9c0-0000-4000-8000-0000000e7a01"
	sidAnonUser   = "0199f9c0-0000-4000-8000-0000000e7a02"
	sidAnonSeller = "0199f9c0-0000-4000-8000-0000000e7a03"
	msgOKNest     = "Thao tác thành công"
	msgCSRFAnon   = "CSRF token invalid or missing"
	// cauChenNanNhanAnon: một nạn nhân USER (name, phone, avatar khác NULL;
	// password giữ chỗ; created_at = updated_at = mốc cố định trong quá khứ).
	cauChenNanNhanAnon = `INSERT INTO iam.users (id, email, password, name, phone, avatar, role, status, deleted, ` +
		`created_at, updated_at) VALUES ($1::text::uuid, $2, 'giu-cho', 'sp2 nạn nhân thử', '0900000000', ` +
		`'https://anh.test/thu.png', 'USER', 1, $3, '2026-10-05 00:00:00', '2026-10-05 00:00:00')`
)

func pathAnon(id string) string { return "/api/v1/auth/" + id + "/anonymize" }

// nanNhanAnon: nạn nhân thứ n của file này (họ uuid …0000000e7NNN, chỉ trong
// database test).
func nanNhanAnon(n int) (id, email string) {
	return fmt.Sprintf("5b2c0000-0000-7000-8000-0000000e7%03x", n), fmt.Sprintf("nan-nhan-e7-%d@auth.test", n)
}

// emailAnonMuon: email ẩn danh tính độc lập (user-anonymization.service.ts:33).
func emailAnonMuon(email string) string {
	h := sha256.Sum256([]byte(email))
	return "deleted-" + hex.EncodeToString(h[:])[:16] + "@anonymized.local"
}

// moAnon: moAuthVoi với routerDeps.Quyen = nil (rbac.Module thật của buildMux)
// cộng ba phiên Nest (ADMIN, USER, SELLER của user mẫu).
func moAnon(t *testing.T) *moiTruongAuth {
	t.Helper()
	m := moAuthVoi(t, "test", func(d *routerDeps) { d.Quyen = nil })
	m.phienNest(t, uidAuthAdmin, "ADMIN", sidAnonAdmin, "r-admin", msAuth-100000)
	m.phienNest(t, uidAuthUser, "USER", sidAnonUser, "r-user", msAuth-100000)
	m.phienNest(t, uidAuthSeller, "SELLER", sidAnonSeller, "r-seller", msAuth-100000)
	return m
}

// lamAmPermsAdmin dựng perms:ADMIN bằng rbac.Module (như request ADMIN đầu
// tiên), trước vet.Xoa.
func (m *moiTruongAuth) lamAmPermsAdmin(t *testing.T) {
	t.Helper()
	q := rbac.New(rbac.Deps{Pool: m.pool, Redis: m.rdb})
	if co, err := q.CoQuyen(context.Background(), "ADMIN", authz.UserAnonymize); err != nil || !co {
		t.Fatalf("dựng perms:ADMIN: (%v, %v)", co, err)
	}
}

// chenNanNhanAnon chèn nạn nhân USER — CHỈ khi current_database() của pool
// router là database test schema_selftest_<12 hex>.
func (m *moiTruongAuth) chenNanNhanAnon(t *testing.T, id, email string, deleted int) {
	t.Helper()
	ctx := context.Background()
	var ten string
	if err := m.pool.QueryRow(ctx, `SELECT current_database()`).Scan(&ten); err != nil {
		t.Fatal(err)
	}
	if !mauTenDBThuAuth.MatchString(ten) {
		t.Fatalf("database %q không phải database test — không chèn nạn nhân", ten)
	}
	if _, err := m.pool.Exec(ctx, cauChenNanNhanAnon, id, email, deleted); err != nil {
		t.Fatalf("chèn nạn nhân %s: %v", id, err)
	}
}

// dongNanNhanAnon: "email|password|name|phone|avatar|role|status|deleted|
// created_at|updated_at" của dòng nạn nhân (NULL ⇒ <NULL>; mốc như PG lưu).
func (m *moiTruongAuth) dongNanNhanAnon(t *testing.T, id string) string {
	t.Helper()
	var s string
	if err := m.pool.QueryRow(context.Background(), `SELECT concat_ws('|', email, password, coalesce(name, '<NULL>'), `+
		`coalesce(phone, '<NULL>'), coalesce(avatar, '<NULL>'), role::text, status, deleted, `+
		`to_char(created_at, 'YYYY-MM-DD HH24:MI:SS.MS'), to_char(updated_at, 'YYYY-MM-DD HH24:MI:SS.MS')) `+
		`FROM iam.users WHERE id = $1::text::uuid`, id).Scan(&s); err != nil {
		t.Fatalf("đọc nạn nhân %s: %v", id, err)
	}
	return s
}

func dongGocAnon(email string, deleted int) string {
	return fmt.Sprintf("%s|giu-cho|sp2 nạn nhân thử|0900000000|https://anh.test/thu.png|USER|1|%d|2026-10-05 00:00:00.000|"+
		"2026-10-05 00:00:00.000", email, deleted)
}

// dongSauAnon: dòng nạn nhân sau UPDATE — tám cột của user.update đổi,
// updated_at = luc1 cắt ms (UTC), role và created_at giữ nguyên.
func dongSauAnon(email string, luc1 time.Time) string {
	return emailAnonMuon(email) + "|__anonymized__|Deleted User|<NULL>|<NULL>|USER|0|1|2026-10-05 00:00:00.000|" +
		luc1.UTC().Format("2006-01-02 15:04:05.000")
}

// auditAnon: "user_id|action|entity_type|entity_id|old_value|new_value|ip|ua|
// correlation_id|created_at" của mọi dòng audit có action user.anonymized và
// entity_id = idTho (audit anonymize không có correlation_id; spec SP2 §13.4).
func (m *moiTruongAuth) auditAnon(t *testing.T, idTho string) []string {
	t.Helper()
	rows, err := m.pool.Query(context.Background(), `SELECT concat_ws('|', coalesce(user_id::text, '<NULL>'), action, `+
		`entity_type, entity_id, coalesce(old_value::text, '<NULL>'), coalesce(new_value::text, '<NULL>'), `+
		`coalesce(ip_address, '<NULL>'), coalesce(user_agent, '<NULL>'), coalesce(correlation_id, '<NULL>'), `+
		`to_char(created_at, 'YYYY-MM-DD HH24:MI:SS.MS')) FROM platform.audit_logs `+
		`WHERE action = 'user.anonymized' AND entity_id = $1 ORDER BY id`, idTho)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ra []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		ra = append(ra, s)
	}
	return ra
}

// auditMuonAnon: dòng audit mà Go phải ghi: user_id = uuid chuẩn, entity_id =
// id thô, new_value = jsonb của nv, ip/ua/correlation_id NULL, created_at =
// luc3 cắt ms.
func (m *moiTruongAuth) auditMuonAnon(t *testing.T, id, idTho, nv string, luc3 time.Time) string {
	t.Helper()
	var j string
	if err := m.pool.QueryRow(context.Background(), `SELECT $1::text::jsonb::text`, nv).Scan(&j); err != nil {
		t.Fatal(err)
	}
	return strings.Join([]string{id, "user.anonymized", "User", idTho, "<NULL>", j, "<NULL>", "<NULL>", "<NULL>",
		luc3.UTC().Format("2006-01-02 15:04:05.000")}, "|")
}

func isoAnon(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

// vetPermsNest: vết lệnh trên perms:<role> của ca oracle, đổi sang vết thô của
// Go: DEL … EXPIRE của Nest nằm giữa MULTI và EXEC (ID-029).
func vetPermsNest(t *testing.T, ca string) []string {
	t.Helper()
	raw, err := os.ReadFile(fileCoQuyenNest)
	if err != nil {
		t.Fatal(err)
	}
	dong := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	if dong[0] != dauCoQuyenNest {
		t.Fatalf("%s: dòng đầu %s, muốn %s", fileCoQuyenNest, dong[0], dauCoQuyenNest)
	}
	for _, d := range dong[1:] {
		var x struct {
			Ca  string     `json:"ca"`
			Vet [][]string `json:"vet"`
		}
		if err := json.Unmarshal([]byte(d), &x); err != nil {
			t.Fatal(err)
		}
		if x.Ca != ca {
			continue
		}
		var ra []string
		for _, l := range x.Vet {
			if l[0] == "DEL" {
				ra = append(ra, "MULTI")
			}
			ra = append(ra, strings.Join(l, " "))
			if l[0] == "EXPIRE" {
				ra = append(ra, "EXEC")
			}
		}
		return ra
	}
	t.Fatalf("%s: không có ca %q", fileCoQuyenNest, ca)
	return nil
}

// vetGuardAnon: GET×2 (JwtAuthGuard toàn cục), pipeline RateLimit theo uid và
// path THÔ, GET×2 (JwtAuthGuard cục bộ) — phần chung mọi request tới Policies.
func vetGuardAnon(uid, sid, path string, msRL int64) []string {
	luot := []string{"GET session:" + sid, "GET blocklist:sid:" + sid}
	return ghep(luot, vetRL("rate_limit:"+uid+":"+path, msRL), luot)
}

// vetHuyPhienAnon: khối Redis của 201 (spec SP2 §13.2 bước 8).
func vetHuyPhienAnon(idTho string, sids ...string) []string {
	ra := []string{"ZRANGE user_sessions:" + idTho + " 0 -1"}
	for _, s := range sids {
		ra = append(ra, "DEL session:"+s+" refresh_token:"+s, "SETEX blocklist:sid:"+s+" 900 anonymized")
	}
	return append(ra, "DEL user_sessions:"+idTho)
}

// mocAnon: sáu mốc, mỗi mốc một giây khác (phần dưới ms khác 0 để thấy phép
// cắt ms) — lần đọc nào rơi vào cột nào lộ ra ở cột đó.
func mocAnon() []time.Time {
	ra := make([]time.Time, 6)
	for i := range ra {
		ra[i] = msAuthCong(i).Add(999_999 * time.Nanosecond)
	}
	return ra
}

// tokenAnon: access token của uid/role/sid hết hạn ĐÚNG ở giây của mốc thứ tư
// (exp = giây nguyên của msAuthCong(3)): lượt JWT hai phải dùng lần đọc thứ ba.
func tokenAnon(t *testing.T, uid, role, sid string) string {
	t.Helper()
	exp := msAuthCong(3).Unix()
	return accessAuth(t, uid, role, sid, time.Unix(exp-900, 0), 900*time.Second)
}

// hdrAnon: Bearer + cặp CSRF khớp + XFF + correlation id (csrf = false ⇒ không
// cặp CSRF).
func hdrAnon(tok, xff, corr string, csrf bool) map[string]string {
	h := map[string]string{"Authorization": "Bearer " + tok, "X-Forwarded-For": xff, "X-Correlation-ID": corr}
	if csrf {
		h["Cookie"], h["X-XSRF-TOKEN"] = "XSRF-TOKEN="+hexAuth, hexAuth
	}
	return h
}

// goiAnon gửi POST path với thân than (nil ⇒ không thân thật), Content-Type
// application/json (hdr đè được; "" ⇒ bỏ header) và hdr.
func (m *moiTruongAuth) goiAnon(t *testing.T, ctx context.Context, path string, than []byte, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var req *http.Request
	if than == nil {
		req = httptest.NewRequestWithContext(ctx, http.MethodPost, path, nil)
	} else {
		req = httptest.NewRequestWithContext(ctx, http.MethodPost, path, bytes.NewReader(than))
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		if v == "" {
			req.Header.Del(k)
			continue
		}
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	m.h.ServeHTTP(rec, req)
	return rec
}

// kiemHeaderAnon: X-Correlation-ID echo đúng corr (corr "" ⇒ không xét), không
// Set-Cookie, không X-RateLimit-*/Retry-After (RateLimit mặc định không ghi
// header; spec SP2 §13.2 bước 9, §13.8 mục 24).
func kiemHeaderAnon(t *testing.T, h http.Header, corr string) {
	t.Helper()
	if corr != "" && h.Get("X-Correlation-ID") != corr {
		t.Errorf("X-Correlation-ID = %q, muốn %q", h.Get("X-Correlation-ID"), corr)
	}
	if sc := h.Values("Set-Cookie"); len(sc) != 0 {
		t.Errorf("Set-Cookie %q, muốn không có", sc)
	}
	kiemHeaderTB(t, h, "", 0, "")
}

// thanCorpusAnon: thân của ca corpus Task 2(b) có id bắt đầu bằng tienTo
// (internal/iam/auth/testdata/ly-do-node.jsonl).
func thanCorpusAnon(t *testing.T, tienTo string) []byte {
	t.Helper()
	raw, err := os.ReadFile("../../internal/iam/auth/testdata/ly-do-node.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	var gap [][]byte
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 1<<20), 16<<20)
	for sc.Scan() {
		var d struct {
			ID      string `json:"id"`
			ThanB64 string `json:"thanB64"`
		}
		if err := json.Unmarshal(sc.Bytes(), &d); err != nil {
			t.Fatal(err)
		}
		if d.ID != "" && strings.HasPrefix(d.ID, tienTo) {
			b, err := base64.StdEncoding.DecodeString(d.ThanB64)
			if err != nil {
				t.Fatal(err)
			}
			gap = append(gap, b)
		}
	}
	if len(gap) != 1 {
		t.Fatalf("corpus: %d ca có id bắt đầu %q, muốn 1", len(gap), tienTo)
	}
	return gap[0]
}

func thanLoiAnon(msg string) string { return thanLoiAuth(msg) }

func thanOKAnon(idTho string) string {
	return `{"success":true,"data":{"message":"User ` + idTho + ` anonymized"},"msg":"` + msgOKNest + `"}`
}

// 201 trên router thật (spec SP2 §13.2 khối vết "ANONYMIZE (2c, 201)", "Mốc
// đồng hồ"; Review Focus dòng 5): vết Redis đầy đủ — GET×2, RateLimit mặc định
// theo adminId và path THÔ, GET×2, Policies (perms:ADMIN lạnh ⇒ dựng lại như
// oracle admin-lanh, MULTI của Go; ấm ⇒ một SISMEMBER), khối huỷ phiên —, câu
// SQL BEGIN, SELECT, UPDATE, INSERT, COMMIT (cộng KhoaQuyenCuaRole khi lạnh) và
// SÁU lần đọc đồng hồ đúng thứ tự: Verifier, RateLimit (điểm ZADD), Verifier
// (token hết hạn ở lần thứ tư), updated_at (luc1), anonymizedAt (luc2),
// created_at (luc3), mỗi lần một giây khác nên lộ ra ở đúng cột. Ba ca: hai
// phiên + perms lạnh; không phiên (e01: zset vắng vẫn DEL); sid mồ côi (e04:
// vẫn DEL + SETEX). Không Set-Cookie, không X-RateLimit-*; log auth.an_danh
// với correlation của request.
func TestAuthAnonymize_RouterThat_VetVaDongHo(t *testing.T) {
	m := moAnon(t)
	ctx := context.Background()
	tok := tokenAnon(t, uidAuthAdmin, "ADMIN", sidAnonAdmin)
	for i, ca := range []struct {
		ten    string
		lanh   bool
		sids   []string // phiên của nạn nhân (điểm tăng dần)
		moCoi  []string // sid trong zset mà session:<sid> vắng
		soHuy  string
		sqlTru []string
	}{
		{ten: "hai-phien-perms-lanh", lanh: true, sids: []string{"0199f9c0-0000-4000-8000-0000000e7b11",
			"0199f9c0-0000-4000-8000-0000000e7b12"}, soHuy: "2"},
		{ten: "khong-phien-perms-am", soHuy: "0"},
		{ten: "sid-mo-coi", moCoi: []string{"0199f9c0-0000-4000-8000-0000000e7b31"}, soHuy: "1"},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			id, email := nanNhanAnon(i + 1)
			path := pathAnon(id)
			m.chenNanNhanAnon(t, id, email, 0)
			for j, s := range ca.sids {
				m.phienNest(t, id, "USER", s, "r-nan-nhan", msAuth-int64(50000-j*1000))
			}
			for _, s := range ca.moCoi {
				m.lenhAuth(t, "ZADD", "user_sessions:"+id, msAuth-40000, s)
			}
			if ca.lanh {
				m.lenhAuth(t, "DEL", "perms:ADMIN")
			} else {
				m.lamAmPermsAdmin(t)
			}
			m.vet.Xoa()
			m.sql.Xoa()
			moc := mocAnon()
			m.dongHo.dat(moc...)
			corr := "auth-it-anonymize-" + ca.ten
			rec := m.goiAnon(t, ctx, path, []byte(`{"reason":"vet va dong ho"}`), hdrAnon(tok, fmt.Sprintf("10.121.240.%d", i+1), corr, true))
			if rec.Code != http.StatusCreated || !httpxtest.Khop(rec.Body.String(), thanOKAnon(id)) {
				t.Fatalf("= %d %s, muốn 201 %s", rec.Code, rec.Body, thanOKAnon(id))
			}
			kiemHeaderAnon(t, rec.Header(), corr)
			perms := vetPermsNest(t, "admin-am")
			muonSQL := []string{"begin", "UserChoAnDanh", "AnDanhUser", "GhiAuditAnDanh", "commit"}
			if ca.lanh {
				perms = vetPermsNest(t, "admin-lanh")
				muonSQL = ghep([]string{"KhoaQuyenCuaRole", "KhoaQuyenCuaRole", "KhoaQuyenCuaRole"}, muonSQL)
			}
			soVetAuth(t, m.vetAuth(), ghep(vetGuardAnon(uidAuthAdmin, sidAnonAdmin, path, moc[1].UnixMilli()), perms,
				vetHuyPhienAnon(id, append(slices.Clone(ca.sids), ca.moCoi...)...)))
			if got := m.sql.Lay(); !slices.Equal(got, muonSQL) {
				t.Errorf("câu SQL = %q, muốn %q", got, muonSQL)
			}
			if n := m.dongHo.soLan(); n != 6 {
				t.Errorf("số lần đọc đồng hồ = %d, muốn 6", n)
			}
			if got, muon := m.dongNanNhanAnon(t, id), dongSauAnon(email, moc[3]); got != muon {
				t.Errorf("dòng nạn nhân\n  %s\nmuốn\n  %s", got, muon)
			}
			nv := `{"reason":"vet va dong ho","anonymizedAt":"` + isoAnon(moc[4]) + `"}`
			if got, muon := m.auditAnon(t, id), []string{m.auditMuonAnon(t, id, id, nv, moc[5])}; !slices.Equal(got, muon) {
				t.Errorf("audit\n  %q\nmuốn\n  %q", got, muon)
			}
			for _, s := range append(slices.Clone(ca.sids), ca.moCoi...) {
				for _, k := range []string{"session:" + s, "refresh_token:" + s} {
					if _, co := m.gia(t, k); co {
						t.Errorf("%s còn sau anonymize", k)
					}
				}
				if v, _ := m.gia(t, "blocklist:sid:"+s); v != "anonymized" {
					t.Errorf("blocklist:sid:%s = %q, muốn anonymized", s, v)
				}
				if n := m.ttl(t, "blocklist:sid:"+s); n < 895 || n > 900 {
					t.Errorf("TTL blocklist:sid:%s = %d, muốn 900", s, n)
				}
			}
			if n, err := m.rdb.Exists(ctx, "user_sessions:"+id).Result(); err != nil || n != 0 {
				t.Errorf("user_sessions:%s còn (%d, %v)", id, n, err)
			}
			logs := m.log.theoMsg("auth.an_danh")
			if len(logs) != 1 || logs[0].corr != corr ||
				fmt.Sprint(logs[0].attr) != fmt.Sprint(map[string]string{"userId": id, "soPhienHuy": ca.soHuy}) {
				t.Errorf("log auth.an_danh = %+v, muốn một dòng {userId, soPhienHuy %s} với correlation của request", logs, ca.soHuy)
			}
			m.log.mu.Lock()
			m.log.dong = nil
			m.log.mu.Unlock()
		})
	}
}

// caAnon là một nhánh của TestAuthAnonymize_RouterThat_NhanhLoi.
type caAnon struct {
	ten     string
	id      func(id string) string // idTho (đã decode) từ uuid nạn nhân (nil ⇒ chính nó)
	duong   func(id string) string // path THÔ gửi đi từ uuid nạn nhân (nil ⇒ pathAnon(idTho))
	chen    int                    // -1 ⇒ không chèn nạn nhân; 0, 1 ⇒ deleted
	truoc   func(t *testing.T, m *moiTruongAuth, id, email string)
	than    []byte
	ct      string // Content-Type ("" ⇒ application/json; "-" ⇒ không có)
	tok     string // "user", "seller", "khong", "rac" (mặc định ADMIN)
	csrf    string // "thieu", "lech" (mặc định cặp khớp)
	status  int
	msg     string // envelope lỗi; rỗng ⇒ 201
	vet     string // "perms", "perms-lanh", "perms-user", "perms-seller", "rl", "rong", "201"
	sql     []string
	dongHo  int
	scrub   bool
	audit   int
	nv      string // reason trong new_value (ca có audit); "-" ⇒ không key reason
	do84    bool   // thân 403 USER dài 84 byte (d01, đo ở thân lỗi cũ: so sau httpxtest.Cu)
	soLuong int
}

// Nhánh lỗi và nhánh biên trên router thật (spec SP2 §13.2 bảng lỗi, khối vết,
// "Mốc đồng hồ"; Review Focus dòng 4, 5): với mỗi nhánh kiểm status và
// envelope đúng byte, header, vết Redis, câu SQL, số lần đọc đồng hồ, dòng nạn
// nhân (không đổi hay đã scrub) và số dòng audit theo (action, entity_id):
//   - thân (dòng 4): không thân thật, text/plain, không Content-Type,
//     urlencoded ⇒ 500 SAU mọi guard (đã ZADD, đã SISMEMBER), không SQL; thân
//     Undefined thắng 404; utf-16 ⇒ 500 trước guard (ID-026); JSON hỏng ⇒ 400
//     trước guard; Content-Length: 0, mảng, {"__proto__":{"reason":…}} ⇒ 201,
//     new_value không có reason;
//   - thân Undefined khi perms:ADMIN lạnh: 500 SAU khi đã dựng lại perms
//     (spec SP2 §13.8 mục 1);
//   - SELECT trước reason: 404, deleted = 1 (201, chỉ SELECT, không Redis),
//     22P02 thắng reason làm Prisma ném;
//   - path: param decode đúng một lần (…dea%2564 ⇒ "…dea%64" ⇒ 22P02; …dea%64 ⇒
//     404 "…dead"), {…} gửi dạng %7B…%7D (201; key rate_limit theo path THÔ,
//     key Redis và entity_id theo id đã decode), "/" cuối (201; key rate_limit
//     giữ "/");
//   - transaction (dòng 5): 23505 ở UPDATE (NB-057), NUL (22P05) và surrogate
//     lẻ (22P02) ở INSERT ⇒ ROLLBACK, không scrub, không Redis; bộ tuần tự ném,
//     độ sâu T_a, ID-036 ⇒ 500 trước UPDATE; T_a − 1 ⇒ 201; String(reason) ném
//     ⇒ 500 SAU commit và khối Redis;
//   - guard: 403 USER (thân 84 byte), SELLER — vết dựng lại perms như oracle
//     user-am, seller-am (NB-049, MULTI của Go); 403 CSRF thiếu/lệch (không
//     chạm perms); 429 (ZADD vẫn ghi); 401 không token, Bearer rác (không lệnh).
func TestAuthAnonymize_RouterThat_NhanhLoi(t *testing.T) {
	m := moAnon(t)
	ctx := context.Background()
	m.lamAmPermsAdmin(t)
	tokA := tokenAnon(t, uidAuthAdmin, "ADMIN", sidAnonAdmin)
	tokU := tokenAnon(t, uidAuthUser, "USER", sidAnonUser)
	tokS := tokenAnon(t, uidAuthSeller, "SELLER", sidAnonSeller)
	sau := func(d int) []byte {
		return []byte(`{"reason":` + strings.Repeat("[", d) + strings.Repeat("]", d) + `}`)
	}
	nemLa := []byte(`{"reason":{"$type":""}}`)
	thanHong := []byte(`{"reason":`)
	_, loiHong := jsbody.Parse(thanHong)
	var lcp *jsbody.LoiCuPhap
	if !errors.As(loiHong, &lcp) {
		t.Fatalf("jsbody.Parse(thân hỏng) = %v, muốn *jsbody.LoiCuPhap", loiHong)
	}
	hoaID := func(id string) string { return strings.ToUpper(id) }
	sqlSelect := []string{"begin", "UserChoAnDanh", "rollback"}
	for i, ca := range []caAnon{
		// SELECT trước reason
		{ten: "404-khong-ton-tai", id: func(string) string { return uuidDichAnon }, chen: -1, than: []byte(`{"reason":"x"}`),
			status: 404, msg: "User " + uuidDichAnon + " not found", vet: "perms", sql: sqlSelect, dongHo: 3},
		{ten: "404-thang-reason-nem", id: func(string) string { return uuidDichAnon }, chen: -1, than: nemLa,
			status: 404, msg: "User " + uuidDichAnon + " not found", vet: "perms", sql: sqlSelect, dongHo: 3},
		{ten: "500-select-22P02", id: func(string) string { return "khong-phai-uuid" }, chen: -1, than: []byte(`{}`),
			status: 500, msg: "Internal server error", vet: "perms", sql: []string{"begin", "UserChoAnDanh/22P02", "rollback"},
			dongHo: 3},
		{ten: "500-select-22P02-thang-reason-nem", id: func(string) string { return "khong-phai-uuid" }, chen: -1, than: nemLa,
			status: 500, msg: "Internal server error", vet: "perms", sql: []string{"begin", "UserChoAnDanh/22P02", "rollback"},
			dongHo: 3},
		{ten: "201-da-xoa", chen: 1, than: []byte(`{"reason":"x"}`), status: 201, vet: "perms", sql: sqlSelect, dongHo: 3},
		{ten: "201-da-xoa-thang-reason-nem", chen: 1, than: nemLa, status: 201, vet: "perms", sql: sqlSelect, dongHo: 3},
		// path thô, decode một lần
		{ten: "404-decode-64", id: func(string) string { return uuidDichAnon }, duong: func(string) string {
			return pathAnon(strings.TrimSuffix(uuidDichAnon, "d") + "%64")
		}, chen: -1, than: []byte(`{}`), status: 404, msg: "User " + uuidDichAnon + " not found", vet: "perms", sql: sqlSelect,
			dongHo: 3},
		{ten: "500-decode-mot-lan-2564", id: func(string) string { return strings.TrimSuffix(uuidDichAnon, "d") + "%64" },
			duong: func(string) string { return pathAnon(strings.TrimSuffix(uuidDichAnon, "d") + "%2564") }, chen: -1,
			than: []byte(`{}`), status: 500, msg: "Internal server error", vet: "perms",
			sql: []string{"begin", "UserChoAnDanh/22P02", "rollback"}, dongHo: 3},
		{ten: "201-userid-ngoac-path-tho", id: func(id string) string { return "{" + id + "}" },
			duong: func(id string) string { return pathAnon("%7B" + id + "%7D") }, than: []byte(`{"reason":"ngoac"}`),
			status: 201, vet: "201", dongHo: 6, scrub: true, audit: 1, nv: `"ngoac"`},
		{ten: "201-gach-cheo-cuoi", duong: func(id string) string { return pathAnon(id) + "/" },
			than: []byte(`{"reason":"gach cheo"}`), status: 201, vet: "201", dongHo: 6, scrub: true, audit: 1,
			nv: `"gach cheo"`},
		// transaction
		{ten: "500-update-23505", truoc: func(t *testing.T, m *moiTruongAuth, _, email string) {
			id2, _ := nanNhanAnon(0xfff)
			m.chenNanNhanAnon(t, id2, emailAnonMuon(email), 0)
		}, than: []byte(`{"reason":"trung email"}`), status: 500, msg: "Internal server error", vet: "perms",
			sql: []string{"begin", "UserChoAnDanh", "AnDanhUser/23505", "rollback"}, dongHo: 4},
		{ten: "500-insert-nul-a18", than: thanCorpusAnon(t, "a18-"), status: 500, msg: "Internal server error", vet: "perms",
			sql: []string{"begin", "UserChoAnDanh", "AnDanhUser", "GhiAuditAnDanh/22P05", "rollback"}, dongHo: 6},
		{ten: "500-insert-surrogate-a19", than: thanCorpusAnon(t, "a19-"), status: 500, msg: "Internal server error",
			vet: "perms", sql: []string{"begin", "UserChoAnDanh", "AnDanhUser", "GhiAuditAnDanh/22P02", "rollback"}, dongHo: 6},
		{ten: "500-bo-tuan-tu-nem-y01", than: thanCorpusAnon(t, "y01-"), status: 500, msg: "Internal server error",
			vet: "perms", sql: sqlSelect, dongHo: 3},
		{ten: "500-bo-tuan-tu-nem-z15", than: thanCorpusAnon(t, "z15-"), status: 500, msg: "Internal server error",
			vet: "perms", sql: sqlSelect, dongHo: 3},
		{ten: "500-do-sau-Ta", than: sau(2272), status: 500, msg: "Internal server error", vet: "perms", sql: sqlSelect,
			dongHo: 3},
		{ten: "201-do-sau-Ta-1", than: sau(2271), status: 201, vet: "201", dongHo: 6, scrub: true, audit: 1,
			nv: strings.Repeat("[", 2271) + strings.Repeat("]", 2271)},
		{ten: "500-id036-y12", than: thanCorpusAnon(t, "y12-"), status: 500, msg: "Internal server error", vet: "perms",
			sql: sqlSelect, dongHo: 3},
		{ten: "500-id036-x10", than: thanCorpusAnon(t, "x10-"), status: 500, msg: "Internal server error", vet: "perms",
			sql: sqlSelect, dongHo: 3},
		{ten: "500-tostring-sau-khi-xong-i01", than: thanCorpusAnon(t, "i01-"), status: 500, msg: "Internal server error",
			vet: "201", dongHo: 6, scrub: true, audit: 1, nv: `{"toString":1}`},
		// thân (Review Focus dòng 4)
		{ten: "500-khong-than-perms-lanh", truoc: func(t *testing.T, m *moiTruongAuth, _, _ string) {
			m.lenhAuth(t, "DEL", "perms:ADMIN")
		}, than: nil, status: 500, msg: "Internal server error", vet: "perms-lanh",
			sql: []string{"KhoaQuyenCuaRole", "KhoaQuyenCuaRole", "KhoaQuyenCuaRole"}, dongHo: 3},
		{ten: "500-khong-than-that", than: nil, status: 500, msg: "Internal server error", vet: "perms", dongHo: 3},
		{ten: "500-khong-than-thang-404", id: func(string) string { return uuidDichAnon }, chen: -1, than: nil, status: 500,
			msg: "Internal server error", vet: "perms", dongHo: 3},
		{ten: "500-text-plain", than: []byte(`{"reason":"x"}`), ct: "text/plain", status: 500, msg: "Internal server error",
			vet: "perms", dongHo: 3},
		{ten: "500-khong-content-type", than: []byte(`{"reason":"x"}`), ct: "-", status: 500, msg: "Internal server error",
			vet: "perms", dongHo: 3},
		{ten: "500-urlencoded-ID023", than: []byte(`reason=x`), ct: "application/x-www-form-urlencoded", status: 500,
			msg: "Internal server error", vet: "perms", dongHo: 3},
		{ten: "500-utf16-truoc-guard-ID026", than: []byte(`{"reason":"x"}`), ct: "application/json; charset=utf-16", status: 500,
			msg: "Internal server error", vet: "rong", dongHo: 0, soLuong: -1},
		{ten: "400-json-hong-truoc-guard", than: thanHong, status: 400, msg: lcp.Msg, vet: "rong", dongHo: 0, soLuong: -1},
		{ten: "201-cl0", than: []byte{}, status: 201, vet: "201", dongHo: 6, scrub: true, audit: 1, nv: "-"},
		{ten: "201-than-mang-a09", than: []byte(`[]`), status: 201, vet: "201", dongHo: 6, scrub: true, audit: 1, nv: "-"},
		{ten: "201-proto-reason-vang-a22", than: thanCorpusAnon(t, "a22-"), status: 201, vet: "201", dongHo: 6, scrub: true,
			audit: 1, nv: "-"},
		{ten: "201-userid-hoa", id: hoaID, than: []byte(`{"reason":"hoa"}`), status: 201, vet: "201", dongHo: 6, scrub: true,
			audit: 1, nv: `"hoa"`},
		// guard
		{ten: "403-user", than: []byte(`{}`), tok: "user", status: 403, msg: authz.MsgThieuQuyen("USER", authz.UserAnonymize),
			vet: "perms-user", sql: []string{"KhoaQuyenCuaRole"}, dongHo: 3, do84: true},
		{ten: "403-user-khong-uuid", id: func(string) string { return "khong-phai-uuid" }, chen: -1, than: []byte(`{}`),
			tok: "user", status: 403, msg: authz.MsgThieuQuyen("USER", authz.UserAnonymize), vet: "perms-user",
			sql: []string{"KhoaQuyenCuaRole"}, dongHo: 3},
		{ten: "403-user-text-plain", than: []byte(`{}`), ct: "text/plain", tok: "user", status: 403,
			msg: authz.MsgThieuQuyen("USER", authz.UserAnonymize), vet: "perms-user", sql: []string{"KhoaQuyenCuaRole"},
			dongHo: 3},
		{ten: "403-seller", than: []byte(`{}`), tok: "seller", status: 403,
			msg: authz.MsgThieuQuyen("SELLER", authz.UserAnonymize), vet: "perms-seller",
			sql: []string{"KhoaQuyenCuaRole", "KhoaQuyenCuaRole"}, dongHo: 3},
		{ten: "403-csrf-thieu", than: []byte(`{}`), csrf: "thieu", status: 403, msg: msgCSRFAnon, vet: "rl", dongHo: 2},
		{ten: "403-csrf-lech", than: []byte(`{}`), csrf: "lech", status: 403, msg: msgCSRFAnon, vet: "rl", dongHo: 2},
		{ten: "429", than: []byte(`{}`), truoc: func(t *testing.T, m *moiTruongAuth, id, _ string) {
			khoa := "rate_limit:" + uidAuthAdmin + ":" + pathAnon(id)
			for j := range 100 {
				m.lenhAuth(t, "ZADD", khoa, msAuth-1000+int64(j), fmt.Sprintf("%d-thu%03d", msAuth-1000+int64(j), j))
			}
			m.lenhAuth(t, "EXPIRE", khoa, "61")
		}, status: 429, msg: msgRLNest, vet: "rl", dongHo: 2, soLuong: 101},
		{ten: "401-khong-token", than: []byte(`{}`), tok: "khong", status: 401, msg: "Token không tồn tại", vet: "rong",
			dongHo: 0},
		{ten: "401-bearer-rac", than: []byte(`{}`), tok: "rac", status: 401, msg: "Token không hợp lệ", vet: "rong", dongHo: 0},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			id, email := nanNhanAnon(0x100 + i)
			tho := id
			if ca.id != nil {
				tho = ca.id(id)
			}
			path := pathAnon(tho)
			if ca.duong != nil {
				path = ca.duong(id)
			}
			if ca.chen >= 0 {
				m.chenNanNhanAnon(t, id, email, ca.chen)
			}
			if ca.truoc != nil {
				ca.truoc(t, m, id, email)
			}
			uid, sid, tok := uidAuthAdmin, sidAnonAdmin, tokA
			switch ca.tok {
			case "user":
				uid, sid, tok = uidAuthUser, sidAnonUser, tokU
			case "seller":
				uid, sid, tok = uidAuthSeller, sidAnonSeller, tokS
			}
			corr := "auth-it-anonymize-" + ca.ten
			hdr := hdrAnon(tok, fmt.Sprintf("10.121.241.%d", i+1), corr, ca.csrf != "thieu")
			switch ca.tok {
			case "khong":
				hdr["Authorization"] = ""
			case "rac":
				hdr["Authorization"] = "Bearer abc.def.ghi"
			}
			if ca.csrf == "lech" {
				hdr["X-XSRF-TOKEN"] = hexAuth[:63] + "0"
			}
			switch ca.ct {
			case "":
			case "-":
				hdr["Content-Type"] = ""
			default:
				hdr["Content-Type"] = ca.ct
			}
			m.vet.Xoa()
			m.sql.Xoa()
			moc := mocAnon()
			m.dongHo.dat(moc...)
			var rec *httptest.ResponseRecorder
			if ca.than != nil && len(ca.than) == 0 {
				req := httptest.NewRequestWithContext(ctx, http.MethodPost, path, http.NoBody)
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Content-Length", "0")
				for k, v := range hdr {
					req.Header.Set(k, v)
				}
				rec = httptest.NewRecorder()
				m.h.ServeHTTP(rec, req)
			} else {
				rec = m.goiAnon(t, ctx, path, ca.than, hdr)
			}
			muonThan := thanOKAnon(tho)
			if ca.msg != "" {
				muonThan = thanLoiAnon(ca.msg)
			}
			if rec.Code != ca.status || !httpxtest.Khop(rec.Body.String(), muonThan) {
				t.Fatalf("= %d %s\nmuốn %d %s", rec.Code, rec.Body, ca.status, muonThan)
			}
			if ca.do84 && len(httpxtest.Cu(rec.Body.String())) != 84 {
				t.Errorf("thân 403 USER dài %d byte, muốn 84 (Node offline d01)", rec.Body.Len())
			}
			corrMuon := corr
			if ca.vet == "rong" && ca.tok == "" {
				corrMuon = "" // lỗi body-parser trước guard: không xét X-Correlation-ID
			}
			kiemHeaderAnon(t, rec.Header(), corrMuon)
			guard := vetGuardAnon(uid, sid, path, moc[1].UnixMilli())
			var muonVet []string
			switch ca.vet {
			case "rong":
			case "rl":
				muonVet = ghep([]string{"GET session:" + sid, "GET blocklist:sid:" + sid}, vetRL("rate_limit:"+uid+":"+path,
					moc[1].UnixMilli()))
			case "perms":
				muonVet = ghep(guard, vetPermsNest(t, "admin-am"))
			case "perms-lanh":
				muonVet = ghep(guard, vetPermsNest(t, "admin-lanh"))
			case "perms-user":
				muonVet = ghep(guard, vetPermsNest(t, "user-am"))
			case "perms-seller":
				muonVet = ghep(guard, vetPermsNest(t, "seller-am"))
			case "201":
				muonVet = ghep(guard, vetPermsNest(t, "admin-am"), vetHuyPhienAnon(tho))
			}
			soVetAuth(t, m.vetAuth(), muonVet)
			muonSQL := ca.sql
			if ca.vet == "201" {
				muonSQL = []string{"begin", "UserChoAnDanh", "AnDanhUser", "GhiAuditAnDanh", "commit"}
			}
			if got := m.sql.Lay(); !slices.Equal(got, muonSQL) {
				t.Errorf("câu SQL = %q, muốn %q", got, muonSQL)
			}
			if n := m.dongHo.soLan(); n != ca.dongHo {
				t.Errorf("số lần đọc đồng hồ = %d, muốn %d", n, ca.dongHo)
			}
			if ca.chen >= 0 {
				muon := dongGocAnon(email, ca.chen)
				if ca.scrub {
					muon = dongSauAnon(email, moc[3])
				}
				if got := m.dongNanNhanAnon(t, id); got != muon {
					t.Errorf("dòng nạn nhân\n  %s\nmuốn\n  %s", got, muon)
				}
			}
			ds := m.auditAnon(t, tho)
			if len(ds) != ca.audit {
				t.Fatalf("audit %q, muốn %d dòng", ds, ca.audit)
			}
			if ca.audit == 1 {
				nv := `{"reason":` + ca.nv + `,"anonymizedAt":"` + isoAnon(moc[4]) + `"}`
				if ca.nv == "-" {
					nv = `{"anonymizedAt":"` + isoAnon(moc[4]) + `"}`
				}
				if muon := m.auditMuonAnon(t, id, tho, nv, moc[5]); ds[0] != muon {
					t.Errorf("audit\n  %s\nmuốn\n  %s", ds[0], muon)
				}
			}
			if ca.soLuong != 0 {
				khoa := "rate_limit:" + uid + ":" + path
				n, err := m.rdb.ZCard(ctx, khoa).Result()
				if muon := int64(max(ca.soLuong, 0)); err != nil || n != muon {
					t.Errorf("ZCARD %s = (%d, %v), muốn %d", khoa, n, err, muon)
				}
			}
		})
	}
}

// Thân vắng thật (spec SP2 §13.4 "POST không thân", §13.4.6; Node offline a01,
// a02; Review Focus dòng 4) qua socket thô tới server thật: request không
// Content-Length, không Transfer-Encoding, Content-Type application/json ⇒ 500
// SAU mọi guard (đã ZADD, đã SISMEMBER), không câu SQL, nạn nhân không đổi;
// CÙNG request thêm "Content-Length: 0" ⇒ 201, scrub (new_value không có
// reason). Client thật (Node http.request, Python http.client, net/http, proxy
// :8000) luôn gửi Content-Length: 0 cho POST không thân.
func TestAuthAnonymize_RouterThat_ThanVangThat_500(t *testing.T) {
	m := moAnon(t)
	m.lamAmPermsAdmin(t)
	srv := httptest.NewServer(m.h)
	t.Cleanup(srv.Close)
	tok := tokenAnon(t, uidAuthAdmin, "ADMIN", sidAnonAdmin)
	id, email := nanNhanAnon(0x200)
	path := pathAnon(id)
	m.chenNanNhanAnon(t, id, email, 0)
	gui := func(clDong string) (int, string) {
		c, err := net.Dial("tcp", srv.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(10 * time.Second))
		yc := "POST " + path + " HTTP/1.1\r\nHost: anon.test\r\nAuthorization: Bearer " + tok +
			"\r\nCookie: XSRF-TOKEN=" + hexAuth + "\r\nX-XSRF-TOKEN: " + hexAuth +
			"\r\nContent-Type: application/json\r\nX-Forwarded-For: 10.121.242.1\r\nX-Correlation-ID: auth-it-than-vang\r\n" +
			clDong + "Connection: close\r\n\r\n"
		if _, err := io.WriteString(c, yc); err != nil {
			t.Fatal(err)
		}
		res, err := http.ReadResponse(bufio.NewReader(c), nil)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	guard := ghep(vetGuardAnon(uidAuthAdmin, sidAnonAdmin, path, msAuthCong(1).UnixMilli()), vetPermsNest(t, "admin-am"))

	m.vet.Xoa()
	m.sql.Xoa()
	moc := []time.Time{msAuthCong(0), msAuthCong(1), msAuthCong(2), msAuthCong(3), msAuthCong(4), msAuthCong(5)}
	m.dongHo.dat(moc...)
	if st, b := gui(""); st != http.StatusInternalServerError || !httpxtest.Khop(b, thanLoiAnon("Internal server error")) {
		t.Fatalf("không CL/TE = %d %s, muốn 500 Internal server error", st, b)
	}
	soVetAuth(t, m.vetAuth(), guard)
	if got := m.sql.Lay(); len(got) != 0 {
		t.Errorf("câu SQL = %q, muốn không câu nào", got)
	}
	if n := m.dongHo.soLan(); n != 3 {
		t.Errorf("số lần đọc đồng hồ = %d, muốn 3", n)
	}
	if got, muon := m.dongNanNhanAnon(t, id), dongGocAnon(email, 0); got != muon {
		t.Errorf("dòng nạn nhân %s, muốn %s", got, muon)
	}

	m.vet.Xoa()
	m.sql.Xoa()
	m.dongHo.dat(moc...)
	if st, b := gui("Content-Length: 0\r\n"); st != http.StatusCreated || b != thanOKAnon(id) {
		t.Fatalf("Content-Length: 0 = %d %s, muốn 201 %s", st, b, thanOKAnon(id))
	}
	soVetAuth(t, m.vetAuth(), ghep(guard, vetHuyPhienAnon(id)))
	if got := m.sql.Lay(); !slices.Equal(got, []string{"begin", "UserChoAnDanh", "AnDanhUser", "GhiAuditAnDanh", "commit"}) {
		t.Errorf("câu SQL = %q", got)
	}
	if got, muon := m.dongNanNhanAnon(t, id), dongSauAnon(email, moc[3]); got != muon {
		t.Errorf("dòng nạn nhân %s, muốn %s", got, muon)
	}
	nv := `{"anonymizedAt":"` + isoAnon(moc[4]) + `"}`
	if got, muon := m.auditAnon(t, id), []string{m.auditMuonAnon(t, id, id, nv, moc[5])}; !slices.Equal(got, muon) {
		t.Errorf("audit %q, muốn %q", got, muon)
	}
}

// A37 mức guard (spec SP2 §13.4 "Bài học 2a, 2b", §18 mục 10): client ngắt
// TRƯỚC chuỗi guard (ctx đã huỷ khi request tới router) ⇒ Go vẫn đi hết luồng:
// RateLimit ZADD, Policies, BEGIN … COMMIT, khối huỷ phiên ⇒ 201, nạn nhân đã
// scrub, một dòng audit, phiên của nạn nhân bị huỷ.
func TestAuthAnonymize_RouterThat_ClientNgatTruocGuard_VanCommit(t *testing.T) {
	m := moAnon(t)
	m.lamAmPermsAdmin(t)
	tok := tokenAnon(t, uidAuthAdmin, "ADMIN", sidAnonAdmin)
	id, email := nanNhanAnon(0x300)
	const sidNan = "0199f9c0-0000-4000-8000-0000000e7c01"
	path := pathAnon(id)
	m.chenNanNhanAnon(t, id, email, 0)
	m.phienNest(t, id, "USER", sidNan, "r-nan", msAuth-30000)
	m.vet.Xoa()
	m.sql.Xoa()
	moc := mocAnon()
	m.dongHo.dat(moc...)
	rec := m.goiAnon(t, ctxDaHuy(), path, []byte(`{"reason":"ngat"}`), hdrAnon(tok, "10.121.243.1", "auth-it-anonymize-ngat", true))
	if rec.Code != http.StatusCreated || !httpxtest.Khop(rec.Body.String(), thanOKAnon(id)) {
		t.Fatalf("= %d %s, muốn 201 dù client ngắt trước guard", rec.Code, rec.Body)
	}
	soVetAuth(t, m.vetAuth(), ghep(vetGuardAnon(uidAuthAdmin, sidAnonAdmin, path, moc[1].UnixMilli()),
		vetPermsNest(t, "admin-am"), vetHuyPhienAnon(id, sidNan)))
	if got := m.sql.Lay(); !slices.Equal(got, []string{"begin", "UserChoAnDanh", "AnDanhUser", "GhiAuditAnDanh", "commit"}) {
		t.Errorf("câu SQL = %q, muốn có COMMIT", got)
	}
	if got, muon := m.dongNanNhanAnon(t, id), dongSauAnon(email, moc[3]); got != muon {
		t.Errorf("dòng nạn nhân %s, muốn %s", got, muon)
	}
	if ds := m.auditAnon(t, id); len(ds) != 1 {
		t.Errorf("audit %q, muốn một dòng", ds)
	}
	if _, co := m.gia(t, "session:"+sidNan); co {
		t.Errorf("session:%s còn, muốn đã huỷ", sidNan)
	}
}

// tokenRoleAnon ký access token ADMIN-sid với claim role là đúng byte roleJSON
// ("" ⇒ không có claim role), cùng thứ tự key và hạn như tokenAnon.
func tokenRoleAnon(t *testing.T, roleJSON string) string {
	t.Helper()
	exp := msAuthCong(3).Unix()
	role := ""
	if roleJSON != "" {
		role = `"role":` + roleJSON + `,`
	}
	payload := fmt.Sprintf(`{"sub":%q,%s"sid":%q,"tokenType":"access","iat":%d,"exp":%d}`, uidAuthAdmin, role, sidAnonAdmin,
		exp-900, exp)
	tok, err := testauth.KyTho("HS256", secretCIAccess, []byte(`{"alg":"HS256","typ":"JWT"}`), []byte(payload))
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// ID-025 (spec SP2 §13.2 khối vết "ANONYMIZE 500 role khuyết…", §13.7 điểm 3):
// role khuyết, null, "", "admin", "ADMIN ", "GHOST" (chuỗi ngoài enum) ⇒ 500
// "Internal server error" ở Perm SAU GET×2, RateLimit, GET×2 — KHÔNG SISMEMBER,
// không dựng perms:<chuỗi>, không SQL, nạn nhân không đổi. Ba lần đọc đồng hồ.
// Nest: SISMEMBER perms:<chuỗi> rồi 500; role khuyết ⇒ anonymize chạy thật
// (NB-050).
func TestAuthAnonymize_RouterThat_RoleKhongHopLe_500_KhongSISMEMBER(t *testing.T) {
	m := moAnon(t)
	ctx := context.Background()
	id, email := nanNhanAnon(0x400)
	path := pathAnon(id)
	m.chenNanNhanAnon(t, id, email, 0)
	for i, roleJSON := range []string{"", "null", `""`, `"admin"`, `"ADMIN "`, `"GHOST"`} {
		t.Run(fmt.Sprintf("role=%s", roleJSON), func(t *testing.T) {
			m.vet.Xoa()
			m.sql.Xoa()
			moc := mocAnon()
			m.dongHo.dat(moc...)
			rec := m.goiAnon(t, ctx, path, []byte(`{}`), hdrAnon(tokenRoleAnon(t, roleJSON), fmt.Sprintf("10.121.244.%d", i+1),
				"auth-it-anonymize-role", true))
			if rec.Code != http.StatusInternalServerError || !httpxtest.Khop(rec.Body.String(), thanLoiAnon("Internal server error")) {
				t.Fatalf("= %d %s, muốn 500", rec.Code, rec.Body)
			}
			kiemHeaderAnon(t, rec.Header(), "auth-it-anonymize-role")
			soVetAuth(t, m.vetAuth(), vetGuardAnon(uidAuthAdmin, sidAnonAdmin, path, moc[1].UnixMilli()))
			if got := m.sql.Lay(); len(got) != 0 {
				t.Errorf("câu SQL = %q, muốn không câu nào", got)
			}
			if n := m.dongHo.soLan(); n != 3 {
				t.Errorf("số lần đọc đồng hồ = %d, muốn 3", n)
			}
		})
	}
	if got, muon := m.dongNanNhanAnon(t, id), dongGocAnon(email, 0); got != muon {
		t.Errorf("dòng nạn nhân %s, muốn %s", got, muon)
	}
	khoa := []string{"perms:ADMIN", "perms:admin", "perms:ADMIN ", "perms:GHOST", "perms:", "perms:null", "perms:undefined"}
	if n, err := m.rdb.Exists(ctx, khoa...).Result(); err != nil || n != 0 {
		t.Errorf("EXISTS %q = (%d, %v), muốn 0 (Perm không gọi Checker, không dựng perms)", khoa, n, err)
	}
}

// ID-028 theo §13.7 điểm 3 (spec SP2 §13.2 bảng lỗi "role không phải chuỗi"):
// token ký đúng có role 5, true, {}, ["ADMIN"] ⇒ 401 "Token không hợp lệ" ở
// Verifier lượt một, TRƯỚC mọi lệnh Redis (không GET session, không ZADD),
// không SQL. Nest: 500 sau ZADD (["ADMIN"]: 201 khi perms:ADMIN ấm — NB-050).
func TestAuthAnonymize_RouterThat_RoleKhongPhaiChuoi_401(t *testing.T) {
	m := moAnon(t)
	m.lamAmPermsAdmin(t)
	ctx := context.Background()
	id, email := nanNhanAnon(0x500)
	path := pathAnon(id)
	m.chenNanNhanAnon(t, id, email, 0)
	for i, roleJSON := range []string{"5", "true", "{}", `["ADMIN"]`} {
		t.Run(fmt.Sprintf("role=%s", roleJSON), func(t *testing.T) {
			m.vet.Xoa()
			m.sql.Xoa()
			m.dongHo.dat(mocAnon()...)
			rec := m.goiAnon(t, ctx, path, []byte(`{}`), hdrAnon(tokenRoleAnon(t, roleJSON), fmt.Sprintf("10.121.245.%d", i+1),
				"auth-it-anonymize-role-401", true))
			if rec.Code != http.StatusUnauthorized || !httpxtest.Khop(rec.Body.String(), thanLoiAnon("Token không hợp lệ")) {
				t.Fatalf("= %d %s, muốn 401 Token không hợp lệ", rec.Code, rec.Body)
			}
			kiemHeaderAnon(t, rec.Header(), "auth-it-anonymize-role-401")
			soVetAuth(t, m.vetAuth(), nil)
			if got := m.sql.Lay(); len(got) != 0 {
				t.Errorf("câu SQL = %q, muốn không câu nào", got)
			}
			if n := m.dongHo.soLan(); n > 1 {
				t.Errorf("số lần đọc đồng hồ = %d, muốn 0–1 (401 ở Verifier)", n)
			}
		})
	}
	if got, muon := m.dongNanNhanAnon(t, id), dongGocAnon(email, 0); got != muon {
		t.Errorf("dòng nạn nhân %s, muốn %s", got, muon)
	}
	if n, err := m.rdb.Exists(ctx, "rate_limit:"+uidAuthAdmin+":"+path).Result(); err != nil || n != 0 {
		t.Errorf("rate_limit của admin có (%d, %v), muốn không (401 trước ZADD)", n, err)
	}
}

// GET, HEAD path anonymize (spec SP2 §13.2 bảng lỗi; Node offline d15, d22,
// z31): không route nào ⇒ 404 qua NotFound của router, KHÔNG qua guard (không
// lệnh Redis, không SQL, không đọc đồng hồ) dù có token ADMIN và cặp CSRF. GET
// ⇒ "Cannot GET <originalUrl>"; HEAD trên server thật ⇒ 404 thân rỗng,
// Content-Length 109 với uuid đích (thân dựng "Cannot HEAD …" như Nest).
func TestAuthAnonymize_RouterThat_GetHead404(t *testing.T) {
	m := moAnon(t)
	tok := tokenAnon(t, uidAuthAdmin, "ADMIN", sidAnonAdmin)
	path := pathAnon(uuidDichAnon)
	m.vet.Xoa()
	m.sql.Xoa()
	m.dongHo.dat(mocAnon()...)
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for k, v := range hdrAnon(tok, "10.121.246.1", "auth-it-anonymize-get", true) {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	m.h.ServeHTTP(rec, req)
	if muon := thanLoiAnon("Cannot GET " + path); rec.Code != http.StatusNotFound || !httpxtest.Khop(rec.Body.String(), muon) {
		t.Errorf("GET = %d %s, muốn 404 %s", rec.Code, rec.Body, muon)
	}
	srv := httptest.NewServer(m.h)
	t.Cleanup(srv.Close)
	reqH, err := http.NewRequest(http.MethodHead, srv.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range hdrAnon(tok, "10.121.246.2", "auth-it-anonymize-head", true) {
		reqH.Header.Set(k, v)
	}
	res, err := srv.Client().Do(reqH)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	// Content-Length của HEAD = độ dài thân lỗi GET tương ứng (109 byte ở thân
	// cũ e250ac0; thân buildErrorBody 475ac71 có message/code/statusCode/id).
	muonCL := strconv.Itoa(len(httpxtest.LoiID(http.StatusNotFound, "Cannot HEAD "+path, "auth-it-anonymize-head")))
	if res.StatusCode != http.StatusNotFound || len(b) != 0 || res.Header.Get("Content-Length") != muonCL ||
		len(thanLoiAnon("Cannot HEAD "+path)) != 109 {
		t.Errorf("HEAD = %d, thân %d byte, Content-Length %q; muốn 404, 0 byte, %s", res.StatusCode, len(b),
			res.Header.Get("Content-Length"), muonCL)
	}
	soVetAuth(t, m.vetAuth(), nil)
	if got := m.sql.Lay(); len(got) != 0 {
		t.Errorf("câu SQL = %q, muốn không câu nào", got)
	}
	if n := m.dongHo.soLan(); n != 0 {
		t.Errorf("số lần đọc đồng hồ = %d, muốn 0 (không qua guard)", n)
	}
}
