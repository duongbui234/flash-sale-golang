package integration

// App Nest offline của golden offline auth (SP2 lát 2a Task 11, spec SP2
// §10.2(b)): scripts/probe/p-auth-offline.mjs trên dist THẬT của NestJS,
// database test do Go dựng (test/testdb + NapSeed rbac.sql, auth-seed.sql —
// PROBE_DATABASE_URL) và Redis DB 15 (test này giữ khoá file chung qua
// testredis.DB15; probe nhận PROBE_KHOA_DB15=da-giu). Máy không có repo NestJS
// đã build (CI) thì Skip báo to (canNestDistAuth). Khoá:
//   - --kiem xanh trên golden SỐNG auth-* và validation-* của repo (độ trung
//     thực), lát 2b thêm route login, register (validation-* thuộc login), mỗi
//     route ≥ 3 golden;
//   - --chup TÁI TẠO mọi golden auth-off-* đã commit: status, header không
//     volatile, thân (và sha256 thân thô), Set-Cookie chuẩn hoá, vết lệnh Redis
//     sau ChuanVet, redisTruoc/redisSau (SoDump, TTL ±3 s), dbTruoc, audit,
//     token.sha256 — so có dung sai ở ttlMs và hậu tố Math.random của member
//     rate_limit (hai chỗ không lặp lại giữa hai lượt chụp); lát 2b thêm
//     bcryptRounds và dbSau (SoDongUser: muối bcrypt so qua MatKhauChuan),
//     PTTL login_attempts:*, tb:login:* (SoDump ±3 s), id audit (không ghi);
//     dist đổi hành vi thì đỏ, nhắc chụp lại;
//   - lát 2b: --chup trên mục tổng hợp — năm bước dựng mới, dấu thay mật
//     khẩu, PROBE_BCRYPT_ROUNDS, dbSau — và bước dựng ra status khác mong đợi
//     (loginSai không 401, redisLenh lỗi Redis) hay dấu ở ngoài body ⇒ exit 1;
//   - --kiem bắt được golden sống bị sửa (không phải luôn xanh);
//   - --phuc-vu (Task 12, app của authdiff): cổng điều khiển đặt đồng hồ, hàng
//     đợi, xoá, trả vết; hàng đợi dùng thiếu hay thừa thì báo;
//   - --dua (Task 12) TÁI TẠO oracle race NB-031 đã commit
//     (internal/iam/auth/testdata/dua-nb031.jsonl): kết quả hai luồng, vết lệnh
//     Redis, audit, Verifier sau đua trùng; redisTruoc/redisSau SoDump ±3 s;
//   - lát 2b, Task 2 (spec SP2 §12.3, §12.5.4, §12.8 mục 1): --dua-dangky và
//     --han-tx TÁI TẠO oracle đua P2002 (dua-dangky.jsonl) và thời hạn
//     transaction (han-tx-node.jsonl) của internal/iam/auth/testdata, và oracle
//     phải mang đúng hành vi đã đo ở addendum; --do-sau-mot ở biên T của
//     internal/platform/jsquery/testdata/do-sau-node.jsonl (T−1 ⇒ 400 như Nest
//     lạnh, 4000 ⇒ 500). Không tái tạo cả --do-sau (≈ 450 tiến trình);
//   - lát 2c, Task 2(d) (spec SP2 §13.1 M2): --vet-policies TÁI TẠO oracle vết
//     CoQuyen internal/iam/rbac/testdata/coquyen-nest.jsonl (năm ca; mọi trường
//     so trùng, ttlSau ±3 s), và oracle phải mang đúng hành vi NB-049 (403 dựng
//     lại perms mỗi lần, TTL 3600; ADMIN lạnh dựng 62; ADMIN ấm một SISMEMBER).

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/shadow/authdiff"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

const probeAuthOff = "scripts/probe/p-auth-offline.mjs" // chạy với cmd.Dir = gốc repo

// envProbeAuthOff: database test do Go dựng, secret CI, khoá DB 15 đã giữ.
func envProbeAuthOff(t *testing.T, nodeEnv string) []string {
	t.Helper()
	testredis.DB15(t)
	db := testdb.TaoDatabaseCoSchema(t)
	testdb.NapSeed(t, db, "rbac.sql")
	testdb.NapSeed(t, db, "auth-seed.sql")
	return []string{"PROBE_DATABASE_URL=" + db.URL, "JWT_SECRET=ci-secret", "JWT_REFRESH_SECRET=ci-refresh-secret",
		"NODE_ENV=" + nodeEnv, "PROBE_KHOA_DB15=da-giu"}
}

func TestProbeAuthOffline_KiemXanh(t *testing.T) {
	canNestDistAuth(t)
	out, loi, code := chayNode(t, envProbeAuthOff(t, "development"), probeAuthOff, "--kiem")
	if code != 0 || !strings.Contains(out, "KHỚP: app offline cho đúng response của mọi golden sống auth") {
		t.Fatalf("--kiem exit %d:\n%s\n%s", code, out, loi)
	}
	// Mặc định đủ năm route; mỗi route ghi (refresh, logout, login, register)
	// ≥ 3 golden KHỚP; validation-* (SP0, tới /auth/login) kiểm ở route login.
	// Lát 2c: thêm route anonymize (golden sống auth-anonymize-* của Task 8, ≥ 3).
	for _, r := range []string{"refresh", "logout", "login", "register", "anonymize"} {
		if n := strings.Count(out, "KHỚP  "+r+"  "); n < 3 {
			t.Errorf("--kiem: route %s có %d golden KHỚP, cần ≥ 3:\n%s", r, n, out)
		}
	}
	for _, id := range []string{"validation-key-la", "validation-missing-required", "validation-bad-format"} {
		if !strings.Contains(out, "KHỚP  login  "+id+"\n") {
			t.Errorf("--kiem không kiểm %s ở route login:\n%s", id, out)
		}
	}
}

// kqChupAuthOff: dòng JSON cuối của --chup.
type kqChupAuthOff struct {
	Status        int                    `json:"status"`
	Headers       [][2]string            `json:"headers"`
	Body          string                 `json:"body"`
	ThanSha256    string                 `json:"thanSha256"`
	SetCookie     []authdiff.CookieChuan `json:"setCookie"`
	VetRedis      [][]string             `json:"vetRedis"`
	RedisTruoc    []authdiff.KhoaRedis   `json:"redisTruoc"`
	DbTruoc       []string               `json:"dbTruoc"`
	RedisSau      []authdiff.KhoaRedis   `json:"redisSau"`
	Audit         []authdiff.DongAudit   `json:"audit"`
	TokenSha256   *string                `json:"tokenSha256"`
	TokenKhopBuoc *int                   `json:"tokenKhopBuoc"`
	BuocTruoc     []string               `json:"buocTruoc"`
	BcryptRounds  int                    `json:"bcryptRounds"`
	DbSau         []authdiff.DongUser    `json:"dbSau"`
	DbSauAnDanh   []authdiff.DongUserAD  `json:"dbSauAnDanh"`
}

func TestProbeAuthOffline_ChupTaiTaoGolden(t *testing.T) {
	canNestDistAuth(t)
	ids, err := golden.IDs()
	if err != nil {
		t.Fatal(err)
	}
	var off []string
	for _, id := range ids {
		if strings.HasPrefix(id, golden.TienToAuthOffline) {
			off = append(off, id)
		}
	}
	if len(off) == 0 {
		t.Fatal("không có golden auth-off-* nào")
	}
	for _, nodeEnv := range []string{"development", "production"} {
		t.Run(nodeEnv, func(t *testing.T) {
			env := envProbeAuthOff(t, nodeEnv)
			for _, id := range off {
				rec, err := golden.LoadAuthOffline(id)
				if err != nil {
					t.Fatal(err)
				}
				if rec.Request.MoiTruongProduction() != (nodeEnv == "production") {
					continue
				}
				t.Run(id, func(t *testing.T) { chupLaiAuthOff(t, env, rec) })
			}
		})
	}
}

func chupLaiAuthOff(t *testing.T, env []string, rec golden.Record) {
	f := filepath.Join(t.TempDir(), "chup.json")
	raw, _ := json.Marshal(map[string]any{"muc": rec.Request})
	if err := os.WriteFile(f, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	out, loi, code := chayNode(t, env, probeAuthOff, "--chup", f)
	if code != 0 {
		t.Fatalf("--chup exit %d: %s", code, loi)
	}
	var kq kqChupAuthOff
	dong := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if err := json.Unmarshal([]byte(dong[len(dong)-1]), &kq); err != nil {
		t.Fatalf("dòng JSON cuối hỏng: %v", err)
	}
	vol := rec.VolatileSet()
	h := map[string]string{}
	for _, kv := range kq.Headers {
		if k := strings.ToLower(kv[0]); !vol[k] {
			h[k] = kv[1]
		}
	}
	var than any
	_ = json.Unmarshal([]byte(kq.Body), &than)
	var lech []string
	if kq.Status != rec.Status || kq.ThanSha256 != rec.ThanSha256 || !reflect.DeepEqual(than, rec.Body) {
		lech = append(lech, "status/thân khác golden")
	}
	if !reflect.DeepEqual(h, rec.Headers) {
		lech = append(lech, "header khác golden")
	}
	lech = append(lech, authdiff.SoSetCookie(rec.SetCookie, kq.SetCookie, false, time.Time{})...)
	if !reflect.DeepEqual(authdiff.ChuanVet(rec.VetRedis), authdiff.ChuanVet(kq.VetRedis)) {
		lech = append(lech, "vết lệnh Redis khác golden")
	}
	for _, l := range authdiff.SoDump(rec.RedisTruoc, kq.RedisTruoc, 3*time.Second) {
		lech = append(lech, "redisTruoc: "+l)
	}
	for _, l := range authdiff.SoDump(rec.RedisSau, kq.RedisSau, 3*time.Second) {
		lech = append(lech, "redisSau: "+l)
	}
	lech = append(lech, authdiff.SoAudit(rec.Audit, kq.Audit)...)
	if !slices.Equal(rec.DbTruoc, kq.DbTruoc) {
		lech = append(lech, "dbTruoc khác golden")
	}
	if tk := rec.Request.Token; tk != nil && (kq.TokenSha256 == nil || *kq.TokenSha256 != tk.Sha256) {
		lech = append(lech, "tokenSha256 khác token.sha256 của golden")
	}
	// Lát 2b: golden 2a không ghi bcryptRounds, dbSau (thân không có email ⇒
	// probe trả dbSau rỗng).
	if rec.BcryptRounds > 0 && kq.BcryptRounds != rec.BcryptRounds {
		lech = append(lech, fmt.Sprintf("bcryptRounds %d, golden %d", kq.BcryptRounds, rec.BcryptRounds))
	}
	for _, l := range authdiff.SoDongUser(rec.DbSau, kq.DbSau) {
		lech = append(lech, "dbSau: "+l)
	}
	// Lát 2c: anonymize ghi dbSauAnDanh (DongUserAD theo nanNhan, có phone/avatar).
	for _, l := range authdiff.SoDongUserAD(rec.DbSauAnDanh, kq.DbSauAnDanh) {
		lech = append(lech, "dbSauAnDanh: "+l)
	}
	if len(lech) > 0 {
		t.Errorf("probe không tái tạo golden %s (dist đổi? chụp lại bằng CHI_MUC=%s ./scripts/capture-golden.sh):\n  %s",
			rec.Request.ID, golden.NhomChupAuthOffline(rec.Request.ID), strings.Join(lech, "\n  "))
	}
}

// chupMucAuthOff chạy --chup trên một mục tổng hợp (map JSON của mục
// requests.yaml); trả kết quả (khi exit 0), stderr và exit code.
func chupMucAuthOff(t *testing.T, env []string, muc map[string]any) (kqChupAuthOff, string, int) {
	t.Helper()
	f := filepath.Join(t.TempDir(), "chup.json")
	raw, _ := json.Marshal(map[string]any{"muc": muc})
	if err := os.WriteFile(f, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	out, loi, code := chayNode(t, env, probeAuthOff, "--chup", f)
	var kq kqChupAuthOff
	if code == 0 {
		dong := strings.Split(strings.TrimRight(out, "\n"), "\n")
		if err := json.Unmarshal([]byte(dong[len(dong)-1]), &kq); err != nil {
			t.Fatalf("dòng JSON cuối hỏng: %v", err)
		}
	}
	return kq, loi, code
}

// mucThu2b: mục probe auth-offline tổng hợp của lát 2b (không vào
// requests.yaml): XFF 10.121.0.2<n> ngoài dải golden, đồng hồ 1791263000250.
func mucThu2b(id, path string, n int, than string, hangDoi bool, truoc ...map[string]any) map[string]any {
	m := map[string]any{"id": "auth-off-" + id, "method": "POST", "path": path, "probe": "auth-offline",
		"headers": map[string]string{"X-Forwarded-For": fmt.Sprintf("10.121.0.%d", 200+n), "X-Correlation-ID": "thu-2b-" + id},
		"body":    than, "dongHo": 1791263000250 + int64(n)*1000, "truoc": truoc}
	if hangDoi {
		m["hangDoi"] = map[string]any{"uuid": []string{fmt.Sprintf("5b2c51d0-0000-4000-8000-%012d", n)},
			"hex32": []string{strings.Repeat(fmt.Sprintf("%02x", n), 32)}}
	}
	return m
}

// TestProbeAuthOffline_Chup2b: --chup của lát 2b trên mục tổng hợp (hợp đồng
// 2b §2 Task 10) — năm bước dựng mới, dấu «matkhau»/«matkhau-dai» thay bằng
// mật khẩu của lượt, PROBE_BCRYPT_ROUNDS, dbSau (password dạng MatKhauChuan),
// dbTruoc dạng mới, X-RateLimit-* của login; bước dựng sai mong đợi hay dấu
// ngoài body ⇒ exit 1; PROBE_BCRYPT_ROUNDS sai dạng ⇒ exit 2.
func TestProbeAuthOffline_Chup2b(t *testing.T) {
	canNestDistAuth(t)
	env := envProbeAuthOff(t, "development")
	const uid43 = "5b2c0000-0000-7000-8000-000000049943"
	const idMoi = "5b2c0000-0000-7000-8000-00000000b2f1"
	tim := func(ds [][]string, ten, key string) bool {
		return slices.ContainsFunc(ds, func(l []string) bool { return len(l) > 1 && l[0] == ten && l[1] == key })
	}

	t.Run("login user khoá: suaUser, «matkhau», PROBE_BCRYPT_ROUNDS, dbSau", func(t *testing.T) {
		muc := mucThu2b("login-thu-khoa", "/api/v1/auth/login", 1,
			`{"email":"user_049943@flashsale.com","password":"«matkhau»"}`, true,
			map[string]any{"suaUser": map[string]any{"id": uid43, "status": 0, "deleted": 1}})
		kq, loi, code := chupMucAuthOff(t, append(slices.Clone(env), "PROBE_BCRYPT_ROUNDS=4"), muc)
		if code != 0 {
			t.Fatalf("--chup exit %d: %s", code, loi)
		}
		h := map[string]string{}
		for _, kv := range kq.Headers {
			h[strings.ToLower(kv[0])] = kv[1]
		}
		if kq.Status != 201 || kq.BcryptRounds != 4 || !slices.Equal(kq.DbTruoc, []string{"suaUser " + uid43 + " status=0 deleted=1"}) ||
			len(kq.DbSau) != 1 || kq.DbSau[0].ID != uid43 || kq.DbSau[0].Status != 0 || kq.DbSau[0].Deleted != 1 ||
			kq.DbSau[0].MatKhau != (authdiff.MatKhauChuan{PhienBan: "2b", Cost: 4, KhopMatKhauThu: true, Khop72Dau: true}) ||
			h["x-ratelimit-limit"] != "5" || h["x-ratelimit-remaining"] != "4" {
			t.Errorf("login user khoá (NB-036 ⇒ 201): status %d, bcryptRounds %d, dbTruoc %q, dbSau %+v, X-RateLimit %q/%q",
				kq.Status, kq.BcryptRounds, kq.DbTruoc, kq.DbSau, h["x-ratelimit-limit"], h["x-ratelimit-remaining"])
		}
	})

	t.Run("register: idUserMoi, «matkhau-dai» khớp cả 100 lẫn 72 đầu", func(t *testing.T) {
		muc := mucThu2b("register-thu-dai", "/api/v1/auth/register", 2,
			`{"email":"sp2-thu-2b@flashsale.test","password":"«matkhau-dai»","name":"Thu 2b"}`, true,
			map[string]any{"idUserMoi": idMoi})
		kq, loi, code := chupMucAuthOff(t, env, muc)
		if code != 0 {
			t.Fatalf("--chup exit %d: %s", code, loi)
		}
		if kq.Status != 201 || kq.BcryptRounds != 10 || !slices.Equal(kq.DbTruoc, []string{"idUserMoi " + idMoi}) ||
			len(kq.DbSau) != 1 || kq.DbSau[0].ID != idMoi || kq.DbSau[0].Email != "sp2-thu-2b@flashsale.test" ||
			kq.DbSau[0].MatKhau != (authdiff.MatKhauChuan{PhienBan: "2b", Cost: 10, KhopMatKhauThu: true, Khop72Dau: true}) ||
			!kq.DbSau[0].CreatedAt.Equal(time.UnixMilli(1791263002250)) || !tim(kq.VetRedis, "ZADD", "user_sessions:"+idMoi) ||
			len(kq.Audit) != 1 || kq.Audit[0].EntityID != idMoi {
			t.Errorf("register: status %d, bcryptRounds %d, dbTruoc %q, dbSau %+v, audit %+v", kq.Status, kq.BcryptRounds,
				kq.DbTruoc, kq.DbSau, kq.Audit)
		}
	})

	t.Run("loginSai ×2 rồi redisLenh: bộ đếm có sẵn, login đúng DEL cả hai", func(t *testing.T) {
		muc := mucThu2b("login-thu-dem", "/api/v1/auth/login", 3,
			`{"email":"user_049944@flashsale.com","password":"«matkhau»"}`, true,
			map[string]any{"tienDongHo": 1791263000250}, map[string]any{"loginSai": map[string]any{"email": "user_049944@flashsale.com", "lap": 2}},
			map[string]any{"redisLenh": []string{"SET", "login_attempts:ip:10.121.0.203", "7", "EX", "3600"}})
		kq, loi, code := chupMucAuthOff(t, env, muc)
		if code != 0 {
			t.Fatalf("--chup exit %d: %s", code, loi)
		}
		var email, ip string
		for _, k := range kq.RedisTruoc {
			switch k.Key {
			case "login_attempts:email:user_049944@flashsale.com":
				email, _ = k.GiaTri.(string)
			case "login_attempts:ip:10.121.0.203":
				ip, _ = k.GiaTri.(string)
			}
		}
		if kq.Status != 201 || email != "2" || ip != "7" || !slices.ContainsFunc(kq.VetRedis, func(l []string) bool {
			return slices.Equal(l, []string{"DEL", "login_attempts:email:user_049944@flashsale.com", "login_attempts:ip:10.121.0.203"})
		}) || len(kq.BuocTruoc) != 3 {
			t.Errorf("status %d, bộ đếm trước email %q ip %q, bước %q, vết %q", kq.Status, email, ip, kq.BuocTruoc, kq.VetRedis)
		}
	})

	t.Run("commitLoi: register 500, không user, dbTruoc commitLoi", func(t *testing.T) {
		muc := mucThu2b("register-thu-commit", "/api/v1/auth/register", 4,
			`{"email":"sp2-thu-commit@flashsale.test","password":"«matkhau»","name":"Thu"}`, true,
			map[string]any{"commitLoi": true})
		// 500 không phát cookie: phiên tạo trước COMMIT dùng sid, XSRF không sinh.
		muc["hangDoi"] = map[string]any{"uuid": []string{"5b2c51d0-0000-4000-8000-000000000004"}}
		kq, loi, code := chupMucAuthOff(t, env, muc)
		if code != 0 {
			t.Fatalf("--chup exit %d: %s", code, loi)
		}
		if kq.Status != 500 || !slices.Equal(kq.DbTruoc, []string{"commitLoi"}) || len(kq.DbSau) != 0 ||
			!tim(kq.VetRedis, "SET", "session:5b2c51d0-0000-4000-8000-000000000004") {
			t.Errorf("commitLoi: status %d, dbTruoc %q, dbSau %+v, vết %q", kq.Status, kq.DbTruoc, kq.DbSau, kq.VetRedis)
		}
	})

	t.Run("không X-Forwarded-For: req.ip dạng ::ffff:127.0.0.1 như Nest nghe hai ngăn xếp (ID-005)", func(t *testing.T) {
		muc := mucThu2b("login-thu-khong-xff", "/api/v1/auth/login", 5, `{"email":"user_049946@flashsale.com","password":"SaiMatKhau1"}`, false)
		delete(muc["headers"].(map[string]string), "X-Forwarded-For")
		kq, loi, code := chupMucAuthOff(t, env, muc)
		if code != 0 {
			t.Fatalf("--chup exit %d: %s", code, loi)
		}
		if kq.Status != 401 || !tim(kq.VetRedis, "INCR", "login_attempts:ip:::ffff:127.0.0.1") ||
			!tim(kq.VetRedis, "ZREMRANGEBYSCORE", "rate_limit:::ffff:127.0.0.1:/api/v1/auth/login") ||
			len(kq.Audit) != 1 || kq.Audit[0].IPAddress == nil || *kq.Audit[0].IPAddress != "::ffff:127.0.0.1" {
			t.Errorf("không XFF: status %d, vết %q, audit %+v", kq.Status, kq.VetRedis, kq.Audit)
		}
	})

	for _, tc := range []struct {
		ten   string
		truoc []map[string]any
		muc   func(m map[string]any)
		loi   string
	}{
		{"loginSai không ra 401 sai mật khẩu (email đã khoá)", []map[string]any{{"tienDongHo": 1791263000250},
			{"redisLenh": []string{"SET", "login_attempts:email:user_049945@flashsale.com", "5"}},
			{"loginSai": map[string]any{"email": "user_049945@flashsale.com"}}}, nil, "loginSai user_049945@flashsale.com lần 1: status 401"},
		{"redisLenh lỗi Redis", []map[string]any{{"redisLenh": []string{"SET", "x", "abc"}}, {"redisLenh": []string{"INCR", "x"}}}, nil,
			"not an integer"},
		{"dấu mật khẩu ngoài body", nil, func(m map[string]any) { m["headers"].(map[string]string)["X-Thu"] = "«matkhau»" },
			"dấu thay mật khẩu chỉ được nằm trong body văn bản"},
	} {
		t.Run("exit 1: "+tc.ten, func(t *testing.T) {
			muc := mucThu2b("login-thu-hong", "/api/v1/auth/login", 9, `{"email":"user_049945@flashsale.com","password":"«matkhau»"}`,
				true, tc.truoc...)
			if tc.muc != nil {
				tc.muc(muc)
			}
			_, loi, code := chupMucAuthOff(t, env, muc)
			if code != 1 || !strings.Contains(loi, tc.loi) {
				t.Errorf("exit %d, muốn 1 với %q:\n%s", code, tc.loi, loi)
			}
		})
	}

	// datLaiDB xoá user ngoài seed TRƯỚC khi nạp lại auth-seed.sql: user ngoài
	// seed mang email của một dòng seed đã xoá (vd register lại email đó) không
	// được chặn INSERT của seed (unique email) — dòng seed về đúng id.
	t.Run("datLaiDB: user ngoài seed mang email seed đã xoá", func(t *testing.T) {
		db := testdb.TaoDatabaseCoSchema(t)
		testdb.NapSeed(t, db, "rbac.sql")
		testdb.NapSeed(t, db, "auth-seed.sql")
		ctx := context.Background()
		for _, cau := range []string{
			"DELETE FROM iam.users WHERE id = '5b2c0000-0000-7000-8000-000000049946'",
			"INSERT INTO iam.users (id, email, password, name, role, status, deleted, created_at, updated_at) VALUES " +
				"('5b2c0000-0000-7000-8000-00000000d4a1', 'user_049946@flashsale.com', 'giu-cho', 'ngoai seed', 'USER', 1, 0, now(), now())",
		} {
			if _, err := db.Conn.Exec(ctx, cau); err != nil {
				t.Fatalf("%s: %v", cau, err)
			}
		}
		envDB := slices.DeleteFunc(slices.Clone(env), func(s string) bool { return strings.HasPrefix(s, "PROBE_DATABASE_URL=") })
		kq, loi, code := chupMucAuthOff(t, append(envDB, "PROBE_DATABASE_URL="+db.URL), mucThu2b("login-thu-dat-lai",
			"/api/v1/auth/login", 6, `{"email":"user_049946@flashsale.com","password":"«matkhau»"}`, true))
		if code != 0 {
			t.Fatalf("--chup exit %d: %s", code, loi)
		}
		if kq.Status != 201 || len(kq.DbSau) != 1 || kq.DbSau[0].ID != "5b2c0000-0000-7000-8000-000000049946" {
			t.Errorf("sau datLaiDB: status %d, dbSau %+v — muốn 201 và đúng dòng seed", kq.Status, kq.DbSau)
		}
	})

	t.Run("exit 2: PROBE_BCRYPT_ROUNDS sai dạng", func(t *testing.T) {
		_, loi, code := chupMucAuthOff(t, append(slices.Clone(env), "PROBE_BCRYPT_ROUNDS=10.5"),
			mucThu2b("login-thu-r", "/api/v1/auth/login", 8, `{}`, false))
		if code != 2 || !strings.Contains(loi, "PROBE_BCRYPT_ROUNDS phải là số nguyên 4–31") {
			t.Errorf("exit %d, muốn 2:\n%s", code, loi)
		}
	})
}

// --kiem phải đỏ khi một golden sống bị sửa: chép thư mục golden sang chỗ tạm,
// đổi msg của một golden refresh, chạy --kiem với GOLDEN_DIR đó.
func TestProbeAuthOffline_KiemBatDuocGoldenSai(t *testing.T) {
	canNestDistAuth(t)
	tam := t.TempDir()
	if err := os.MkdirAll(filepath.Join(tam, "responses"), 0o755); err != nil {
		t.Fatal(err)
	}
	goc, err := filepath.Glob(filepath.Join(golden.ResponsesDir(), "auth-*.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range goc {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if filepath.Base(p) == "auth-refresh-khong-cookie.json" {
			raw = []byte(strings.Replace(string(raw), "Không có refresh token", "Không có refresh token (sửa)", 1))
		}
		if err := os.WriteFile(filepath.Join(tam, "responses", filepath.Base(p)), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	out, _, code := chayNode(t, append(envProbeAuthOff(t, "development"), "GOLDEN_DIR="+tam), probeAuthOff, "--kiem", "--route", "refresh")
	if code == 0 || !strings.Contains(out, "LỆCH  refresh  auth-refresh-khong-cookie") {
		t.Fatalf("--kiem exit %d với golden bị sửa, muốn đỏ ở auth-refresh-khong-cookie:\n%s", code, out)
	}
}

// fileOracleDua: oracle race NB-031 của internal/iam/auth (chạy với cmd.Dir =
// gốc repo thì đường dẫn tính từ gốc; test này chạy ở test/integration).
const fileOracleDua = "../../internal/iam/auth/testdata/dua-nb031.jsonl"

// TestProbeAuthOffline_DuaTaiTaoOracle: chạy lại --dua cho từng ca của oracle
// (ten, nhanh, xenKe) trên database test do Go dựng; mọi trường tất định phải
// trùng dòng đã commit, dump Redis so bằng SoDump (TTL đếm theo đồng hồ thật).
// Lệch ⇒ dist Nest đổi hành vi hay probe đổi: sinh lại oracle (lệnh ở plan 2a
// Task 12) rồi chạy internal/iam/auth TestDua_NB031_KhopOracle.
func TestProbeAuthOffline_DuaTaiTaoOracle(t *testing.T) {
	canNestDistAuth(t)
	f, err := os.Open(fileOracleDua)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 1<<24)
	var dong []string
	for sc.Scan() {
		dong = append(dong, sc.Text())
	}
	if err := sc.Err(); err != nil || len(dong) < 2 {
		t.Fatalf("đọc oracle: %v (%d dòng)", err, len(dong))
	}
	env := envProbeAuthOff(t, "development")
	for _, d := range dong[1:] {
		var ca map[string]any
		if err := json.Unmarshal([]byte(d), &ca); err != nil {
			t.Fatal(err)
		}
		ten, _ := ca["ten"].(string)
		t.Run(ten, func(t *testing.T) { duaLai(t, env, ca) })
	}
}

func duaLai(t *testing.T, env []string, ca map[string]any) {
	file := filepath.Join(t.TempDir(), "ca.json")
	raw, _ := json.Marshal(map[string]any{"ten": ca["ten"], "nhanh": ca["nhanh"], "xenKe": ca["xenKe"]})
	if err := os.WriteFile(file, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	out, loi, code := chayNode(t, env, probeAuthOff, "--dua", file)
	if code != 0 {
		t.Fatalf("--dua exit %d: %s", code, loi)
	}
	dong := strings.Split(strings.TrimRight(out, "\n"), "\n")
	var moi map[string]any
	if err := json.Unmarshal([]byte(dong[len(dong)-1]), &moi); err != nil {
		t.Fatalf("dòng JSON cuối hỏng: %v", err)
	}
	var lech []string
	for _, k := range []string{"ten", "nhanh", "xenKe", "dongHoLogin", "dongHo", "cookie", "nguon", "ketQua", "vet", "audit", "sau"} {
		if !reflect.DeepEqual(moi[k], ca[k]) {
			a, _ := json.Marshal(moi[k])
			b, _ := json.Marshal(ca[k])
			lech = append(lech, fmt.Sprintf("%s:\n    chạy lại: %.400s\n    oracle:   %.400s", k, a, b))
		}
	}
	for _, k := range []string{"redisTruoc", "redisSau"} {
		var a, b []authdiff.KhoaRedis
		ra, _ := json.Marshal(moi[k])
		rb, _ := json.Marshal(ca[k])
		if json.Unmarshal(ra, &a) != nil || json.Unmarshal(rb, &b) != nil {
			lech = append(lech, k+": không đọc được")
			continue
		}
		for _, l := range authdiff.SoDump(b, a, 3*time.Second) {
			lech = append(lech, k+": "+l)
		}
	}
	if len(lech) > 0 {
		t.Errorf("--dua không tái tạo oracle %v:\n  %s", ca["ten"], strings.Join(lech, "\n  "))
	}
}

// --dua hỏng to khi xenKe hết mà còn luồng chưa xong (lệnh còn bị giữ): exit
// khác 0, không in dòng kết quả.
func TestProbeAuthOffline_DuaXenKeThieu(t *testing.T) {
	canNestDistAuth(t)
	file := filepath.Join(t.TempDir(), "ca.json")
	if err := os.WriteFile(file, []byte(`{"ten":"thieu","nhanh":"a","xenKe":["A:2"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out, loi, code := chayNode(t, envProbeAuthOff(t, "development"), probeAuthOff, "--dua", file)
	if code == 0 || out != "" || !strings.Contains(loi, `xenKe ["A:2"] hết mà luồng A, B chưa xong`) {
		t.Fatalf("--dua xenKe thiếu: exit %d, stdout %q, stderr:\n%s", code, out, loi)
	}
}

// --phuc-vu (app của authdiff): Xoa dọn Redis DB 15 và nạp lại seed (user bị
// xoá quay lại); login qua BenNest — mật khẩu của lượt thay vào thân — phát
// phiên đúng sid và XSRF của hàng đợi, vết có SET session, audit created_at
// theo đồng hồ ảo; request cần hex32 khi hàng rỗng ⇒ lỗi hàng đợi (không lặng
// lẽ sinh ngẫu nhiên); hàng thừa ⇒ "thừa"; điều khiển sai ⇒ 400.
func TestProbeAuthOffline_PhucVu(t *testing.T) {
	canNestDistAuth(t)
	ctx := context.Background()
	rdb := testredis.DB15(t)
	db := testdb.TaoDatabaseCoSchema(t)
	testdb.NapSeed(t, db, "rbac.sql")
	testdb.NapSeed(t, db, "auth-seed.sql")
	pool, err := pg.New(ctx, &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	matKhau, err := authdiff.MatKhauNgauNhien()
	if err != nil {
		t.Fatal(err)
	}
	url, dk := authdiff.MoAppNest(t, "phuc-vu", "../..", db.URL, matKhau)
	b := &authdiff.BenNest{URL: url, URLDieuKhien: dk, Redis: rdb, Pool: pool, MatKhau: matKhau}

	if err := rdb.Set(ctx, "rac", "1", 0).Err(); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "DELETE FROM iam.users WHERE email = 'user_049941@flashsale.com'"); err != nil {
		t.Fatal(err)
	}
	if err := b.Xoa(ctx); err != nil {
		t.Fatal(err)
	}
	if n := rdb.DBSize(ctx).Val(); n != 0 {
		t.Fatalf("sau Xoa DB 15 còn %d key", n)
	}

	const ms = int64(1791180000250)
	sid, xsrf := "ad1f00fa-0000-4000-8000-000000000001", strings.Repeat("ab", 32)
	hdr := func(corr string) map[string][]string {
		return map[string][]string{"Content-Type": {"application/json"}, "X-Correlation-ID": {corr}, "X-Forwarded-For": {"10.121.250.1"}}
	}
	b.DatDongHo(ms)
	b.DatHangDoi([]string{sid}, []string{xsrf})
	ph, err := b.Gui(ctx, authdiff.YeuCau{Method: http.MethodPost, Path: "/api/v1/auth/login", Header: hdr("phuc-vu-login"),
		Than: []byte(`{"email":"user_049941@flashsale.com","password":"` + authdiff.DauMatKhau + `"}`)})
	if err != nil || ph.Status != http.StatusCreated {
		t.Fatalf("login = %d %s, %v", ph.Status, ph.Than, err)
	}
	var refresh string
	for _, d := range ph.Header.Values("Set-Cookie") {
		if v, ok := strings.CutPrefix(strings.SplitN(d, ";", 2)[0], "refreshToken="); ok {
			refresh = v
		}
	}
	if sc := ph.Header.Values("Set-Cookie"); len(sc) != 2 || !strings.HasPrefix(sc[1], "XSRF-TOKEN="+xsrf+";") || refresh == "" {
		t.Errorf("Set-Cookie của login = %d dòng, XSRF phải lấy từ hàng đợi", len(sc))
	}
	tt, err := b.TrangThai(ctx, "phuc-vu-login")
	if err != nil {
		t.Fatal(err)
	}
	coPhien := slices.ContainsFunc(tt.Redis, func(k authdiff.KhoaRedis) bool { return k.Key == "session:"+sid })
	if len(tt.LoiHang) != 0 || !coPhien || len(tt.Audit) != 1 || tt.Audit[0].Action != "user.login.success" ||
		!tt.Audit[0].CreatedAt.Equal(time.UnixMilli(ms)) {
		t.Errorf("sau login: lỗi hàng đợi %q, có session:%s %v, audit %+v", tt.LoiHang, sid, coPhien, tt.Audit)
	}
	if v := b.Vet(); !slices.ContainsFunc(v, func(l []string) bool { return len(l) > 1 && l[0] == "SET" && l[1] == "session:"+sid }) {
		t.Errorf("vết của login không có SET session:%s (%d lệnh)", sid, len(v))
	}

	b.DatDongHo(ms + 1000)
	b.DatHangDoi(nil, nil)
	h := hdr("phuc-vu-refresh")
	h["Cookie"] = []string{"refreshToken=" + refresh}
	if ph, err = b.Gui(ctx, authdiff.YeuCau{Method: http.MethodPost, Path: "/api/v1/auth/refresh", Header: h}); err != nil ||
		ph.Status != http.StatusCreated {
		t.Fatalf("refresh = %d, %v", ph.Status, err)
	}
	if tt, err = b.TrangThai(ctx, "phuc-vu-refresh"); err != nil ||
		!slices.Equal(tt.LoiHang, []string{"randomBytes(32) gọi khi hàng đợi hex32 đã hết"}) {
		t.Errorf("refresh khi hàng hex32 rỗng: lỗi hàng đợi %q, %v", tt.LoiHang, err)
	}

	b.DatHangDoi([]string{"thua"}, nil)
	if ph, err = b.Gui(ctx, authdiff.YeuCau{Method: http.MethodPost, Path: "/api/v1/auth/refresh", Header: hdr("phuc-vu-thua")}); err != nil ||
		ph.Status != http.StatusUnauthorized {
		t.Fatalf("refresh không cookie = %d, %v", ph.Status, err)
	}
	if tt, err = b.TrangThai(ctx, "phuc-vu-thua"); err != nil || !slices.Equal(tt.LoiHang, []string{"thừa 1 uuid"}) {
		t.Errorf("hàng thừa: lỗi hàng đợi %q, %v", tt.LoiHang, err)
	}

	resp, err := http.Post(dk+"/__dieu-khien/dong-ho", "application/json", strings.NewReader(`{"ms":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("dong-ho với ms không phải số = %d, muốn 400", resp.StatusCode)
	}
}

// ── Lát 2b, Task 2: oracle --dua-dangky, --han-tx, --do-sau ──────────────────

// Oracle của lát 2b Task 2 (cmd.Dir của test là test/integration).
const (
	fileOracleDuaDangKy = "../../internal/iam/auth/testdata/dua-dangky.jsonl"
	fileOracleHanTx     = "../../internal/iam/auth/testdata/han-tx-node.jsonl"
	fileDoSauNode       = "../../internal/platform/jsquery/testdata/do-sau-node.jsonl"
)

// dauOracleAuthOff: dòng đầu mà p-auth-offline.mjs in cho mọi oracle (hợp đồng
// 2b "Cách viết phần plan"), đúng từng byte.
const dauOracleAuthOff = `{"_dau":{"node":"v24.15.0","script":"scripts/probe/p-auth-offline.mjs","ghiChu":"Sinh từ Node — KHÔNG sửa tay"}}`

// dongOracle tách văn bản jsonl: dòng đầu phải đúng dauOracleAuthOff; trả các
// dòng sau đã parse (strict: mỗi dòng một object JSON).
func dongOracle(t *testing.T, nguon, vanBan string) []map[string]any {
	t.Helper()
	dong := strings.Split(strings.TrimRight(vanBan, "\n"), "\n")
	if len(dong) < 2 || dong[0] != dauOracleAuthOff {
		t.Fatalf("%s: dòng đầu phải là %s (có %d dòng)", nguon, dauOracleAuthOff, len(dong))
	}
	var ra []map[string]any
	for i, d := range dong[1:] {
		var m map[string]any
		if err := json.Unmarshal([]byte(d), &m); err != nil {
			t.Fatalf("%s dòng %d: %v", nguon, i+2, err)
		}
		ra = append(ra, m)
	}
	return ra
}

func docOracle(t *testing.T, file string) []map[string]any {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return dongOracle(t, file, string(raw))
}

// soTruong so mọi trường của hai dòng (hợp các key) trừ boQua; trả mô tả lệch.
func soTruong(moi, oracle map[string]any, boQua ...string) []string {
	var lech []string
	keys := map[string]bool{}
	for k := range moi {
		keys[k] = true
	}
	for k := range oracle {
		keys[k] = true
	}
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		if slices.Contains(boQua, k) || reflect.DeepEqual(moi[k], oracle[k]) {
			continue
		}
		a, _ := json.Marshal(moi[k])
		b, _ := json.Marshal(oracle[k])
		lech = append(lech, fmt.Sprintf("%s:\n    chạy lại: %.600s\n    oracle:   %.600s", k, a, b))
	}
	return lech
}

// soDumpTruong so trường dump Redis (mảng KhoaRedis) bằng SoDump ±3 s.
func soDumpTruong(moi, oracle any, ten string) []string {
	var a, b []authdiff.KhoaRedis
	ra, _ := json.Marshal(moi)
	rb, _ := json.Marshal(oracle)
	if json.Unmarshal(ra, &a) != nil || json.Unmarshal(rb, &b) != nil {
		return []string{ten + ": không đọc được"}
	}
	var lech []string
	for _, l := range authdiff.SoDump(b, a, 3*time.Second) {
		lech = append(lech, ten+": "+l)
	}
	return lech
}

func jsonGon(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

// kiemDuaDangKyNhuAddendum: dòng oracle --dua-dangky phải mang đúng hành vi
// NB-044 (spec SP2 §12.5.4): lịch tất định A BEGIN, A SELECT; B BEGIN, B
// SELECT; A INSERT, COMMIT; B INSERT 23505, ROLLBACK; A 201, B 500; bên thua
// đã băm nhưng không gửi lệnh Redis nào; một dòng iam.users, một audit
// user.registered; id user và hash refresh token đã thay bằng dấu.
func kiemDuaDangKyNhuAddendum(d map[string]any) []string {
	var lech []string
	muon := func(ten string, co, muon any) {
		if jsonGon(co) != jsonGon(muon) {
			lech = append(lech, fmt.Sprintf("%s = %s, muốn %s", ten, jsonGon(co), jsonGon(muon)))
		}
	}
	muon("ketQua", d["ketQua"], map[string]any{
		"A": map[string]any{"status": 201, "msg": "Đăng ký thành công"},
		"B": map[string]any{"status": 500, "msg": "Internal server error"},
	})
	var sql []map[string]string
	for _, c := range [][3]string{{"A", "BEGIN", ""}, {"A", "userTheoEmail", ""}, {"B", "BEGIN", ""}, {"B", "userTheoEmail", ""},
		{"A", "taoUser", ""}, {"A", "COMMIT", ""}, {"B", "taoUser", "23505"}, {"B", "ROLLBACK", ""}} {
		sql = append(sql, map[string]string{"luong": c[0], "cau": c[1], "loi": c[2]})
	}
	muon("sql", d["sql"], sql)
	muon("bcrypt", d["bcrypt"], map[string]int{"A": 1, "B": 1})
	muon("soUser", d["soUser"], 1)
	muon("auditRegistered", d["auditRegistered"], 1)
	vet, _ := d["vet"].([]any)
	coA := 0
	for _, v := range vet {
		if m, _ := v.(map[string]any); m["luong"] != "A" {
			lech = append(lech, "vet có lệnh không phải của A: "+jsonGon(v))
		} else {
			coA++
		}
	}
	if coA == 0 {
		lech = append(lech, "vet không có lệnh nào của A")
	}
	vetJSON := jsonGon(d["vet"])
	for _, dau := range []string{"«uidA»", "«hashRefreshA»"} {
		if !strings.Contains(vetJSON, dau) {
			lech = append(lech, "vet thiếu dấu "+dau)
		}
	}
	return lech
}

// TestProbeAuthOffline_DuaDangKyTaiTaoOracle: --dua-dangky chạy lại trên
// database test do Go dựng phải ra đúng dòng oracle đã commit — mọi trường so
// trùng, riêng redisSau so bằng SoDump ±3 s (TTL đếm theo đồng hồ thật, hậu
// tố Math.random của member rate_limit) — và oracle phải mang đúng hành vi
// NB-044. Lệch ⇒ dist Nest đổi hành vi hay probe đổi: sinh lại oracle (lệnh ở
// plan 2b Task 2) rồi chạy TestDangKy_DuaP2002_KhopOracle (internal/iam/auth).
func TestProbeAuthOffline_DuaDangKyTaiTaoOracle(t *testing.T) {
	canNestDistAuth(t)
	oracle := docOracle(t, fileOracleDuaDangKy)
	if len(oracle) != 1 {
		t.Fatalf("%s: cần đúng 1 dòng sau _dau, có %d", fileOracleDuaDangKy, len(oracle))
	}
	if lech := kiemDuaDangKyNhuAddendum(oracle[0]); len(lech) > 0 {
		t.Errorf("oracle %s không mang hành vi NB-044:\n  %s", fileOracleDuaDangKy, strings.Join(lech, "\n  "))
	}
	out, loi, code := chayNode(t, envProbeAuthOff(t, "development"), probeAuthOff, "--dua-dangky")
	if code != 0 {
		t.Fatalf("--dua-dangky exit %d: %s", code, loi)
	}
	moi := dongOracle(t, "stdout --dua-dangky", out)
	if len(moi) != 1 {
		t.Fatalf("--dua-dangky in %d dòng sau _dau, muốn 1", len(moi))
	}
	lech := soTruong(moi[0], oracle[0], "redisSau")
	lech = append(lech, soDumpTruong(moi[0]["redisSau"], oracle[0]["redisSau"], "redisSau")...)
	if len(lech) > 0 {
		t.Errorf("--dua-dangky không tái tạo oracle:\n  %s", strings.Join(lech, "\n  "))
	}
}

// muonHanTx: hành vi của năm ca đã đo ở addendum (spec SP2 §12.3 bảng "Thời
// hạn transaction"; hợp đồng 2b §2 Task 2): câu lỗi, mã Prisma, ROLLBACK gửi ở
// hạn hay không, số lệnh Redis của request, dòng iam.users của email, audit
// user.registered (Nest ghi trước COMMIT, trên kết nối khác), kết nối "idle in
// transaction" còn lại sau ca (Prisma 7.10.1 đã trả sạch).
var muonHanTx = []struct {
	ca                                      string
	cauLoi, ma                              string
	rollbackOHan                            bool
	soLenhRedis, soUser, soAudit, idleSauTx int
}{
	{"het-han-luc-bam", "taoUser", "P2028", true, 0, 0, 0, 0},
	{"het-han-sau-insert", "commit", "P2028", true, 9, 0, 1, 0},
	{"insert-cho-khoa-rollback", "commit", "P2028", true, 9, 0, 1, 0},
	{"insert-cho-khoa-commit", "taoUser", "P2002", true, 0, 1, 0, 0},
	{"pool-can", "batDau", "P2028", false, 0, 0, 0, 0},
}

func kiemHanTxNhuAddendum(ds []map[string]any) []string {
	if len(ds) != len(muonHanTx) {
		return []string{fmt.Sprintf("%d ca, muốn %d", len(ds), len(muonHanTx))}
	}
	var lech []string
	for i, m := range muonHanTx {
		d := ds[i]
		vet, _ := d["vetRedis"].([]any)
		co := map[string]any{"ca": d["ca"], "cauLoi": d["cauLoi"], "ma": d["ma"], "rollbackOHan": d["rollbackOHan"],
			"status": d["status"], "msg": d["msg"], "setCookie": d["setCookie"], "soLenhRedis": len(vet), "soUser": d["soUser"],
			"soAuditRegistered": d["soAuditRegistered"], "idleInTransactionSau": d["idleInTransactionSau"],
			"hanTx": d["hanTx"]}
		muon := map[string]any{"ca": m.ca, "cauLoi": m.cauLoi, "ma": m.ma, "rollbackOHan": m.rollbackOHan,
			"status": 500, "msg": "Internal server error", "setCookie": 0, "soLenhRedis": m.soLenhRedis, "soUser": m.soUser,
			"soAuditRegistered": m.soAudit, "idleInTransactionSau": m.idleSauTx,
			"hanTx": map[string]int{"cho": 2000, "tong": 5000}}
		if jsonGon(co) != jsonGon(muon) {
			lech = append(lech, fmt.Sprintf("ca %d:\n    có   %s\n    muốn %s", i+1, jsonGon(co), jsonGon(muon)))
		}
	}
	return lech
}

// TestProbeAuthOffline_HanTxTaiTaoOracle: --han-tx chạy lại năm ca trên
// database test do Go dựng (Prisma production: timeout 5 s, maxWait 2 s; thời
// gian thật, ≈ 40 s) phải ra đúng từng dòng oracle đã commit — mọi trường so
// trùng (oracle không có mốc ms, id audit hay dump Redis) — và oracle phải
// mang đúng hành vi của addendum (muonHanTx). Lệch ⇒ sinh lại oracle rồi chạy
// TestDangKy_HanTx_KhopOracle (internal/iam/auth).
func TestProbeAuthOffline_HanTxTaiTaoOracle(t *testing.T) {
	canNestDistAuth(t)
	oracle := docOracle(t, fileOracleHanTx)
	if lech := kiemHanTxNhuAddendum(oracle); len(lech) > 0 {
		t.Fatalf("oracle %s không mang hành vi đã đo ở addendum:\n  %s", fileOracleHanTx, strings.Join(lech, "\n  "))
	}
	out, loi, code := chayNode(t, envProbeAuthOff(t, "development"), probeAuthOff, "--han-tx")
	if code != 0 {
		t.Fatalf("--han-tx exit %d: %s", code, loi)
	}
	moi := dongOracle(t, "stdout --han-tx", out)
	if len(moi) != len(oracle) {
		t.Fatalf("--han-tx in %d ca, oracle có %d", len(moi), len(oracle))
	}
	for i := range oracle {
		if lech := soTruong(moi[i], oracle[i]); len(lech) > 0 {
			t.Errorf("--han-tx ca %v không tái tạo oracle:\n  %s", oracle[i]["ca"], strings.Join(lech, "\n  "))
		}
	}
}

// docDoSau đọc do-sau-node.jsonl: T của dòng tomTat (duy nhất, mọi kiểm đạt)
// và msg của các điểm (login, mang, T−1) — mọi điểm đó phải 400 cùng msg.
func docDoSau(t *testing.T) (int, string) {
	t.Helper()
	T, nguongMin, soNguong := -1, 1<<30, 0
	var msgT1 []string
	ds := docOracle(t, fileDoSauNode)
	for _, d := range ds {
		switch d["loai"] {
		case "tomTat":
			if T >= 0 {
				t.Fatal("do-sau-node.jsonl có hơn một dòng tomTat")
			}
			if jsonGon(d["kiemT1"]) != `{"lan":5,"tatCa400":true}` || d["kiem4000"] != true || d["kiem50000"] != true {
				t.Fatalf("tomTat có kiểm không đạt: %s", jsonGon(d))
			}
			T = int(d["T"].(float64))
		case "nguong":
			soNguong++
			nguongMin = min(nguongMin, int(d["nguong"].(float64)))
		}
	}
	if T < 0 || soNguong != 10 || T > nguongMin {
		t.Fatalf("do-sau-node.jsonl: T %d, %d dòng nguong (muốn 10: 2 route × 5 hình), ngưỡng nhỏ nhất %d", T, soNguong, nguongMin)
	}
	for _, d := range ds {
		if d["loai"] == "diem" && d["route"] == "login" && d["hinh"] == "mang" && int(d["doSau"].(float64)) == T-1 {
			if d["status"] != float64(400) {
				t.Fatalf("điểm login mang %d trong oracle ra %v, muốn 400", T-1, d["status"])
			}
			msg, _ := d["msg"].(string)
			msgT1 = append(msgT1, msg)
		}
	}
	if len(msgT1) < 5 || slices.ContainsFunc(msgT1, func(m string) bool { return m != msgT1[0] }) {
		t.Fatalf("điểm login mang %d trong oracle: %q, muốn ≥ 5 điểm cùng msg", T-1, msgT1)
	}
	return T, msgT1[0]
}

// TestProbeAuthOffline_DoSauMot_BienT: một tiến trình lạnh --do-sau-mot ở biên
// T đọc từ dòng tomTat của do-sau-node.jsonl (ID-034, spec SP2 §12.8 mục 1):
// login thân mảng T−1 tầng ⇒ 400 đúng msg của oracle; 4000 tầng ⇒ 500.
func TestProbeAuthOffline_DoSauMot_BienT(t *testing.T) {
	canNestDistAuth(t)
	T, msgT1 := docDoSau(t)
	env := envProbeAuthOff(t, "development")
	for _, ca := range []struct {
		doSau, status int
		msg           string
	}{
		{T - 1, http.StatusBadRequest, msgT1},
		{4000, http.StatusInternalServerError, "Internal server error"},
	} {
		out, loi, code := chayNode(t, env, probeAuthOff, "--do-sau-mot", "login", "mang", strconv.Itoa(ca.doSau), "1")
		if code != 0 {
			t.Fatalf("--do-sau-mot login mang %d exit %d: %s", ca.doSau, code, loi)
		}
		dong := strings.Split(strings.TrimRight(out, "\n"), "\n")
		var kq struct {
			Status int    `json:"status"`
			Msg    string `json:"msg"`
		}
		if err := json.Unmarshal([]byte(dong[len(dong)-1]), &kq); err != nil {
			t.Fatalf("dòng JSON cuối hỏng: %v", err)
		}
		if kq.Status != ca.status || kq.Msg != ca.msg {
			t.Errorf("--do-sau-mot login mang %d (T = %d) = %d %q, muốn %d %q", ca.doSau, T, kq.Status, kq.Msg, ca.status, ca.msg)
		}
	}
}

// ── Lát 2c, Task 2(d): oracle --vet-policies ─────────────────────────────────

const fileOracleCoQuyen = "../../internal/iam/rbac/testdata/coquyen-nest.jsonl"

// muonVetPolicies: năm ca của hợp đồng 2c §2 Task 2(d), đúng thứ tự, với hành
// vi đã đo ở addendum (Node offline d01, d03, d04, d05): status, msg, dãy tên
// lệnh trên perms:<role>, số phần tử SADD (= SCARD sau).
var muonVetPolicies = []struct {
	ca, role, msg string
	status        int
	lenh          []string
	phanTu        int
}{
	{"admin-lanh", "ADMIN", "User 5b2c0000-0000-7000-8000-00000000dead not found", 404,
		[]string{"SISMEMBER", "DEL", "SADD", "EXPIRE", "SISMEMBER"}, 62},
	{"admin-am", "ADMIN", "User 5b2c0000-0000-7000-8000-00000000dead not found", 404, []string{"SISMEMBER"}, 62},
	{"user-lanh", "USER", "Permission denied: USER lacks 'user:anonymize'", 403,
		[]string{"SISMEMBER", "DEL", "SADD", "EXPIRE", "SISMEMBER"}, 22},
	{"user-am", "USER", "Permission denied: USER lacks 'user:anonymize'", 403,
		[]string{"SISMEMBER", "DEL", "SADD", "EXPIRE", "SISMEMBER"}, 22},
	{"seller-am", "SELLER", "Permission denied: SELLER lacks 'user:anonymize'", 403,
		[]string{"SISMEMBER", "DEL", "SADD", "EXPIRE", "SISMEMBER"}, 34},
}

// kiemVetPoliciesNhuAddendum: oracle mang đúng hành vi đã đo — tên ca, role,
// status, msg; mỗi lệnh trên đúng key perms:<role>; SISMEMBER hỏi
// user:anonymize; SADD đủ phanTu phần tử, không trùng; EXPIRE 3600; TTL sau
// 3597–3600.
func kiemVetPoliciesNhuAddendum(ds []map[string]any) []string {
	if len(ds) != len(muonVetPolicies) {
		return []string{fmt.Sprintf("%d ca, muốn %d", len(ds), len(muonVetPolicies))}
	}
	var lech []string
	for i, m := range muonVetPolicies {
		d := ds[i]
		key := "perms:" + m.role
		var ten []string
		vet, _ := d["vet"].([]any)
		for _, v := range vet {
			l, _ := v.([]any)
			if len(l) < 2 || l[1] != key {
				lech = append(lech, fmt.Sprintf("%s: lệnh không trên %s: %s", m.ca, key, jsonGon(v)))
				continue
			}
			ten = append(ten, fmt.Sprint(l[0]))
			switch l[0] {
			case "SISMEMBER":
				if len(l) != 3 || l[2] != "user:anonymize" {
					lech = append(lech, fmt.Sprintf("%s: %s", m.ca, jsonGon(l)))
				}
			case "SADD":
				thanh := map[any]bool{}
				for _, x := range l[2:] {
					thanh[x] = true
				}
				if len(l)-2 != m.phanTu || len(thanh) != m.phanTu {
					lech = append(lech, fmt.Sprintf("%s: SADD %d phần tử (%d khác nhau), muốn %d", m.ca, len(l)-2, len(thanh), m.phanTu))
				}
			case "EXPIRE":
				if len(l) != 3 || l[2] != "3600" {
					lech = append(lech, fmt.Sprintf("%s: %s", m.ca, jsonGon(l)))
				}
			}
		}
		co := map[string]any{"ca": d["ca"], "role": d["role"], "perm": d["perm"], "status": d["status"], "msg": d["msg"],
			"lenh": ten, "phanTu": d["phanTu"]}
		muon := map[string]any{"ca": m.ca, "role": m.role, "perm": "user:anonymize", "status": m.status, "msg": m.msg,
			"lenh": m.lenh, "phanTu": m.phanTu}
		if jsonGon(co) != jsonGon(muon) {
			lech = append(lech, fmt.Sprintf("ca %d:\n    có   %s\n    muốn %s", i+1, jsonGon(co), jsonGon(muon)))
		}
		if ttl, _ := d["ttlSau"].(float64); ttl < 3597 || ttl > 3600 {
			lech = append(lech, fmt.Sprintf("%s: ttlSau %v, muốn 3597–3600", m.ca, d["ttlSau"]))
		}
	}
	return lech
}

// TestProbeAuthOffline_VetPoliciesTaiTaoOracle: --vet-policies chạy lại trên
// database test do Go dựng và Redis DB 15 (khoá giữ bằng testredis.DB15) phải
// ra đúng từng dòng oracle đã commit — mọi trường so trùng, riêng ttlSau ±3 s
// (TTL đếm theo đồng hồ thật) — và oracle phải mang đúng hành vi NB-049. Lệch
// ⇒ dist Nest hay probe đổi: sinh lại oracle bằng lệnh của plan 2c Task 2(d)
// rồi chạy TestCoQuyen_* (internal/iam/rbac, Task 3).
func TestProbeAuthOffline_VetPoliciesTaiTaoOracle(t *testing.T) {
	canNestDistAuth(t)
	oracle := docOracle(t, fileOracleCoQuyen)
	if lech := kiemVetPoliciesNhuAddendum(oracle); len(lech) > 0 {
		t.Fatalf("oracle %s không mang hành vi đã đo ở addendum:\n  %s", fileOracleCoQuyen, strings.Join(lech, "\n  "))
	}
	out, loi, code := chayNode(t, envProbeAuthOff(t, "development"), probeAuthOff, "--vet-policies")
	if code != 0 {
		t.Fatalf("--vet-policies exit %d: %s", code, loi)
	}
	moi := dongOracle(t, "stdout --vet-policies", out)
	if len(moi) != len(oracle) {
		t.Fatalf("--vet-policies in %d ca, oracle có %d", len(moi), len(oracle))
	}
	for i := range oracle {
		lech := soTruong(moi[i], oracle[i], "ttlSau")
		a, _ := moi[i]["ttlSau"].(float64)
		b, _ := oracle[i]["ttlSau"].(float64)
		if a-b > 3 || b-a > 3 {
			lech = append(lech, fmt.Sprintf("ttlSau %v, oracle %v (dung sai ±3 s)", moi[i]["ttlSau"], oracle[i]["ttlSau"]))
		}
		if len(lech) > 0 {
			t.Errorf("--vet-policies ca %v không tái tạo oracle:\n  %s", oracle[i]["ca"], strings.Join(lech, "\n  "))
		}
	}
}

// --chup của mục anonymize (lát 2c, đợt sửa cuối F2) trên app offline +
// database test + Redis DB 15, mục dựng từ golden auth-off-anonymize-ok (thân
// "{}", không phải ca treo):
//   - T9-I1: số dòng audit user.anonymized Nest ghi phải bằng soAuditAnDanh của
//     mục — khai sai ⇒ exit 1, không in kết quả;
//   - T9-m4: token.roleJSON số không ở dạng chuẩn JS ("5.0") hay null JSON ⇒
//     exit khác 0 trước khi gửi;
//   - B2-M1: mục đúng ⇒ dbSauAnDanh mang password dạng "anonymized".
func TestProbeAuthOffline_ChupKiemAnonymize(t *testing.T) {
	canNestDistAuth(t)
	rec, err := golden.LoadAuthOffline("auth-off-anonymize-ok")
	if err != nil {
		t.Fatal(err)
	}
	mucGoc := func(t *testing.T) map[string]any {
		t.Helper()
		raw, _ := json.Marshal(rec.Request)
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	env := envProbeAuthOff(t, "development")
	t.Run("mục đúng: dbSauAnDanh password anonymized", func(t *testing.T) {
		kq, loi, code := chupMucAuthOff(t, env, mucGoc(t))
		if code != 0 {
			t.Fatalf("exit %d: %s", code, loi)
		}
		if len(kq.DbSauAnDanh) != 1 || kq.DbSauAnDanh[0].MatKhau != (authdiff.MatKhauChuan{PhienBan: "anonymized"}) {
			t.Errorf("dbSauAnDanh = %+v, muốn một dòng password PhienBan anonymized", kq.DbSauAnDanh)
		}
	})
	for _, c := range []struct {
		ten, loi string
		sua      func(m map[string]any)
	}{
		{"soAuditAnDanh 0 mà Nest ghi 1 dòng", "soAuditAnDanh", func(m map[string]any) { m["soAuditAnDanh"] = 0 }},
		{"soAuditAnDanh 2", "soAuditAnDanh", func(m map[string]any) { m["soAuditAnDanh"] = 2 }},
		{"roleJSON 5.0 (không chuẩn JS)", "roleJSON", func(m map[string]any) {
			tk := m["token"].(map[string]any)
			tk["role"], tk["roleJSON"] = "", "5.0"
			delete(tk, "sha256") // token dựng lại khác token của golden
		}},
		{"roleJSON null JSON", "roleJSON", func(m map[string]any) {
			tk := m["token"].(map[string]any)
			tk["role"], tk["roleJSON"] = "", nil
			delete(tk, "sha256") // token dựng lại khác token của golden
		}},
	} {
		t.Run(c.ten, func(t *testing.T) {
			m := mucGoc(t)
			c.sua(m)
			_, loi, code := chupMucAuthOff(t, env, m)
			if code == 0 || !strings.Contains(loi, c.loi) {
				t.Errorf("exit %d, muốn khác 0 với lỗi chứa %q:\n%s", code, c.loi, loi)
			}
		})
	}
}
