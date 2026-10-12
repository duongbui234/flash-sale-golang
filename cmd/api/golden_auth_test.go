// cmd/api/golden_auth_test.go
//
// Golden OFFLINE của route auth (spec SP2 §10.2(b) "Replay trên CI", §10.3,
// §11.5 và §12.5.3 bảng "Golden offline"; A13, A42, A43; hợp đồng 2a Task 11,
// 2b Task 10): id auth-off-*, `probe: auth-offline`, chụp từ app Nest offline
// scripts/probe/p-auth-offline.mjs (database test, Redis DB 15, đồng hồ ảo,
// hàng đợi uuid/hex32) bằng scripts/capture-golden.sh.
//
// Replay trên router THẬT (buildRouter) — không Node, chạy được trên CI (job
// integration, Postgres + redis:7, secret CI công khai):
//   - database test: db/schema.sql + test/testdb/seed/rbac.sql +
//     test/testdb/seed/auth-seed.sql, một database cho mọi golden; đầu mỗi
//     golden đặt lại như app offline (datLaiDBAuthOffline: xoá trigger thử,
//     trả default cột id, xoá user ngoài seed, nạp lại auth-seed.sql —
//     idempotent; xoá trước để user ngoài seed mang email của một dòng seed đã
//     xoá không chặn INSERT của seed —, authdiff.DatMatKhauSeed với mật khẩu
//     của lượt và cost bcryptRounds)
//     rồi áp dbTruoc ("xoaUser <id>", "suaUser <id> <cột>=<giá trị>…",
//     "idUserMoi <uuid>", "commitLoi");
//   - Redis DB 15 (testredis.DB15: khoá file, FLUSHDB đầu và cuối mỗi golden),
//     nạp redisTruoc (authdiff.NapRedis), rồi ghi vết (testredis.GhiVet);
//   - Redis: SCRIPT LOAD Lua TokenBucket (napLuaTB: vết có đúng một EVALSHA
//     như Nest, không thêm EVAL khi Redis CI trống) trước redisTruoc;
//   - routerDeps: Cfg với secret CI, Env "production" cho auth-off-prod-*,
//     BcryptRounds = bcryptRounds của golden (2a: 10), Now = đồng hồ đứng yên
//     ở dongHo, SinhSID/SinhHex32 = hàng đợi của golden (dùng đúng hết),
//     ChoPha2 giữ bo.Cho của audit, DummyBcrypt = dummyBcryptThu();
//   - request: thân golden.Request.ThanByte với dấu thay mật khẩu thay bằng
//     mật khẩu của lượt (authdiff.ThayDauMatKhau), header của golden,
//     RemoteAddr 127.0.0.1 (như app offline nhận kết nối local), token dựng lại
//     từ request.token (HeaderPayload + testauth.KyTho) và kiểm sha256 trùng
//     token Nest đã nhận TRƯỚC khi gửi.
//
// So (spec SP2 §10.3): status; sha256 thân THÔ (token trùng byte nên thân Go
// phải trùng từng byte thân Nest — lệch thì in so có cấu trúc sau
// BieuDienJWT); header không volatile hai chiều; Set-Cookie chuẩn hoá
// (SoSetCookie, Expires tuyệt đối); vết lệnh Redis sau ChuanVet; dump Redis
// sau request (SoDump, TTL ±3 s); dòng audit theo correlation_id (SoAudit,
// sau khi chờ bộ ghi audit); dòng iam.users của email trong thân (dbSau,
// authdiff.SoDongUser — password dạng MatKhauChuan với mật khẩu thử là trường
// password của thân, không có ⇒ mật khẩu lượt).
//
// Lệch có chủ đích (lechCoChuYAuth, kiểu lechAuth): Go cố ý khác Nest
// (docs/intentional-diffs.md). Test khoá (1) golden vẫn mang đúng sai khác đã
// đăng ký (TestGoldenAuthOffline_KhopRequestsYAMLVaToken: nestStatus, và với
// mục status như nhau: IP của doiIP có trong golden, key goBoKhoa có trong
// redisSau, số dòng audit Nest, vết golden khác goVet) và (2) Go trả đúng
// goStatus, goMsg. Mục status như nhau đi đường so ĐẦY ĐỦ ở trên, chỉ phần
// khai được thay (goVet, doiIP, goBoKhoa, audit). Mục status khác nhau chỉ so
// goVet và hàng đợi: Go đi nhánh khác hẳn Nest nên thân, header, Set-Cookie,
// dump, audit, dbSau của golden không phải kỳ vọng của Go. Hàng đợi kiểm ở
// mọi mục trừ khongHangDoi.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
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
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit"
	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/shadow/authdiff"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

// lechAuth: một golden offline auth mà Go CỐ Ý trả khác Nest. Hai dạng:
//   - goStatus khác nestStatus (ID-023, ID-027): Go đi nhánh khác hẳn ⇒ chỉ so
//     goStatus, goMsg, goVet (bắt buộc) và hàng đợi (trừ khongHangDoi);
//   - goStatus bằng nestStatus (ID-005, ID-028, ID-031): đường so đầy đủ như
//     golden thường (thân, header kể cả X-RateLimit-* tuyệt đối, Set-Cookie,
//     vết, redisSau, audit, dbSau, hàng đợi); chỉ các trường khai dưới đây
//     thay phép so tương ứng. Phải khai ít nhất một.
type lechAuth struct {
	ma         string // mã trong docs/intentional-diffs.md
	nestStatus int    // status golden Nest phải có
	goStatus   int    // status Go phải trả
	goMsg      string // msg Go phải trả
	// goVet: vết Go (sau ChuanVet) thay vết của golden; nil ⇒ so vết golden.
	goVet [][]string
	// doiIP {IP Nest, IP Go}: thay trong vết, key redisSau và audit của golden
	// trước khi so; golden phải còn IP Nest trong vết hay key.
	doiIP [2]string
	// goBoKhoa: key của redisSau golden mà Go không ghi (bỏ khỏi phép so dump);
	// golden phải còn các key đó.
	goBoKhoa []string
	// audit {số dòng Nest, số dòng Go} theo correlation_id: thay SoAudit bằng
	// phép đếm; golden phải có đúng số dòng Nest. nil ⇒ SoAudit.
	audit *[2]int
	// khongHangDoi: không kiểm hàng đợi (Go không phát phiên ở chỗ Nest phát).
	khongHangDoi bool
	// goKhongEcho: Go lỗi ở jsbody.Middleware (charset utf-16, ID-026) TRƯỚC
	// middleware correlation ⇒ không echo X-Correlation-ID, dù golden Nest
	// (201) có echo. Không đòi Go echo.
	goKhongEcho bool
	// goVetAnon (lát 2c, anonymize): vết Go dựng từ request thay goVet tĩnh —
	// "rong" (Go 500/401 trước guard, không lệnh Redis), "guard" (Go dừng ở Perm
	// trước SISMEMBER: GET×2, RL, GET×2), "guardPolicy" (Go dừng ở handler/
	// jsonLyDo sau Policies: thêm SISMEMBER perms:ADMIN). "" ⇒ dùng goVet.
	goVetAnon string
	// goKhongGhi (lát 2c, anonymize ID-024): status như nhau (500) nhưng Nest
	// scrub nạn nhân (ba câu rời: UPDATE tự commit) rồi lỗi ở INSERT audit /
	// bộ tuần tự / độ sâu, còn Go ROLLBACK không scrub. Go không ghi gì:
	// dbSauAnDanh = dòng nạn nhân TRƯỚC request (không phải dòng scrubbed của
	// golden), audit 0. redisSau và vết so golden như thường (hai bên đều chỉ
	// rate_limit của RateLimit, perms:ADMIN đã ấm). Chỉ dùng với mục anonymize.
	goKhongGhi bool
}

// lechCoChuYAuth: golden offline auth mà Go CỐ Ý trả khác Nest.
var lechCoChuYAuth = map[string]lechAuth{
	// Refresh token ký đúng mà thiếu sid: Nest ghép "undefined" vào key và thu
	// hồi sid undefined (+ audit); Go trả cùng 401 mà không chạm key phiên —
	// chỉ pipeline RateLimit đứng trước handler (spec SP2 §4.2). Thân, header,
	// không Set-Cookie, phần còn lại của redisSau, hàng đợi rỗng: như Nest.
	"auth-off-refresh-thieu-sid": {ma: "ID-028", nestStatus: http.StatusUnauthorized, goStatus: http.StatusUnauthorized,
		goMsg:    "Phiên đăng nhập đã bị thu hồi",
		goVet:    vetRateLimitAuth("10.121.0.7", "/api/v1/auth/refresh", 1791170430250),
		goBoKhoa: []string{"blocklist:sid:undefined"}, audit: &[2]int{1, 0}},
	// Cookie XSRF-TOKEN=j:"x" với header j:"x": cookie-parser đổi cookie thành
	// x ⇒ Nest 403; Go giữ chuỗi j: nguyên văn ⇒ bằng header ⇒ logout chạy hết
	// (spec SP2 §7.3, A24).
	"auth-off-logout-cookie-j": {ma: "ID-027", nestStatus: http.StatusForbidden, goStatus: http.StatusCreated,
		goMsg: "Đăng xuất thành công",
		goVet: vetDangXuatAuth("5b2c0000-0000-7000-8000-000000049962", "5b2c51d0-0000-4000-8000-000000001800",
			1791170431250, "899")},
	// Lát 2b (hợp đồng 2b §2 Task 10). Thân urlencoded: Nest parse (qs) ra
	// email, password ⇒ 201 và phát phiên; Go chỉ đọc JSON ⇒ thân Undefined ⇒
	// 400 lỗi field đầu — vết chỉ có RateLimit (và Lua TokenBucket với login);
	// Go không lấy sid, hex32 của hàng đợi.
	"auth-off-login-urlencoded": {ma: "ID-023", nestStatus: http.StatusCreated, goStatus: http.StatusBadRequest,
		goMsg: "Email không được để trống",
		goVet: slices.Concat(vetRateLimitAuth("10.121.0.52", "/api/v1/auth/login", 1791260025250),
			vetTBLoginAuth("10.121.0.52", 1791260025250)), khongHangDoi: true},
	"auth-off-register-urlencoded": {ma: "ID-023", nestStatus: http.StatusCreated, goStatus: http.StatusBadRequest,
		goMsg: "Email không được để trống", goVet: vetRateLimitAuth("10.121.0.66", "/api/v1/auth/register", 1791260039250),
		khongHangDoi: true},
	// Không X-Forwarded-For: Nest (nghe hai ngăn xếp) có req.ip ::ffff:127.0.0.1,
	// Go lấy host của socket 127.0.0.1 — khác ở key rate_limit, tb:login,
	// login_attempts:ip, cột ip_address và new_value.ip của audit; thân, header,
	// dbSau và mọi thứ khác như nhau (spec SP2 §12.2).
	"auth-off-login-khong-xff": {ma: "ID-005", nestStatus: http.StatusUnauthorized, goStatus: http.StatusUnauthorized,
		goMsg: "Email hoặc mật khẩu không chính xác", doiIP: [2]string{"::ffff:127.0.0.1", "127.0.0.1"}},
	// COMMIT lỗi (trigger hoãn): vết Redis, phiên mồ côi trong redisSau, không
	// user (dbSau rỗng), thân, header như Nest (NB-045); Nest ghi audit
	// user.registered TRƯỚC COMMIT nên có dòng, Go chỉ ghi sau COMMIT thành công
	// nên không (spec SP2 §12.3 bước 12).
	"auth-off-register-commit-loi": {ma: "ID-031", nestStatus: http.StatusInternalServerError,
		goStatus: http.StatusInternalServerError, goMsg: "Internal server error", audit: &[2]int{1, 0}},

	// ── Lát 2c: anonymize (spec SP2 §13.4.3) ──
	// urlencoded (ID-023): Nest parse qs ⇒ reason ⇒ 201 scrub; Go thân không
	// phải JSON ⇒ Undefined ⇒ 500 sau mọi guard (đã qua Policies).
	"auth-off-anonymize-urlencoded": {ma: "ID-023", nestStatus: http.StatusCreated, goStatus: http.StatusInternalServerError,
		goMsg: "Internal server error", goVetAnon: "guardPolicy"},
	// utf16 (ID-026): Nest giải utf-16 ⇒ 201; Go charset ngoài utf- ⇒ 500 ở
	// middleware, TRƯỚC guard (không lệnh Redis).
	"auth-off-anonymize-utf16": {ma: "ID-026", nestStatus: http.StatusCreated, goStatus: http.StatusInternalServerError,
		goMsg: "Internal server error", goVetAnon: "rong", goKhongEcho: true},
	// audit-loi, reason-nul, reason-surrogate, reason-proto-null, reason-type-rong,
	// reason-decimal-tag, reason-sau-*-50000 (ID-024): cùng 500. Nest scrub
	// (ba câu rời: UPDATE tự commit) rồi lỗi ở INSERT audit / bộ tuần tự / độ
	// sâu; Go ROLLBACK không scrub. Vết·redisSau·audit hai bên như nhau (chỉ
	// rate_limit, perms:ADMIN ấm, không huỷ phiên); chỉ dbSauAnDanh lệch.
	"auth-off-anonymize-audit-loi":              {ma: "ID-024", nestStatus: 500, goStatus: 500, goMsg: "Internal server error", goKhongGhi: true},
	"auth-off-anonymize-reason-nul":             {ma: "ID-024", nestStatus: 500, goStatus: 500, goMsg: "Internal server error", goKhongGhi: true},
	"auth-off-anonymize-reason-surrogate":       {ma: "ID-024", nestStatus: 500, goStatus: 500, goMsg: "Internal server error", goKhongGhi: true},
	"auth-off-anonymize-reason-proto-null":      {ma: "ID-024", nestStatus: 500, goStatus: 500, goMsg: "Internal server error", goKhongGhi: true},
	"auth-off-anonymize-reason-type-rong":       {ma: "ID-024", nestStatus: 500, goStatus: 500, goMsg: "Internal server error", goKhongGhi: true},
	"auth-off-anonymize-reason-decimal-tag":     {ma: "ID-024", nestStatus: 500, goStatus: 500, goMsg: "Internal server error", goKhongGhi: true},
	"auth-off-anonymize-reason-sau-mang-50000":  {ma: "ID-024", nestStatus: 500, goStatus: 500, goMsg: "Internal server error", goKhongGhi: true},
	"auth-off-anonymize-reason-sau-proto-50000": {ma: "ID-024", nestStatus: 500, goStatus: 500, goMsg: "Internal server error", goKhongGhi: true},
	// role-vang (ID-025): claim role vắng ⇒ Nest perms:undefined ⇒ 201 scrub;
	// Go RoleHopLe("") false ⇒ 500 ở Perm, trước SISMEMBER.
	"auth-off-anonymize-role-vang": {ma: "ID-025", nestStatus: http.StatusCreated, goStatus: http.StatusInternalServerError,
		goMsg: "Internal server error", goVetAnon: "guard"},
	// role-rong, role-null, role-thuong (ID-025): cùng 500. Nest SISMEMBER
	// perms:<chuỗi lạ>; Go RoleHopLe false ⇒ 500 ở Perm, không SISMEMBER (vết
	// lệch). Nạn nhân, audit, redisSau hai bên như nhau.
	"auth-off-anonymize-role-rong":   {ma: "ID-025", nestStatus: 500, goStatus: 500, goMsg: "Internal server error", goVetAnon: "guard"},
	"auth-off-anonymize-role-null":   {ma: "ID-025", nestStatus: 500, goStatus: 500, goMsg: "Internal server error", goVetAnon: "guard"},
	"auth-off-anonymize-role-thuong": {ma: "ID-025", nestStatus: 500, goStatus: 500, goMsg: "Internal server error", goVetAnon: "guard"},
	// role-so (ID-028): claim role là số ⇒ Verifier Go 401 trước ZADD; Nest
	// 500 ở Policies sau ZADD.
	"auth-off-anonymize-role-so": {ma: "ID-028", nestStatus: 500, goStatus: http.StatusUnauthorized,
		goMsg: "Token không hợp lệ", goVetAnon: "rong"},
	// reason-datetime, reason-decimal (ID-036): Nest giải DateTime/Decimal ⇒
	// 201 scrub; Go 500 ở jsonLyDo TRƯỚC UPDATE, sau Policies.
	"auth-off-anonymize-reason-datetime": {ma: "ID-036", nestStatus: http.StatusCreated, goStatus: http.StatusInternalServerError,
		goMsg: "Internal server error", goVetAnon: "guardPolicy"},
	"auth-off-anonymize-reason-decimal": {ma: "ID-036", nestStatus: http.StatusCreated, goStatus: http.StatusInternalServerError,
		goMsg: "Internal server error", goVetAnon: "guardPolicy"},
}

// thayIP: bản sao v (vết, dump hay audit của golden) với mọi chuỗi con cu
// thay bằng moi — đi qua JSON nên chạm cả key, đối số lệnh và new_value.
func thayIP[T any](t *testing.T, v T, cu, moi string) T {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var ra T
	if err := json.Unmarshal([]byte(strings.ReplaceAll(string(raw), cu, moi)), &ra); err != nil {
		t.Fatal(err)
	}
	return ra
}

// coChuoiCon: chuỗi s có trong một phần tử của vết hay một key của dump.
func coChuoiCon(vet [][]string, dump []authdiff.KhoaRedis, s string) bool {
	for _, l := range vet {
		if slices.ContainsFunc(l, func(x string) bool { return strings.Contains(x, s) }) {
			return true
		}
	}
	return slices.ContainsFunc(dump, func(k authdiff.KhoaRedis) bool { return strings.Contains(k.Key, s) })
}

// kiemLechAuth: golden còn mang đúng sai khác mà l đăng ký (chạy ở -short):
// status Nest; mục status khác nhau khai goVet và chỉ goVet, khongHangDoi;
// mục status như nhau khai ít nhất một phần thay, mỗi phần còn thấy trong
// golden — IP Nest của doiIP trong vết hay key, key goBoKhoa trong redisSau,
// đúng số dòng audit Nest, vết golden (sau ChuanVet) khác goVet hay khác vết
// goVetAnon dựng từ request, nạn nhân của goKhongGhi đã scrub trong golden.
// App offline đổi cách nghe, hay Nest thôi audit, thì đỏ ở đây thay vì xanh
// câm (TestKiemLechAuth_BatGoldenMatSaiKhac đột biến golden để khoá).
func kiemLechAuth(l lechAuth, rec golden.Record) []string {
	var ra []string
	if rec.Status != l.nestStatus {
		ra = append(ra, fmt.Sprintf("golden Nest %d, khai %d — Nest đổi hành vi? xem lại sai khác đã đăng ký", rec.Status, l.nestStatus))
	}
	coGoVet := l.goVet != nil || l.goVetAnon != ""
	if l.goStatus != l.nestStatus {
		if !coGoVet || l.doiIP != [2]string{} || l.goBoKhoa != nil || l.audit != nil || l.goKhongGhi {
			ra = append(ra, "status Go khác Nest: khai goVet/goVetAnon, và chỉ vậy, khongHangDoi (doiIP, goBoKhoa, audit, goKhongGhi không dùng)")
		}
		return ra
	}
	if !coGoVet && l.doiIP == [2]string{} && l.goBoKhoa == nil && l.audit == nil && !l.goKhongGhi {
		ra = append(ra, "status như nhau mà không khai phần nào thay phép so — không phải lệch, bỏ khỏi lechCoChuYAuth")
	}
	if l.doiIP != [2]string{} && !coChuoiCon(rec.VetRedis, rec.RedisSau, l.doiIP[0]) {
		ra = append(ra, fmt.Sprintf("doiIP: golden không còn %q trong vết hay key redisSau — sai khác đã mất?", l.doiIP[0]))
	}
	for _, k := range l.goBoKhoa {
		if !slices.ContainsFunc(rec.RedisSau, func(x authdiff.KhoaRedis) bool { return x.Key == k }) {
			ra = append(ra, fmt.Sprintf("goBoKhoa: redisSau của golden không có key %q", k))
		}
	}
	if l.audit != nil && len(rec.Audit) != l.audit[0] {
		ra = append(ra, fmt.Sprintf("audit: golden Nest có %d dòng, khai %d", len(rec.Audit), l.audit[0]))
	}
	if l.goVet != nil && reflect.DeepEqual(authdiff.ChuanVet(rec.VetRedis), l.goVet) {
		ra = append(ra, "goVet trùng vết của golden — không còn lệch vết")
	}
	// T9-m2 của review lát 2c: hai dạng lệch của anonymize cũng phải còn thấy.
	if l.goVetAnon != "" && reflect.DeepEqual(authdiff.ChuanVet(rec.VetRedis), vetAnonExpected(rec.Request, l.goVetAnon)) {
		ra = append(ra, fmt.Sprintf("goVetAnon %q trùng vết của golden — không còn lệch vết", l.goVetAnon))
	}
	if l.goKhongGhi && (len(rec.DbSauAnDanh) != 1 || rec.DbSauAnDanh[0].Deleted != 1 ||
		!strings.HasPrefix(rec.DbSauAnDanh[0].Email, "deleted-")) {
		ra = append(ra, "goKhongGhi: dbSauAnDanh của golden không còn là một dòng nạn nhân đã scrub (deleted 1, email "+
			"deleted-…) — Nest thôi scrub trước lỗi? sai khác đã mất")
	}
	return ra
}

// T9-m2 của review lát 2c: kiemLechAuth bắt được golden mất sai khác đã đăng
// ký — đột biến golden (trong bộ nhớ) của ít nhất ba mục lechCoChuYAuth sao
// cho sai khác biến mất: mỗi đột biến ⇒ kiemLechAuth báo. Chạy ở -short (chỉ
// đọc file).
func TestKiemLechAuth_BatGoldenMatSaiKhac(t *testing.T) {
	for _, c := range []struct {
		id, ten string
		sua     func(rec *golden.Record)
	}{
		{"auth-off-anonymize-role-rong", "goVetAnon guard: vết golden thành đúng vết Go", func(rec *golden.Record) {
			rec.VetRedis = vetAnonExpected(rec.Request, "guard")
		}},
		{"auth-off-anonymize-role-null", "goVetAnon guard: vết golden thành đúng vết Go", func(rec *golden.Record) {
			rec.VetRedis = vetAnonExpected(rec.Request, "guard")
		}},
		{"auth-off-anonymize-audit-loi", "goKhongGhi: Nest không scrub nạn nhân", func(rec *golden.Record) {
			rec.DbSauAnDanh[0].Deleted, rec.DbSauAnDanh[0].Email = 0, "sp2-anon-041@flashsale.test"
		}},
		{"auth-off-anonymize-reason-nul", "goKhongGhi: golden không còn dòng nạn nhân", func(rec *golden.Record) {
			rec.DbSauAnDanh = nil
		}},
		{"auth-off-anonymize-utf16", "status khác: Nest thành 500 như Go", func(rec *golden.Record) { rec.Status = 500 }},
		{"auth-off-refresh-thieu-sid", "goBoKhoa: redisSau mất key", func(rec *golden.Record) {
			rec.RedisSau = slices.DeleteFunc(slices.Clone(rec.RedisSau), func(k authdiff.KhoaRedis) bool {
				return k.Key == "blocklist:sid:undefined"
			})
		}},
	} {
		t.Run(c.id+": "+c.ten, func(t *testing.T) {
			l, co := lechCoChuYAuth[c.id]
			if !co {
				t.Fatalf("%s không có trong lechCoChuYAuth", c.id)
			}
			rec, err := golden.LoadAuthOffline(c.id)
			if err != nil {
				t.Fatal(err)
			}
			if loi := kiemLechAuth(l, rec); len(loi) != 0 {
				t.Fatalf("golden gốc đã lỗi: %q", loi)
			}
			c.sua(&rec)
			if loi := kiemLechAuth(l, rec); len(loi) == 0 {
				t.Errorf("đột biến %q: kiemLechAuth không báo — golden mất sai khác mà vẫn xanh câm", c.ten)
			}
		})
	}
}

// vetRateLimitAuth: pipeline RateLimit (60 s) của một request lúc ms, dạng
// ChuanVet (thành viên ZADD chỉ còn "<ms>-").
func vetRateLimitAuth(chuThe, path string, ms int64) [][]string {
	k := "rate_limit:" + chuThe + ":" + path
	return [][]string{
		{"ZREMRANGEBYSCORE", k, "0", fmt.Sprint(ms - 60000)}, {"ZCARD", k},
		{"ZADD", k, fmt.Sprint(ms), fmt.Sprint(ms) + "-"}, {"EXPIRE", k, "61"},
	}
}

// vetTBLoginAuth: lệnh Lua TokenBucket "login" (cap 5, rate 0.083, chi phí 1)
// của một request lúc ms, subject ip (spec SP2 §4.3 khối LOGIN).
func vetTBLoginAuth(ip string, ms int64) [][]string {
	return [][]string{{"EVALSHA", ratelimit.ShaLuaTokenBucket, "1", "tb:login:" + ip, "5", "0.083", "1", fmt.Sprint(ms)}}
}

// vetAnonExpected: vết Go kỳ vọng của mục anonymize lệch (lát 2c), dựng từ
// request — sid, uid (token.sub), path thô, dongHo. "rong" ⇒ Go 500/401 trước
// guard (jsbody charset, Verifier role không phải chuỗi) ⇒ không lệnh Redis;
// "guard" ⇒ Go dừng ở Perm (role khuyết/rỗng/null/ngoài enum) sau JWT·RL·JWT,
// trước SISMEMBER; "guardPolicy" ⇒ Go dừng ở handler/jsonLyDo sau Policies
// (perms:ADMIN ấm ⇒ một SISMEMBER). Dạng ChuanVet (thành viên ZADD "<ms>-").
func vetAnonExpected(r golden.Request, mode string) [][]string {
	if mode == "rong" {
		return nil // ChuanVet của vết rỗng trả nil
	}
	sid := r.Token.SID
	guard := [][]string{{"GET", "session:" + sid}, {"GET", "blocklist:sid:" + sid}}
	v := slices.Concat(guard, vetRateLimitAuth(r.Token.Sub, r.Path, r.DongHo), guard)
	if mode == "guardPolicy" {
		v = append(v, []string{"SISMEMBER", "perms:ADMIN", "user:anonymize"})
	}
	return v
}

// vetDangXuatAuth: vết logout thành công (spec SP2 §4.3 "LOGOUT"): Verifier,
// RateLimit theo uid, Verifier lượt hai, DEL, ZREM, blocklist EX ttl.
func vetDangXuatAuth(uid, sid string, ms int64, ttl string) [][]string {
	guard := [][]string{{"GET", "session:" + sid}, {"GET", "blocklist:sid:" + sid}}
	v := slices.Concat(guard, vetRateLimitAuth(uid, "/api/v1/auth/logout", ms), guard)
	return append(v, []string{"DEL", "session:" + sid, "refresh_token:" + sid}, []string{"ZREM", "user_sessions:" + uid, sid},
		[]string{"SET", "blocklist:sid:" + sid, "1", "EX", ttl})
}

// idGoldenAuthOffline: id các golden probe auth-offline, đã sắp xếp.
func idGoldenAuthOffline(t *testing.T) []string {
	t.Helper()
	ids, err := golden.IDs()
	if err != nil {
		t.Fatal(err)
	}
	var ra []string
	for _, id := range ids {
		rec, err := golden.Load(id)
		if err != nil {
			t.Fatal(err)
		}
		if rec.Request.LaGoldenAuthOffline() || strings.HasPrefix(id, golden.TienToAuthOffline) {
			ra = append(ra, id)
		}
	}
	return ra
}

// mucAuthOfflineSpec: mục golden offline của spec SP2 §11.5 và §12.5.3 bảng
// "Golden offline" (tên id do plan 2a Task 11 và hợp đồng 2b Task 10 chốt).
// Thiếu một mục là đỏ.
var mucAuthOfflineSpec = []string{
	"auth-off-refresh-ok", "auth-off-refresh-cung-giay", "auth-off-refresh-dung-lai", "auth-off-refresh-sau-logout",
	"auth-off-refresh-user-xoa", "auth-off-refresh-hs512-access", "auth-off-refresh-thieu-sid",
	"auth-off-refresh-duoi-phien", "auth-off-refresh-perms-vang", "auth-off-refresh-seller", "auth-off-refresh-admin",
	"auth-off-refresh-429", "auth-off-refresh-phien-hong", "auth-off-refresh-phien-so", "auth-off-refresh-created-chuoi",
	"auth-off-refresh-hex-hoa",
	"auth-off-logout-ok", "auth-off-logout-token-cu", "auth-off-logout-phien-ma", "auth-off-logout-lan-hai",
	"auth-off-logout-429", "auth-off-logout-khong-exp", "auth-off-logout-csrf-tu-sinh", "auth-off-logout-cookie-j",
	"auth-off-prod-refresh-ok", "auth-off-prod-logout-ok",
	// Lát 2b: spec SP2 §12.5.3 bảng "Golden offline", tên chốt ở hợp đồng 2b §2
	// Task 10 (27 login, 14 register, 2 production).
	"auth-off-login-ok", "auth-off-login-seller", "auth-off-login-admin", "auth-off-login-perms-vang", "auth-off-login-dem-cu",
	"auth-off-login-duoi-phien", "auth-off-login-user-khoa", "auth-off-login-sai-mat-khau", "auth-off-login-sai-dem-4",
	"auth-off-login-khong-co-user", "auth-off-login-email-hoa", "auth-off-login-khoa-email-that", "auth-off-login-khoa-email",
	"auth-off-login-khoa-ip", "auth-off-login-khoa-ca-hai", "auth-off-login-dem-hex", "auth-off-login-dem-la",
	"auth-off-login-429", "auth-off-login-tb-can", "auth-off-login-dto", "auth-off-login-email-surrogate",
	"auth-off-login-sau-mang-t1", "auth-off-login-sau-object-t1", "auth-off-login-sau-4000", "auth-off-login-sau-50000",
	"auth-off-login-urlencoded", "auth-off-login-khong-xff",
	"auth-off-register-ok", "auth-off-register-mat-khau-dai", "auth-off-register-perms-vang", "auth-off-register-ten-surrogate",
	"auth-off-register-email-quoted", "auth-off-register-email-unicode", "auth-off-register-email-hoa", "auth-off-register-trung",
	"auth-off-register-ten-nul", "auth-off-register-commit-loi", "auth-off-register-429", "auth-off-register-dto",
	"auth-off-register-email-surrogate", "auth-off-register-urlencoded",
	"auth-off-prod-login-ok", "auth-off-prod-register-ok",
	// Lát 2c: 59 golden offline anonymize (spec SP2 §13.4.3; hợp đồng 2c §2
	// Task 9). 201 (29), 4xx/5xx (13), lechCoChuY (17).
	"auth-off-anonymize-ok", "auth-off-anonymize-perms-lanh", "auth-off-anonymize-khong-phien",
	"auth-off-anonymize-ba-phien", "auth-off-anonymize-sid-mo-coi", "auth-off-anonymize-reason-vang",
	"auth-off-anonymize-reason-null", "auth-off-anonymize-reason-object", "auth-off-anonymize-reason-so-js",
	"auth-off-anonymize-reason-chuoi-la", "auth-off-anonymize-reason-proto", "auth-off-anonymize-reason-type-proto",
	"auth-off-anonymize-reason-type-proto-null", "auth-off-anonymize-reason-proto-type",
	"auth-off-anonymize-reason-constructor", "auth-off-anonymize-reason-raw-params",
	"auth-off-anonymize-reason-raw-params-tagged", "auth-off-anonymize-reason-giu-raw",
	"auth-off-anonymize-reason-cay-khong-duyet", "auth-off-anonymize-reason-mang-null", "auth-off-anonymize-cl0",
	"auth-off-anonymize-than-mang", "auth-off-anonymize-userid-hoa", "auth-off-anonymize-userid-ngoac",
	"auth-off-anonymize-userid-khong-gach", "auth-off-anonymize-userid-gach-la", "auth-off-anonymize-tu-anonymize",
	"auth-off-anonymize-admin-khac", "auth-off-anonymize-da-xoa",
	"auth-off-anonymize-than-ngoac", "auth-off-anonymize-khong-ton-tai", "auth-off-anonymize-userid-khong-uuid",
	"auth-off-anonymize-userid-cach-dau", "auth-off-anonymize-than-text-plain", "auth-off-anonymize-than-khong-ct",
	"auth-off-anonymize-trung-email", "auth-off-anonymize-log-tostring", "auth-off-anonymize-user-403",
	"auth-off-anonymize-seller-403", "auth-off-anonymize-thieu-csrf", "auth-off-anonymize-sau-logout",
	"auth-off-anonymize-429",
	"auth-off-anonymize-urlencoded", "auth-off-anonymize-utf16", "auth-off-anonymize-audit-loi",
	"auth-off-anonymize-reason-nul", "auth-off-anonymize-reason-surrogate", "auth-off-anonymize-reason-proto-null",
	"auth-off-anonymize-reason-type-rong", "auth-off-anonymize-reason-decimal-tag",
	"auth-off-anonymize-reason-sau-mang-50000", "auth-off-anonymize-reason-sau-proto-50000",
	"auth-off-anonymize-role-vang", "auth-off-anonymize-role-rong", "auth-off-anonymize-role-null",
	"auth-off-anonymize-role-thuong", "auth-off-anonymize-role-so", "auth-off-anonymize-reason-datetime",
	"auth-off-anonymize-reason-decimal",
}

// Chạy cả ở -short (chỉ đọc file): requests.yaml và golden offline khớp nhau
// hai chiều (request của golden = mục requests.yaml, trừ token.sha256 do lượt
// chụp ghi); golden đọc STRICT và qua luật bản ghi (golden.LoadAuthOffline);
// đủ mục của spec §11.5; lechCoChuYAuth trỏ golden có thật với đúng
// nestStatus; token dựng lại từ request.token (HeaderPayload + testauth.KyTho,
// secret CI) trùng sha256 mà Nest đã nhận.
func TestGoldenAuthOffline_KhopRequestsYAMLVaToken(t *testing.T) {
	reqs, err := golden.YeuCauChup()
	if err != nil {
		t.Fatal(err)
	}
	khai := map[string]golden.Request{}
	for _, r := range reqs {
		if r.LaGoldenAuthOffline() {
			khai[r.ID] = r
		}
	}
	ids := idGoldenAuthOffline(t)
	for _, id := range slices.Sorted(maps.Keys(khai)) {
		if !slices.Contains(ids, id) {
			t.Errorf("requests.yaml khai %q nhưng chưa có golden — chụp bằng CHI_MUC=%s ./scripts/capture-golden.sh", id,
				golden.NhomChupAuthOffline(id))
		}
	}
	for _, id := range ids {
		rec, err := golden.LoadAuthOffline(id)
		if err != nil {
			t.Errorf("%v", err)
			continue
		}
		r, co := khai[id]
		if !co {
			t.Errorf("golden %q không có mục trong requests.yaml", id)
			continue
		}
		g := rec.Request
		if g.Token != nil && r.Token != nil {
			tk := *g.Token
			tk.Sha256 = ""
			g.Token = &tk
		}
		if a, b := jsonRequest(t, g), jsonRequest(t, r); a != b {
			t.Errorf("golden %q ghi request khác requests.yaml (trừ token.sha256) — chụp lại:\n  golden: %s\n  yaml:   %s", id, a, b)
		}
		if tk := rec.Request.Token; tk != nil {
			tok := dungTokenGia(t, *tk)
			if bamHex(tok) != tk.Sha256 {
				t.Errorf("golden %q: token dựng lại từ request.token có sha256 %s, Nest đã nhận %s", id, bamHex(tok), tk.Sha256)
			}
		}
	}
	for _, id := range mucAuthOfflineSpec {
		if !slices.Contains(ids, id) {
			t.Errorf("thiếu golden offline %q của spec SP2 §11.5, §12.5.3", id)
		}
	}
	for _, id := range ids {
		if !slices.Contains(mucAuthOfflineSpec, id) {
			t.Errorf("golden offline %q không thuộc bảng của spec (mucAuthOfflineSpec) — thêm tên hay bỏ golden", id)
		}
	}
	for id, l := range lechCoChuYAuth {
		rec, err := golden.Load(id)
		switch {
		case err != nil:
			t.Errorf("lechCoChuYAuth[%q] (%s): %v", id, l.ma, err)
		case !rec.Request.LaGoldenAuthOffline():
			t.Errorf("lechCoChuYAuth[%q] (%s) không phải golden offline auth", id, l.ma)
		default:
			for _, s := range kiemLechAuth(l, rec) {
				t.Errorf("lechCoChuYAuth[%q] (%s): %s", id, l.ma, s)
			}
		}
	}
}

// jsonRequest: request ở dạng JSON có thứ tự trường cố định, để so hai nguồn.
func jsonRequest(t *testing.T, r golden.Request) string {
	t.Helper()
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// dungTokenGia ký lại token của request.token bằng secret CI (hợp đồng 2a §0
// "Secret": golden offline không bao giờ dùng secret dev).
func dungTokenGia(t *testing.T, tk golden.TokenGia) string {
	t.Helper()
	secret, err := tk.Secret(secretCIAccess, secretCIRefresh)
	if err != nil {
		t.Fatal(err)
	}
	h, p := tk.HeaderPayload()
	tok, err := testauth.KyTho(tk.Alg, secret, h, p)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// hangDoiGo: SinhSID / SinhHex32 của replay — cấp lần lượt giá trị của golden;
// hết hàng thì ghi lỗi.
type hangDoiGo struct {
	mu   sync.Mutex
	ds   []string
	loi  []string
	ten  string
	dung int
}

func (h *hangDoiGo) sinh() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.dung >= len(h.ds) {
		h.loi = append(h.loi, fmt.Sprintf("%s gọi lần %d khi hàng đợi chỉ có %d", h.ten, h.dung+1, len(h.ds)))
		h.dung++
		return ""
	}
	h.dung++
	return h.ds[h.dung-1]
}

func (h *hangDoiGo) kiem() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	ra := slices.Clone(h.loi)
	if h.dung < len(h.ds) {
		ra = append(ra, fmt.Sprintf("%s: dùng %d/%d giá trị của hàng đợi", h.ten, h.dung, len(h.ds)))
	}
	return ra
}

// moiTruongAuthOffline: database test và pool dùng chung cho mọi golden; mật
// khẩu của lượt (thay dấu «matkhau», «matkhau-dai»; đặt cho mọi dòng seed).
type moiTruongAuthOffline struct {
	db      *testdb.DB
	pool    *pgxpool.Pool
	matKhau string
}

func moAuthOffline(t *testing.T) *moiTruongAuthOffline {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	testdb.NapSeed(t, db, "rbac.sql")
	testdb.NapSeed(t, db, "auth-seed.sql")
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	t.Cleanup(pool.Close)
	mk, err := authdiff.MatKhauNgauNhien()
	if err != nil {
		t.Fatal(err)
	}
	return &moiTruongAuthOffline{db: db, pool: pool, matKhau: mk}
}

// mauTenDBThuAuth: database test của test/testdb — chỉ ở đó mới được tạo
// trigger thử, đổi default cột id, xoá user ngoài seed (hợp đồng 2b §0).
var mauTenDBThuAuth = regexp.MustCompile(`^schema_selftest_[0-9a-f]{12}$`)

// idSeedAuth: id của mọi dòng test/testdb/seed/auth-seed.sql (đọc từ file,
// như xoaUserNgoaiSeed của app offline).
func idSeedAuth(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile(testdb.DuongDanSeed("auth-seed.sql"))
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range regexp.MustCompile(`(?m)^\s*\('([0-9a-f-]{36})',`).FindAllStringSubmatch(string(raw), -1) {
		ids = append(ids, m[1])
	}
	if len(ids) == 0 {
		t.Fatal("không đọc được id nào trong auth-seed.sql")
	}
	return ids
}

// datLaiDBAuthOffline: đầu mỗi golden, như datLaiDB của app offline — xoá
// trigger thử của commitLoi, trả default cột id về public.uuid_generate_v7()
// (idUserMoi), xoá user ngoài seed, nạp lại auth-seed.sql (sau khi xoá: user
// ngoài seed mang email của dòng seed đã xoá sẽ chặn INSERT của seed), rồi
// DatMatKhauSeed(mật khẩu lượt, cost).
func datLaiDBAuthOffline(t *testing.T, m *moiTruongAuthOffline, cost int) {
	t.Helper()
	ctx := context.Background()
	if !mauTenDBThuAuth.MatchString(m.db.Ten) {
		t.Fatalf("database %q không phải database test", m.db.Ten)
	}
	for _, cau := range []string{
		"DROP TRIGGER IF EXISTS thu_2b_commit_loi ON iam.users",
		"DROP FUNCTION IF EXISTS public.thu_2b_commit_loi()",
		// Lát 2c: trigger INSERT audit lỗi (auditLoi) và audit của mục trước —
		// anonymize đọc audit theo (action, entity_id), dòng mục trước không lẫn.
		"DROP TRIGGER IF EXISTS thu_2c_audit_loi ON platform.audit_logs",
		"DROP FUNCTION IF EXISTS public.thu_2c_audit_loi()",
		"DELETE FROM platform.audit_logs",
		"ALTER TABLE iam.users ALTER COLUMN id SET DEFAULT public.uuid_generate_v7()",
	} {
		if _, err := m.db.Conn.Exec(ctx, cau); err != nil {
			t.Fatalf("%s: %v", cau, err)
		}
	}
	if _, err := m.db.Conn.Exec(ctx, "DELETE FROM iam.users WHERE NOT (id = ANY($1::text[]::uuid[]))", idSeedAuth(t)); err != nil {
		t.Fatalf("xoá user ngoài seed: %v", err)
	}
	testdb.NapSeed(t, m.db, "auth-seed.sql")
	if err := authdiff.DatMatKhauSeed(ctx, m.pool, m.matKhau, cost); err != nil {
		t.Fatal(err)
	}
}

// datLaiDBAuthOffline xoá user ngoài seed TRƯỚC khi nạp lại auth-seed.sql
// (như datLaiDB của app offline): user ngoài seed mang email của một dòng
// seed đã xoá không được chặn INSERT của seed (unique email); sau đặt lại,
// dòng seed về đúng id, user ngoài seed không còn.
func TestDatLaiDBAuthOffline_XoaUserNgoaiSeedTruoc(t *testing.T) {
	m := moAuthOffline(t)
	ctx := context.Background()
	for _, cau := range []string{
		"DELETE FROM iam.users WHERE id = '5b2c0000-0000-7000-8000-000000049946'",
		"INSERT INTO iam.users (id, email, password, name, role, status, deleted, created_at, updated_at) VALUES " +
			"('5b2c0000-0000-7000-8000-00000000d4a1', 'user_049946@flashsale.com', 'giu-cho', 'ngoai seed', 'USER', 1, 0, now(), now())",
	} {
		if _, err := m.db.Conn.Exec(ctx, cau); err != nil {
			t.Fatalf("%s: %v", cau, err)
		}
	}
	datLaiDBAuthOffline(t, m, 4)
	var id string
	if err := m.db.Conn.QueryRow(ctx, "SELECT id::text FROM iam.users WHERE email = 'user_049946@flashsale.com'").Scan(&id); err != nil {
		t.Fatal(err)
	}
	var thua int
	if err := m.db.Conn.QueryRow(ctx, "SELECT count(*) FROM iam.users WHERE id = '5b2c0000-0000-7000-8000-00000000d4a1'").Scan(&thua); err != nil {
		t.Fatal(err)
	}
	if id != "5b2c0000-0000-7000-8000-000000049946" || thua != 0 {
		t.Errorf("sau datLaiDBAuthOffline: email seed có id %s (muốn …049946), user ngoài seed còn %d dòng", id, thua)
	}
}

// TestDatLaiDBAuthOffline_XoaAuditVaTriggerAuditLoi: datLaiDBAuthOffline (đầu
// mỗi golden) xoá sạch platform.audit_logs và trigger INSERT audit lỗi
// (auditLoi) của mục trước (lát 2c, spec SP2 §13.4.3): anonymize đọc audit theo
// (action, entity_id), dòng mục trước không được lẫn. Chốt "chỉ database test"
// (mauTenDBThuAuth) khoá ở TestMauTenDBThuAuth (T9-m5 của review lát 2c: tên cũ
// "…ChiDBThu" nói quá điều test này kiểm). Skip -short.
func TestDatLaiDBAuthOffline_XoaAuditVaTriggerAuditLoi(t *testing.T) {
	m := moAuthOffline(t)
	ctx := context.Background()
	if !mauTenDBThuAuth.MatchString(m.db.Ten) {
		t.Fatalf("database %q không phải database test — datLaiDBAuthOffline chỉ chạy ở đó", m.db.Ten)
	}
	// Mục trước để lại: một dòng audit và trigger auditLoi.
	apDbTruoc(t, m, "auditLoi")
	if _, err := m.db.Conn.Exec(ctx, "ALTER TABLE platform.audit_logs DISABLE TRIGGER thu_2c_audit_loi"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.db.Conn.Exec(ctx,
		"INSERT INTO platform.audit_logs (user_id, action, entity_type, entity_id, created_at) "+
			"VALUES (NULL, 'user.anonymized', 'User', '5b2c0000-0000-7000-8000-00000000b001', now())"); err != nil {
		t.Fatal(err)
	}
	datLaiDBAuthOffline(t, m, 4)
	var soAudit, soTrigger int
	if err := m.db.Conn.QueryRow(ctx, "SELECT count(*) FROM platform.audit_logs").Scan(&soAudit); err != nil {
		t.Fatal(err)
	}
	if err := m.db.Conn.QueryRow(ctx,
		"SELECT count(*) FROM pg_trigger WHERE tgname = 'thu_2c_audit_loi'").Scan(&soTrigger); err != nil {
		t.Fatal(err)
	}
	if soAudit != 0 || soTrigger != 0 {
		t.Errorf("sau datLaiDBAuthOffline: %d dòng audit (muốn 0), %d trigger auditLoi (muốn 0)", soAudit, soTrigger)
	}
}

// TestMauTenDBThuAuth: chốt của datLaiDBAuthOffline (xoá audit, user ngoài
// seed, đổi default cột id, tạo trigger thử) chỉ nhận database của test/testdb
// — schema_selftest_<12 hex thường>, đúng cả chuỗi. Hàm thuần.
func TestMauTenDBThuAuth(t *testing.T) {
	for _, c := range []struct {
		ten string
		qua bool
	}{
		{"schema_selftest_0123456789ab", true},
		{"flash_sale", false},
		{"schema_selftest_0123456789AB", false},
		{"schema_selftest_0123456789a", false},
		{"schema_selftest_0123456789abc", false},
		{"x_schema_selftest_0123456789ab", false},
		{"schema_selftest_0123456789ab ", false},
		{"", false},
	} {
		if got := mauTenDBThuAuth.MatchString(c.ten); got != c.qua {
			t.Errorf("mauTenDBThuAuth(%q) = %v, muốn %v", c.ten, got, c.qua)
		}
	}
}

// apDbTruoc áp một phần tử dbTruoc của golden lên database test (dạng ở
// golden.mauDbTruoc; tên cột của suaUser là status, deleted, password).
func apDbTruoc(t *testing.T, m *moiTruongAuthOffline, d string) {
	t.Helper()
	ctx := context.Background()
	lenh, sau, _ := strings.Cut(d, " ")
	var err error
	switch lenh {
	case "xoaUser":
		_, err = m.db.Conn.Exec(ctx, "DELETE FROM iam.users WHERE id = $1::text::uuid", sau)
	case "suaUser":
		phan := strings.Fields(sau)
		cot, ts := []string{}, []any{phan[0]}
		for _, kv := range phan[1:] {
			k, v, _ := strings.Cut(kv, "=")
			if k == "status" || k == "deleted" {
				n, e := strconv.Atoi(v)
				if e != nil {
					t.Fatalf("dbTruoc %q: %v", d, e)
				}
				ts = append(ts, n)
			} else {
				ts = append(ts, v)
			}
			if k == "role" {
				cot = append(cot, fmt.Sprintf(`role = $%d::iam."Role"`, len(ts)))
			} else {
				cot = append(cot, fmt.Sprintf("%s = $%d", k, len(ts)))
			}
		}
		_, err = m.db.Conn.Exec(ctx, "UPDATE iam.users SET "+strings.Join(cot, ", ")+" WHERE id = $1::text::uuid", ts...)
	case "auditLoi":
		// Lát 2c (spec SP2 §13.4.3): trigger INSERT audit lỗi (cùng câu với app
		// offline). Sống tới hết golden; datLaiDBAuthOffline của golden kế dọn.
		if _, err = m.db.Conn.Exec(ctx, `CREATE FUNCTION public.thu_2c_audit_loi() RETURNS trigger LANGUAGE plpgsql
  AS $$ BEGIN RAISE EXCEPTION 'thu 2c: audit loi'; END $$`); err == nil {
			_, err = m.db.Conn.Exec(ctx, `CREATE TRIGGER thu_2c_audit_loi BEFORE INSERT ON platform.audit_logs
  FOR EACH ROW EXECUTE FUNCTION public.thu_2c_audit_loi()`)
		}
	case "idUserMoi":
		if !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`).MatchString(sau) {
			t.Fatalf("dbTruoc %q: uuid sai dạng", d)
		}
		_, err = m.db.Conn.Exec(ctx, "ALTER TABLE iam.users ALTER COLUMN id SET DEFAULT '"+sau+"'::uuid")
	case "commitLoi":
		// Constraint trigger hoãn của spec SP2 §12.5.4 (cùng câu với app offline).
		if _, err = m.db.Conn.Exec(ctx, `CREATE FUNCTION public.thu_2b_commit_loi() RETURNS trigger LANGUAGE plpgsql
  AS $$ BEGIN RAISE EXCEPTION 'thu 2b: commit loi'; END $$`); err == nil {
			_, err = m.db.Conn.Exec(ctx, `CREATE CONSTRAINT TRIGGER thu_2b_commit_loi AFTER INSERT ON iam.users
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION public.thu_2b_commit_loi()`)
		}
	default:
		t.Fatalf("dbTruoc %q: thao tác lạ", d)
	}
	if err != nil {
		t.Fatalf("dbTruoc %q: %v", d, err)
	}
}

// truongThan: trường chuỗi ten của thân request (đã thay dấu) — cùng luật với
// truongThan của p-auth-offline.mjs: thân JSON object ⇒ giá trị khi là chuỗi;
// thân không phải JSON ⇒ tham số đầu tiên dạng urlencoded.
func truongThan(than []byte, ten string) (string, bool) {
	if than == nil {
		return "", false
	}
	var v any
	if err := json.Unmarshal(than, &v); err == nil {
		m, _ := v.(map[string]any)
		s, ok := m[ten].(string)
		return s, ok
	}
	q, _ := url.ParseQuery(string(than))
	if vs := q[ten]; len(vs) > 0 {
		return vs[0], true
	}
	return "", false
}

// TestGoldenAuthOffline_ReplayRouterThat: mọi golden offline auth trên router
// thật (xem đầu file). Skip khi -short (cần Postgres và Redis DB 15).
func TestGoldenAuthOffline_ReplayRouterThat(t *testing.T) {
	testredis.DB15(t) // Skip khi -short; khoá DB 15 cho cả lượt, mỗi golden FLUSHDB lại
	ids := idGoldenAuthOffline(t)
	if len(ids) == 0 {
		// Fatal, không Skip: SKIP ở job integration trông như xanh trong khi không
		// golden nào được replay.
		t.Fatal("không có golden offline auth nào — chụp từng nhóm: CHI_MUC=auth-off-{refresh,logout,login,register}- và " +
			"auth-off-prod-{refresh,logout,login,register}- ./scripts/capture-golden.sh (không CHI_MUC=auth-off- trơn)")
	}
	m := moAuthOffline(t)
	for _, id := range ids {
		t.Run(id, func(t *testing.T) { replayAuthOffline(t, m, id) })
	}
}

func replayAuthOffline(t *testing.T, m *moiTruongAuthOffline, id string) {
	ctx := context.Background()
	rec, err := golden.LoadAuthOffline(id)
	if err != nil {
		t.Fatal(err)
	}
	r := rec.Request

	// Database: đặt lại như app offline, rồi thao tác DB của bước dựng. Golden
	// 2a không ghi bcryptRounds: app offline lúc đó băm cost 10.
	cost := rec.BcryptRounds
	if cost == 0 {
		cost = 10
	}
	datLaiDBAuthOffline(t, m, cost)
	for _, d := range rec.DbTruoc {
		apDbTruoc(t, m, d)
	}
	// Redis DB 15: Lua TokenBucket nạp sẵn như onModuleInit của Nest, rồi trạng
	// thái sau các bước dựng của Nest.
	rdb := testredis.DB15(t)
	napLuaTB(t, rdb)
	if err := authdiff.NapRedis(ctx, rdb, rec.RedisTruoc); err != nil {
		t.Fatalf("nạp redisTruoc: %v", err)
	}
	vet := testredis.GhiVet(rdb)

	moc := time.UnixMilli(r.DongHo).UTC()
	sid := &hangDoiGo{ten: "SinhSID"}
	hex32 := &hangDoiGo{ten: "SinhHex32"}
	if r.HangDoi != nil {
		sid.ds, hex32.ds = r.HangDoi.UUID, r.HangDoi.Hex32
	}
	var cho []func(context.Context) error
	d := voiObsMoi(testDeps())
	cfg := *d.Cfg
	cfg.Env, cfg.JWTSecret, cfg.JWTRefreshSecret = "development", secretCIAccess, secretCIRefresh
	cfg.BcryptRounds = float64(cost)
	if r.MoiTruongProduction() {
		cfg.Env = "production"
	}
	d.Cfg, d.Pool, d.Redis = &cfg, m.pool, rdb
	// Anonymize dùng rbac THẬT (guard.Perm → CoQuyen → SISMEMBER perms:<role>
	// trên Redis DB 15, dựng lại từ rbac.sql khi nguội) để vết trùng Nest —
	// khác checkerGia của testDeps (không chạm Redis). Route 2a/2b dùng q của
	// buildMux dù Quyen nil nên không đổi (spec SP2 §13.4.2; như moAnon Task 8).
	d.Quyen = nil
	d.Now = func() time.Time { return moc }
	d.SinhSID, d.SinhHex32 = sid.sinh, hex32.sinh
	d.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	d.ChoPha2 = func(_ string, f func(context.Context) error) { cho = append(cho, f) }
	h := buildRouter(d)

	// Request: thân (dấu mật khẩu thay bằng mật khẩu lượt) và header của
	// golden, token dựng lại (kiểm sha256 trước).
	than, err := r.ThanByte()
	if err != nil {
		t.Fatal(err)
	}
	than = authdiff.ThayDauMatKhau(than, m.matKhau)
	req := httptest.NewRequest(r.Method, r.Path, bytes.NewReader(than))
	if than == nil {
		req = httptest.NewRequest(r.Method, r.Path, nil)
		// POST/PUT/PATCH không thân: gửi Content-Length: 0 (client thật và proxy
		// đều vậy — Node http.request, net/http). httptest để ContentLength -1,
		// không có header CL ⇒ jsbody coi là không thân (Undefined, 500). Anonymize
		// là route đầu tiên mà khác biệt này đổi kết quả (cl0 ⇒ 201, spec SP2
		// §13.4); replay đặt CL0 cho POST/PUT/PATCH không thân (hợp đồng 2c §2
		// Task 9).
		if m := strings.ToUpper(r.Method); m == "POST" || m == "PUT" || m == "PATCH" {
			req.ContentLength = 0
			req.Header.Set("Content-Length", "0")
		}
	}
	req.RemoteAddr = "127.0.0.1:40000"
	coCT := false
	for k, v := range r.Headers {
		req.Header.Set(k, v)
		coCT = coCT || strings.EqualFold(k, "Content-Type")
	}
	// khongContentType (lát 2c, ca than-khong-ct): gửi thân mà KHÔNG tự thêm
	// Content-Type (như probe headerGui).
	if than != nil && !coCT && !r.KhongContentType {
		req.Header.Set("Content-Type", "application/json")
	}
	if tk := r.Token; tk != nil {
		tok := dungTokenGia(t, *tk)
		if bamHex(tok) != tk.Sha256 {
			t.Fatalf("token dựng lại có sha256 %s, golden ghi %s — không gửi", bamHex(tok), tk.Sha256)
		}
		if tk.Noi == "cookie" {
			req.Header.Set("Cookie", "refreshToken="+tok)
		} else {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
	}
	// Anonymize: chụp dòng nạn nhân TRƯỚC request (cho ca goKhongGhi: Go
	// ROLLBACK không scrub ⇒ dòng sau = dòng trước) và userId thô (entity_id
	// của audit).
	anon := r.LaAnonOff()
	var dbTruocAnon []authdiff.DongUserAD
	var idThoAnon string
	if anon {
		idThoAnon = userIDThoAnon(r.Path)
		if dbTruocAnon, err = authdiff.DocUserTheoID(ctx, m.pool, r.NanNhan, m.matKhau); err != nil {
			t.Fatal(err)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	for _, f := range cho {
		if err := f(ctx); err != nil {
			t.Fatalf("chờ bộ ghi audit: %v", err)
		}
	}
	vetGo := vet.Lay()
	l, lech := lechCoChuYAuth[id]
	// Anonymize lệch: vết Go dựng từ request (goVetAnon) thay goVet tĩnh.
	if lech && l.goVetAnon != "" {
		l.goVet = vetAnonExpected(r, l.goVetAnon)
	}
	// Hàng đợi phải dùng đúng hết — kể cả mục lechCoChuYAuth, trừ mục khai
	// khongHangDoi (Go không phát phiên ở chỗ Nest phát: urlencoded, ID-023).
	if !l.khongHangDoi {
		for _, s := range slices.Concat(sid.kiem(), hex32.kiem()) {
			t.Errorf("hàng đợi: %s", s)
		}
	}
	goBody := w.Body.Bytes()

	// Echo X-Correlation-ID (spec SP2 §14, §18 mục 8): header là volatile
	// trong golden chỉ vì request không gửi thì id sinh ngẫu nhiên. Golden
	// gửi giá trị tất định (cả 26 golden auth-off-*) ⇒ Go phải echo đúng giá
	// trị đó; không gửi ⇒ bỏ qua. Áp cả ca lechCoChuYAuth.
	// Chỉ đòi echo khi golden của Nest CÓ echo (X-Correlation-ID nằm trong
	// volatileHeaders). Ca 400 body-parser của anonymize (than-ngoac) dừng
	// TRƯỚC middleware correlation ở cả hai bên ⇒ golden không có header này ⇒
	// không đòi Go echo (spec SP2 §13.4.2 "400 trước guard").
	if cid := headerGolden(r, "X-Correlation-ID"); cid != "" && rec.VolatileSet()["x-correlation-id"] && !l.goKhongEcho {
		if got := w.Header().Values("X-Correlation-Id"); len(got) != 1 || got[0] != cid {
			t.Errorf("X-Correlation-ID response = %q, muốn echo đúng giá trị golden gửi %q", got, cid)
		}
	}

	if lech {
		t.Logf("%s: Nest %d; Go cố ý trả %d %q", l.ma, rec.Status, l.goStatus, l.goMsg)
		var env struct{ Msg string }
		_ = json.Unmarshal(goBody, &env)
		if w.Code != l.goStatus || env.Msg != l.goMsg {
			t.Errorf("Go trả %d %q, lechCoChuYAuth (%s) muốn %d %q; thân: %s", w.Code, env.Msg, l.ma, l.goStatus, l.goMsg, goBody)
		}
		if l.goStatus != l.nestStatus {
			// Go đi nhánh khác hẳn Nest: thân, Set-Cookie, dump, audit, dbSau của
			// golden không phải kỳ vọng của Go — vết goVet; anonymize thêm phía
			// Go không đổi trạng thái (anonKhongDoiTrangThai, T9-m1).
			if got := authdiff.ChuanVet(vetGo); !reflect.DeepEqual(got, l.goVet) {
				t.Errorf("vết Go (%s):\n  có:  %q\n  muốn: %q", l.ma, got, l.goVet)
			}
			if anon {
				anonKhongDoiTrangThai(t, m, rec, l, w.Header(), rdb, dbTruocAnon)
			}
			return
		}
		// Status như nhau: so đầy đủ dưới đây, chỉ phần khai được thay.
		if l.doiIP != [2]string{} {
			rec.VetRedis = thayIP(t, rec.VetRedis, l.doiIP[0], l.doiIP[1])
			rec.RedisSau = thayIP(t, rec.RedisSau, l.doiIP[0], l.doiIP[1])
			rec.Audit = thayIP(t, rec.Audit, l.doiIP[0], l.doiIP[1])
		}
		rec.RedisSau = slices.DeleteFunc(rec.RedisSau, func(k authdiff.KhoaRedis) bool { return slices.Contains(l.goBoKhoa, k.Key) })
	}

	if w.Code != rec.Status {
		t.Errorf("status Go %d, golden Nest %d; thân Go: %s", w.Code, rec.Status, goBody)
	}
	if bamHex(string(goBody)) != rec.ThanSha256 {
		var v any
		_ = json.Unmarshal(goBody, &v)
		if !reflect.DeepEqual(authdiff.BieuDienJWT(v), rec.Body) {
			t.Errorf("thân Go khác golden (so có cấu trúc, token theo {header, payload, sha256}):\n  Go:     %s\n  golden: %s",
				jsonGon(authdiff.BieuDienJWT(v)), jsonGon(rec.Body))
		} else {
			t.Errorf("thân Go cùng cấu trúc nhưng khác BYTE thân Nest (sha256 %s, golden %s): %s",
				bamHex(string(goBody)), rec.ThanSha256, goBody)
		}
	}
	// Header().Set/Add của Go canonical hoá tên; TokenBucket ghi thẳng map với
	// tên "X-RateLimit-*" (giữ chữ hoa như Nest trên dây) — dựng lại map
	// canonical như client HTTP đọc được, rồi mới so.
	hdr := http.Header{}
	for k, vs := range w.Header() {
		for _, v := range vs {
			hdr.Add(k, v)
		}
	}
	soSanhHeaderGolden(t, rec, hdr)
	for _, s := range authdiff.SoSetCookie(rec.SetCookie, authdiff.ChuanSetCookie(w.Header().Values("Set-Cookie")), false, time.Time{}) {
		t.Error(s)
	}
	muonVet := authdiff.ChuanVet(rec.VetRedis)
	if l.goVet != nil {
		muonVet = l.goVet
	}
	if g := authdiff.ChuanVet(vetGo); !reflect.DeepEqual(muonVet, g) {
		t.Errorf("vết lệnh Redis (sau ChuanVet) lệch:\n%s", soVetDong(muonVet, g))
	}
	sau, err := authdiff.DumpRedis(ctx, rdb)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range authdiff.SoDump(rec.RedisSau, sau, 3*time.Second) {
		t.Errorf("redisSau: %s", s)
	}
	// B2-M2 của review lát 2c: số dòng TOÀN platform.audit_logs của Go (bảng
	// xoá sạch đầu mỗi golden, bước dựng không chạy qua Go) bằng số dòng Nest
	// ghi — một dòng thừa ngoài bộ lọc (action, entity_id) hay correlation_id
	// cũng đỏ.
	soAuditMuon := len(rec.Audit)
	switch {
	case anon && l.goKhongGhi:
		soAuditMuon = 0
	case l.audit != nil:
		soAuditMuon = l.audit[1]
	}
	if n := demAuditToanBang(t, m); n != soAuditMuon {
		t.Errorf("platform.audit_logs của Go có %d dòng (toàn bảng), muốn %d", n, soAuditMuon)
	}
	if anon {
		// Anonymize: audit theo (action, entity_id), nạn nhân theo nanNhan.
		ds, err := authdiff.DocAuditAnDanh(ctx, m.pool, idThoAnon)
		if err != nil {
			t.Fatal(err)
		}
		dongGo, err := authdiff.DocUserTheoID(ctx, m.pool, r.NanNhan, m.matKhau)
		if err != nil {
			t.Fatal(err)
		}
		if l.goKhongGhi {
			// Go không scrub, không audit: dòng nạn nhân = dòng TRƯỚC request;
			// audit 0. redisSau, vết so golden như thường (ở trên).
			for _, s := range authdiff.SoDongUserAD(dbTruocAnon, dongGo) {
				t.Errorf("dbSauAnDanh (goKhongGhi, Go không scrub nên bằng dòng trước request): %s", s)
			}
			if len(ds) != 0 {
				t.Errorf("audit Go (goKhongGhi): %d dòng, muốn 0 (Go ROLLBACK không ghi audit)", len(ds))
			}
		} else {
			for _, s := range authdiff.SoDongUserAD(rec.DbSauAnDanh, dongGo) {
				t.Errorf("dbSauAnDanh: %s", s)
			}
			for _, s := range authdiff.SoAudit(rec.Audit, ds) {
				t.Error(s)
			}
		}
		return
	}
	ds, err := authdiff.DocAudit(ctx, m.pool, headerGolden(r, "X-Correlation-ID"), 0)
	if err != nil {
		t.Fatal(err)
	}
	if l.audit != nil {
		if len(ds) != l.audit[1] {
			t.Errorf("audit Go (%s): %d dòng, muốn %d (golden Nest %d)", l.ma, len(ds), l.audit[1], len(rec.Audit))
		}
	} else {
		for _, s := range authdiff.SoAudit(rec.Audit, ds) {
			t.Error(s)
		}
	}
	// dbSau: dòng iam.users của email trong thân (golden 2a không ghi ⇒ thân
	// không có email ⇒ cả hai rỗng).
	var dongGo []authdiff.DongUser
	if email, co := truongThan(than, "email"); co {
		thu, coMK := truongThan(than, "password")
		if !coMK {
			thu = m.matKhau
		}
		if dongGo, err = authdiff.DocUser(ctx, m.pool, email, thu); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range authdiff.SoDongUser(rec.DbSau, dongGo) {
		t.Errorf("dbSau: %s", s)
	}
}

// demAuditToanBang: count(*) toàn platform.audit_logs trên database test.
func demAuditToanBang(t *testing.T, m *moiTruongAuthOffline) int {
	t.Helper()
	var n int
	if err := m.pool.QueryRow(context.Background(), "SELECT count(*) FROM platform.audit_logs").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// anonKhongDoiTrangThai (T9-m1 của review lát 2c): mục anonymize mà Go cố ý
// trả status khác Nest (urlencoded, utf16, role-vang, role-so, reason-datetime,
// reason-decimal) — Go dừng trước UPDATE nên phía Go không đổi trạng thái:
// dòng nạn nhân bằng dòng TRƯỚC request (không scrub), 0 dòng audit toàn bảng,
// không Set-Cookie, header (trừ volatile) như golden Nest, Redis giữ nguyên
// redisTruoc ngoài key rate_limit:* của RateLimit (goVetAnon "rong": không lệnh
// Redis nào ⇒ giữ nguyên cả key RateLimit).
func anonKhongDoiTrangThai(t *testing.T, m *moiTruongAuthOffline, rec golden.Record, l lechAuth, h http.Header,
	rdb *goredis.Client, dbTruoc []authdiff.DongUserAD) {
	t.Helper()
	ctx := context.Background()
	dongGo, err := authdiff.DocUserTheoID(ctx, m.pool, rec.Request.NanNhan, m.matKhau)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range authdiff.SoDongUserAD(dbTruoc, dongGo) {
		t.Errorf("nạn nhân (%s, Go dừng trước UPDATE nên bằng dòng trước request): %s", l.ma, s)
	}
	if n := demAuditToanBang(t, m); n != 0 {
		t.Errorf("platform.audit_logs của Go có %d dòng (%s), muốn 0", n, l.ma)
	}
	if sc := h.Values("Set-Cookie"); len(sc) != 0 {
		t.Errorf("Go phát %d Set-Cookie (%s) — anonymize không phát cookie", len(sc), l.ma)
	}
	hdr := http.Header{}
	for k, vs := range h {
		for _, v := range vs {
			hdr.Add(k, v)
		}
	}
	soSanhHeaderGolden(t, rec, hdr)
	sau, err := authdiff.DumpRedis(ctx, rdb)
	if err != nil {
		t.Fatal(err)
	}
	truoc := rec.RedisTruoc
	if l.goVetAnon != "rong" {
		boRL := func(ds []authdiff.KhoaRedis) []authdiff.KhoaRedis {
			return slices.DeleteFunc(slices.Clone(ds), func(k authdiff.KhoaRedis) bool { return strings.HasPrefix(k.Key, "rate_limit:") })
		}
		truoc, sau = boRL(truoc), boRL(sau)
	}
	for _, s := range authdiff.SoDump(truoc, sau, 3*time.Second) {
		t.Errorf("Redis của Go (%s, chỉ RateLimit được ghi): %s", l.ma, s)
	}
}

// userIDThoAnon: segment userId thô (đã decode một lần như DecodePathParams /
// Express) của path anonymize — entity_id của audit, id key Redis.
func userIDThoAnon(path string) string {
	p := path
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	phan := strings.Split(p, "/")
	if len(phan) < 6 {
		return ""
	}
	seg := phan[4]
	if d, err := url.PathUnescape(seg); err == nil {
		return d
	}
	return seg
}

// headerGolden: giá trị header (tên không phân biệt hoa thường) của request.
func headerGolden(r golden.Request, ten string) string {
	for k, v := range r.Headers {
		if strings.EqualFold(k, ten) {
			return v
		}
	}
	return ""
}

func jsonGon(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

// soVetDong: hai vết theo từng dòng, đánh dấu dòng lệch.
func soVetDong(n, g [][]string) string {
	var b strings.Builder
	for i := range max(len(n), len(g)) {
		var dn, dg string
		if i < len(n) {
			dn = strings.Join(n[i], " ")
		}
		if i < len(g) {
			dg = strings.Join(g[i], " ")
		}
		dau := "  "
		if dn != dg {
			dau = "≠ "
		}
		fmt.Fprintf(&b, "%s%2d Nest: %s\n%s   Go:   %s\n", dau, i, catDai(dn), dau, catDai(dg))
	}
	return b.String()
}

func catDai(s string) string {
	if len(s) > 160 {
		return s[:160] + "…"
	}
	return s
}
