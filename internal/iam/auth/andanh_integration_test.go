package auth

// Integration test của anonymize ở mức package (lát 2c; spec SP2 §13.2,
// §13.4.6; hợp đồng soạn plan 2c §2 Task 7, §4 dòng 5): service.AnDanh THẬT
// (qua New: store, khối huỷ phiên, đồng hồ, logger) trên Postgres thật — database
// thử của poolAD, vết câu SQL và trạng thái giao dịch lúc trả kết nối (vetAD) —
// và Redis DB 15 thật (testredis.DB15, khoá file chung; vết testredis.GhiVet).
// Lệnh bị chèn lỗi (hookAD) dừng ở hook, KHÔNG tới Redis; nhánh "không Redis"
// chặn mọi lệnh (camRedisAD) và đòi vết rỗng. Đồng hồ dongHoAD đếm lần đọc.
// Skip khi -short.
//   - ID-024: TestAnDanh_InsertLoi_RollbackKhongScrubKhongRedis,
//     TestAnDanh_LyDoNem_RollbackKhongScrub, TestAnDanh_CommitLoi_KhongRedis,
//     TestAnDanh_RedisLoiSauCommit_Van201, TestAnDanh_UpdateKhongDong_500;
//   - ID-036: TestAnDanh_LyDoID036_RollbackKhongScrub;
//   - NB-053: TestAnDanh_UserIdHoa_ScrubMaKhongHuyPhien; NB-054:
//     TestAnDanh_TuAnonymize_HuyPhienChinhMinh (router dựng tay: Verifier,
//     RateLimit thật trên DB 15, Checker giả checkerThu);
//   - đua: TestAnDanh_HaiRequestDongThoi_HaiAudit (rào chắn ngay sau SELECT,
//     không ngủ).
//
// Thân reason của ca có trong corpus Task 2 (ly-do-node.jsonl) lấy từ đó
// (docCorpusLyDo); ca treo NB-058 không dùng ở đây.

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
	"github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

// ── Hạ tầng thử ─────────────────────────────────────────────────────────────

// dongHoAD: đồng hồ tiêm vào Deps.Now — lần đọc thứ i trả moc[i] (hết danh
// sách thì mốc cuối; chưa đặt thì dongHoThu), đếm số lần đọc.
type dongHoAD struct {
	mu  sync.Mutex
	moc []time.Time
	n   int
}

func (d *dongHoAD) now() time.Time {
	d.mu.Lock()
	defer d.mu.Unlock()
	i := min(d.n, len(d.moc)-1)
	d.n++
	if i < 0 {
		return dongHoThu()
	}
	return d.moc[i]
}

func (d *dongHoAD) dat(moc ...time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.moc, d.n = moc, 0
}

func (d *dongHoAD) soLan() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.n
}

// hookAD chèn lỗi TRƯỚC khi gửi: loi(l) khác nil ⇒ lệnh nhận lỗi đó và KHÔNG
// được gửi tới Redis (l: tên thường rồi tham số dạng chuỗi). Thêm SAU
// testredis.GhiVet nên vết vẫn ghi lệnh bị chặn. Pipeline đi thẳng (anonymize
// không dùng pipeline ngoài RateLimit).
type hookAD struct {
	mu  sync.Mutex
	loi func(l []string) error
}

func (h *hookAD) DialHook(next goredis.DialHook) goredis.DialHook { return next }

func (h *hookAD) ProcessHook(next goredis.ProcessHook) goredis.ProcessHook {
	return func(ctx context.Context, cmd goredis.Cmder) error {
		l := argsChuoi(cmd)
		l[0] = strings.ToLower(l[0])
		h.mu.Lock()
		f := h.loi
		h.mu.Unlock()
		if f != nil {
			if err := f(l); err != nil {
				cmd.SetErr(err)
				return err
			}
		}
		return next(ctx, cmd)
	}
}

func (h *hookAD) ProcessPipelineHook(next goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return next
}

func (h *hookAD) dat(f func(l []string) error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.loi = f
}

// camRedisAD: chặn mọi lệnh — nhánh phải không chạm Redis.
func camRedisAD(l []string) error { return fmt.Errorf("hookAD: không được gửi %v", l) }

// benAD: module iam/auth THẬT (New) trên database thử và Redis DB 15, cộng
// router dựng tay (CorrelationID, jsbody.Middleware, RoutePath rồi Mount dưới
// /api/v1) với guard.Set thật: Verifier, RateLimit 100/60 s trên cùng Redis,
// Checker giả checkerThu (ADMIN có mọi quyền).
type benAD struct {
	db     *testdb.DB
	pool   *pgxpool.Pool
	sql    *vetAD
	rdb    *goredis.Client
	vet    *testredis.Vet
	hook   *hookAD
	log    *ghiLog
	dongHo *dongHoAD
	svc    *service
	h      http.Handler
}

func moBenAD(t *testing.T) *benAD {
	t.Helper()
	db, pool, sql := poolAD(t, 3)
	rdb := testredis.DB15(t)
	b := &benAD{db: db, pool: pool, sql: sql, rdb: rdb, vet: testredis.GhiVet(rdb), hook: &hookAD{}, log: &ghiLog{},
		dongHo: &dongHoAD{}}
	rdb.AddHook(b.hook)
	cfg := cfgThu("test")
	lg := slog.New(b.log)
	gs := guard.Set{
		Verifier: authn.NewVerifier(cfg, rdb, b.dongHo.now),
		Limiter:  ratelimit.New(rdb, 100, time.Minute, lg, b.dongHo.now),
		TB:       ratelimit.NewTokenBucket(rdb, ratelimit.CauHinhTokenBucket(cfg), lg, b.dongHo.now),
		Quyen:    &checkerThu{},
	}
	m := New(Deps{Pool: pool, Redis: rdb, Guards: gs, Cfg: cfg, Now: b.dongHo.now, Logger: lg, DummyBcrypt: dummyThu(t)})
	b.svc = m.h.svc
	r := chi.NewRouter()
	r.Use(middleware.CorrelationID, jsbody.Middleware(lg), middleware.RoutePath)
	r.Route("/api/v1", m.Mount)
	b.h = r
	return b
}

// xoaVet xoá vết SQL, vết Redis, nhật ký log và đặt đồng hồ trước một lượt.
func (b *benAD) xoaVet(moc ...time.Time) {
	b.sql.xoaAD()
	b.vet.Xoa()
	b.log.mu.Lock()
	b.log.dong = nil
	b.log.mu.Unlock()
	b.dongHo.dat(moc...)
}

// anDanh gọi service.AnDanh với thân là văn bản JSON (như jsbody đã parse).
func (b *benAD) anDanh(t *testing.T, idTho, than string) error {
	t.Helper()
	v, err := jsbody.Parse([]byte(than))
	if err != nil {
		t.Fatalf("thân thử không phải JSON: %v", err)
	}
	return b.svc.AnDanh(context.Background(), idTho, v)
}

// vetRedis: vết từ lần xoaVet gần nhất, bỏ lệnh mức kết nối; member ZADD của
// rate_limit thành "<ms>-*".
func (b *benAD) vetRedis() []string {
	var ra []string
	for _, l := range b.vet.Lay() {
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

func kiemVetRedisAD(t *testing.T, got []string, muon ...string) {
	t.Helper()
	if !slices.Equal(got, muon) {
		t.Errorf("vết Redis:\n  %s\nmuốn:\n  %s", strings.Join(got, "\n  "), strings.Join(muon, "\n  "))
	}
}

// nanNhanTuAD: nạn nhân thứ n của file này (họ uuid …0000000f7NNN, chỉ trong
// database thử).
func nanNhanTuAD(n int) (id, email string) {
	return fmt.Sprintf("5b2c0000-0000-7000-8000-0000000f7%03x", n), fmt.Sprintf("nan-nhan-7-%d@andanh.test", n)
}

// emailADMuon: email ẩn danh tính độc lập với emailAnDanh
// (user-anonymization.service.ts:33: sha256 hex, 16 ký tự đầu).
func emailADMuon(email string) string {
	h := sha256.Sum256([]byte(email))
	return "deleted-" + hex.EncodeToString(h[:])[:16] + "@anonymized.local"
}

// datPhienAD ghi một phiên như Nest login (session JSON, zset điểm ms,
// refresh_token) cho uid, trên Redis DB 15, trước xoaVet.
func (b *benAD) datPhienAD(t *testing.T, uid, sid string, ms int64) {
	t.Helper()
	ctx := context.Background()
	for _, l := range [][]any{
		{"SET", "session:" + sid, fmt.Sprintf(`{"userId":%q,"role":"USER","createdAt":%d,"lastAuthAt":%d,"lastSeenAt":%d}`,
			uid, ms, ms, ms), "EX", "604800"},
		{"ZADD", "user_sessions:" + uid, ms, sid},
		{"SET", "refresh_token:" + sid, strings.Repeat("ab", 32), "EX", "604800"},
	} {
		if err := b.rdb.Do(ctx, l...).Err(); err != nil {
			t.Fatalf("%v: %v", l, err)
		}
	}
}

// coKhoa: key có trên Redis DB 15 (EXISTS, đọc).
func (b *benAD) coKhoa(t *testing.T, khoa string) bool {
	t.Helper()
	n, err := b.rdb.Exists(context.Background(), khoa).Result()
	if err != nil {
		t.Fatal(err)
	}
	return n == 1
}

// auditCua: dòng audit có entity_id = idTho.
func auditCua(t *testing.T, db *testdb.DB, idTho string) []dongAuditAD {
	t.Helper()
	var ra []dongAuditAD
	for _, d := range docAuditAD(t, db) {
		if d.entityID == idTho {
			ra = append(ra, d)
		}
	}
	return ra
}

// thanCorpusAD: thân (văn bản JSON) và dòng corpus của ca có id bắt đầu bằng
// tienTo (đúng một ca).
func thanCorpusAD(t *testing.T, ds []dongCorpusLyDo, tienTo string) (string, dongCorpusLyDo) {
	t.Helper()
	var gap []dongCorpusLyDo
	for _, d := range ds {
		if strings.HasPrefix(d.ID, tienTo) {
			gap = append(gap, d)
		}
	}
	if len(gap) != 1 {
		t.Fatalf("corpus: %d ca có id bắt đầu %q, muốn 1", len(gap), tienTo)
	}
	b, err := base64.StdEncoding.DecodeString(gap[0].ThanB64)
	if err != nil {
		t.Fatal(err)
	}
	return string(b), gap[0]
}

// kiemLoi500AD: err là lỗi 500 "Internal server error" của httpx.Fail.
func kiemLoi500AD(t *testing.T, err error) {
	t.Helper()
	if st, msg := httpx.StatusFor(err); err == nil || st != http.StatusInternalServerError || msg != "Internal server error" {
		t.Errorf("AnDanh = %v ⇒ (%d, %q), muốn 500 Internal server error", err, st, msg)
	}
}

// taoTriggerAD tạo hàm RAISE EXCEPTION (P0001) và trigger thử trên
// platform.audit_logs — CHỈ khi database là database thử (kiểm tên lúc tạo và
// current_database()) — và gỡ trong t.Cleanup. khaiBao là phần "CREATE …"
// trước "FOR EACH ROW", phải nhắc đúng tên ten và bảng platform.audit_logs.
func taoTriggerAD(t *testing.T, db *testdb.DB, ten, khaiBao string) {
	t.Helper()
	ctx := context.Background()
	var cur string
	if err := db.Conn.QueryRow(ctx, `SELECT current_database()`).Scan(&cur); err != nil {
		t.Fatal(err)
	}
	if !mauTenDBThuStore.MatchString(db.Ten) || cur != db.Ten {
		t.Fatalf("database %q (%q) không phải database thử — không tạo trigger", db.Ten, cur)
	}
	for _, cau := range []string{
		`CREATE FUNCTION public.` + ten + `() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION '` + ten +
			`'; END $$`,
		`CREATE ` + khaiBao + ` FOR EACH ROW EXECUTE FUNCTION public.` + ten + `()`,
	} {
		if _, err := db.Conn.Exec(ctx, cau); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		for _, cau := range []string{`DROP TRIGGER ` + ten + ` ON platform.audit_logs`, `DROP FUNCTION public.` + ten + `()`} {
			if _, err := db.Conn.Exec(context.Background(), cau); err != nil {
				t.Errorf("%s: %v", cau, err)
			}
		}
	})
}

// khoBocAD bọc kho thật: sauSelect chạy ngay sau userChoAnDanh THẬT (trong
// goroutine của request), truocUpdate ngay trước anDanhUser THẬT.
type khoBocAD struct {
	khoUser
	sauSelect   func(email string, deleted int32)
	truocUpdate func()
}

func (k *khoBocAD) batDauAnDanh(ctx context.Context) (txAnDanh, error) {
	tx, err := k.khoUser.batDauAnDanh(ctx)
	if err != nil {
		return nil, err
	}
	return &txBocAD{txAnDanh: tx, k: k}, nil
}

type txBocAD struct {
	txAnDanh
	k *khoBocAD
}

func (x *txBocAD) userChoAnDanh(ctx context.Context, idTho string) (string, int32, bool, error) {
	email, deleted, co, err := x.txAnDanh.userChoAnDanh(ctx, idTho)
	if x.k.sauSelect != nil {
		x.k.sauSelect(email, deleted)
	}
	return email, deleted, co, err
}

func (x *txBocAD) anDanhUser(ctx context.Context, idTho, emailMoi string, luc time.Time) (int64, error) {
	if x.k.truocUpdate != nil {
		x.k.truocUpdate()
	}
	return x.txAnDanh.anDanhUser(ctx, idTho, emailMoi, luc)
}

// mocAD: sáu mốc đồng hồ riêng (giây khác nhau, phần dưới ms khác 0 để thấy
// phép cắt ms).
func mocAD() []time.Time {
	ra := make([]time.Time, 6)
	for i := range ra {
		ra[i] = time.UnixMilli(msThu + int64(i)*1000).Add(999_999 * time.Nanosecond).UTC()
	}
	return ra
}

// gioDB: mốc dạng PG lưu ("YYYY-MM-DD HH:MI:SS.mmm"), đã cắt ms.
func gioDB(t time.Time) string { return t.UTC().Format("2006-01-02 15:04:05.000") }

// ── ID-024 ──────────────────────────────────────────────────────────────────

// INSERT audit lỗi (spec SP2 §13.2 bước 6; ID-024; Review Focus dòng 5): trigger
// BEFORE INSERT RAISE (P0001, lỗi hạ tầng như c01), NUL (a18, g14: 22P05) và
// surrogate lẻ (a19: 22P02) của corpus ⇒ 500, ROLLBACK cả UPDATE rồi mới trả
// kết nối: nạn nhân KHÔNG bị scrub, không audit, KHÔNG lệnh Redis nào (phiên
// của nạn nhân còn). Đã đọc đủ ba mốc luc1, luc2, luc3 (UPDATE, new_value,
// created_at). Nest: đã scrub, không audit, phiên còn (NB-052).
func TestAnDanh_InsertLoi_RollbackKhongScrubKhongRedis(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres và Redis DB 15")
	}
	b := moBenAD(t)
	corpus := docCorpusLyDo(t)
	for i, ca := range []struct{ ten, tienTo, ma string }{
		{ten: "audit-loi", ma: "P0001"},
		{ten: "a18-reason-nul", tienTo: "a18-", ma: "22P05"},
		{ten: "a19-reason-surrogate", tienTo: "a19-", ma: "22P02"},
		{ten: "g14-reason-nul-trong-key", tienTo: "g14-", ma: "22P05"},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			than := `{"reason":"ly do"}`
			if ca.tienTo != "" {
				var d dongCorpusLyDo
				than, d = thanCorpusAD(t, corpus, ca.tienTo)
				if d.Loi != "pg"+ca.ma || d.Status == nil || *d.Status != 500 || !d.Scrub {
					t.Fatalf("corpus %s: loi %q, scrub %v — muốn Nest 500 pg%s, đã scrub", d.ID, d.Loi, d.Scrub, ca.ma)
				}
			} else {
				taoTriggerAD(t, b.db, "thu_2c_audit_loi", "TRIGGER thu_2c_audit_loi BEFORE INSERT ON platform.audit_logs")
			}
			id, email := nanNhanTuAD(i + 1)
			sid := fmt.Sprintf("0199f9b0-0000-4000-8000-0000000f7a%02x", i)
			chenNanNhanThu(t, b.pool, id, email)
			b.datPhienAD(t, id, sid, msThu)
			b.xoaVet(mocAD()...)
			b.hook.dat(camRedisAD)
			err := b.anDanh(t, id, than)
			b.hook.dat(nil)
			kiemLoi500AD(t, err)
			if maLoiAD(err) != ca.ma {
				t.Errorf("SQLSTATE = %q, muốn %q", maLoiAD(err), ca.ma)
			}
			kiemVetTx(t, b.sql.vetSQLTx, "begin", "UserChoAnDanh", "AnDanhUser", "GhiAuditAnDanh/"+ca.ma, "rollback")
			kiemTraAD(t, b.sql, "I sau rollback")
			kiemKetNoiDaTraTx(t, b.pool)
			if got, muon := docNanNhan(t, b.db, id), dongNanNhanGoc(email); got != muon {
				t.Errorf("dòng nạn nhân %+v, muốn %+v (UPDATE phải bị ROLLBACK)", got, muon)
			}
			if got := auditCua(t, b.db, id); len(got) != 0 {
				t.Errorf("audit %+v, muốn không dòng nào", got)
			}
			kiemVetRedisAD(t, b.vetRedis())
			if !b.coKhoa(t, "session:"+sid) || !b.coKhoa(t, "user_sessions:"+id) || b.coKhoa(t, "blocklist:sid:"+sid) {
				t.Errorf("phiên của nạn nhân bị đụng, muốn còn nguyên")
			}
			if n := b.dongHo.soLan(); n != 3 {
				t.Errorf("số lần đọc đồng hồ = %d, muốn 3 (luc1, luc2, luc3)", n)
			}
		})
	}
}

// jsonLyDo ném hay quá sâu (spec SP2 §13.2 bước 4; ID-024, ID-034; Review Focus
// dòng 5): mọi ca corpus Nest ném ("nem") hay lồng sâu ("quaSau") mà không phải
// ID-036 ⇒ errLyDoNem / errLyDoQuaSau ⇒ 500 SAU SELECT, TRƯỚC UPDATE: câu SQL
// chỉ BEGIN, SELECT, ROLLBACK, kết nối trả ở trạng thái 'I' ngay sau ROLLBACK
// (ID-035; lệch ở một ca ⇒ dừng, không để kết nối rò làm cạn pool); nạn nhân
// (dùng chung mọi ca) không đổi, không audit, không Redis, không đọc đồng hồ.
// Nest: đã scrub (cột scrub của corpus).
func TestAnDanh_LyDoNem_RollbackKhongScrub(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres và Redis DB 15")
	}
	b := moBenAD(t)
	id, email := nanNhanTuAD(1)
	chenNanNhanThu(t, b.pool, id, email)
	dem := map[string]int{}
	for _, d := range docCorpusLyDo(t) {
		muon := map[string]error{"nem": errLyDoNem, "quaSau": errLyDoQuaSau}[d.Loi]
		if muon == nil || d.ID036 {
			continue
		}
		dem[d.Loi]++
		than, err := base64.StdEncoding.DecodeString(d.ThanB64)
		if err != nil {
			t.Fatal(err)
		}
		b.xoaVet()
		b.hook.dat(camRedisAD)
		err = b.anDanh(t, id, string(than))
		b.hook.dat(nil)
		if !errors.Is(err, muon) {
			t.Errorf("%s: AnDanh = %v, muốn %v", d.ID, err, muon)
			continue
		}
		kiemLoi500AD(t, err)
		if !d.Scrub {
			t.Errorf("%s: corpus scrub = false, muốn Nest đã scrub (lỗi sau UPDATE)", d.ID)
		}
		if got := b.sql.lay(); !slices.Equal(got, []string{"begin", "UserChoAnDanh", "rollback"}) {
			t.Fatalf("%s: câu SQL %q, muốn BEGIN, SELECT, ROLLBACK (kiểm reason trước UPDATE)", d.ID, got)
		}
		if _, tra := b.sql.layAD(); !slices.Equal(tra, []string{"I sau rollback"}) || b.pool.Stat().AcquiredConns() != 0 {
			t.Fatalf("%s: trả kết nối %q, còn mượn %d; muốn ROLLBACK rồi trả kết nối (ID-035)", d.ID, tra,
				b.pool.Stat().AcquiredConns())
		}
		if v := b.vetRedis(); len(v) != 0 || b.dongHo.soLan() != 0 {
			t.Errorf("%s: vết Redis %q, đọc đồng hồ %d lần; muốn không lệnh, 0 lần", d.ID, v, b.dongHo.soLan())
		}
	}
	if got, muon := docNanNhan(t, b.db, id), dongNanNhanGoc(email); got != muon {
		t.Errorf("dòng nạn nhân %+v, muốn %+v", got, muon)
	}
	if got := auditCua(t, b.db, id); len(got) != 0 {
		t.Errorf("audit %+v, muốn không dòng nào", got)
	}
	if dem["nem"] < 40 || dem["quaSau"] < 6 {
		t.Errorf("số ca %v, muốn ≥ 40 nem, ≥ 6 quaSau (sàn chống xanh rỗng)", dem)
	}
	t.Logf("ca corpus: %v", dem)
}

// COMMIT lỗi (spec SP2 §13.2 bước 7; ID-024; Review Focus dòng 5): constraint
// trigger hoãn trên platform.audit_logs ⇒ COMMIT P0001 ⇒ 500, KHÔNG lệnh Redis
// nào (phiên của nạn nhân còn), nạn nhân không đổi, không audit; kết nối về pool
// ở trạng thái 'I'. Đã đọc ba mốc.
func TestAnDanh_CommitLoi_KhongRedis(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres và Redis DB 15")
	}
	b := moBenAD(t)
	taoTriggerAD(t, b.db, "thu_2c_commit_loi_ad", "CONSTRAINT TRIGGER thu_2c_commit_loi_ad AFTER INSERT ON "+
		"platform.audit_logs DEFERRABLE INITIALLY DEFERRED")
	id, email := nanNhanTuAD(1)
	const sid = "0199f9b0-0000-4000-8000-0000000f7b01"
	chenNanNhanThu(t, b.pool, id, email)
	b.datPhienAD(t, id, sid, msThu)
	b.xoaVet(mocAD()...)
	b.hook.dat(camRedisAD)
	err := b.anDanh(t, id, `{"reason":"commit loi"}`)
	b.hook.dat(nil)
	kiemLoi500AD(t, err)
	if maLoiAD(err) != "P0001" {
		t.Errorf("SQLSTATE = %q, muốn P0001 (COMMIT)", maLoiAD(err))
	}
	kiemVetTx(t, b.sql.vetSQLTx, "begin", "UserChoAnDanh", "AnDanhUser", "GhiAuditAnDanh", "commit/P0001")
	kiemTraAD(t, b.sql, "I sau commit/P0001")
	kiemKetNoiDaTraTx(t, b.pool)
	if got, muon := docNanNhan(t, b.db, id), dongNanNhanGoc(email); got != muon {
		t.Errorf("dòng nạn nhân %+v, muốn %+v", got, muon)
	}
	if got := auditCua(t, b.db, id); len(got) != 0 {
		t.Errorf("audit %+v, muốn không dòng nào", got)
	}
	kiemVetRedisAD(t, b.vetRedis())
	if !b.coKhoa(t, "session:"+sid) || !b.coKhoa(t, "user_sessions:"+id) {
		t.Errorf("phiên của nạn nhân bị huỷ dù COMMIT lỗi")
	}
	if n := b.dongHo.soLan(); n != 3 {
		t.Errorf("số lần đọc đồng hồ = %d, muốn 3", n)
	}
}

// Redis best-effort sau COMMIT (spec SP2 §13.2 bước 8; Node offline e03;
// Review Focus dòng 5): lệnh lỗi ở bất kỳ bước nào ⇒ dừng khối (lệnh sau
// không gửi), một warn msgHuyPhienADLoi (userId, lenh, loi), vẫn nil (201):
// nạn nhân đã scrub, đúng một dòng audit. Số phiên huỷ xong trong log
// auth.an_danh. Hai phiên s1 (điểm nhỏ), s2: ZRANGE trả theo điểm.
func TestAnDanh_RedisLoiSauCommit_Van201(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres và Redis DB 15")
	}
	b := moBenAD(t)
	loiChen := errors.New("loi chen thu")
	for i, ca := range []struct {
		ten, lenh string
		chen      func(id, s1, s2 string, l []string) bool
		vet       func(id, s1, s2 string) []string
		soPhien   string
		con       func(id, s1, s2 string) []string // key còn sau request
		mat       func(id, s1, s2 string) []string // key không còn
	}{
		{ten: "zrange-loi", lenh: "ZRANGE",
			chen: func(_, _, _ string, l []string) bool { return l[0] == "zrange" },
			vet: func(id, _, _ string) []string {
				return []string{"ZRANGE user_sessions:" + id + " 0 -1"}
			},
			soPhien: "0",
			con: func(id, s1, s2 string) []string {
				return []string{"session:" + s1, "session:" + s2, "user_sessions:" + id}
			}},
		{ten: "del-phien-loi", lenh: "DEL",
			chen: func(_, s1, _ string, l []string) bool { return l[0] == "del" && l[1] == "session:"+s1 },
			vet: func(id, s1, _ string) []string {
				return []string{"ZRANGE user_sessions:" + id + " 0 -1", "DEL session:" + s1 + " refresh_token:" + s1}
			},
			soPhien: "0",
			con: func(id, s1, s2 string) []string {
				return []string{"session:" + s1, "refresh_token:" + s1, "session:" + s2, "user_sessions:" + id}
			},
			mat: func(_, s1, _ string) []string { return []string{"blocklist:sid:" + s1} }},
		{ten: "setex-loi", lenh: "SETEX",
			chen: func(_, _, s2 string, l []string) bool { return l[0] == "setex" && l[1] == "blocklist:sid:"+s2 },
			vet: func(id, s1, s2 string) []string {
				return []string{"ZRANGE user_sessions:" + id + " 0 -1", "DEL session:" + s1 + " refresh_token:" + s1,
					"SETEX blocklist:sid:" + s1 + " 900 anonymized", "DEL session:" + s2 + " refresh_token:" + s2,
					"SETEX blocklist:sid:" + s2 + " 900 anonymized"}
			},
			soPhien: "1",
			con:     func(id, s1, _ string) []string { return []string{"blocklist:sid:" + s1, "user_sessions:" + id} },
			mat: func(_, s1, s2 string) []string {
				return []string{"session:" + s1, "session:" + s2, "refresh_token:" + s2, "blocklist:sid:" + s2}
			}},
		{ten: "del-zset-loi", lenh: "DEL",
			chen: func(id, _, _ string, l []string) bool { return l[0] == "del" && l[1] == "user_sessions:"+id },
			vet: func(id, s1, s2 string) []string {
				return []string{"ZRANGE user_sessions:" + id + " 0 -1", "DEL session:" + s1 + " refresh_token:" + s1,
					"SETEX blocklist:sid:" + s1 + " 900 anonymized", "DEL session:" + s2 + " refresh_token:" + s2,
					"SETEX blocklist:sid:" + s2 + " 900 anonymized", "DEL user_sessions:" + id}
			},
			soPhien: "2",
			con: func(id, s1, s2 string) []string {
				return []string{"blocklist:sid:" + s1, "blocklist:sid:" + s2, "user_sessions:" + id}
			},
			mat: func(_, s1, s2 string) []string { return []string{"session:" + s1, "session:" + s2} }},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			id, email := nanNhanTuAD(i + 1)
			s1, s2 := fmt.Sprintf("0199f9b0-0000-4000-8000-0000000f7c%d1", i), fmt.Sprintf("0199f9b0-0000-4000-8000-0000000f7c%d2", i)
			chenNanNhanThu(t, b.pool, id, email)
			b.datPhienAD(t, id, s1, msThu-2000)
			b.datPhienAD(t, id, s2, msThu-1000)
			moc := mocAD()
			b.xoaVet(moc...)
			b.hook.dat(func(l []string) error {
				if ca.chen(id, s1, s2, l) {
					return loiChen
				}
				return nil
			})
			err := b.anDanh(t, id, `{"reason":"redis loi"}`)
			b.hook.dat(nil)
			if err != nil {
				t.Fatalf("AnDanh = %v, muốn nil (Redis best-effort)", err)
			}
			kiemVetRedisAD(t, b.vetRedis(), ca.vet(id, s1, s2)...)
			kiemVetTx(t, b.sql.vetSQLTx, "begin", "UserChoAnDanh", "AnDanhUser", "GhiAuditAnDanh", "commit")
			if got, muon := docNanNhan(t, b.db, id), dongNanNhanSau(emailADMuon(email), gioDB(moc[0])); got != muon {
				t.Errorf("dòng nạn nhân %+v, muốn %+v", got, muon)
			}
			if got := auditCua(t, b.db, id); len(got) != 1 {
				t.Errorf("audit %+v, muốn đúng một dòng", got)
			}
			for _, k := range ca.con(id, s1, s2) {
				if !b.coKhoa(t, k) {
					t.Errorf("key %s mất, muốn còn (khối dừng ở lệnh lỗi)", k)
				}
			}
			if ca.mat != nil {
				for _, k := range ca.mat(id, s1, s2) {
					if b.coKhoa(t, k) {
						t.Errorf("key %s còn, muốn không", k)
					}
				}
			}
			var warn, info []dongLog
			for _, d := range b.log.lay() {
				switch d.msg {
				case msgHuyPhienADLoi:
					warn = append(warn, d)
				case "auth.an_danh":
					info = append(info, d)
				}
			}
			if len(warn) != 1 || fmt.Sprint(warn[0].attr) != fmt.Sprint(map[string]string{"userId": id, "lenh": ca.lenh,
				"loi": loiChen.Error()}) {
				t.Errorf("warn = %+v, muốn một dòng {userId, lenh %s, loi}", warn, ca.lenh)
			}
			if len(info) != 1 || fmt.Sprint(info[0].attr) != fmt.Sprint(map[string]string{"userId": id, "soPhienHuy": ca.soPhien}) {
				t.Errorf("info auth.an_danh = %+v, muốn một dòng {userId, soPhienHuy %s}", info, ca.soPhien)
			}
		})
	}
}

// UPDATE 0 dòng (spec SP2 §13.1 M6: như P2025 ⇒ 500; Review Focus dòng 5):
// phiên khác xoá cứng dòng nạn nhân giữa SELECT và UPDATE (bọc tx, không ngủ)
// ⇒ errAnDanhKhongDong, ROLLBACK, không INSERT, không Redis; đọc đồng hồ một
// lần (luc1).
func TestAnDanh_UpdateKhongDong_500(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres và Redis DB 15")
	}
	b := moBenAD(t)
	if !mauTenDBThuStore.MatchString(b.db.Ten) {
		t.Fatalf("database %q không phải database thử", b.db.Ten)
	}
	id, email := nanNhanTuAD(1)
	chenNanNhanThu(t, b.pool, id, email)
	goc := b.svc.kho
	b.svc.kho = &khoBocAD{khoUser: goc, truocUpdate: func() {
		if tag, err := b.db.Conn.Exec(context.Background(), `DELETE FROM iam.users WHERE id = $1::text::uuid`, id); err != nil ||
			tag.RowsAffected() != 1 {
			t.Errorf("phiên khác xoá dòng: (%v, %v)", tag, err)
		}
	}}
	t.Cleanup(func() { b.svc.kho = goc })
	if _, err := b.db.Conn.Exec(context.Background(), `SET lock_timeout = '2s'`); err != nil {
		t.Fatal(err)
	}
	b.xoaVet(mocAD()...)
	b.hook.dat(camRedisAD)
	err := b.anDanh(t, id, `{"reason":"khong dong"}`)
	b.hook.dat(nil)
	if !errors.Is(err, errAnDanhKhongDong) {
		t.Fatalf("AnDanh = %v, muốn errAnDanhKhongDong", err)
	}
	kiemLoi500AD(t, err)
	kiemVetTx(t, b.sql.vetSQLTx, "begin", "UserChoAnDanh", "AnDanhUser", "rollback")
	kiemTraAD(t, b.sql, "I sau rollback")
	if got := docAuditAD(t, b.db); len(got) != 0 {
		t.Errorf("audit %+v, muốn không dòng nào", got)
	}
	kiemVetRedisAD(t, b.vetRedis())
	if n := b.dongHo.soLan(); n != 1 {
		t.Errorf("số lần đọc đồng hồ = %d, muốn 1 (luc1)", n)
	}
}

// ── ID-036 ──────────────────────────────────────────────────────────────────

// Giải tagged DateTime/Decimal (spec SP2 §13.7 điểm 5; ID-036): y10 (DateTime
// hỏng), y12 (Decimal "1.50"), x08 (DateTime thừa kế qua __proto__), x10
// (DateTime ISO) — Nest 201 ghi audit — ⇒ errLyDoID036 ⇒ 500 SAU SELECT, TRƯỚC
// UPDATE: không scrub, không audit, không Redis (phiên của nạn nhân còn).
func TestAnDanh_LyDoID036_RollbackKhongScrub(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres và Redis DB 15")
	}
	b := moBenAD(t)
	corpus := docCorpusLyDo(t)
	id, email := nanNhanTuAD(1)
	const sid = "0199f9b0-0000-4000-8000-0000000f7d01"
	chenNanNhanThu(t, b.pool, id, email)
	b.datPhienAD(t, id, sid, msThu)
	for _, tienTo := range []string{"y10-", "y12-", "x08-", "x10-"} {
		than, d := thanCorpusAD(t, corpus, tienTo)
		t.Run(d.ID, func(t *testing.T) {
			if !d.ID036 || d.Status == nil || *d.Status != 201 || d.Audit != 1 {
				t.Fatalf("corpus %s: id036 %v, audit %d — muốn ca ID-036 mà Nest 201 ghi audit", d.ID, d.ID036, d.Audit)
			}
			b.xoaVet(mocAD()...)
			b.hook.dat(camRedisAD)
			err := b.anDanh(t, id, than)
			b.hook.dat(nil)
			if !errors.Is(err, errLyDoID036) {
				t.Fatalf("AnDanh = %v, muốn errLyDoID036", err)
			}
			kiemLoi500AD(t, err)
			kiemVetTx(t, b.sql.vetSQLTx, "begin", "UserChoAnDanh", "rollback")
			kiemTraAD(t, b.sql, "I sau rollback")
			kiemVetRedisAD(t, b.vetRedis())
			if n := b.dongHo.soLan(); n != 0 {
				t.Errorf("số lần đọc đồng hồ = %d, muốn 0 (trước luc1)", n)
			}
		})
	}
	if got, muon := docNanNhan(t, b.db, id), dongNanNhanGoc(email); got != muon {
		t.Errorf("dòng nạn nhân %+v, muốn %+v", got, muon)
	}
	if got := auditCua(t, b.db, id); len(got) != 0 {
		t.Errorf("audit %+v, muốn không dòng nào", got)
	}
	if !b.coKhoa(t, "session:"+sid) || !b.coKhoa(t, "user_sessions:"+id) {
		t.Errorf("phiên của nạn nhân bị huỷ")
	}
}

// ── NB-053, NB-054 ──────────────────────────────────────────────────────────

// userId dạng hoa, {…}, không gạch, gạch lạ (spec SP2 §13.2 bước 8; NB-053;
// Node offline b01–b03, b07, b12): PG khớp nạn nhân ⇒ scrub, audit user_id =
// uuid chuẩn, entity_id = id THÔ; nhưng key Redis theo id thô ⇒ ZRANGE
// user_sessions:<thô> rỗng, rồi DEL user_sessions:<thô> — phiên lưu dưới uuid
// thường KHÔNG bị huỷ. Đối chứng uuid thường: phiên bị huỷ.
func TestAnDanh_UserIdHoa_ScrubMaKhongHuyPhien(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres và Redis DB 15")
	}
	b := moBenAD(t)
	gachLa := func(id string) string {
		h := strings.ReplaceAll(id, "-", "")
		var nhom []string
		for i := 0; i < len(h); i += 4 {
			nhom = append(nhom, h[i:i+4])
		}
		return strings.Join(nhom, "-")
	}
	for i, ca := range []struct {
		ten    string
		dang   func(string) string
		huyCon bool
	}{
		{"thuong-doi-chung", func(id string) string { return id }, true},
		{"hoa", strings.ToUpper, false},
		{"ngoac", func(id string) string { return "{" + id + "}" }, false},
		{"khong-gach", func(id string) string { return strings.ReplaceAll(id, "-", "") }, false},
		{"gach-la", gachLa, false},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			id, email := nanNhanTuAD(i + 1)
			tho := ca.dang(id)
			sid := fmt.Sprintf("0199f9b0-0000-4000-8000-0000000f7e%02x", i)
			chenNanNhanThu(t, b.pool, id, email)
			b.datPhienAD(t, id, sid, msThu)
			moc := mocAD()
			b.xoaVet(moc...)
			if err := b.anDanh(t, tho, `{"reason":"nb053"}`); err != nil {
				t.Fatalf("AnDanh(%q) = %v, muốn nil", tho, err)
			}
			muonVet := []string{"ZRANGE user_sessions:" + tho + " 0 -1", "DEL user_sessions:" + tho}
			if ca.huyCon {
				muonVet = []string{"ZRANGE user_sessions:" + tho + " 0 -1", "DEL session:" + sid + " refresh_token:" + sid,
					"SETEX blocklist:sid:" + sid + " 900 anonymized", "DEL user_sessions:" + tho}
			}
			kiemVetRedisAD(t, b.vetRedis(), muonVet...)
			if got, muon := docNanNhan(t, b.db, id), dongNanNhanSau(emailADMuon(email), gioDB(moc[0])); got != muon {
				t.Errorf("dòng nạn nhân %+v, muốn %+v (scrub)", got, muon)
			}
			nv := `{"reason":"nb053","anonymizedAt":"` + moc[1].Format("2006-01-02T15:04:05.000Z") + `"}`
			if got, muon := auditCua(t, b.db, tho), []dongAuditAD{auditADMoi(t, b.db, id, tho, nv, gioDB(moc[2]))}; !slices.Equal(got, muon) {
				t.Errorf("audit %+v, muốn %+v", got, muon)
			}
			if con := b.coKhoa(t, "session:"+sid) && b.coKhoa(t, "user_sessions:"+id); con == ca.huyCon {
				t.Errorf("phiên của nạn nhân còn = %v, muốn %v", con, !ca.huyCon)
			}
		})
	}
}

// Tự anonymize (spec SP2 §13.2 bảng lỗi; NB-054; Node offline b08) qua router
// dựng tay: ADMIN anonymize chính mình ⇒ 201, khối Redis huỷ phiên của chính
// request (DEL session/refresh_token, SETEX blocklist 900 anonymized, DEL zset)
// sau COMMIT; request sau cùng token ⇒ 401 "Phiên đăng nhập đã bị thu hồi" ở
// Verifier lượt một (chỉ GET session), không ZADD. Không chặn tự xoá (như
// Nest).
func TestAnDanh_TuAnonymize_HuyPhienChinhMinh(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres và Redis DB 15")
	}
	b := moBenAD(t)
	id, email := nanNhanTuAD(1)
	const sid = "0199f9b0-0000-4000-8000-0000000f7f01"
	chenNanNhanThu(t, b.pool, id, email)
	b.datPhienAD(t, id, sid, msThu-5000)
	tok, err := testauth.MintAccess(secretAccessThu, id, "ADMIN", sid, time.UnixMilli(msThu-5000), 900*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/auth/" + id + "/anonymize"
	goi := func(corr string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{}`))
		for k, v := range map[string]string{"Authorization": "Bearer " + tok, "Content-Type": "application/json",
			"Cookie": "XSRF-TOKEN=" + hexThu, "X-XSRF-TOKEN": hexThu, "X-Correlation-ID": corr,
			"X-Forwarded-For": "10.121.240.1"} {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		b.h.ServeHTTP(rec, req)
		return rec
	}
	moc := mocAD()
	b.xoaVet(moc...)
	rec := goi("tu-anonymize-1")
	if muon := `{"success":true,"data":{"message":"User ` + id + ` anonymized"},"msg":"Thao tác thành công"}`; rec.Code != 201 ||
		!httpxtest.Khop(rec.Body.String(), muon) {
		t.Fatalf("= %d %s, muốn 201 %s", rec.Code, rec.Body, muon)
	}
	khoaRL := "rate_limit:" + id + ":" + path
	luot := []string{"GET session:" + sid, "GET blocklist:sid:" + sid}
	kiemVetRedisAD(t, b.vetRedis(), slices.Concat(luot, []string{
		fmt.Sprintf("ZREMRANGEBYSCORE %s 0 %d", khoaRL, moc[1].UnixMilli()-60000), "ZCARD " + khoaRL,
		fmt.Sprintf("ZADD %s %d %d-*", khoaRL, moc[1].UnixMilli(), moc[1].UnixMilli()), "EXPIRE " + khoaRL + " 61",
	}, luot, []string{"ZRANGE user_sessions:" + id + " 0 -1", "DEL session:" + sid + " refresh_token:" + sid,
		"SETEX blocklist:sid:" + sid + " 900 anonymized", "DEL user_sessions:" + id})...)
	if n := b.dongHo.soLan(); n != 6 {
		t.Errorf("số lần đọc đồng hồ = %d, muốn 6", n)
	}
	if v, err := b.rdb.Get(context.Background(), "blocklist:sid:"+sid).Result(); err != nil || v != "anonymized" {
		t.Errorf("blocklist:sid:%s = (%q, %v), muốn anonymized", sid, v, err)
	}
	if ttl, err := b.rdb.TTL(context.Background(), "blocklist:sid:"+sid).Result(); err != nil || ttl < 895*time.Second ||
		ttl > 900*time.Second {
		t.Errorf("TTL blocklist = (%v, %v), muốn 900 s", ttl, err)
	}
	var info []dongLog
	for _, d := range b.log.lay() {
		if d.msg == "auth.an_danh" {
			info = append(info, d)
		}
	}
	if len(info) != 1 || info[0].corr != "tu-anonymize-1" ||
		fmt.Sprint(info[0].attr) != fmt.Sprint(map[string]string{"userId": id, "soPhienHuy": "1"}) {
		t.Errorf("log auth.an_danh = %+v, muốn một dòng {userId, soPhienHuy 1} với correlation của request", info)
	}
	b.xoaVet(moc[5])
	rec = goi("tu-anonymize-2")
	if muon := thanLoi("Phiên đăng nhập đã bị thu hồi"); rec.Code != 401 || !httpxtest.Khop(rec.Body.String(), muon) {
		t.Errorf("request sau tự anonymize = %d %s, muốn 401 %s", rec.Code, rec.Body, muon)
	}
	kiemVetRedisAD(t, b.vetRedis(), "GET session:"+sid)
	if got := auditCua(t, b.db, id); len(got) != 1 {
		t.Errorf("audit %+v, muốn đúng một dòng", got)
	}
}

// ── Đua ─────────────────────────────────────────────────────────────────────

// raoAD: rào chắn cho can bên — bên tới sau cùng mở rào; chờ quá 10 s thì báo
// đỏ rồi đi tiếp (test đỏ, không treo).
type raoAD struct {
	mu  sync.Mutex
	n   int
	can int
	mo  chan struct{}
}

func (r *raoAD) cho(t *testing.T, viec string) {
	r.mu.Lock()
	r.n++
	if r.n == r.can {
		close(r.mo)
	}
	r.mu.Unlock()
	select {
	case <-r.mo:
	case <-time.After(10 * time.Second):
		t.Errorf("%s: chờ rào quá 10 s — bên kia không tới được (SELECT bị chặn: FOR UPDATE?)", viec)
	}
}

// Hai anonymize đồng thời cùng nạn nhân (spec SP2 §13.2 "Transaction và thời
// hạn"; Review Focus dòng 5): rào chắn ngay sau SELECT — cả hai SELECT đều
// thấy deleted = 0 trước khi bên nào UPDATE (không FOR UPDATE: SELECT không
// chặn nhau). UPDATE thứ hai chờ khoá dòng tới COMMIT của bên kia rồi vẫn trúng
// một dòng (READ COMMITTED, WHERE chỉ theo id) ⇒ cả hai nil, HAI dòng audit
// user.anonymized cùng entity_id, như ba câu rời của Nest.
func TestAnDanh_HaiRequestDongThoi_HaiAudit(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres và Redis DB 15")
	}
	b := moBenAD(t)
	id, email := nanNhanTuAD(1)
	chenNanNhanThu(t, b.pool, id, email)
	rao := &raoAD{can: 2, mo: make(chan struct{})}
	var mu sync.Mutex
	var thay []int32
	goc := b.svc.kho
	b.svc.kho = &khoBocAD{khoUser: goc, sauSelect: func(_ string, deleted int32) {
		mu.Lock()
		thay = append(thay, deleted)
		mu.Unlock()
		rao.cho(t, "sau SELECT")
	}}
	t.Cleanup(func() { b.svc.kho = goc })
	moc := mocAD()
	b.xoaVet(moc[0])
	var wg sync.WaitGroup
	loi := make([]error, 2)
	for i := range loi {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, _ := jsbody.Parse([]byte(fmt.Sprintf(`{"reason":"dua %d"}`, i)))
			loi[i] = b.svc.AnDanh(context.Background(), id, v)
		}()
	}
	wg.Wait()
	if loi[0] != nil || loi[1] != nil {
		t.Fatalf("AnDanh = %v, muốn cả hai nil", loi)
	}
	if !slices.Equal(thay, []int32{0, 0}) {
		t.Errorf("deleted hai SELECT thấy = %v, muốn [0 0] (cả hai đọc trước mọi UPDATE)", thay)
	}
	cau := b.sql.lay()
	slices.Sort(cau)
	if muon := []string{"AnDanhUser", "AnDanhUser", "GhiAuditAnDanh", "GhiAuditAnDanh", "UserChoAnDanh", "UserChoAnDanh",
		"begin", "begin", "commit", "commit"}; !slices.Equal(cau, muon) {
		t.Errorf("câu SQL (sắp xếp) %q, muốn %q", cau, muon)
	}
	ds := auditCua(t, b.db, id)
	var ly []string
	for _, d := range ds {
		if d.action != "user.anonymized" || d.userID != id {
			t.Errorf("dòng audit %+v", d)
		}
		ly = append(ly, d.newValue)
	}
	slices.Sort(ly)
	nv := func(i int) string {
		return jsonbAD(t, b.db, fmt.Sprintf(`{"reason":"dua %d","anonymizedAt":"%s"}`, i, moc[0].Format("2006-01-02T15:04:05.000Z")))
	}
	if muon := []string{nv(0), nv(1)}; !slices.Equal(ly, muon) {
		t.Errorf("new_value của audit %q, muốn %q (hai dòng)", ly, muon)
	}
	if got, muon := docNanNhan(t, b.db, id), dongNanNhanSau(emailADMuon(email), gioDB(moc[0])); got != muon {
		t.Errorf("dòng nạn nhân %+v, muốn %+v", got, muon)
	}
	kiemKetNoiDaTraTx(t, b.pool)
}
