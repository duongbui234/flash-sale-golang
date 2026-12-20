package auth

// Integration test của register ở mức package (spec SP2 §12.3, §12.5.4,
// §12.5.7; hợp đồng 2b §2 Task 8): handler.register và service.DangKy THẬT
// trên store THẬT (Postgres, database test: schema + rbac.sql), authn.BoPhien
// và rbac.Module THẬT trên Redis DB 15 (testredis.DB15, khoá file chung).
// Audit là bản giả có luồng (dòng audit thật qua router: cmd/api). Câu SQL ghi
// bằng pgx.QueryTracer trên pool thử (vetSQLDK), lệnh Redis bằng hook
// (hookDK); luồng ("A", "B", "dk") đi trong ctx (khoaLuong). Skip khi -short.
//   - TestDangKy_DuaP2002_KhopOracle: hai register cùng email mới, lịch tất
//     định qua bọc txDangKy (khoDK + lichDK), so với testdata/dua-dangky.jsonl
//     (p-auth-offline.mjs --dua-dangky, NB-044);
//   - TestDangKy_HanTx_KhopOracle: năm ca thời hạn transaction của
//     testdata/han-tx-node.jsonl (p-auth-offline.mjs --han-tx);
//   - TestDangKy_HetHan_RollbackDungHan: ROLLBACK ở hạn tới DB và kết nối về
//     pool TRƯỚC khi service trả;
//   - TestDangKy_CommitLoi_PhienMoCoiKhongAudit: COMMIT lỗi (trigger hoãn,
//     spec §12.5.4) ⇒ 500, phiên Redis mồ côi, không audit (NB-045, ID-031).
//
// Thời hạn tx chạy theo thời gian ẢO: store.hen = henGiaTx của Task 6, test
// chọn lúc tới hạn (phán quyết controller 2b §5 mục 1) — không ngủ, không đua
// thời gian. Thời gian thật chỉ ở hạn Acquire của ca pool cạn (pool bị giữ tới
// khi batDauDangKy trả, nên không có đua).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/iam/rbac"
	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/shadow/authdiff"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

// Hai oracle của Task 2 (p-auth-offline.mjs, register THẬT của dist Nest trên
// Redis DB 15 và database test; Prisma cấu hình production): dòng _dau rồi
// dữ liệu.
const (
	fileOracleDuaDK = "testdata/dua-dangky.jsonl"
	fileOracleHanTx = "testdata/han-tx-node.jsonl"
	dauOracleDK     = `{"_dau":{"node":"v24.15.0","script":"scripts/probe/p-auth-offline.mjs","ghiChu":"Sinh từ Node — KHÔNG sửa tay"}}`
)

// ── Hạ tầng thử: vết SQL, vết Redis, pool, kho bọc ──────────────────────────

// thayDauDumpDK thay chuỗi (id mới, hash refresh) bằng dấu trong mọi key và
// giá trị của dump, như thayDau của p-auth-offline.mjs (JSON.stringify rồi
// split/join).
func thayDauDumpDK(t *testing.T, ds []authdiff.KhoaRedis, thay map[string]string) []authdiff.KhoaRedis {
	t.Helper()
	raw, err := json.Marshal(ds)
	if err != nil {
		t.Fatal(err)
	}
	v := string(raw)
	for tu, dau := range thay {
		v = strings.ReplaceAll(v, tu, dau)
	}
	var ra []authdiff.KhoaRedis
	if err := json.Unmarshal([]byte(v), &ra); err != nil {
		t.Fatal(err)
	}
	return ra
}

func luongDK(ctx context.Context) string {
	l, _ := ctx.Value(khoaLuong{}).(string)
	return l
}

// cauDK là một câu SQL pool thử gửi: luồng của ctx và nhãn nhanCauTx ("begin",
// "commit", "rollback", tên câu sqlc, "khac: …"; câu lỗi PG thêm
// "/<SQLSTATE>").
type cauDK struct{ luong, nhan string }

// vetSQLDK ghi câu SQL theo thứ tự XONG; khiBatDau (nếu có) chạy trong
// goroutine gửi câu, ngay trước khi gửi.
type vetSQLDK struct {
	mu        sync.Mutex
	cau       []cauDK
	khiBatDau func(luong, nhan string)
}

func (v *vetSQLDK) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	nhan := nhanCauTx(d.SQL)
	v.mu.Lock()
	f := v.khiBatDau
	v.mu.Unlock()
	if f != nil {
		f(luongDK(ctx), nhan)
	}
	return context.WithValue(ctx, khoaNhanTx{}, nhan)
}

func (v *vetSQLDK) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryEndData) {
	nhan, _ := ctx.Value(khoaNhanTx{}).(string)
	var pe *pgconn.PgError
	if errors.As(d.Err, &pe) {
		nhan += "/" + pe.Code
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.cau = append(v.cau, cauDK{luong: luongDK(ctx), nhan: nhan})
}

func (v *vetSQLDK) datKhiBatDau(f func(luong, nhan string)) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.khiBatDau = f
}

func (v *vetSQLDK) lay() []cauDK {
	v.mu.Lock()
	defer v.mu.Unlock()
	return slices.Clone(v.cau)
}

func (v *vetSQLDK) xoa() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.cau, v.khiBatDau = nil, nil
}

// cauTxDK: nhãn của transaction đăng ký (BEGIN, hai câu sqlc, COMMIT,
// ROLLBACK) — bỏ câu dựng lại quyền của iam/rbac và câu nạp kiểu của kết nối
// mới.
var cauTxDK = map[string]bool{"begin": true, "UserTheoEmail": true, "TaoUser": true, "commit": true, "rollback": true}

// txCua: câu tx của luồng l, theo thứ tự.
func (v *vetSQLDK) txCua(l string) []string {
	var ra []string
	for _, c := range v.lay() {
		if goc, _, _ := strings.Cut(c.nhan, "/"); c.luong == l && cauTxDK[goc] {
			ra = append(ra, c.nhan)
		}
	}
	return ra
}

// coCau: luồng l đã gửi xong câu có nhãn nhan.
func (v *vetSQLDK) coCau(l, nhan string) bool {
	return slices.Contains(v.lay(), cauDK{luong: l, nhan: nhan})
}

// poolDK: database test có schema và fixture RBAC (rbac.sql: dựng lại
// perms:USER như Nest), một pool dựng như pg.New (Config của pool pg.New) với
// MaxConns = n và tracer vetSQLDK. Mở sẵn đủ n kết nối rồi xoá vết: vết chỉ
// còn câu của test, không có câu nạp kiểu của kết nối mới.
func poolDK(t *testing.T, n int32) (*testdb.DB, *pgxpool.Pool, *vetSQLDK) {
	t.Helper()
	ctx := context.Background()
	db := testdb.TaoDatabaseCoSchema(t)
	testdb.NapSeed(t, db, "rbac.sql")
	goc, err := pg.New(ctx, &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatal(err)
	}
	cfg := goc.Config()
	goc.Close()
	vet := &vetSQLDK{}
	cfg.ConnConfig.Tracer = vet
	cfg.MaxConns = n
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var cs []*pgxpool.Conn
	for range n {
		c, err := pool.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		cs = append(cs, c)
	}
	for _, c := range cs {
		c.Release()
	}
	vet.xoa()
	return db, pool, vet
}

// soIdleTrongTxDK: số phiên của database test đang "idle in transaction"
// (NB-056: Prisma để lại một kết nối như vậy ở ca pool cạn; Go không — ID-035).
func soIdleTrongTxDK(t *testing.T, db *testdb.DB) int {
	t.Helper()
	var n int
	if err := db.Conn.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity `+
		`WHERE datname = $1 AND state = 'idle in transaction'`, db.Ten).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// lenhDK là một lệnh Redis có luồng.
type lenhDK struct {
	luong string
	l     []string
}

// hookDK ghi lệnh Redis của ctx có luồng (lệnh dựng/dọn của test không có
// luồng thì bỏ), theo thứ tự xong; truoc (nếu có) chạy TRƯỚC khi gửi lệnh —
// test dùng nó làm "lệnh Redis bị móc chậm".
type hookDK struct {
	mu    sync.Mutex
	vet   []lenhDK
	truoc func(ctx context.Context, l []string)
}

func moiHookDK(rdb *goredis.Client) *hookDK {
	h := &hookDK{}
	rdb.AddHook(h)
	return h
}

func (h *hookDK) DialHook(next goredis.DialHook) goredis.DialHook { return next }

func (h *hookDK) ProcessHook(next goredis.ProcessHook) goredis.ProcessHook {
	return func(ctx context.Context, cmd goredis.Cmder) error {
		l := argsChuoi(cmd)
		h.mu.Lock()
		f := h.truoc
		h.mu.Unlock()
		if f != nil {
			f(ctx, l)
		}
		err := next(ctx, cmd)
		h.ghi(ctx, l)
		return err
	}
}

func (h *hookDK) ProcessPipelineHook(next goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return func(ctx context.Context, cmds []goredis.Cmder) error {
		err := next(ctx, cmds)
		for _, c := range cmds {
			h.ghi(ctx, argsChuoi(c))
		}
		return err
	}
}

func (h *hookDK) ghi(ctx context.Context, l []string) {
	if luong := luongDK(ctx); luong != "" {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.vet = append(h.vet, lenhDK{luong: luong, l: l})
	}
}

func (h *hookDK) datTruoc(f func(ctx context.Context, l []string)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.truoc = f
}

// lay: lệnh của luồng l theo thứ tự.
func (h *hookDK) lay(l string) [][]string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var ra [][]string
	for _, x := range h.vet {
		if x.luong == l {
			ra = append(ra, slices.Clone(x.l))
		}
	}
	return ra
}

// chuanVetDK: authdiff.ChuanVet (bỏ lệnh mức kết nối, bỏ MULTI/EXEC của dựng
// lại perms — ID-029, tên lệnh hoa, số theo giá trị) rồi thay giá trị đổi theo
// lượt (id user mới, hash refresh) bằng dấu của oracle.
func chuanVetDK(v [][]string, thay map[string]string) [][]string {
	ra := authdiff.ChuanVet(v)
	for _, l := range ra {
		for i := range l {
			for tu, sang := range thay {
				if tu != "" {
					l[i] = strings.ReplaceAll(l[i], tu, sang)
				}
			}
		}
	}
	return ra
}

func dongVetDK(v [][]string) []string {
	ra := make([]string, len(v))
	for i, l := range v {
		ra[i] = strings.Join(l, " ")
	}
	return ra
}

// lichDK: lịch tất định — bước thứ i ("<luồng>:<thao tác>") chỉ bắt đầu khi
// bước i−1 đã XONG. Thao tác không có trong lịch chạy ngay. Chờ quá 10 s thì
// ghi lỗi rồi chạy tiếp (test đỏ, không treo).
type lichDK struct {
	buoc []string
	xong []chan struct{}
	mot  []sync.Once
	mu   sync.Mutex
	loi  []string
}

func moiLichDK(buoc ...string) *lichDK {
	l := &lichDK{buoc: buoc, xong: make([]chan struct{}, len(buoc)), mot: make([]sync.Once, len(buoc))}
	for i := range l.xong {
		l.xong[i] = make(chan struct{})
	}
	return l
}

func (l *lichDK) truoc(b string) {
	if l == nil {
		return
	}
	if i := slices.Index(l.buoc, b); i > 0 {
		select {
		case <-l.xong[i-1]:
		case <-time.After(10 * time.Second):
			l.mu.Lock()
			l.loi = append(l.loi, "chờ quá 10 s trước bước "+b)
			l.mu.Unlock()
		}
	}
}

func (l *lichDK) sau(b string) {
	if l == nil {
		return
	}
	if i := slices.Index(l.buoc, b); i >= 0 {
		l.mot[i].Do(func() { close(l.xong[i]) })
	}
}

func (l *lichDK) cacLoi() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	ra := slices.Clone(l.loi)
	for i, b := range l.buoc {
		select {
		case <-l.xong[i]:
		default:
			ra = append(ra, "bước "+b+" không chạy")
		}
	}
	return ra
}

// loiDK: lỗi đầu tiên của một luồng: thao tác (batDau, userTheoEmail,
// taoUser, commit) và lỗi.
type loiDK struct {
	cau string
	err error
}

// khoDK bọc khoUser thật (*store): giữ lịch (nếu có) quanh mọi thao tác của
// transaction đăng ký, ghi tx thật (*txDK), id user mới và lỗi đầu tiên theo
// luồng.
type khoDK struct {
	goc  khoUser
	lich *lichDK
	mu   sync.Mutex
	tx   map[string]*txDK
	uid  map[string]string
	loi  map[string]loiDK
}

func moiKhoDK(goc khoUser, lich *lichDK) *khoDK {
	return &khoDK{goc: goc, lich: lich, tx: map[string]*txDK{}, uid: map[string]string{}, loi: map[string]loiDK{}}
}

func (k *khoDK) ghiLoi(l, cau string, err error) {
	if err == nil {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, co := k.loi[l]; !co {
		k.loi[l] = loiDK{cau: cau, err: err}
	}
}

func (k *khoDK) layTx(l string) *txDK {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.tx[l]
}

func (k *khoDK) layUID(l string) string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.uid[l]
}

func (k *khoDK) layLoi(l string) loiDK {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.loi[l]
}

func (k *khoDK) userTheoID(ctx context.Context, id string) (authn.NguoiDung, bool, error) {
	return k.goc.userTheoID(ctx, id)
}

func (k *khoDK) userTheoEmail(ctx context.Context, email string) (nguoiDungMK, bool, error) {
	return k.goc.userTheoEmail(ctx, email)
}

// batDauAnDanh (lát 2c): register không dùng; chuyển thẳng cho store thật.
func (k *khoDK) batDauAnDanh(ctx context.Context) (txAnDanh, error) {
	return k.goc.batDauAnDanh(ctx)
}

func (k *khoDK) batDauDangKy(ctx context.Context, h hanTx) (txDangKy, error) {
	l := luongDK(ctx)
	k.lich.truoc(l + ":batDau")
	tx, err := k.goc.batDauDangKy(ctx, h)
	k.lich.sau(l + ":batDau")
	if err != nil {
		k.ghiLoi(l, "batDau", err)
		return nil, err
	}
	k.mu.Lock()
	k.tx[l], _ = tx.(*txDK)
	k.mu.Unlock()
	return &txBocDK{goc: tx, luong: l, k: k}, nil
}

// txBocDK bọc txDangKy thật của một luồng.
type txBocDK struct {
	goc   txDangKy
	luong string
	k     *khoDK
}

func (x *txBocDK) userTheoEmail(ctx context.Context, email string) (nguoiDungMK, bool, error) {
	b := x.luong + ":userTheoEmail"
	x.k.lich.truoc(b)
	u, co, err := x.goc.userTheoEmail(ctx, email)
	x.k.lich.sau(b)
	x.k.ghiLoi(x.luong, "userTheoEmail", err)
	return u, co, err
}

func (x *txBocDK) taoUser(ctx context.Context, email, hash, ten string, luc time.Time) (authn.NguoiDung, error) {
	b := x.luong + ":taoUser"
	x.k.lich.truoc(b)
	u, err := x.goc.taoUser(ctx, email, hash, ten, luc)
	x.k.lich.sau(b)
	x.k.ghiLoi(x.luong, "taoUser", err)
	if err == nil {
		x.k.mu.Lock()
		x.k.uid[x.luong] = u.ID
		x.k.mu.Unlock()
	}
	return u, err
}

func (x *txBocDK) commit(ctx context.Context) error {
	b := x.luong + ":commit"
	x.k.lich.truoc(b)
	err := x.goc.commit(ctx)
	x.k.lich.sau(b)
	x.k.ghiLoi(x.luong, "commit", err)
	return err
}

func (x *txBocDK) rollback(ctx context.Context) error {
	b := x.luong + ":rollback"
	x.k.lich.truoc(b)
	err := x.goc.rollback(ctx)
	x.k.lich.sau(b)
	x.k.ghiLoi(x.luong, "rollback", err)
	return err
}

// maDK: mã Prisma tương ứng của lỗi Go (hợp đồng 2b §2 Task 8): P2028 ⇔
// errTxHetHan hay Acquire quá hạn cho (maxWait); P2002 ⇔ SQLSTATE 23505.
func maDK(err error) string {
	var pe *pgconn.PgError
	switch {
	case err == nil:
		return ""
	case errors.Is(err, errTxHetHan), errors.Is(err, context.DeadlineExceeded):
		return "P2028"
	case errors.As(err, &pe) && pe.Code == "23505":
		return "P2002"
	case errors.As(err, &pe):
		return "SQLSTATE " + pe.Code
	}
	return "khác: " + err.Error()
}

// auditDK: bộ ghi audit giả có luồng; sauCommit = câu COMMIT của luồng đó đã
// xong lúc Ghi (sql nil ⇒ không xét).
type auditDK struct {
	mu   sync.Mutex
	sql  *vetSQLDK
	dong []dongAuditDK
}

type dongAuditDK struct {
	luong     string
	m         audit.Muc
	sauCommit bool
}

func (a *auditDK) Ghi(ctx context.Context, m audit.Muc) {
	l := luongDK(ctx)
	sau := a.sql != nil && a.sql.coCau(l, "commit")
	a.mu.Lock()
	defer a.mu.Unlock()
	a.dong = append(a.dong, dongAuditDK{luong: l, m: m, sauCommit: sau})
}

func (a *auditDK) lay() []dongAuditDK {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.dong)
}

// hangDK: hàng đợi giá trị của bộ sinh (sid, hex XSRF) như hangDoi của oracle;
// hết hàng thì trả giá trị ngẫu nhiên và đếm (test đòi không thừa lần nào).
type hangDK struct {
	mu   sync.Mutex
	ds   []string
	thua int
}

func (q *hangDK) lay() string {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.ds) == 0 {
		q.thua++
		return authn.Hex32NgauNhien()
	}
	v := q.ds[0]
	q.ds = q.ds[1:]
	return v
}

func (q *hangDK) conLai() (int, int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.ds), q.thua
}

// benDK: một bên gọi register — route thật dựng tay (handler, service,
// BoPhien) sau middleware.CorrelationID và jsbody.Middleware như buildMux,
// đồng hồ đứng yên ở moc, sid và hex XSRF lấy từ hàng đợi, cost 4, hạn
// hanTxThu; phép băm đếm số lần chạy rồi gọi bam (nil ⇒ bamMatKhau).
type benDK struct {
	h     http.Handler
	sid   *hangDK
	hex   *hangDK
	soBam atomic.Int32
	log   *ghiLog
}

func moiBenDK(rdb *goredis.Client, kho khoUser, ad ghiAudit, q quyen, moc time.Time, sids, hexs []string,
	bam func(pw string, cost int) (string, error)) *benDK {
	b := &benDK{sid: &hangDK{ds: slices.Clone(sids)}, hex: &hangDK{ds: slices.Clone(hexs)}, log: &ghiLog{}}
	now := func() time.Time { return moc }
	if bam == nil {
		bam = bamMatKhau
	}
	svc := &service{phien: authn.NewBoPhien(rdb, cfgThu("test"), now, b.sid.lay), rdb: rdb, kho: kho, audit: ad, quyen: q,
		secretRefresh: secretRefreshThu, now: now, log: slog.New(b.log), cost: 4, hanTx: hanTxThu,
		bam: func(pw string, cost int) (string, error) {
			b.soBam.Add(1)
			return bam(pw, cost)
		}}
	h := &handler{svc: svc, now: now, sinhHex32: b.hex.lay}
	r := chi.NewRouter()
	r.Use(middleware.CorrelationID, jsbody.Middleware(nil))
	r.Post("/api/v1/auth/register", h.register)
	b.h = r
	return b
}

// goi gửi POST register với thân than dưới ctx (mang luồng), XFF xff.
func (b *benDK) goi(ctx context.Context, than, xff string) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/auth/register", strings.NewReader(than))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-For", xff)
	rec := httptest.NewRecorder()
	b.h.ServeHTTP(rec, req)
	return rec
}

func msgDK(b []byte) string {
	var env struct{ Msg string }
	_ = json.Unmarshal(b, &env)
	return env.Msg
}

func quyenDK(pool *pgxpool.Pool, rdb *goredis.Client) *rbac.Module {
	return rbac.New(rbac.Deps{Pool: pool, Redis: rdb, Logger: slog.New(slog.DiscardHandler)})
}

// docOracleDK đọc file oracle của Task 2: dòng đầu đúng header _dau của
// p-auth-offline.mjs, trả các dòng sau (mỗi dòng một JSON).
func docOracleDK(t *testing.T, file string) [][]byte {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	ds := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if len(ds) < 2 || ds[0] != dauOracleDK {
		t.Fatalf("%s: dòng đầu không phải header _dau của p-auth-offline.mjs (Node v24.15.0)", file)
	}
	var ra [][]byte
	for _, d := range ds[1:] {
		ra = append(ra, []byte(d))
	}
	return ra
}

func giaiChatDK(t *testing.T, file string, dong []byte, v any) {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(string(dong)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
}

type hangDoiDK struct {
	UUID  []string `json:"uuid"`
	Hex32 []string `json:"hex32"`
}

// ── Đua P2002 (NB-044) ─────────────────────────────────────────────────────

// oracleDuaDangKy: dòng dữ liệu của dua-dangky.jsonl (hợp đồng 2b §2 Task 2).
type oracleDuaDangKy struct {
	Ten     string               `json:"ten"`
	Email   string               `json:"email"`
	DongHo  int64                `json:"dongHo"`
	HangDoi map[string]hangDoiDK `json:"hangDoi"`
	KetQua  map[string]struct {
		Status int    `json:"status"`
		Msg    string `json:"msg"`
	} `json:"ketQua"`
	SQL []struct {
		Luong string `json:"luong"`
		Cau   string `json:"cau"`
		Loi   string `json:"loi"`
	} `json:"sql"`
	Vet             []lenhDua            `json:"vet"`
	Bcrypt          map[string]int       `json:"bcrypt"`
	SoUser          int                  `json:"soUser"`
	AuditRegistered int                  `json:"auditRegistered"`
	RedisSau        []authdiff.KhoaRedis `json:"redisSau"`
}

func docOracleDuaDK(t *testing.T) oracleDuaDangKy {
	t.Helper()
	ds := docOracleDK(t, fileOracleDuaDK)
	if len(ds) != 1 {
		t.Fatalf("%s có %d dòng dữ liệu, muốn đúng 1", fileOracleDuaDK, len(ds))
	}
	var o oracleDuaDangKy
	giaiChatDK(t, fileOracleDuaDK, ds[0], &o)
	if o.Ten != "p2002" {
		t.Fatalf("%s: ten %q, muốn p2002", fileOracleDuaDK, o.Ten)
	}
	return o
}

// tenCauOracleDK: nhãn câu tx của Go ⇒ cau của oracle.
var tenCauOracleDK = map[string]string{"begin": "BEGIN", "UserTheoEmail": "userTheoEmail", "TaoUser": "taoUser",
	"commit": "COMMIT", "rollback": "ROLLBACK"}

// Đua P2002 (spec SP2 §12.5.4, NB-044; hợp đồng 2b §2 Task 8): hai register
// THẬT (A, B) cùng email mới, lịch tất định qua bọc txDangKy — A BEGIN, A
// SELECT (vắng); B BEGIN, B SELECT (vắng: A chưa commit); A INSERT, lệnh phiên
// và quyền, COMMIT; B INSERT ⇒ 23505 ⇒ ROLLBACK ⇒ 500. So với oracle của
// Nest (register thật của dist): kết quả hai bên, chuỗi câu SQL (luồng, câu,
// SQLSTATE), vết Redis (chỉ của A; id mới ⇒ «uidA», hash refresh ⇒
// «hashRefreshA», bỏ MULTI/EXEC — ID-029), dump Redis DB 15 sau đua (redisSau,
// cùng dấu thay; bỏ key rate_limit:* — route dựng tay không có RateLimit, vết
// của oracle cũng bỏ chúng), số lần bcrypt mỗi bên (bên thua vẫn băm), số dòng
// iam.users; hàng đợi sid/hex của mỗi bên dùng đúng như oracle. Audit: Go đúng một dòng user.registered của A, gửi SAU COMMIT của A
// (ID-031; oracle cũng một dòng).
func TestDangKy_DuaP2002_KhopOracle(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres và Redis DB 15")
	}
	o := docOracleDuaDK(t)
	ctx := context.Background()
	db, pool, sql := poolDK(t, 6)
	rdb := testredis.DB15(t)
	hk := moiHookDK(rdb)
	lich := moiLichDK("A:batDau", "A:userTheoEmail", "B:batDau", "B:userTheoEmail", "A:taoUser", "A:commit",
		"B:taoUser", "B:rollback")
	kho := moiKhoDK(&store{pool: pool, han: pg.HanLayKetNoi}, lich)
	ad := &auditDK{sql: sql}
	q := quyenDK(pool, rdb)
	moc := time.UnixMilli(o.DongHo).UTC()
	pw, _ := matKhauDangNhapThu(t)
	ben := map[string]*benDK{}
	for _, l := range []string{"A", "B"} {
		ben[l] = moiBenDK(rdb, kho, ad, q, moc, o.HangDoi[l].UUID, o.HangDoi[l].Hex32, nil)
	}
	rec := map[string]*httptest.ResponseRecorder{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i, l := range []string{"A", "B"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := ben[l].goi(context.WithValue(ctx, khoaLuong{}, l), thanDangKy(o.Email, pw, "Dua"),
				fmt.Sprintf("10.121.232.%d", i+1))
			mu.Lock()
			rec[l] = r
			mu.Unlock()
		}()
	}
	wg.Wait()
	for _, e := range lich.cacLoi() {
		t.Error(e)
	}

	for _, l := range []string{"A", "B"} {
		if st, msg := rec[l].Code, msgDK(rec[l].Body.Bytes()); st != o.KetQua[l].Status || msg != o.KetQua[l].Msg {
			t.Errorf("kết quả luồng %s: Go %d %q, oracle %d %q", l, st, msg, o.KetQua[l].Status, o.KetQua[l].Msg)
		}
	}
	if sc := rec["B"].Header().Values("Set-Cookie"); len(sc) != 0 {
		t.Errorf("Set-Cookie của bên thua = %q, muốn không có", sc)
	}

	var sqlGo, sqlNest []string
	for _, c := range sql.lay() {
		goc, loi, _ := strings.Cut(c.nhan, "/")
		if ten, co := tenCauOracleDK[goc]; co {
			sqlGo = append(sqlGo, c.luong+" "+ten+" "+loi)
		}
	}
	for _, c := range o.SQL {
		sqlNest = append(sqlNest, c.Luong+" "+c.Cau+" "+c.Loi)
	}
	if !slices.Equal(sqlGo, sqlNest) {
		t.Errorf("câu SQL:\n  Go:     %q\n  oracle: %q", sqlGo, sqlNest)
	}

	uidA := kho.layUID("A")
	if uidA == "" {
		t.Fatal("luồng A không tạo được user")
	}
	sidA := o.HangDoi["A"].UUID[0]
	cookieA := refreshThu(t, uidA, sidA, moc)
	if sc := rec["A"].Header().Values("Set-Cookie"); len(sc) != 2 || !strings.HasPrefix(sc[0], "refreshToken="+cookieA+";") {
		t.Errorf("Set-Cookie của A = %d dòng, muốn refreshToken là refresh token ký lại (sub mới, sid của hàng đợi)", len(sc))
	}
	var lenhNest [][]string
	for _, l := range o.Vet {
		if l.Luong != "A" {
			t.Errorf("oracle có lệnh Redis của luồng %s, muốn chỉ A", l.Luong)
		}
		lenhNest = append(lenhNest, l.Lenh)
	}
	vetNest := dongVetDK(authdiff.ChuanVet(lenhNest))
	vetGo := dongVetDK(chuanVetDK(hk.lay("A"), map[string]string{uidA: "«uidA»", bamHexDua(cookieA): "«hashRefreshA»"}))
	if !slices.Equal(vetGo, vetNest) {
		t.Errorf("vết Redis của A:\n  Go:\n    %s\n  oracle:\n    %s", strings.Join(vetGo, "\n    "), strings.Join(vetNest, "\n    "))
	}
	if v := hk.lay("B"); len(v) != 0 {
		t.Errorf("luồng B gửi lệnh Redis %q, muốn không lệnh nào (thua ở INSERT)", v)
	}
	var redisNest []authdiff.KhoaRedis
	for _, k := range o.RedisSau {
		if !strings.HasPrefix(k.Key, "rate_limit:") {
			redisNest = append(redisNest, k)
		}
	}
	dumpGo, err := authdiff.DumpRedis(ctx, rdb)
	if err != nil {
		t.Fatal(err)
	}
	dumpGo = thayDauDumpDK(t, dumpGo, map[string]string{uidA: "«uidA»", bamHexDua(cookieA): "«hashRefreshA»"})
	if len(redisNest) == 0 {
		t.Error("redisSau của oracle (trừ rate_limit:*) rỗng — không so được gì")
	}
	if lech := authdiff.SoDump(redisNest, dumpGo, 3*time.Second); len(lech) > 0 {
		t.Errorf("Redis DB 15 sau đua lệch oracle:\n  %s", strings.Join(lech, "\n  "))
	}

	for _, l := range []string{"A", "B"} {
		if n := int(ben[l].soBam.Load()); n != o.Bcrypt[l] {
			t.Errorf("bcrypt của %s chạy %d lần, oracle %d", l, n, o.Bcrypt[l])
		}
		for ten, q := range map[string]*hangDK{"sid": ben[l].sid, "hex": ben[l].hex} {
			if con, thua := q.conLai(); con != 0 || thua != 0 {
				t.Errorf("hàng đợi %s của %s: còn %d, lấy thừa %d; muốn dùng đúng như oracle", ten, l, con, thua)
			}
		}
	}
	if n := soUserTheoEmailKho(t, db.URL, o.Email); n != o.SoUser {
		t.Errorf("số dòng iam.users của %s = %d, oracle %d", o.Email, n, o.SoUser)
	}
	ds := ad.lay()
	if o.AuditRegistered != 1 || len(ds) != 1 || ds[0].luong != "A" || ds[0].m.Action != "user.registered" ||
		ds[0].m.UserID != uidA || ds[0].m.EntityID != uidA || !ds[0].sauCommit {
		t.Errorf("audit Go = %+v (oracle %d dòng); muốn đúng một user.registered của A (user_id = entity_id = id mới) "+
			"gửi SAU COMMIT của A", ds, o.AuditRegistered)
	}
	kiemKetNoiDaTraTx(t, pool)
}

// ── Thời hạn transaction (§12.3) ───────────────────────────────────────────

// caHanTxDK: một dòng của han-tx-node.jsonl (hợp đồng 2b §2 Task 2).
type caHanTxDK struct {
	Ca    string `json:"ca"`
	Email string `json:"email"`
	HanTx struct {
		Cho  int64 `json:"cho"`
		Tong int64 `json:"tong"`
	} `json:"hanTx"`
	CauLoi               string     `json:"cauLoi"`
	Ma                   string     `json:"ma"`
	RollbackOHan         bool       `json:"rollbackOHan"`
	Status               int        `json:"status"`
	Msg                  string     `json:"msg"`
	SetCookie            int        `json:"setCookie"`
	VetRedis             [][]string `json:"vetRedis"`
	SoUser               int        `json:"soUser"`
	SoAuditRegistered    int        `json:"soAuditRegistered"`
	IdleInTransactionSau int        `json:"idleInTransactionSau"`
	DongHo               int64      `json:"dongHo"`
	HangDoi              hangDoiDK  `json:"hangDoi"`
}

// caHanTxChot: ĐÚNG năm ca của oracle, đúng thứ tự, cùng hai chỗ Go lệch có
// mã: auditNest — Nest có dòng user.registered khi INSERT đã chạy (gửi trước
// generateTokens), Go không bao giờ (ID-031); idleNest — Prisma 7.10.1 trả sạch
// cả kết nối pool cạn (NB-056 đã được runtime hiện sửa; Go cũng không để lại
// transaction). sqlGo:
// câu tx Go gửi (khoá thêm, oracle không có).
var caHanTxChot = []struct {
	ca                  string
	auditNest, idleNest int
	sqlGo               []string
}{
	{"het-han-luc-bam", 0, 0, []string{"begin", "UserTheoEmail", "rollback"}},
	{"het-han-sau-insert", 1, 0, []string{"begin", "UserTheoEmail", "TaoUser", "rollback"}},
	{"insert-cho-khoa-rollback", 1, 0, []string{"begin", "UserTheoEmail", "TaoUser", "rollback"}},
	{"insert-cho-khoa-commit", 0, 0, []string{"begin", "UserTheoEmail", "TaoUser/23505", "rollback"}},
	{"pool-can", 0, 0, nil},
}

// Thời hạn transaction của register (spec SP2 §12.3 bảng năm ca, §12.5.7;
// hợp đồng 2b §2 Task 8, §5 mục 1): năm ca của han-tx-node.jsonl (register
// THẬT của dist, cấu hình production 5 s/2 s) trên Go với hạn nhỏ hanTxThu
// và thời gian ẢO (henGiaTx — test chọn lúc tới hạn):
//   - het-han-luc-bam: hạn tới khi đang băm ⇒ ROLLBACK ở hạn, INSERT không
//     gửi (taoUser ⇒ errTxHetHan);
//   - het-han-sau-insert: hạn tới khi lệnh Redis đầu của PhatHanh (SET
//     session) đang chờ ⇒ đủ lệnh phiên và dựng lại perms, COMMIT không gửi;
//   - insert-cho-khoa-rollback / -commit: phiên pg khác giữ INSERT cùng email
//     chưa commit; hạn tới khi INSERT của register đang chờ khoá ⇒ INSERT trả
//     kết quả THẬT (thành công / 23505) rồi mới ROLLBACK;
//   - pool-can: mọi kết nối bị giữ ⇒ Acquire quá hạn cho, không câu SQL nào.
//
// So mọi trường của oracle: cauLoi (thao tác lỗi đầu tiên của tx), ma (P2028
// ⇔ errTxHetHan hay Acquire quá hạn; P2002 ⇔ 23505), rollbackOHan
// (txDK.hetHan), status, msg, số Set-Cookie, vetRedis (id mới ⇒ «uid», hash
// refresh ⇒ «hashRefresh»), số dòng iam.users, hàng đợi sid/hex Go dùng đúng
// phần Nest dùng (suy từ vetRedis và Set-Cookie: hangDoi của oracle là hàng
// cấp) và không lấy thừa; audit Go 0 ở mọi ca (ID-031), không kết nối nào kẹt
// trong transaction. Hạn của oracle là của
// production: đúng hanTxTheoEnv("production").
func TestDangKy_HanTx_KhopOracle(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres và Redis DB 15")
	}
	ds := docOracleDK(t, fileOracleHanTx)
	if len(ds) != len(caHanTxChot) {
		t.Fatalf("%s có %d ca, muốn đúng %d", fileOracleHanTx, len(ds), len(caHanTxChot))
	}
	db, pool, sql := poolDK(t, 4)
	prod := hanTxTheoEnv("production")
	for i, chot := range caHanTxChot {
		var o caHanTxDK
		giaiChatDK(t, fileOracleHanTx, ds[i], &o)
		if o.Ca != chot.ca {
			t.Fatalf("ca %d của oracle = %q, muốn %q", i, o.Ca, chot.ca)
		}
		if time.Duration(o.HanTx.Cho)*time.Millisecond != prod.cho || time.Duration(o.HanTx.Tong)*time.Millisecond != prod.tong {
			t.Errorf("%s: hạn của oracle %+v, muốn hanTxTheoEnv(production) = %+v", o.Ca, o.HanTx, prod)
		}
		if o.SoAuditRegistered != chot.auditNest || o.IdleInTransactionSau != chot.idleNest {
			t.Errorf("%s: oracle audit %d, idle %d; muốn %d, %d (ID-031)", o.Ca, o.SoAuditRegistered,
				o.IdleInTransactionSau, chot.auditNest, chot.idleNest)
		}
		t.Run(o.Ca, func(t *testing.T) { chayCaHanTxDK(t, db, pool, sql, o, chot.sqlGo, i) })
	}
}

func chayCaHanTxDK(t *testing.T, db *testdb.DB, pool *pgxpool.Pool, sql *vetSQLDK, o caHanTxDK, sqlGo []string, i int) {
	ctx := context.Background()
	rdb := testredis.DB15(t)
	hk := moiHookDK(rdb)
	g := &henGiaTx{}
	kho := moiKhoDK(&store{pool: pool, han: pg.HanLayKetNoi, hen: g.hen}, nil)
	ad := &auditDK{}
	moc := time.UnixMilli(o.DongHo).UTC()
	var bam func(string, int) (string, error)
	if o.Ca == "het-han-luc-bam" {
		bam = func(pw string, cost int) (string, error) {
			g.no(0) // tới hạn khi đang băm
			return bamMatKhau(pw, cost)
		}
	}
	ben := moiBenDK(rdb, kho, ad, quyenDK(pool, rdb), moc, o.HangDoi.UUID, o.HangDoi.Hex32, bam)
	pw, _ := matKhauDangNhapThu(t)
	ctxL := context.WithValue(ctx, khoaLuong{}, "dk")
	than := thanDangKy(o.Email, pw, "Hạn tx")
	xff := fmt.Sprintf("10.121.233.%d", i+1)
	sql.xoa()
	defer sql.datKhiBatDau(nil)
	defer hk.datTruoc(nil)
	var rec *httptest.ResponseRecorder
	switch o.Ca {
	case "het-han-luc-bam":
		rec = ben.goi(ctxL, than, xff)
	case "het-han-sau-insert":
		var mot sync.Once
		hk.datTruoc(func(c context.Context, l []string) {
			if luongDK(c) == "dk" && strings.EqualFold(l[0], "set") && strings.HasPrefix(l[1], "session:") {
				mot.Do(func() { g.no(0) }) // tới hạn khi lệnh Redis đầu của PhatHanh đang chờ
			}
		})
		rec = ben.goi(ctxL, than, xff)
	case "insert-cho-khoa-rollback", "insert-cho-khoa-commit":
		kia, err := db.Conn.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = kia.Rollback(ctx) }()
		if _, err := kia.Exec(ctx, cauChenUserKho, uuid.NewString(), o.Email, "khong-phai-bcrypt", "USER", 1, 0); err != nil {
			t.Fatal(err)
		}
		insertDi := make(chan struct{})
		var mot sync.Once
		sql.datKhiBatDau(func(luong, nhan string) {
			if luong == "dk" && nhan == "TaoUser" {
				mot.Do(func() { close(insertDi) })
			}
		})
		xong := make(chan *httptest.ResponseRecorder, 1)
		go func() { xong <- ben.goi(ctxL, than, xff) }()
		choKenhTx(t, insertDi, "INSERT của register bắt đầu")
		henXong := make(chan struct{})
		go func() {
			g.no(0) // tới hạn khi INSERT đang chờ khoá: đánh dấu rồi chờ mutex
			close(henXong)
		}()
		txdk := kho.layTx("dk")
		for n := 0; !txdk.toiHan.Load(); n++ {
			if n > 10000 {
				t.Fatal("bộ hẹn giờ không đánh dấu tới hạn")
			}
			time.Sleep(time.Millisecond)
		}
		if o.Ca == "insert-cho-khoa-commit" {
			err = kia.Commit(ctx)
		} else {
			err = kia.Rollback(ctx)
		}
		if err != nil {
			t.Fatal(err)
		}
		select {
		case rec = <-xong:
		case <-time.After(10 * time.Second):
			t.Fatal("register không trả sau khi phiên kia nhả khoá")
		}
		choKenhTx(t, henXong, "bộ hẹn giờ xong")
	case "pool-can":
		var giu []*pgxpool.Conn
		for range pool.Stat().MaxConns() {
			c, err := pool.Acquire(ctx)
			if err != nil {
				t.Fatal(err)
			}
			giu = append(giu, c)
		}
		rec = ben.goi(ctxL, than, xff)
		for _, c := range giu {
			c.Release()
		}
	default:
		t.Fatalf("ca lạ %q", o.Ca)
	}

	if rec.Code != o.Status || msgDK(rec.Body.Bytes()) != o.Msg || len(rec.Header().Values("Set-Cookie")) != o.SetCookie {
		t.Errorf("= %d %s, %d Set-Cookie; oracle %d %q, %d", rec.Code, rec.Body, len(rec.Header().Values("Set-Cookie")),
			o.Status, o.Msg, o.SetCookie)
	}
	loi := kho.layLoi("dk")
	if loi.cau != o.CauLoi || maDK(loi.err) != o.Ma {
		t.Errorf("câu lỗi %q mã %q (%v); oracle %q %q", loi.cau, maDK(loi.err), loi.err, o.CauLoi, o.Ma)
	}
	txdk := kho.layTx("dk")
	if hetHan := txdk != nil && txdk.hetHan.Load(); hetHan != o.RollbackOHan {
		t.Errorf("rollbackOHan (txDK.hetHan) = %v, oracle %v", hetHan, o.RollbackOHan)
	}
	if got := sql.txCua("dk"); !slices.Equal(got, sqlGo) {
		t.Errorf("câu tx Go = %q, muốn %q", got, sqlGo)
	}
	uid := kho.layUID("dk")
	thay := map[string]string{uid: "«uid»"}
	if uid != "" {
		thay[bamHexDua(refreshThu(t, uid, o.HangDoi.UUID[0], moc))] = "«hashRefresh»"
	}
	vetGo, vetNest := dongVetDK(chuanVetDK(hk.lay("dk"), thay)), dongVetDK(authdiff.ChuanVet(o.VetRedis))
	if !slices.Equal(vetGo, vetNest) {
		t.Errorf("vết Redis:\n  Go:\n    %s\n  oracle:\n    %s", strings.Join(vetGo, "\n    "), strings.Join(vetNest, "\n    "))
	}
	if n := soUserTheoEmailKho(t, db.URL, o.Email); n != o.SoUser {
		t.Errorf("số dòng iam.users = %d, oracle %d", n, o.SoUser)
	}
	if ds := ad.lay(); len(ds) != 0 {
		t.Errorf("audit Go = %+v, muốn không dòng nào (ID-031: chỉ ghi sau COMMIT thành công)", ds)
	}
	// hangDoi của --han-tx là hàng CẤP (probe chỉ đòi không lấy quá, không đòi
	// dùng hết); phần Nest dùng suy từ oracle: sid ⇔ vetRedis có lệnh mang sid
	// (PhatHanh đã chạy), hex XSRF ⇔ có Set-Cookie.
	soSidNest, soHexNest := 0, 0
	for _, l := range o.VetRedis {
		if len(o.HangDoi.UUID) > 0 && strings.Contains(strings.Join(l, " "), o.HangDoi.UUID[0]) {
			soSidNest = 1
			break
		}
	}
	if o.SetCookie > 0 {
		soHexNest = 1
	}
	for _, q := range []struct {
		ten       string
		h         *hangDK
		cap, dung int
	}{{"sid", ben.sid, len(o.HangDoi.UUID), soSidNest}, {"hex", ben.hex, len(o.HangDoi.Hex32), soHexNest}} {
		if con, thua := q.h.conLai(); con != q.cap-q.dung || thua != 0 {
			t.Errorf("hàng đợi %s: Go còn %d, lấy thừa %d; Nest dùng %d trên %d cấp", q.ten, con, thua, q.dung, q.cap)
		}
	}
	kiemKetNoiDaTraTx(t, pool)
	if n := soIdleTrongTxDK(t, db); n != 0 {
		t.Errorf("%d phiên idle in transaction, muốn 0 (ID-035)", n)
	}
}

// ROLLBACK ở hạn tới DB TRƯỚC khi service trả (spec SP2 §12.3 "Tới hạn khi tx
// còn mở", §12.5.7; hợp đồng 2b §4 dòng 3), thời gian ảo:
//   - luc-bam: hạn tới khi đang băm — ngay sau đó, service còn đang băm, kết
//     nối của tx đã về pool và không phiên nào kẹt trong transaction;
//   - sau-insert: hạn tới khi lệnh Redis đầu của PhatHanh đang chờ — trong lúc
//     lệnh đó còn chờ, khoá unique của email đã nhả: phiên khác INSERT cùng
//     email xong ngay (lock_timeout 2 s). Register vẫn 500 (COMMIT không gửi),
//     dòng còn lại là của phiên kia.
func TestDangKy_HetHan_RollbackDungHan(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres và Redis DB 15")
	}
	db, pool, sql := poolDK(t, 4)
	ctx := context.Background()
	pw, _ := matKhauDangNhapThu(t)
	for i, ca := range []struct {
		ten    string
		sauIns bool
		suKien []string
		sqlGo  []string
		soUser int
	}{
		{"luc-bam", false, []string{"han", "service-tra"}, []string{"begin", "UserTheoEmail", "rollback"}, 0},
		{"sau-insert", true, []string{"han", "phien-khac-chen", "service-tra"},
			[]string{"begin", "UserTheoEmail", "TaoUser", "rollback"}, 1},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			rdb := testredis.DB15(t)
			hk := moiHookDK(rdb)
			g := &henGiaTx{}
			kho := moiKhoDK(&store{pool: pool, han: pg.HanLayKetNoi, hen: g.hen}, nil)
			email := "het-han-dung-han-" + ca.ten + "@auth.test"
			var mu sync.Mutex
			var suKien []string
			ghi := func(s string) {
				mu.Lock()
				defer mu.Unlock()
				suKien = append(suKien, s)
			}
			// taiHan: tới hạn rồi kiểm DB NGAY, trong lúc service còn chờ.
			taiHan := func() {
				g.no(0)
				ghi("han")
				if n := pool.Stat().AcquiredConns(); n != 0 {
					t.Errorf("ngay sau hạn: pool còn %d kết nối đang mượn, muốn 0 (ROLLBACK đã trả kết nối)", n)
				}
				if n := soIdleTrongTxDK(t, db); n != 0 {
					t.Errorf("ngay sau hạn: %d phiên idle in transaction, muốn 0", n)
				}
				if ca.sauIns {
					if _, err := db.Conn.Exec(ctx, `SET lock_timeout = '2s'`); err != nil {
						t.Fatal(err)
					}
					if _, err := db.Conn.Exec(ctx, cauChenUserKho, uuid.NewString(), email, "khong-phai-bcrypt", "USER", 1, 0); err != nil {
						t.Errorf("phiên khác chèn cùng email ngay sau hạn: %v (khoá chưa nhả)", err)
						return
					}
					ghi("phien-khac-chen")
				}
			}
			var bam func(string, int) (string, error)
			if ca.sauIns {
				var mot sync.Once
				hk.datTruoc(func(c context.Context, l []string) {
					if luongDK(c) == "dk" && strings.EqualFold(l[0], "set") && strings.HasPrefix(l[1], "session:") {
						mot.Do(taiHan)
					}
				})
			} else {
				bam = func(pw string, cost int) (string, error) {
					taiHan()
					return bamMatKhau(pw, cost)
				}
			}
			ben := moiBenDK(rdb, kho, &auditDK{}, quyenDK(pool, rdb), dongHoThu(), []string{sidThu}, []string{hexThu}, bam)
			sql.xoa()
			rec := ben.goi(context.WithValue(ctx, khoaLuong{}, "dk"), thanDangKy(email, pw, "Đúng hạn"),
				fmt.Sprintf("10.121.234.%d", i+1))
			ghi("service-tra")
			if rec.Code != http.StatusInternalServerError {
				t.Errorf("= %d %s, muốn 500", rec.Code, rec.Body)
			}
			mu.Lock()
			if !slices.Equal(suKien, ca.suKien) {
				t.Errorf("sự kiện = %q, muốn %q", suKien, ca.suKien)
			}
			mu.Unlock()
			if txdk := kho.layTx("dk"); txdk == nil || !txdk.hetHan.Load() {
				t.Error("txDK.hetHan = false, muốn ROLLBACK ở hạn")
			}
			if got := sql.txCua("dk"); !slices.Equal(got, ca.sqlGo) {
				t.Errorf("câu tx Go = %q, muốn %q", got, ca.sqlGo)
			}
			if n := soUserTheoEmailKho(t, db.URL, email); n != ca.soUser {
				t.Errorf("số dòng %s = %d, muốn %d", email, n, ca.soUser)
			}
		})
	}
}

// ── COMMIT lỗi (§12.5.4) ───────────────────────────────────────────────────

// COMMIT lỗi (spec SP2 §12.3 bước 11, §12.5.4, §4.3 "REGISTER COMMIT lỗi";
// NB-045, ID-031): constraint trigger hoãn chỉ chạy lúc COMMIT ⇒ INSERT qua,
// lệnh phiên và dựng lại perms đã gửi (vết trùng vết thành công của Nest:
// dòng A của dua-dangky.jsonl, cùng đồng hồ và sid), rồi COMMIT lỗi P0001 ⇒
// 500, không Set-Cookie. Phiên Redis mồ côi còn (session, refresh_token,
// user_sessions) và sid của nó có trong log auth.phat_phien (A47); Go không
// ghi audit; không dòng iam.users nào; kết nối về pool. Trigger chỉ tạo trên
// database schema_selftest_* (hợp đồng 2b §0 "Postgres").
func TestDangKy_CommitLoi_PhienMoCoiKhongAudit(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres và Redis DB 15")
	}
	o := docOracleDuaDK(t)
	ctx := context.Background()
	db, pool, sql := poolDK(t, 4)
	if !strings.HasPrefix(db.Ten, "schema_selftest_") {
		t.Fatalf("database %q không phải database test", db.Ten)
	}
	for _, cau := range []string{
		`CREATE FUNCTION public.thu_2b_commit_loi() RETURNS trigger LANGUAGE plpgsql ` +
			`AS $$ BEGIN RAISE EXCEPTION 'thu 2b: commit loi'; END $$`,
		`CREATE CONSTRAINT TRIGGER thu_2b_commit_loi AFTER INSERT ON iam.users ` +
			`DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION public.thu_2b_commit_loi()`,
	} {
		if _, err := db.Conn.Exec(ctx, cau); err != nil {
			t.Fatal(err)
		}
	}
	rdb := testredis.DB15(t)
	hk := moiHookDK(rdb)
	kho := moiKhoDK(&store{pool: pool, han: pg.HanLayKetNoi}, nil)
	ad := &auditDK{sql: sql}
	moc := time.UnixMilli(o.DongHo).UTC()
	sid := o.HangDoi["A"].UUID[0]
	ben := moiBenDK(rdb, kho, ad, quyenDK(pool, rdb), moc, []string{sid}, o.HangDoi["A"].Hex32, nil)
	pw, _ := matKhauDangNhapThu(t)
	const email = "commit-loi@auth.test"
	sql.xoa()
	rec := ben.goi(context.WithValue(ctx, khoaLuong{}, "dk"), thanDangKy(email, pw, "Commit lỗi"), "10.121.235.1")
	if rec.Code != http.StatusInternalServerError || msgDK(rec.Body.Bytes()) != "Internal server error" {
		t.Errorf("= %d %s, muốn 500", rec.Code, rec.Body)
	}
	if sc := rec.Header().Values("Set-Cookie"); len(sc) != 0 {
		t.Errorf("Set-Cookie = %q, muốn không có", sc)
	}
	var pe *pgconn.PgError
	if loi := kho.layLoi("dk"); loi.cau != "commit" || !errors.As(loi.err, &pe) || pe.Code != "P0001" {
		t.Errorf("lỗi đầu tiên = %q %v, muốn commit P0001", loi.cau, loi.err)
	}
	if got, muon := sql.txCua("dk"), []string{"begin", "UserTheoEmail", "TaoUser", "commit/P0001"}; !slices.Equal(got, muon) {
		t.Errorf("câu tx = %q, muốn %q", got, muon)
	}
	uid := kho.layUID("dk")
	if uid == "" {
		t.Fatal("INSERT không chạy")
	}
	refresh := refreshThu(t, uid, sid, moc)
	var lenhNest [][]string
	for _, l := range o.Vet {
		lenhNest = append(lenhNest, l.Lenh)
	}
	vetNest := dongVetDK(authdiff.ChuanVet(lenhNest))
	vetGo := dongVetDK(chuanVetDK(hk.lay("dk"), map[string]string{uid: "«uidA»", bamHexDua(refresh): "«hashRefreshA»"}))
	if !slices.Equal(vetGo, vetNest) {
		t.Errorf("vết Redis (như register thành công của Nest):\n  Go:\n    %s\n  Nest:\n    %s",
			strings.Join(vetGo, "\n    "), strings.Join(vetNest, "\n    "))
	}
	if ph, err := rdb.Get(ctx, "session:"+sid).Result(); err != nil || !strings.Contains(ph, `"userId":"`+uid+`"`) {
		t.Errorf("session:%s = (%q, %v), muốn phiên mồ côi còn", sid, ph, err)
	}
	if rt, err := rdb.Get(ctx, "refresh_token:"+sid).Result(); err != nil || rt != bamHexDua(refresh) {
		t.Errorf("refresh_token:%s = (%q, %v), muốn còn", sid, rt, err)
	}
	if _, err := rdb.ZScore(ctx, "user_sessions:"+uid, sid).Result(); err != nil {
		t.Errorf("user_sessions:%s không còn sid %s: %v", uid, sid, err)
	}
	logs := ben.log.lay()
	if len(logs) != 1 || logs[0].msg != "auth.phat_phien" || logs[0].attr["sid"] != sid || logs[0].attr["userId"] != uid {
		t.Errorf("log = %+v, muốn một dòng auth.phat_phien {sid, userId} của phiên mồ côi", logs)
	}
	if ds := ad.lay(); len(ds) != 0 {
		t.Errorf("audit = %+v, muốn không dòng nào (COMMIT lỗi ⇒ Go không audit, ID-031)", ds)
	}
	if n := soUserTheoEmailKho(t, db.URL, email); n != 0 {
		t.Errorf("số dòng %s = %d, muốn 0", email, n)
	}
	kiemKetNoiDaTraTx(t, pool)
}
