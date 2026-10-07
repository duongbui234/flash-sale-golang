package auth

// Integration test mức store của iam/auth (ADR-004 §5): Postgres thật, database
// test tự tạo và tự xoá (test/testdb). Skip khi -short, trừ TestHanTx_TheoEnv
// (hàm thuần).
//
// Lát 2b (M9; spec SP2 §12.1 M9, §12.3; hợp đồng 2b §2 Task 6): UserTheoEmail,
// TaoUser, transaction đăng ký và thời hạn của nó. Câu SQL Go gửi ghi bằng
// pgx.QueryTracer trên pool thử (vetSQLTx), không móc vào code sản phẩm. Bộ
// hẹn giờ của tx là henGiaTx — hạn chạy theo thời gian ẢO (phán quyết
// controller 2b §5 mục 1): test tự chọn lúc tới hạn, không ngủ, nên không
// chập chờn. Thời gian thật chỉ ở hạn Acquire của pool cạn (không có đua: pool
// bị giữ tới khi batDauDangKy trả) và ở một test của time.AfterFunc thật (chỉ
// đòi "không sớm hơn tong").

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

// User mẫu của test store (chỉ nằm trong database test).
const (
	uidStoreUser   = "0199f9a0-0000-7000-8000-000000000001"
	uidStoreSeller = "0199f9a0-0000-7000-8000-000000000002"
)

// poolStore: database test có schema và hai user mẫu (USER, SELLER); thamSo
// thêm vào URL của pool (vd. pool_max_conns của pgxpool).
func poolStore(t *testing.T, thamSo url.Values) *pgxpool.Pool {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	for id, role := range map[string]string{uidStoreUser: "USER", uidStoreSeller: "SELLER"} {
		if _, err := db.Conn.Exec(context.Background(), cauChenUser, id, id+"@store.test", role); err != nil {
			t.Fatal(err)
		}
	}
	u, err := url.Parse(db.URL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	for k, v := range thamSo {
		q[k] = v
	}
	u.RawQuery = q.Encode()
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: u.String()})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	// Đăng ký SAU cleanup DROP của testdb ⇒ chạy TRƯỚC nó: đóng pool rồi mới xoá DB.
	t.Cleanup(pool.Close)
	return pool
}

// cauChenUser: một dòng iam.users theo thứ tự cột của db/schema.sql (id, email,
// mật khẩu, name, phone, avatar, role, status, deleted, created_at,
// updated_at); cột mật khẩu là chuỗi giữ chỗ không phải bcrypt.
const cauChenUser = `INSERT INTO iam.users VALUES ($1::text::uuid, $2, 'khong-phai-bcrypt', NULL, NULL, NULL, ` +
	`$3::text::iam."Role", 1, 0, now(), now())`

// cauPrismaUserTheoID: câu Prisma của prisma.user.findUnique({ where: { id } })
// (spec SP2 §4.4; KS2 phien-token/p-auth-sql.out) — mệnh đề FROM, WHERE,
// LIMIT, OFFSET nguyên văn, danh sách cột rút về hai cột mà generateTokens
// dùng (id, role::text) — với ba tham số dạng chữ như pg của Node gửi (id,
// "1", "0").
const cauPrismaUserTheoID = `SELECT "iam"."users"."id", "iam"."users"."role"::text ` +
	`FROM "iam"."users" WHERE ("iam"."users"."id" = $1 AND 1=1) LIMIT $2 OFFSET $3`

// ketQuaTim: kết quả một lần tìm user — có dòng (id dạng chuẩn, role), không
// dòng, hay SQLSTATE của lỗi.
type ketQuaTim struct {
	co       bool
	id, role string
	maLoi    string
}

// timTheoPrisma chạy câu Prisma qua giao thức đơn giản: tham số thành literal
// chữ, PG tự suy kiểu uuid từ cột — cùng cách pg của Node gửi tham số dạng
// chữ không kèm kiểu.
func timTheoPrisma(t *testing.T, pool *pgxpool.Pool, id string) ketQuaTim {
	t.Helper()
	var u uuid.UUID
	var role string
	err := pool.QueryRow(context.Background(), cauPrismaUserTheoID, pgx.QueryExecModeSimpleProtocol, id, "1", "0").
		Scan(&u, &role)
	return thanhKetQua(t, u.String(), role, err)
}

func thanhKetQua(t *testing.T, id, role string, err error) ketQuaTim {
	t.Helper()
	var pe *pgconn.PgError
	switch {
	case err == nil:
		return ketQuaTim{co: true, id: id, role: role}
	case errors.Is(err, pgx.ErrNoRows):
		return ketQuaTim{}
	case errors.As(err, &pe):
		return ketQuaTim{maLoi: pe.Code}
	}
	t.Fatalf("lỗi không phải của PG: %v", err)
	return ketQuaTim{}
}

// UserTheoID (spec SP2 §4.4, §5.4 bước 6) cho đúng kết quả câu Prisma (mệnh
// đề WHERE nguyên văn) trên cùng database: uuid viết hoa, có ngoặc nhọn hay
// không gạch nối vẫn khớp và id trả về dạng chuẩn; không có dòng ⇒ (false,
// nil); chuỗi không phải uuid (kể cả rỗng, có dấu cách) ⇒ 22P02 ở cả hai.
func TestUserTheoID_KhopCauPrisma(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres")
	}
	pool := poolStore(t, nil)
	s := &store{pool: pool, han: pg.HanLayKetNoi}
	for _, ca := range []struct {
		id   string
		muon ketQuaTim
	}{
		{uidStoreUser, ketQuaTim{co: true, id: uidStoreUser, role: "USER"}},
		{uidStoreSeller, ketQuaTim{co: true, id: uidStoreSeller, role: "SELLER"}},
		{"0199F9A0-0000-7000-8000-000000000001", ketQuaTim{co: true, id: uidStoreUser, role: "USER"}},
		{"{0199f9a0-0000-7000-8000-000000000001}", ketQuaTim{co: true, id: uidStoreUser, role: "USER"}},
		{"0199f9a0000070008000000000000001", ketQuaTim{co: true, id: uidStoreUser, role: "USER"}},
		{"0199f9a0-0000-7000-8000-00000000ffff", ketQuaTim{}},
		{"abc", ketQuaTim{maLoi: "22P02"}},
		{"", ketQuaTim{maLoi: "22P02"}},
		{uidStoreUser + " ", ketQuaTim{maLoi: "22P02"}},
	} {
		prisma := timTheoPrisma(t, pool, ca.id)
		u, co, err := s.userTheoID(context.Background(), ca.id)
		var goKQ ketQuaTim
		if err != nil {
			goKQ = thanhKetQua(t, "", "", err)
		} else if co {
			goKQ = ketQuaTim{co: true, id: u.ID, role: u.Role}
		}
		if prisma != ca.muon || goKQ != ca.muon {
			t.Errorf("id %q: Prisma %+v, Go %+v, muốn %+v", ca.id, prisma, goKQ, ca.muon)
		}
	}
}

// Hạn lấy kết nối (pg.HanLayKetNoi ở production) chặn việc chờ pool cạn dù ctx
// không có hạn (service chạy dưới context.WithoutCancel): pool một kết nối,
// kết nối đang bị giữ ⇒ userTheoID trả context.DeadlineExceeded sau đúng hạn;
// nhả kết nối thì chạy lại được.
func TestStore_HetHanLayKetNoi(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres")
	}
	pool := poolStore(t, url.Values{"pool_max_conns": {"1"}})
	giu, err := pool.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	s := &store{pool: pool, han: 200 * time.Millisecond}
	dau := time.Now()
	_, co, err := s.userTheoID(context.WithoutCancel(context.Background()), uidStoreUser)
	troi := time.Since(dau)
	if !errors.Is(err, context.DeadlineExceeded) || co {
		t.Fatalf("pool cạn: (co=%v, err=%v), muốn context.DeadlineExceeded", co, err)
	}
	if troi < 200*time.Millisecond || troi > 5*time.Second {
		t.Errorf("chờ %v, muốn khoảng hạn 200ms", troi)
	}
	giu.Release()
	u, co, err := s.userTheoID(context.Background(), uidStoreUser)
	if err != nil || !co || u != (authn.NguoiDung{ID: uidStoreUser, Role: "USER"}) {
		t.Errorf("sau khi nhả kết nối: (%+v, %v, %v)", u, co, err)
	}
}

// ── Lát 2b (M9): UserTheoEmail, TaoUser, transaction đăng ký, thời hạn ──

// hanTxThu: hạn nhỏ của test (hợp đồng 2b §2 Task 6, chốt; Task 8 dùng lại).
// tong chỉ là số store đưa cho bộ hẹn giờ (henGiaTx ghi lại, không chờ); cho
// là hạn THẬT của Acquire.
var hanTxThu = hanTx{cho: 200 * time.Millisecond, tong: 300 * time.Millisecond}

// production ⇒ maxWait 2 s, timeout 5 s (mặc định Prisma 7.8); môi trường khác
// ⇒ transactionOptions của prisma.service.ts:20-31 (10 s, 5 phút). So đúng chữ
// "production" như isProduction của Nest.
func TestHanTx_TheoEnv(t *testing.T) {
	for env, muon := range map[string]hanTx{
		"production":  {cho: 2 * time.Second, tong: 5 * time.Second},
		"development": {cho: 10 * time.Second, tong: 300 * time.Second},
		"test":        {cho: 10 * time.Second, tong: 300 * time.Second},
		"":            {cho: 10 * time.Second, tong: 300 * time.Second},
		"Production":  {cho: 10 * time.Second, tong: 300 * time.Second},
	} {
		if got := hanTxTheoEnv(env); got != muon {
			t.Errorf("hanTxTheoEnv(%q) = %+v, muốn %+v", env, got, muon)
		}
	}
}

// khoaNhanTx: khoá context mang nhãn câu từ TraceQueryStart sang TraceQueryEnd.
type khoaNhanTx struct{}

// vetSQLTx ghi câu SQL pool thử gửi, theo thứ tự XONG: "begin", "commit",
// "rollback" (lệnh của pgx.Tx), tên câu sqlc ("UserTheoEmail", "TaoUser"… từ
// dòng "-- name: X"), hay "khac: <câu>"; câu lỗi PG thêm "/<SQLSTATE>".
// khiBatDau (nếu có) chạy trong goroutine gửi câu, ngay trước khi gửi.
type vetSQLTx struct {
	mu        sync.Mutex
	cau       []string
	khiBatDau func(nhan string)
}

func nhanCauTx(sql string) string {
	s := strings.TrimSpace(sql)
	switch l := strings.ToLower(s); {
	case l == "begin" || l == "commit" || l == "rollback":
		return l
	case strings.HasPrefix(s, "-- name: "):
		return strings.Fields(strings.TrimPrefix(s, "-- name: "))[0]
	}
	return "khac: " + s
}

func (v *vetSQLTx) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	nhan := nhanCauTx(d.SQL)
	v.mu.Lock()
	f := v.khiBatDau
	v.mu.Unlock()
	if f != nil {
		f(nhan)
	}
	return context.WithValue(ctx, khoaNhanTx{}, nhan)
}

func (v *vetSQLTx) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryEndData) {
	nhan, _ := ctx.Value(khoaNhanTx{}).(string)
	var pe *pgconn.PgError
	if errors.As(d.Err, &pe) {
		nhan += "/" + pe.Code
	}
	v.mu.Lock()
	v.cau = append(v.cau, nhan)
	v.mu.Unlock()
}

func (v *vetSQLTx) lay() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return append([]string(nil), v.cau...)
}

func (v *vetSQLTx) xoa() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.cau = nil
	v.khiBatDau = nil
}

func kiemVetTx(t *testing.T, v *vetSQLTx, muon ...string) {
	t.Helper()
	if got := v.lay(); strings.Join(got, " | ") != strings.Join(muon, " | ") {
		t.Errorf("câu SQL %q, muốn %q", got, muon)
	}
}

// poolTx: database test có schema và một pool dựng như pg.New (cùng
// AfterConnect nạp enum/uuid, CacheDescribe, hạn nối — lấy bằng Config() của
// pool pg.New) nhưng MaxConns = n và có tracer vetSQLTx. Mở sẵn đủ n kết nối
// rồi xoá vết: vết chỉ còn câu của test.
func poolTx(t *testing.T, n int32) (*testdb.DB, *pgxpool.Pool, *vetSQLTx) {
	t.Helper()
	ctx := context.Background()
	db := testdb.TaoDatabaseCoSchema(t)
	goc, err := pg.New(ctx, &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatal(err)
	}
	cfg := goc.Config()
	goc.Close()
	vet := &vetSQLTx{}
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

// henGiaTx: bộ hẹn giờ giả của tx đăng ký (thời gian ảo). store gọi hen(d, f)
// thay time.AfterFunc; test gọi no(i) để hẹn thứ i tới hạn đúng lúc mình chọn:
// no chạy f trong goroutine gọi nó và chỉ trả khi f trả. Stop như *time.Timer:
// đã dừng hay đã nổ thì no không chạy f.
type henGiaTx struct {
	mu   sync.Mutex
	han  []time.Duration
	viec []*henMotTx
}

type henMotTx struct {
	mu       sync.Mutex
	f        func()
	dung, no bool
}

func (h *henMotTx) Stop() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	dang := !h.dung && !h.no
	h.dung = true
	return dang
}

func (g *henGiaTx) hen(d time.Duration, f func()) henTx {
	g.mu.Lock()
	defer g.mu.Unlock()
	m := &henMotTx{f: f}
	g.han = append(g.han, d)
	g.viec = append(g.viec, m)
	return m
}

func (g *henGiaTx) no(i int) bool {
	g.mu.Lock()
	m := g.viec[i]
	g.mu.Unlock()
	m.mu.Lock()
	if m.dung || m.no {
		m.mu.Unlock()
		return false
	}
	m.no = true
	m.mu.Unlock()
	m.f()
	return true
}

func (g *henGiaTx) daDung(i int) bool {
	g.mu.Lock()
	m := g.viec[i]
	g.mu.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.dung
}

// cauChenUserKho: một dòng iam.users đủ cột (id, email, password, role,
// status, deleted); password là chuỗi giữ chỗ không phải bcrypt.
const cauChenUserKho = `INSERT INTO iam.users VALUES ($1::text::uuid, $2, $3, NULL, NULL, NULL, ` +
	`$4::text::iam."Role", $5, $6, now(), now())`

// cauPrismaUserTheoEmailKho: câu Prisma của findUnique({ where: { email } })
// (spec SP2 §4.4: cùng câu với "email" = $1), cột rút về ba cột Go đọc.
const cauPrismaUserTheoEmailKho = `SELECT "iam"."users"."id", "iam"."users"."role"::text, "iam"."users"."password" ` +
	`FROM "iam"."users" WHERE ("iam"."users"."email" = $1 AND 1=1) LIMIT $2 OFFSET $3`

func kiemKetNoiDaTraTx(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	if n := pool.Stat().AcquiredConns(); n != 0 {
		t.Errorf("pool còn %d kết nối đang mượn, muốn 0 (kết nối của tx đã trả)", n)
	}
}

func soUserTheoEmailKho(t *testing.T, url, email string) int {
	t.Helper()
	ctx := context.Background()
	c, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close(ctx) }()
	var n int
	if err := c.QueryRow(ctx, `SELECT count(*) FROM iam.users WHERE email = $1`, email).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// UserTheoEmail (spec SP2 §12.1 M9, §4.4; NB-041, NB-036) cho đúng kết quả
// câu Prisma trên cùng database, ở pool (login) và trong tx (register): so
// phân biệt hoa thường, không trim, không lọc status/deleted; password trả
// nguyên văn; cặp surrogate ở domain (4 byte UTF-8) khớp.
func TestStore_UserTheoEmail_PhanBietHoaThuong(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres")
	}
	ctx := context.Background()
	db, pool, _ := poolTx(t, 4)
	const (
		id1 = "0199f9a0-0000-7000-8000-0000000000e1"
		id2 = "0199f9a0-0000-7000-8000-0000000000e2"
		id3 = "0199f9a0-0000-7000-8000-0000000000e3"
		id4 = "0199f9a0-0000-7000-8000-0000000000e4"
	)
	emoji := "a@" + string(rune(0x1f600)) + ".com"
	for _, d := range [][]any{
		{id1, "nguoi.dung@store.test", "khong-phai-bcrypt-1", "USER", 1, 0},
		{id2, "Nguoi.Dung@store.test", "khong-phai-bcrypt-2", "SELLER", 1, 0},
		{id3, "da.khoa@store.test", "__anonymized__", "ADMIN", 0, 1},
		{id4, emoji, "", "USER", 1, 0},
	} {
		if _, err := db.Conn.Exec(ctx, cauChenUserKho, d...); err != nil {
			t.Fatal(err)
		}
	}
	type kq struct {
		co              bool
		id, role, matKh string
	}
	muon := map[string]kq{
		"nguoi.dung@store.test":  {true, id1, "USER", "khong-phai-bcrypt-1"},
		"Nguoi.Dung@store.test":  {true, id2, "SELLER", "khong-phai-bcrypt-2"},
		"NGUOI.DUNG@store.test":  {},
		" nguoi.dung@store.test": {},
		"nguoi.dung@store.test ": {},
		"da.khoa@store.test":     {true, id3, "ADMIN", "__anonymized__"},
		emoji:                    {true, id4, "USER", ""},
		"vang@store.test":        {},
	}
	s := &store{pool: pool, han: pg.HanLayKetNoi}
	for email, m := range muon {
		var p kq
		var u uuid.UUID
		err := pool.QueryRow(ctx, cauPrismaUserTheoEmailKho, pgx.QueryExecModeSimpleProtocol, email, "1", "0").
			Scan(&u, &p.role, &p.matKh)
		switch {
		case err == nil:
			p.co, p.id = true, u.String()
		case !errors.Is(err, pgx.ErrNoRows):
			t.Fatal(err)
		}
		g, co, err := s.userTheoEmail(ctx, email)
		if err != nil {
			t.Fatalf("userTheoEmail(%q): %v", email, err)
		}
		goKQ := kq{co, g.ID, g.Role, g.MatKhau}
		if p != m || goKQ != m {
			t.Errorf("email %q: Prisma %+v, Go %+v, muốn %+v", email, p, goKQ, m)
		}
	}
	tx, err := s.batDauDangKy(ctx, hanTxThu)
	if err != nil {
		t.Fatal(err)
	}
	g, co, err := tx.userTheoEmail(ctx, "Nguoi.Dung@store.test")
	if err != nil || !co || g != (nguoiDungMK{NguoiDung: authn.NguoiDung{ID: id2, Role: "SELLER"}, MatKhau: "khong-phai-bcrypt-2"}) {
		t.Errorf("tx.userTheoEmail: (%+v, %v, %v)", g, co, err)
	}
	if err := tx.rollback(ctx); err != nil {
		t.Fatal(err)
	}
	kiemKetNoiDaTraTx(t, pool)
}

// TaoUser trong tx (spec SP2 §12.1 M9, §4.4; KS2 M1 §9): BEGIN → SELECT →
// INSERT → COMMIT trên MỘT kết nối; role USER, status 1, deleted 0 gửi tường
// minh; phone và avatar không gửi (cột mặc định NULL, như Prisma bỏ field
// vắng); created_at = updated_at = luc đổi sang UTC rồi
// CẮT ms (không làm tròn: .123999999 ⇒ .123, PG timestamp(3) tự làm thì ra
// .124); id do DB sinh (uuid v7, dạng chuẩn). Bộ hẹn giờ hẹn đúng tong và bị
// dừng khi COMMIT; sau COMMIT mọi thao tác không gửi SQL.
func TestStore_TaoUser_CotVaMoc(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres")
	}
	ctx := context.Background()
	db, pool, vet := poolTx(t, 4)
	g := &henGiaTx{}
	s := &store{pool: pool, han: pg.HanLayKetNoi, hen: g.hen}
	const email = "moi@store.test"
	luc := time.Date(2026, 10, 6, 10, 20, 30, 123999999, time.FixedZone("ICT", 7*3600))

	tx, err := s.batDauDangKy(ctx, hanTxThu)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.han) != 1 || g.han[0] != hanTxThu.tong {
		t.Fatalf("hẹn %v, muốn một hẹn %v", g.han, hanTxThu.tong)
	}
	if _, co, err := tx.userTheoEmail(ctx, email); err != nil || co {
		t.Fatalf("tx.userTheoEmail email mới: (%v, %v)", co, err)
	}
	u, err := tx.taoUser(ctx, email, "khong-phai-bcrypt-tao", "Tên thử", luc)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.commit(ctx); err != nil {
		t.Fatal(err)
	}
	kiemVetTx(t, vet, "begin", "UserTheoEmail", "TaoUser", "commit")
	kiemKetNoiDaTraTx(t, pool)
	if !g.daDung(0) || g.no(0) {
		t.Error("COMMIT phải dừng bộ hẹn giờ")
	}
	id, err := uuid.Parse(u.ID)
	if err != nil || u.ID != id.String() || id.Version() != 7 || u.Role != "USER" {
		t.Errorf("taoUser trả %+v, muốn id uuid v7 dạng chuẩn và role USER", u)
	}

	var (
		dbID, dbEmail, dbMK, role string
		ten, phone, avatar        *string
		status, deleted           int
		taoLuc, suaLuc            time.Time
	)
	if err := db.Conn.QueryRow(ctx, `SELECT id::text, email, password, name, phone, avatar, role::text, status, `+
		`deleted, created_at, updated_at FROM iam.users WHERE email = $1`, email).
		Scan(&dbID, &dbEmail, &dbMK, &ten, &phone, &avatar, &role, &status, &deleted, &taoLuc, &suaLuc); err != nil {
		t.Fatal(err)
	}
	mocMuon := time.Date(2026, 10, 6, 3, 20, 30, 123000000, time.UTC)
	if dbID != u.ID || dbEmail != email || dbMK != "khong-phai-bcrypt-tao" || ten == nil || *ten != "Tên thử" ||
		phone != nil || avatar != nil || role != "USER" || status != 1 || deleted != 0 ||
		!taoLuc.Equal(mocMuon) || !suaLuc.Equal(mocMuon) {
		t.Errorf("dòng iam.users: id %s, email %s, password %q, name %v, phone %v, avatar %v, role %s, status %d, "+
			"deleted %d, created_at %v, updated_at %v; muốn mốc %v", dbID, dbEmail, dbMK, ten, phone, avatar, role,
			status, deleted, taoLuc, suaLuc, mocMuon)
	}

	vet.xoa()
	if err := tx.rollback(ctx); err != nil {
		t.Errorf("rollback sau commit: %v, muốn nil (không làm gì)", err)
	}
	if err := tx.commit(ctx); !errors.Is(err, errTxDaDong) {
		t.Errorf("commit lần hai: %v, muốn errTxDaDong", err)
	}
	if _, _, err := tx.userTheoEmail(ctx, email); !errors.Is(err, errTxDaDong) {
		t.Errorf("userTheoEmail sau commit: %v, muốn errTxDaDong", err)
	}
	kiemVetTx(t, vet)
}

// Bên gọi rollback (409, INSERT lỗi — spec SP2 §12.3 bước 5, 7): ROLLBACK một
// lần rồi trả kết nối, dừng bộ hẹn giờ; gọi lại không gửi gì. INSERT lỗi trả
// nguyên lỗi PG (23505 email trùng — NB-044, không map 409; 22021 name có
// NUL).
func TestTxDangKy_BenGoiRollback_MotLan(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres")
	}
	ctx := context.Background()
	db, pool, vet := poolTx(t, 4)
	const daCo = "da.co@store.test"
	if _, err := db.Conn.Exec(ctx, cauChenUserKho, "0199f9a0-0000-7000-8000-0000000000f1", daCo,
		"khong-phai-bcrypt", "USER", 1, 0); err != nil {
		t.Fatal(err)
	}
	luc := time.Date(2026, 10, 6, 3, 20, 30, 0, time.UTC)
	for _, ca := range []struct {
		ten, email, tenUser string
		chen                bool
		muonVet             []string
		maLoi               string
	}{
		{ten: "409", email: daCo, muonVet: []string{"begin", "UserTheoEmail", "rollback"}},
		{ten: "23505", email: daCo, chen: true, maLoi: "23505",
			muonVet: []string{"begin", "TaoUser/23505", "rollback"}},
		{ten: "22021", email: "nul@store.test", tenUser: "a\x00b", chen: true, maLoi: "22021",
			muonVet: []string{"begin", "TaoUser/22021", "rollback"}},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			g := &henGiaTx{}
			s := &store{pool: pool, han: pg.HanLayKetNoi, hen: g.hen}
			vet.xoa()
			tx, err := s.batDauDangKy(ctx, hanTxThu)
			if err != nil {
				t.Fatal(err)
			}
			if ca.chen {
				_, err := tx.taoUser(ctx, ca.email, "khong-phai-bcrypt", ca.tenUser, luc)
				var pe *pgconn.PgError
				if !errors.As(err, &pe) || pe.Code != ca.maLoi {
					t.Fatalf("taoUser: %v, muốn SQLSTATE %s", err, ca.maLoi)
				}
			} else if _, co, err := tx.userTheoEmail(ctx, ca.email); err != nil || !co {
				t.Fatalf("userTheoEmail: (%v, %v), muốn có dòng", co, err)
			}
			if err := tx.rollback(ctx); err != nil {
				t.Fatal(err)
			}
			kiemKetNoiDaTraTx(t, pool)
			if err := tx.rollback(ctx); err != nil {
				t.Errorf("rollback lần hai: %v", err)
			}
			if _, _, err := tx.userTheoEmail(ctx, ca.email); !errors.Is(err, errTxDaDong) {
				t.Errorf("userTheoEmail sau rollback: %v, muốn errTxDaDong", err)
			}
			kiemVetTx(t, vet, ca.muonVet...)
			if !g.daDung(0) || g.no(0) {
				t.Error("ROLLBACK phải dừng bộ hẹn giờ")
			}
		})
	}
}

// Tới hạn khi không có câu nào đang chạy (spec SP2 §12.3 "Thời hạn
// transaction"; ca het-han-luc-bam và het-han-sau-insert của han-tx-node.jsonl):
// bộ hẹn giờ gửi ROLLBACK và trả kết nối NGAY, không chờ service; sau đó
// userTheoEmail, taoUser, commit trả errTxHetHan mà không gửi SQL, rollback
// không làm gì; hetHan = true (rollbackOHan của oracle). Sau INSERT: khoá dòng
// được nhả ở hạn — phiên khác chèn được cùng email trước khi service làm gì
// tiếp.
func TestBatDauDangKy_HetHan_RollbackVaTraKetNoi(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres")
	}
	ctx := context.Background()
	db, pool, vet := poolTx(t, 4)
	luc := time.Date(2026, 10, 6, 3, 20, 30, 0, time.UTC)
	for _, ca := range []struct {
		ten     string
		insert  bool
		muonVet []string
	}{
		{ten: "luc-bam", muonVet: []string{"begin", "UserTheoEmail", "rollback"}},
		{ten: "sau-insert", insert: true, muonVet: []string{"begin", "UserTheoEmail", "TaoUser", "rollback"}},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			email := "het-han-" + ca.ten + "@store.test"
			g := &henGiaTx{}
			s := &store{pool: pool, han: pg.HanLayKetNoi, hen: g.hen}
			vet.xoa()
			tx, err := s.batDauDangKy(ctx, hanTxThu)
			if err != nil {
				t.Fatal(err)
			}
			if _, co, err := tx.userTheoEmail(ctx, email); err != nil || co {
				t.Fatalf("userTheoEmail: (%v, %v)", co, err)
			}
			if ca.insert {
				if _, err := tx.taoUser(ctx, email, "khong-phai-bcrypt", "Hết hạn", luc); err != nil {
					t.Fatal(err)
				}
			}
			txdk := tx.(*txDK)
			if txdk.hetHan.Load() {
				t.Fatal("hetHan = true trước khi tới hạn")
			}
			if !g.no(0) {
				t.Fatal("bộ hẹn giờ đã dừng trước hạn")
			}
			if !txdk.hetHan.Load() {
				t.Error("hetHan = false sau hạn")
			}
			kiemVetTx(t, vet, ca.muonVet...)
			kiemKetNoiDaTraTx(t, pool)
			if ca.insert {
				// Khoá unique của email đã nhả: phiên khác chèn ngay, không chờ.
				if _, err := db.Conn.Exec(ctx, `SET lock_timeout = '2s'`); err != nil {
					t.Fatal(err)
				}
				if _, err := db.Conn.Exec(ctx, cauChenUserKho, "0199f9a0-0000-7000-8000-0000000000d1", email,
					"khong-phai-bcrypt", "USER", 1, 0); err != nil {
					t.Fatalf("phiên khác chèn cùng email sau hạn: %v", err)
				}
			}
			if _, _, err := tx.userTheoEmail(ctx, email); !errors.Is(err, errTxHetHan) {
				t.Errorf("userTheoEmail sau hạn: %v, muốn errTxHetHan", err)
			}
			if _, err := tx.taoUser(ctx, email, "khong-phai-bcrypt", "x", luc); !errors.Is(err, errTxHetHan) {
				t.Errorf("taoUser sau hạn: %v, muốn errTxHetHan", err)
			}
			if err := tx.commit(ctx); !errors.Is(err, errTxHetHan) {
				t.Errorf("commit sau hạn: %v, muốn errTxHetHan", err)
			}
			if err := tx.rollback(ctx); err != nil {
				t.Errorf("rollback sau hạn: %v, muốn nil", err)
			}
			kiemVetTx(t, vet, ca.muonVet...)
		})
	}
}

// Tới hạn khi một câu tx đang chạy (spec SP2 §12.3; ca insert-cho-khoa-* của
// han-tx-node.jsonl): phiên khác giữ INSERT cùng email chưa commit, INSERT của
// tx chờ khoá. Bộ hẹn giờ nổ trong lúc đó: nó đánh dấu tới hạn rồi CHỜ câu
// đang chạy (mutex), không gửi gì; câu đó trả kết quả THẬT cho bên gọi (phiên
// kia ROLLBACK ⇒ INSERT thành công; COMMIT ⇒ 23505); rồi mới ROLLBACK và trả
// kết nối. Thứ tự sự kiện do test điều khiển (thời gian ảo), không ngủ.
func TestBatDauDangKy_CauDangChay_ChoXongRoiRollback(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres")
	}
	ctx := context.Background()
	db, pool, vet := poolTx(t, 4)
	luc := time.Date(2026, 10, 6, 3, 20, 30, 0, time.UTC)
	for _, ca := range []struct {
		ten         string
		phienCommit bool
	}{
		{ten: "phien-kia-rollback"},
		{ten: "phien-kia-commit", phienCommit: true},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			email := "cho-khoa-" + ca.ten + "@store.test"
			kia, err := db.Conn.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := kia.Exec(ctx, cauChenUserKho, uuid.NewString(), email, "khong-phai-bcrypt", "USER", 1, 0); err != nil {
				t.Fatal(err)
			}
			g := &henGiaTx{}
			s := &store{pool: pool, han: pg.HanLayKetNoi, hen: g.hen}
			vet.xoa()
			tx, err := s.batDauDangKy(ctx, hanTxThu)
			if err != nil {
				t.Fatal(err)
			}
			if _, co, err := tx.userTheoEmail(ctx, email); err != nil || co {
				t.Fatalf("userTheoEmail (dòng phiên kia chưa commit): (%v, %v)", co, err)
			}
			insertDi := make(chan struct{})
			var mot sync.Once
			vet.mu.Lock()
			vet.khiBatDau = func(nhan string) {
				if nhan == "TaoUser" {
					mot.Do(func() { close(insertDi) })
				}
			}
			vet.mu.Unlock()
			type ketQua struct {
				u   authn.NguoiDung
				err error
			}
			kq := make(chan ketQua, 1)
			go func() {
				u, err := tx.taoUser(ctx, email, "khong-phai-bcrypt", "Chờ khoá", luc)
				kq <- ketQua{u, err}
			}()
			choKenhTx(t, insertDi, "INSERT bắt đầu")
			henXong := make(chan struct{})
			go func() {
				g.no(0)
				close(henXong)
			}()
			txdk := tx.(*txDK)
			for i := 0; !txdk.toiHan.Load(); i++ {
				if i > 10000 {
					t.Fatal("bộ hẹn giờ không đánh dấu tới hạn")
				}
				time.Sleep(time.Millisecond)
			}
			// INSERT còn chờ khoá của phiên kia nên chưa thể trả; bộ hẹn giờ chờ mutex.
			select {
			case r := <-kq:
				t.Fatalf("taoUser trả trước khi phiên kia nhả khoá: %+v", r)
			case <-henXong:
				t.Fatal("bộ hẹn giờ xong trước khi câu đang chạy trả")
			default:
			}
			if txdk.hetHan.Load() {
				t.Error("hetHan = true khi câu còn chạy")
			}
			if ca.phienCommit {
				err = kia.Commit(ctx)
			} else {
				err = kia.Rollback(ctx)
			}
			if err != nil {
				t.Fatal(err)
			}
			var r ketQua
			select {
			case r = <-kq:
			case <-time.After(10 * time.Second):
				t.Fatal("taoUser không trả sau khi phiên kia nhả khoá")
			}
			choKenhTx(t, henXong, "bộ hẹn giờ xong")
			var pe *pgconn.PgError
			if ca.phienCommit {
				if !errors.As(r.err, &pe) || pe.Code != "23505" {
					t.Errorf("taoUser: %+v, muốn 23505 (kết quả thật của câu đang chạy)", r)
				}
				kiemVetTx(t, vet, "begin", "UserTheoEmail", "TaoUser/23505", "rollback")
			} else {
				if r.err != nil || r.u.ID == "" || r.u.Role != "USER" {
					t.Errorf("taoUser: %+v, muốn thành công (kết quả thật của câu đang chạy)", r)
				}
				kiemVetTx(t, vet, "begin", "UserTheoEmail", "TaoUser", "rollback")
			}
			if !txdk.hetHan.Load() {
				t.Error("hetHan = false sau hạn")
			}
			kiemKetNoiDaTraTx(t, pool)
			if err := tx.commit(ctx); !errors.Is(err, errTxHetHan) {
				t.Errorf("commit sau hạn: %v, muốn errTxHetHan", err)
			}
			if err := tx.rollback(ctx); err != nil {
				t.Errorf("rollback sau hạn: %v", err)
			}
			muonSo := 0
			if ca.phienCommit {
				muonSo = 1
			}
			if n := soUserTheoEmailKho(t, db.URL, email); n != muonSo {
				t.Errorf("số dòng %s = %d, muốn %d", email, n, muonSo)
			}
		})
	}
}

// Bộ hẹn giờ đã nổ (toiHan) nhưng goroutine của nó chưa kịp lấy mu, và bên
// gọi lấy mu trước: method tự ROLLBACK ở hạn rồi trả errTxHetHan — COMMIT không
// bao giờ được gửi sau hạn, bất kể goroutine nào thắng mu. Lượt chạy muộn của
// bộ hẹn giờ không làm gì nữa.
func TestTxDangKy_ToiHanChuaKipXuLy_KhongCommit(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres")
	}
	ctx := context.Background()
	db, pool, vet := poolTx(t, 4)
	const email = "toi-han@store.test"
	g := &henGiaTx{}
	s := &store{pool: pool, han: pg.HanLayKetNoi, hen: g.hen}
	tx, err := s.batDauDangKy(ctx, hanTxThu)
	if err != nil {
		t.Fatal(err)
	}
	luc := time.Date(2026, 10, 6, 0, 0, 0, 0, time.UTC)
	if _, err := tx.taoUser(ctx, email, "khong-phai-bcrypt", "Tới hạn", luc); err != nil {
		t.Fatal(err)
	}
	txdk := tx.(*txDK)
	txdk.toiHan.Store(true) // như toiHanTx đã chạy dòng đầu rồi chờ mu
	if err := tx.commit(ctx); !errors.Is(err, errTxHetHan) {
		t.Fatalf("commit khi đã tới hạn: %v, muốn errTxHetHan", err)
	}
	if !txdk.hetHan.Load() {
		t.Error("hetHan = false")
	}
	kiemVetTx(t, vet, "begin", "TaoUser", "rollback")
	kiemKetNoiDaTraTx(t, pool)
	g.no(0)
	kiemVetTx(t, vet, "begin", "TaoUser", "rollback")
	if n := soUserTheoEmailKho(t, db.URL, email); n != 0 {
		t.Errorf("số dòng %s = %d, muốn 0", email, n)
	}
}

// COMMIT lỗi (spec SP2 §12.5.4: constraint trigger hoãn chỉ chạy lúc COMMIT
// ⇒ P0001; NB-045): commit trả nguyên lỗi PG; PG đã kết thúc transaction nên
// kết nối về pool ở trạng thái sạch; rollback sau đó không gửi gì; không dòng
// nào được ghi. Trigger chỉ tạo trên database schema_selftest_* (hợp đồng 2b
// §0 "Postgres").
func TestTxDangKy_CommitLoi_TraLoiVaTraKetNoi(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres")
	}
	ctx := context.Background()
	db, pool, vet := poolTx(t, 2)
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
	const email = "commit-loi@store.test"
	g := &henGiaTx{}
	s := &store{pool: pool, han: pg.HanLayKetNoi, hen: g.hen}
	tx, err := s.batDauDangKy(ctx, hanTxThu)
	if err != nil {
		t.Fatal(err)
	}
	luc := time.Date(2026, 10, 6, 0, 0, 0, 0, time.UTC)
	if _, err := tx.taoUser(ctx, email, "khong-phai-bcrypt", "Commit lỗi", luc); err != nil {
		t.Fatalf("INSERT phải qua (trigger hoãn tới COMMIT): %v", err)
	}
	var pe *pgconn.PgError
	if err := tx.commit(ctx); !errors.As(err, &pe) || pe.Code != "P0001" {
		t.Fatalf("commit: %v, muốn SQLSTATE P0001", err)
	}
	kiemVetTx(t, vet, "begin", "TaoUser", "commit/P0001")
	kiemKetNoiDaTraTx(t, pool)
	if err := tx.rollback(ctx); err != nil {
		t.Errorf("rollback sau commit lỗi: %v, muốn nil", err)
	}
	kiemVetTx(t, vet, "begin", "TaoUser", "commit/P0001")
	if !g.daDung(0) {
		t.Error("COMMIT phải dừng bộ hẹn giờ")
	}
	for range 2 {
		c, err := pool.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if st := c.Conn().PgConn().TxStatus(); st != 'I' {
			t.Errorf("kết nối của pool ở trạng thái tx %q, muốn 'I'", st)
		}
		defer c.Release()
	}
	if n := soUserTheoEmailKho(t, db.URL, email); n != 0 {
		t.Errorf("số dòng %s = %d, muốn 0", email, n)
	}
}

func choKenhTx(t *testing.T, c <-chan struct{}, viec string) {
	t.Helper()
	select {
	case <-c:
	case <-time.After(10 * time.Second):
		t.Fatalf("chờ quá 10 s: %s", viec)
	}
}

// Pool cạn (spec SP2 §12.3, ca pool-can; ID-035): mọi kết nối bị giữ ⇒
// Acquire hết hạn cho ⇒ lỗi (context.DeadlineExceeded) sau ≈ cho, KHÔNG câu
// SQL nào, không hẹn giờ; khi pool được nhả, không kết nối nào kẹt trong
// transaction (Go không BEGIN muộn như Prisma — NB-056). Pool bị giữ tới khi
// batDauDangKy trả, nên kết quả không phụ thuộc thời điểm.
func TestBatDauDangKy_PoolCan_QuaHanCho(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres")
	}
	ctx := context.Background()
	_, pool, vet := poolTx(t, 2)
	var giu []*pgxpool.Conn
	for range 2 {
		c, err := pool.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		giu = append(giu, c)
	}
	g := &henGiaTx{}
	s := &store{pool: pool, han: pg.HanLayKetNoi, hen: g.hen}
	dau := time.Now()
	tx, err := s.batDauDangKy(context.WithoutCancel(ctx), hanTxThu)
	troi := time.Since(dau)
	if tx != nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("pool cạn: (%v, %v), muốn (nil, context.DeadlineExceeded)", tx, err)
	}
	if troi < hanTxThu.cho || troi > hanTxThu.cho+5*time.Second {
		t.Errorf("chờ %v, muốn khoảng hạn cho %v", troi, hanTxThu.cho)
	}
	kiemVetTx(t, vet)
	if len(g.han) != 0 {
		t.Errorf("hẹn giờ %v, muốn không hẹn (chưa BEGIN)", g.han)
	}
	for _, c := range giu {
		c.Release()
	}
	for range 2 {
		c, err := pool.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if st := c.Conn().PgConn().TxStatus(); st != 'I' {
			t.Errorf("kết nối của pool ở trạng thái tx %q, muốn 'I' (không kẹt trong transaction)", st)
		}
		defer c.Release()
	}
	kiemVetTx(t, vet)
}

// Bộ hẹn giờ THẬT (store.hen nil ⇒ time.AfterFunc): tới hạn tong tính từ lúc
// BEGIN xong thì ROLLBACK và trả kết nối, không ai gọi gì. Chỉ đòi "không sớm
// hơn tong" (bộ hẹn giờ Go không nổ sớm) và "có nổ trong 10 s": không chập
// chờn.
func TestBatDauDangKy_HetHanThat_SauTong(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres")
	}
	ctx := context.Background()
	_, pool, vet := poolTx(t, 2)
	s := &store{pool: pool, han: pg.HanLayKetNoi}
	dau := time.Now()
	tx, err := s.batDauDangKy(ctx, hanTxThu)
	if err != nil {
		t.Fatal(err)
	}
	txdk := tx.(*txDK)
	for !txdk.hetHan.Load() {
		if time.Since(dau) > 10*time.Second {
			t.Fatal("bộ hẹn giờ thật không nổ trong 10 s")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if troi := time.Since(dau); troi < hanTxThu.tong {
		t.Errorf("hết hạn sau %v, sớm hơn tong %v", troi, hanTxThu.tong)
	}
	kiemVetTx(t, vet, "begin", "rollback")
	kiemKetNoiDaTraTx(t, pool)
	if _, _, err := tx.userTheoEmail(ctx, "x@store.test"); !errors.Is(err, errTxHetHan) {
		t.Errorf("userTheoEmail sau hạn: %v, muốn errTxHetHan", err)
	}
}

// ── BEGIN lỗi, ROLLBACK lỗi, ctx huỷ (mức store) ────────────────────────────

// mauTenDBThuStore: tên database test của test/testdb.
var mauTenDBThuStore = regexp.MustCompile(`^schema_selftest_[0-9a-f]{12}$`)

// gietKetNoiTx kết thúc phiên Postgres pid — CHỈ khi phiên đó thuộc database
// test db.Ten (kiểm cả tên database trước) — và chờ tới khi phiên thật sự
// thoát (pg_terminate_backend có hạn 5 s). Dựng "kết nối chết giữa chừng" mà
// không móc vào code sản phẩm.
func gietKetNoiTx(t *testing.T, db *testdb.DB, pid uint32) {
	t.Helper()
	if !mauTenDBThuStore.MatchString(db.Ten) {
		t.Fatalf("database %q không phải database test — không kết thúc phiên nào", db.Ten)
	}
	var xong bool
	if err := db.Conn.QueryRow(context.Background(), `SELECT pg_terminate_backend(pid, 5000) FROM pg_stat_activity `+
		`WHERE pid = $1 AND datname = $2`, int32(pid), db.Ten).Scan(&xong); err != nil || !xong {
		t.Fatalf("kết thúc phiên %d của database test: (%v, %v)", pid, xong, err)
	}
}

// choKetNoiHuyXong: kết nối chết mà store trả (Release) bị pool huỷ BẤT ĐỒNG
// BỘ (puddle Resource.Destroy chạy goroutine; trong lúc đóng kết nối nó vẫn
// tính là đang mượn) — chờ tới khi pool không còn kết nối đang mượn, tối đa 5 s.
func choKetNoiHuyXong(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	for dau := time.Now(); pool.Stat().AcquiredConns() != 0 && time.Since(dau) < 5*time.Second; {
		time.Sleep(5 * time.Millisecond)
	}
	kiemKetNoiDaTraTx(t, pool)
}

// layKetNoiCoHan: Acquire có hạn 5 s — kết nối bị giữ (đột biến bỏ Release)
// thì test đỏ thay vì treo.
func layKetNoiCoHan(pool *pgxpool.Pool) (*pgxpool.Conn, error) {
	ctx, huy := context.WithTimeout(context.Background(), 5*time.Second)
	defer huy()
	return pool.Acquire(ctx)
}

// canhBaoRollbackThu: các dòng log của nk, đòi mỗi dòng là warn ROLLBACK của tx
// đăng ký (msgRollbackLoi) chỉ mang nhãn cố định nguon, sqlstate, loai (loai
// vắng khi có SQLSTATE); trả nhãn của từng dòng.
func canhBaoRollbackThu(t *testing.T, nk *ghiLog) []map[string]string {
	t.Helper()
	var ra []map[string]string
	for _, d := range nk.lay() {
		khoa := slices.Sorted(maps.Keys(d.attr))
		if d.msg != msgRollbackLoi || (!slices.Equal(khoa, []string{"loai", "nguon", "sqlstate"}) &&
			!slices.Equal(khoa, []string{"nguon", "sqlstate"})) {
			t.Errorf("log %q %v, muốn warn %q chỉ mang nguon, sqlstate, loai", d.msg, d.attr, msgRollbackLoi)
			continue
		}
		if (d.attr["sqlstate"] == "") == (d.attr["loai"] == "") {
			t.Errorf("warn ROLLBACK %v: muốn đúng một trong sqlstate (lỗi PG) và loai (lỗi khác)", d.attr)
		}
		ra = append(ra, d.attr)
	}
	return ra
}

// BEGIN lỗi (kết nối chết ngay trước BEGIN): batDauDangKy trả lỗi, không hẹn
// giờ, trả kết nối — pool huỷ kết nối hỏng, lần lấy sau là kết nối mới chạy
// được. Lỗi về bên gọi (service ⇒ 500), store không log.
func TestBatDauDangKy_BeginLoi_TraKetNoi(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres")
	}
	ctx := context.Background()
	db, pool, vet := poolTx(t, 1)
	c, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pid := c.Conn().PgConn().PID()
	c.Release()
	vet.mu.Lock()
	vet.khiBatDau = func(nhan string) {
		if nhan == "begin" {
			gietKetNoiTx(t, db, pid)
		}
	}
	vet.mu.Unlock()
	g := &henGiaTx{}
	nk := &ghiLog{}
	s := &store{pool: pool, han: pg.HanLayKetNoi, hen: g.hen, log: slog.New(nk)}
	tx, err := s.batDauDangKy(ctx, hanTxThu)
	vet.xoa()
	if err == nil || tx != nil {
		t.Fatalf("batDauDangKy khi BEGIN lỗi = (%v, %v), muốn lỗi", tx, err)
	}
	if len(g.han) != 0 {
		t.Errorf("hẹn %v, muốn không hẹn giờ khi BEGIN lỗi", g.han)
	}
	choKetNoiHuyXong(t, pool)
	c2, err := layKetNoiCoHan(pool)
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Release()
	if c2.Conn().PgConn().PID() == pid {
		t.Error("pool trả lại kết nối đã chết, muốn kết nối mới")
	}
	if _, err := c2.Exec(ctx, "SELECT 1"); err != nil {
		t.Errorf("kết nối mới không chạy được: %v", err)
	}
	if d := nk.lay(); len(d) != 0 {
		t.Errorf("store log %v khi BEGIN lỗi, muốn không (lỗi về bên gọi)", d)
	}
}

// ROLLBACK ở hạn lỗi (phiên chết trong lúc tx mở): pgx đóng kết nối, Release
// huỷ nó; tx vẫn đánh dấu hết hạn (câu sau ⇒ errTxHetHan, rollback của bên gọi
// không làm gì); đúng một warn nguon=hen_gio chỉ mang nhãn cố định.
func TestTxDangKy_RollbackOHanLoi_CanhBao(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres")
	}
	ctx := context.Background()
	db, pool, vet := poolTx(t, 1)
	g := &henGiaTx{}
	nk := &ghiLog{}
	s := &store{pool: pool, han: pg.HanLayKetNoi, hen: g.hen, log: slog.New(nk)}
	tx, err := s.batDauDangKy(ctx, hanTxThu)
	if err != nil {
		t.Fatal(err)
	}
	txdk := tx.(*txDK)
	gietKetNoiTx(t, db, txdk.c.Conn().PgConn().PID())
	vet.xoa()
	if !g.no(0) {
		t.Fatal("bộ hẹn giờ không nổ")
	}
	if !txdk.hetHan.Load() {
		t.Error("ROLLBACK ở hạn lỗi: tx chưa đánh dấu hết hạn")
	}
	if got := vet.lay(); len(got) != 1 || !strings.HasPrefix(got[0], "rollback") {
		t.Errorf("câu SQL %q, muốn đúng một ROLLBACK (lỗi)", got)
	}
	choKetNoiHuyXong(t, pool)
	if _, _, err := tx.userTheoEmail(ctx, "x@store.test"); !errors.Is(err, errTxHetHan) {
		t.Errorf("userTheoEmail sau hạn: %v, muốn errTxHetHan", err)
	}
	if err := tx.rollback(ctx); err != nil {
		t.Errorf("rollback của bên gọi sau hạn: %v, muốn nil (không làm gì)", err)
	}
	cb := canhBaoRollbackThu(t, nk)
	if len(cb) != 1 || cb[0]["nguon"] != "hen_gio" {
		t.Errorf("warn %v, muốn đúng một warn nguon=hen_gio", cb)
	}
	c, err := layKetNoiCoHan(pool)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Release()
	if _, err := c.Exec(ctx, "SELECT 1"); err != nil {
		t.Errorf("pool sau khi huỷ kết nối chết: %v", err)
	}
}

// ctx huỷ (service chạy dưới WithoutCancel nên production không gặp; store
// vẫn phải an toàn): huỷ trước khi mở ⇒ Acquire trả context.Canceled, không câu
// SQL, không hẹn giờ; huỷ khi tx đang mở ⇒ câu sau trả lỗi huỷ, ROLLBACK của
// bên gọi với ctx đó lỗi ⇒ pgx đóng kết nối, Release huỷ nó (không kết nối nào
// về pool trong transaction — ID-035), dừng hẹn giờ, đúng một warn
// nguon=ben_goi loai=huy.
func TestTxDangKy_CtxHuy_KhongKetNoiKetTrongTx(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres")
	}
	ctx := context.Background()
	db, pool, vet := poolTx(t, 1)
	g := &henGiaTx{}
	nk := &ghiLog{}
	s := &store{pool: pool, han: pg.HanLayKetNoi, hen: g.hen, log: slog.New(nk)}

	daHuy, huy := context.WithCancel(ctx)
	huy()
	if tx, err := s.batDauDangKy(daHuy, hanTxThu); !errors.Is(err, context.Canceled) || tx != nil {
		t.Fatalf("batDauDangKy với ctx đã huỷ = (%v, %v), muốn context.Canceled", tx, err)
	}
	kiemVetTx(t, vet)
	kiemKetNoiDaTraTx(t, pool)
	if len(g.han) != 0 {
		t.Errorf("hẹn %v, muốn không hẹn giờ", g.han)
	}

	ctxTx, huyTx := context.WithCancel(ctx)
	tx, err := s.batDauDangKy(ctxTx, hanTxThu)
	if err != nil {
		t.Fatal(err)
	}
	huyTx()
	if _, _, err := tx.userTheoEmail(ctxTx, "x@store.test"); !errors.Is(err, context.Canceled) {
		t.Errorf("userTheoEmail sau khi huỷ: %v, muốn context.Canceled", err)
	}
	if err := tx.rollback(ctxTx); !errors.Is(err, context.Canceled) {
		t.Errorf("rollback với ctx đã huỷ: %v, muốn context.Canceled", err)
	}
	if !g.daDung(0) {
		t.Error("rollback phải dừng bộ hẹn giờ")
	}
	choKetNoiHuyXong(t, pool)
	if err := tx.rollback(ctx); err != nil {
		t.Errorf("rollback lần hai: %v, muốn nil", err)
	}
	cb := canhBaoRollbackThu(t, nk)
	if len(cb) != 1 || cb[0]["nguon"] != "ben_goi" || cb[0]["loai"] != "huy" {
		t.Errorf("warn %v, muốn đúng một warn nguon=ben_goi loai=huy", cb)
	}
	c, err := layKetNoiCoHan(pool)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Release()
	if st := c.Conn().PgConn().TxStatus(); st != 'I' {
		t.Errorf("kết nối của pool ở trạng thái tx %q, muốn 'I'", st)
	}
	if n := soIdleTrongTxDK(t, db); n != 0 {
		t.Errorf("%d phiên idle in transaction, muốn 0 (ID-035)", n)
	}
}
