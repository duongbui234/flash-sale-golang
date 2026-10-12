package auth

// Integration test mức store của anonymize (lát 2c; spec SP2 §13.1 M6, §13.2;
// hợp đồng soạn plan 2c §2 Task 5): sqlc UserChoAnDanh, AnDanhUser,
// GhiAuditAnDanh và transaction batDauAnDanh/txAnDanh trên Postgres thật,
// database thử tự tạo, tự xoá (test/testdb). Skip khi -short.
//
// Câu SQL ghi bằng pgx.QueryTracer trên pool thử (vetSQLTx của
// store_integration_test.go); hạn của ctx lúc Acquire và trạng thái giao dịch
// lúc trả kết nối ghi bằng AcquireTracer, ReleaseTracer của pgxpool (vetAD) —
// không móc vào code sản phẩm. Thời gian thật chỉ ở hạn Acquire của pool cạn:
// pool bị giữ tới khi batDauAnDanh trả, test đòi lỗi trong [hạn, hạn + 2 s]
// (phán quyết controller 2c §5 mục 1).
//
// chenNanNhanThu dùng lại ở test route anonymize (Task 7).

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

// cauChenNanNhan: một dòng iam.users USER như nạn nhân của addendum (name,
// phone, avatar khác NULL; password giữ chỗ không phải bcrypt; status 1,
// deleted 0; created_at = updated_at = mốc cố định trong quá khứ).
const cauChenNanNhan = `INSERT INTO iam.users (id, email, password, name, phone, avatar, role, status, deleted, ` +
	`created_at, updated_at) VALUES ($1::text::uuid, $2, 'giu-cho', 'sp2 nạn nhân thử', '0900000000', ` +
	`'https://anh.test/thu.png', 'USER', 1, 0, '2026-10-05 00:00:00', '2026-10-05 00:00:00')`

// chenNanNhanThu chèn một nạn nhân USER (id, email; name, phone, avatar có giá
// trị) vào database của pool — CHỈ khi current_database() là database thử
// schema_selftest_<12 hex> (kiểm trước khi ghi).
func chenNanNhanThu(t testing.TB, pool *pgxpool.Pool, id, email string) {
	t.Helper()
	ctx := context.Background()
	var ten string
	if err := pool.QueryRow(ctx, `SELECT current_database()`).Scan(&ten); err != nil {
		t.Fatalf("đọc tên database: %v", err)
	}
	if !mauTenDBThuStore.MatchString(ten) {
		t.Fatalf("database %q không phải database thử — không chèn nạn nhân", ten)
	}
	if _, err := pool.Exec(ctx, cauChenNanNhan, id, email); err != nil {
		t.Fatalf("chèn nạn nhân %s: %v", id, err)
	}
}

// nanNhanAD: nạn nhân thứ n của test store (họ uuid …0000000d5NNN, chỉ trong
// database thử): id, email gốc và email ẩn danh dạng của emailAnDanh (ở mức
// store email ẩn danh chỉ là tham số; Task 6 tính nó từ email đọc DB).
func nanNhanAD(n int) (id, email, emailMoi string) {
	return fmt.Sprintf("5b2c0000-0000-7000-8000-0000000d5%03x", n), fmt.Sprintf("nan-nhan-%d@store.test", n),
		fmt.Sprintf("deleted-%016x@anonymized.local", n)
}

// dongNanNhan: một dòng iam.users dạng so được (cột NULL ⇒ "<NULL>"; mốc
// "YYYY-MM-DD HH:MI:SS.mmm" như PG lưu, không múi giờ).
type dongNanNhan struct {
	email, matKhau, ten, phone, avatar, role, taoLuc, suaLuc string
	status, deleted                                          int32
}

func docNanNhan(t *testing.T, db *testdb.DB, id string) dongNanNhan {
	t.Helper()
	var d dongNanNhan
	if err := db.Conn.QueryRow(context.Background(), `SELECT email, password, coalesce(name, '<NULL>'), `+
		`coalesce(phone, '<NULL>'), coalesce(avatar, '<NULL>'), role::text, `+
		`to_char(created_at, 'YYYY-MM-DD HH24:MI:SS.MS'), to_char(updated_at, 'YYYY-MM-DD HH24:MI:SS.MS'), `+
		`status, deleted FROM iam.users WHERE id = $1::text::uuid`, id).
		Scan(&d.email, &d.matKhau, &d.ten, &d.phone, &d.avatar, &d.role, &d.taoLuc, &d.suaLuc, &d.status, &d.deleted); err != nil {
		t.Fatalf("đọc nạn nhân %s: %v", id, err)
	}
	return d
}

// dongNanNhanGoc: dòng nạn nhân ngay sau chenNanNhanThu.
func dongNanNhanGoc(email string) dongNanNhan {
	return dongNanNhan{email: email, matKhau: "giu-cho", ten: "sp2 nạn nhân thử", phone: "0900000000",
		avatar: "https://anh.test/thu.png", role: "USER", taoLuc: "2026-10-05 00:00:00.000",
		suaLuc: "2026-10-05 00:00:00.000", status: 1, deleted: 0}
}

// dongNanNhanSau: dòng nạn nhân sau AnDanhUser — tám cột của user.update đổi,
// role và created_at giữ nguyên.
func dongNanNhanSau(emailMoi, suaLuc string) dongNanNhan {
	return dongNanNhan{email: emailMoi, matKhau: "__anonymized__", ten: "Deleted User", phone: "<NULL>",
		avatar: "<NULL>", role: "USER", taoLuc: "2026-10-05 00:00:00.000", suaLuc: suaLuc, status: 0, deleted: 1}
}

// dongAuditAD: một dòng platform.audit_logs dạng so được (NULL ⇒ "<NULL>";
// new_value, old_value là văn bản jsonb của PG).
type dongAuditAD struct {
	userID, action, entityType, entityID, oldValue, newValue, ip, ua, corr, taoLuc string
}

// docAuditAD: mọi dòng audit của database thử, theo entity_id rồi created_at.
func docAuditAD(t *testing.T, db *testdb.DB) []dongAuditAD {
	t.Helper()
	rows, err := db.Conn.Query(context.Background(), `SELECT coalesce(user_id::text, '<NULL>'), action, `+
		`entity_type, entity_id, coalesce(old_value::text, '<NULL>'), coalesce(new_value::text, '<NULL>'), `+
		`coalesce(ip_address, '<NULL>'), coalesce(user_agent, '<NULL>'), coalesce(correlation_id, '<NULL>'), `+
		`to_char(created_at, 'YYYY-MM-DD HH24:MI:SS.MS') FROM platform.audit_logs ORDER BY entity_id, created_at`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ra []dongAuditAD
	for rows.Next() {
		var d dongAuditAD
		if err := rows.Scan(&d.userID, &d.action, &d.entityType, &d.entityID, &d.oldValue, &d.newValue, &d.ip,
			&d.ua, &d.corr, &d.taoLuc); err != nil {
			t.Fatal(err)
		}
		ra = append(ra, d)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return ra
}

// jsonbAD: văn bản PG in lại cho jsonb parse từ s (thứ tự khoá, khoảng trắng
// của jsonb).
func jsonbAD(t *testing.T, db *testdb.DB, s string) string {
	t.Helper()
	var ra string
	if err := db.Conn.QueryRow(context.Background(), `SELECT $1::text::jsonb::text`, s).Scan(&ra); err != nil {
		t.Fatal(err)
	}
	return ra
}

// auditADMoi: dòng audit mà ghiAuditAnDanh(idTho, nv, luc) phải ghi cho nạn
// nhân có uuid chuẩn id.
func auditADMoi(t *testing.T, db *testdb.DB, id, idTho, nv, taoLuc string) dongAuditAD {
	return dongAuditAD{userID: id, action: "user.anonymized", entityType: "User", entityID: idTho,
		oldValue: "<NULL>", newValue: jsonbAD(t, db, nv), ip: "<NULL>", ua: "<NULL>", corr: "<NULL>", taoLuc: taoLuc}
}

// maLoiAD: SQLSTATE của lỗi PG, "" khi không phải lỗi PG.
func maLoiAD(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}

// escAD: escape JSON gạch chéo ngược + u + bốn hex, dựng bằng ghép chuỗi.
func escAD(hex4 string) string { return "\\" + "u" + hex4 }

// vetAD: vetSQLTx (câu SQL theo thứ tự xong) cộng hai móc của pgxpool trên
// cùng pool thử: hạn còn lại của ctx lúc Acquire bắt đầu (AcquireTracer; -1
// khi ctx không có hạn) và, ở mỗi Release, trạng thái giao dịch của kết nối
// cùng câu SQL xong gần nhất (ReleaseTracer chạy ĐẦU Release, trước khi pool
// quyết định giữ hay huỷ kết nối). Nhờ vậy "ROLLBACK rồi mới trả kết nối"
// (ID-035) đọc được mà không móc vào code sản phẩm.
type vetAD struct {
	*vetSQLTx
	muAD   sync.Mutex
	hanLay []time.Duration
	tra    []string // "<TxStatus> sau <câu xong gần nhất>"; kết nối đã đóng ⇒ "dong sau …"
}

func (v *vetAD) TraceAcquireStart(ctx context.Context, _ *pgxpool.Pool, _ pgxpool.TraceAcquireStartData) context.Context {
	han := time.Duration(-1)
	if dl, co := ctx.Deadline(); co {
		han = time.Until(dl)
	}
	v.muAD.Lock()
	v.hanLay = append(v.hanLay, han)
	v.muAD.Unlock()
	return ctx
}

func (v *vetAD) TraceAcquireEnd(context.Context, *pgxpool.Pool, pgxpool.TraceAcquireEndData) {}

func (v *vetAD) TraceRelease(_ *pgxpool.Pool, d pgxpool.TraceReleaseData) {
	cuoi := "(chưa câu nào)"
	if c := v.lay(); len(c) > 0 {
		cuoi = c[len(c)-1]
	}
	tt := string(rune(d.Conn.PgConn().TxStatus()))
	if d.Conn.IsClosed() {
		tt = "dong"
	}
	v.muAD.Lock()
	v.tra = append(v.tra, tt+" sau "+cuoi)
	v.muAD.Unlock()
}

func (v *vetAD) layAD() ([]time.Duration, []string) {
	v.muAD.Lock()
	defer v.muAD.Unlock()
	return append([]time.Duration(nil), v.hanLay...), append([]string(nil), v.tra...)
}

func (v *vetAD) xoaAD() {
	v.xoa()
	v.muAD.Lock()
	defer v.muAD.Unlock()
	v.hanLay, v.tra = nil, nil
}

func kiemTraAD(t *testing.T, v *vetAD, muon ...string) {
	t.Helper()
	if _, got := v.layAD(); strings.Join(got, " | ") != strings.Join(muon, " | ") {
		t.Errorf("trả kết nối %q, muốn %q", got, muon)
	}
}

// poolAD: như poolTx (cấu hình pool của pg.New, MaxConns = n, mở sẵn đủ n kết
// nối rồi xoá vết) nhưng tracer là vetAD.
func poolAD(t *testing.T, n int32) (*testdb.DB, *pgxpool.Pool, *vetAD) {
	t.Helper()
	ctx := context.Background()
	db := testdb.TaoDatabaseCoSchema(t)
	goc, err := pg.New(ctx, &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatal(err)
	}
	cfg := goc.Config()
	goc.Close()
	vet := &vetAD{vetSQLTx: &vetSQLTx{}}
	cfg.ConnConfig.Tracer = vet
	cfg.MaxConns = n
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { dongPoolAD(t, pool) })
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
	vet.xoaAD()
	return db, pool, vet
}

// dongPoolAD đóng pool (t.Cleanup của poolAD), chờ tối đa 10 s: code lỡ giữ kết
// nối (không Release) thì pool.Close treo mãi — test báo đỏ thay vì treo tới
// -timeout.
func dongPoolAD(t *testing.T, pool *pgxpool.Pool) {
	xong := make(chan struct{})
	go func() {
		pool.Close()
		close(xong)
	}()
	select {
	case <-xong:
	case <-time.After(10 * time.Second):
		t.Errorf("pool.Close chờ quá 10 s: còn %d kết nối bị giữ (rò kết nối)", pool.Stat().AcquiredConns())
	}
}

// moTxAD mở tx anonymize (lỗi ⇒ Fatal) và dọn trong t.Cleanup: rollback (sau
// commit/rollback thì không làm gì) rồi trả kết nối nếu code lỡ giữ — t.Fatal
// giữa chừng hay rò kết nối làm test đỏ, không treo pool.Close.
func moTxAD(t *testing.T, s *store) txAnDanh {
	t.Helper()
	tx, err := s.batDauAnDanh(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = tx.rollback(context.Background())
		if x, ok := tx.(*txAD); ok {
			x.c.Release()
		}
	})
	return tx
}

// UPDATE đủ tám cột của user.update (spec SP2 §4.4, §13.1 M6): email ẩn danh,
// name 'Deleted User', phone và avatar NULL, password '__anonymized__',
// deleted 1, status 0, updated_at = luc1 đổi sang UTC rồi CẮT ms
// (.123999999 ⇒ .123; PG timestamp(3) tự làm thì ra .124); role, created_at
// giữ nguyên; dòng khác không đổi. Audit đúng một dòng: user_id = uuid chuẩn,
// user.anonymized, User, entity_id = id thô, new_value = jsonb của văn bản
// gửi, old_value, ip_address, user_agent, correlation_id NULL, created_at =
// luc3 cắt ms. BEGIN → SELECT → UPDATE → INSERT → COMMIT trên MỘT kết nối, trả
// kết nối sau COMMIT; sau đó mọi thao tác không gửi SQL. Transaction mới đọc
// lại nạn nhân: deleted = 1, email ẩn danh (nhánh 201 idempotent, Node offline
// b05); UPDATE lần hai vẫn trúng một dòng (WHERE không thêm deleted = 0, như
// hai câu update rời của Nest khi hai anonymize đồng thời).
func TestStore_AnDanh_CotVaMoc(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres")
	}
	ctx := context.Background()
	db, pool, vet := poolAD(t, 2)
	id, email, emailMoi := nanNhanAD(1)
	idKhac, emailKhac, _ := nanNhanAD(2)
	chenNanNhanThu(t, pool, id, email)
	chenNanNhanThu(t, pool, idKhac, emailKhac)
	vet.xoaAD()
	s := &store{pool: pool, han: pg.HanLayKetNoi}
	ict := time.FixedZone("ICT", 7*3600)
	luc1 := time.Date(2026, 10, 11, 17, 0, 0, 123999999, ict)
	luc3 := time.Date(2026, 10, 11, 17, 0, 0, 456999999, ict)
	nv := `{"reason":"lý do <a>&","anonymizedAt":"2026-10-11T10:00:00.123Z"}`

	tx := moTxAD(t, s)
	e, deleted, co, err := tx.userChoAnDanh(ctx, id)
	if err != nil || !co || e != email || deleted != 0 {
		t.Fatalf("userChoAnDanh = (%q, %d, %v, %v), muốn (%q, 0, true, nil)", e, deleted, co, err, email)
	}
	if n, err := tx.anDanhUser(ctx, id, emailMoi, luc1); err != nil || n != 1 {
		t.Fatalf("anDanhUser = (%d, %v), muốn (1, nil)", n, err)
	}
	if err := tx.ghiAuditAnDanh(ctx, id, []byte(nv), luc3); err != nil {
		t.Fatal(err)
	}
	if err := tx.commit(ctx); err != nil {
		t.Fatal(err)
	}
	kiemVetTx(t, vet.vetSQLTx, "begin", "UserChoAnDanh", "AnDanhUser", "GhiAuditAnDanh", "commit")
	kiemTraAD(t, vet, "I sau commit")
	kiemKetNoiDaTraTx(t, pool)

	if got, muon := docNanNhan(t, db, id), dongNanNhanSau(emailMoi, "2026-10-11 10:00:00.123"); got != muon {
		t.Errorf("dòng nạn nhân %+v, muốn %+v", got, muon)
	}
	if got, muon := docNanNhan(t, db, idKhac), dongNanNhanGoc(emailKhac); got != muon {
		t.Errorf("dòng khác bị đổi: %+v, muốn %+v", got, muon)
	}
	muonAD := []dongAuditAD{auditADMoi(t, db, id, id, nv, "2026-10-11 10:00:00.456")}
	if got := docAuditAD(t, db); fmt.Sprint(got) != fmt.Sprint(muonAD) {
		t.Errorf("audit %+v, muốn %+v", got, muonAD)
	}

	vet.xoaAD()
	if err := tx.rollback(ctx); err != nil {
		t.Errorf("rollback sau commit: %v, muốn nil (không làm gì)", err)
	}
	if err := tx.commit(ctx); !errors.Is(err, errTxADDaDong) {
		t.Errorf("commit lần hai: %v, muốn errTxADDaDong", err)
	}
	if _, _, _, err := tx.userChoAnDanh(ctx, id); !errors.Is(err, errTxADDaDong) {
		t.Errorf("userChoAnDanh sau commit: %v, muốn errTxADDaDong", err)
	}
	if _, err := tx.anDanhUser(ctx, id, emailMoi, luc1); !errors.Is(err, errTxADDaDong) {
		t.Errorf("anDanhUser sau commit: %v, muốn errTxADDaDong", err)
	}
	if err := tx.ghiAuditAnDanh(ctx, id, []byte(nv), luc3); !errors.Is(err, errTxADDaDong) {
		t.Errorf("ghiAuditAnDanh sau commit: %v, muốn errTxADDaDong", err)
	}
	kiemVetTx(t, vet.vetSQLTx)
	kiemTraAD(t, vet)

	tx2 := moTxAD(t, s)
	if e, deleted, co, err := tx2.userChoAnDanh(ctx, id); err != nil || !co || e != emailMoi || deleted != 1 {
		t.Errorf("userChoAnDanh sau anonymize = (%q, %d, %v, %v), muốn (%q, 1, true, nil)", e, deleted, co, err, emailMoi)
	}
	if n, err := tx2.anDanhUser(ctx, id, emailMoi, luc1); err != nil || n != 1 {
		t.Errorf("anDanhUser lần hai = (%d, %v), muốn (1, nil)", n, err)
	}
	if err := tx2.rollback(ctx); err != nil {
		t.Fatal(err)
	}
	kiemVetTx(t, vet.vetSQLTx, "begin", "UserChoAnDanh", "AnDanhUser", "rollback")
}

// Dạng userId mà PG tự parse thành uuid (spec SP2 §13.1 M6; Node offline b01,
// b02, b03, b07, b12): hoa, hoa một phần, {…}, không gạch, gạch sau mỗi bốn hex
// ⇒ câu Prisma (WHERE nguyên văn, tham số dạng chữ) và UserChoAnDanh cùng tìm
// thấy nạn nhân; UPDATE một dòng; audit user_id = uuid CHUẨN, entity_id = id
// THÔ đúng dạng gửi. Uuid hợp lệ không có dòng ⇒ cả hai không thấy,
// userChoAnDanh trả (false, nil) (nhánh 404, Node offline b06).
func TestStore_AnDanh_DangUserIdKhop(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres")
	}
	ctx := context.Background()
	db, pool, vet := poolAD(t, 2)
	gachLa := func(id string) string {
		h := strings.ReplaceAll(id, "-", "")
		var nhom []string
		for i := 0; i < len(h); i += 4 {
			nhom = append(nhom, h[i:i+4])
		}
		return strings.Join(nhom, "-")
	}
	luc := time.Date(2026, 10, 11, 10, 0, 0, 0, time.UTC)
	nv := `{"anonymizedAt":"2026-10-11T10:00:00.000Z"}`
	var muonAD []dongAuditAD
	for i, ca := range []struct {
		ten  string
		dang func(id string) string
	}{
		{"hoa", strings.ToUpper},
		{"hoa-mot-phan", func(id string) string { return id[:len(id)-4] + strings.ToUpper(id[len(id)-4:]) }},
		{"ngoac", func(id string) string { return "{" + id + "}" }},
		{"khong-gach", func(id string) string { return strings.ReplaceAll(id, "-", "") }},
		{"gach-la", gachLa},
	} {
		id, email, emailMoi := nanNhanAD(i + 1)
		tho := ca.dang(id)
		t.Run(ca.ten, func(t *testing.T) {
			chenNanNhanThu(t, pool, id, email)
			if p := timTheoPrisma(t, pool, tho); p != (ketQuaTim{co: true, id: id, role: "USER"}) {
				t.Fatalf("câu Prisma với %q = %+v, muốn tìm thấy %s", tho, p, id)
			}
			vet.xoaAD()
			s := &store{pool: pool, han: pg.HanLayKetNoi}
			tx := moTxAD(t, s)
			if e, deleted, co, err := tx.userChoAnDanh(ctx, tho); err != nil || !co || e != email || deleted != 0 {
				t.Fatalf("userChoAnDanh(%q) = (%q, %d, %v, %v)", tho, e, deleted, co, err)
			}
			if n, err := tx.anDanhUser(ctx, tho, emailMoi, luc); err != nil || n != 1 {
				t.Fatalf("anDanhUser(%q) = (%d, %v), muốn (1, nil)", tho, n, err)
			}
			if err := tx.ghiAuditAnDanh(ctx, tho, []byte(nv), luc); err != nil {
				t.Fatal(err)
			}
			if err := tx.commit(ctx); err != nil {
				t.Fatal(err)
			}
			kiemVetTx(t, vet.vetSQLTx, "begin", "UserChoAnDanh", "AnDanhUser", "GhiAuditAnDanh", "commit")
			kiemTraAD(t, vet, "I sau commit")
			if got, muon := docNanNhan(t, db, id), dongNanNhanSau(emailMoi, "2026-10-11 10:00:00.000"); got != muon {
				t.Errorf("dòng nạn nhân %+v, muốn %+v", got, muon)
			}
		})
		muonAD = append(muonAD, auditADMoi(t, db, id, tho, nv, "2026-10-11 10:00:00.000"))
	}
	t.Run("khong-co-dong", func(t *testing.T) {
		vang, _, _ := nanNhanAD(0xfff)
		if p := timTheoPrisma(t, pool, vang); p != (ketQuaTim{}) {
			t.Fatalf("câu Prisma với %q = %+v, muốn không dòng", vang, p)
		}
		vet.xoaAD()
		s := &store{pool: pool, han: pg.HanLayKetNoi}
		tx := moTxAD(t, s)
		if e, deleted, co, err := tx.userChoAnDanh(ctx, vang); err != nil || co || e != "" || deleted != 0 {
			t.Fatalf("userChoAnDanh(%q) = (%q, %d, %v, %v), muốn (\"\", 0, false, nil)", vang, e, deleted, co, err)
		}
		if err := tx.rollback(ctx); err != nil {
			t.Fatal(err)
		}
		kiemVetTx(t, vet.vetSQLTx, "begin", "UserChoAnDanh", "rollback")
		kiemTraAD(t, vet, "I sau rollback")
	})
	got := docAuditAD(t, db)
	byEntity := map[string]dongAuditAD{}
	for _, d := range got {
		byEntity[d.entityID] = d
	}
	if len(got) != len(muonAD) {
		t.Errorf("%d dòng audit, muốn %d", len(got), len(muonAD))
	}
	for _, m := range muonAD {
		if byEntity[m.entityID] != m {
			t.Errorf("audit entity_id %q = %+v, muốn %+v", m.entityID, byEntity[m.entityID], m)
		}
	}
}

// userId không parse được thành uuid (spec SP2 §13.1 M6; Node offline b04, b10,
// b11, b13): câu Prisma và UserChoAnDanh cùng 22P02; bên gọi ROLLBACK rồi mới
// trả kết nối; nạn nhân không đổi, không audit.
func TestStore_AnDanh_UserIdSai_22P02(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres")
	}
	ctx := context.Background()
	db, pool, vet := poolAD(t, 2)
	id, email, _ := nanNhanAD(1)
	chenNanNhanThu(t, pool, id, email)
	for _, ca := range []struct{ ten, tho string }{
		{"khong-phai-uuid", "khong-phai-uuid"},
		{"cach-dau", " " + id},
		{"31-hex", strings.ReplaceAll(id, "-", "")[:31]},
		{"urn", "urn:uuid:" + id},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			if p := timTheoPrisma(t, pool, ca.tho); p != (ketQuaTim{maLoi: "22P02"}) {
				t.Fatalf("câu Prisma với %q = %+v, muốn 22P02", ca.tho, p)
			}
			vet.xoaAD()
			s := &store{pool: pool, han: pg.HanLayKetNoi}
			tx := moTxAD(t, s)
			if _, _, co, err := tx.userChoAnDanh(ctx, ca.tho); maLoiAD(err) != "22P02" || co {
				t.Fatalf("userChoAnDanh(%q) = (co=%v, %v), muốn 22P02", ca.tho, co, err)
			}
			if err := tx.rollback(ctx); err != nil {
				t.Fatal(err)
			}
			kiemVetTx(t, vet.vetSQLTx, "begin", "UserChoAnDanh/22P02", "rollback")
			kiemTraAD(t, vet, "I sau rollback")
		})
	}
	if got, muon := docNanNhan(t, db, id), dongNanNhanGoc(email); got != muon {
		t.Errorf("dòng nạn nhân %+v, muốn %+v", got, muon)
	}
	if got := docAuditAD(t, db); len(got) != 0 {
		t.Errorf("audit %+v, muốn không dòng nào", got)
	}
}

// Email ẩn danh đã thuộc user khác (NB-057; Node offline c02): UPDATE ⇒ 23505
// (users_email_key), 0 dòng; ROLLBACK; hai dòng không đổi, không audit.
func TestStore_AnDanh_Update23505(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres")
	}
	ctx := context.Background()
	db, pool, vet := poolAD(t, 2)
	id, email, emailMoi := nanNhanAD(1)
	idB, _, _ := nanNhanAD(2)
	chenNanNhanThu(t, pool, id, email)
	chenNanNhanThu(t, pool, idB, emailMoi) // B đã mang đúng email ẩn danh của nạn nhân
	vet.xoaAD()
	s := &store{pool: pool, han: pg.HanLayKetNoi}
	tx := moTxAD(t, s)
	if _, _, co, err := tx.userChoAnDanh(ctx, id); err != nil || !co {
		t.Fatalf("userChoAnDanh = (%v, %v)", co, err)
	}
	n, err := tx.anDanhUser(ctx, id, emailMoi, time.Date(2026, 10, 11, 10, 0, 0, 0, time.UTC))
	var pe *pgconn.PgError
	if !errors.As(err, &pe) || pe.Code != "23505" || pe.ConstraintName != "users_email_key" || n != 0 {
		t.Fatalf("anDanhUser = (%d, %v), muốn (0, 23505 users_email_key)", n, err)
	}
	if err := tx.rollback(ctx); err != nil {
		t.Fatal(err)
	}
	kiemVetTx(t, vet.vetSQLTx, "begin", "UserChoAnDanh", "AnDanhUser/23505", "rollback")
	kiemTraAD(t, vet, "I sau rollback")
	if got, muon := docNanNhan(t, db, id), dongNanNhanGoc(email); got != muon {
		t.Errorf("dòng nạn nhân %+v, muốn %+v", got, muon)
	}
	if got, muon := docNanNhan(t, db, idB), dongNanNhanGoc(emailMoi); got != muon {
		t.Errorf("dòng B %+v, muốn %+v", got, muon)
	}
	if got := docAuditAD(t, db); len(got) != 0 {
		t.Errorf("audit %+v, muốn không dòng nào", got)
	}
}

// new_value PG từ chối (ID-024; Node offline a18, a19, g14): escape NUL (giá
// trị hay khoá) ⇒ 22P05, surrogate lẻ ⇒ 22P02 ở INSERT audit SAU UPDATE;
// ROLLBACK huỷ cả UPDATE: dòng nạn nhân không đổi, không audit. Đối chứng: cặp
// surrogate hợp lệ (g15) ghi được.
func TestStore_AnDanh_NewValueLoiPG_Rollback(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres")
	}
	ctx := context.Background()
	db, pool, vet := poolAD(t, 2)
	luc := time.Date(2026, 10, 11, 10, 0, 0, 0, time.UTC)
	duoi := `,"anonymizedAt":"2026-10-11T10:00:00.000Z"}`
	for i, ca := range []struct{ ten, nv, ma string }{
		{"nul-gia-tri", `{"reason":"a` + escAD("0000") + `b"` + duoi, "22P05"},
		{"nul-khoa", `{"reason":{"a` + escAD("0000") + `":1}` + duoi, "22P05"},
		{"surrogate-cao-le", `{"reason":"a` + escAD("d800") + `b"` + duoi, "22P02"},
		{"surrogate-thap-le", `{"reason":"a` + escAD("dc00") + `b"` + duoi, "22P02"},
		{"cap-surrogate-hop-le", `{"reason":"a` + escAD("d83d") + escAD("de00") + `b"` + duoi, ""},
	} {
		id, email, emailMoi := nanNhanAD(i + 1)
		t.Run(ca.ten, func(t *testing.T) {
			chenNanNhanThu(t, pool, id, email)
			vet.xoaAD()
			s := &store{pool: pool, han: pg.HanLayKetNoi}
			tx := moTxAD(t, s)
			if _, _, co, err := tx.userChoAnDanh(ctx, id); err != nil || !co {
				t.Fatalf("userChoAnDanh = (%v, %v)", co, err)
			}
			if n, err := tx.anDanhUser(ctx, id, emailMoi, luc); err != nil || n != 1 {
				t.Fatalf("anDanhUser = (%d, %v)", n, err)
			}
			err := tx.ghiAuditAnDanh(ctx, id, []byte(ca.nv), luc)
			if maLoiAD(err) != ca.ma || (ca.ma == "") != (err == nil) {
				t.Fatalf("ghiAuditAnDanh = %v, muốn SQLSTATE %q", err, ca.ma)
			}
			if ca.ma == "" {
				if err := tx.commit(ctx); err != nil {
					t.Fatal(err)
				}
				kiemVetTx(t, vet.vetSQLTx, "begin", "UserChoAnDanh", "AnDanhUser", "GhiAuditAnDanh", "commit")
				var ly string
				if err := db.Conn.QueryRow(ctx, `SELECT new_value->>'reason' FROM platform.audit_logs `+
					`WHERE entity_id = $1`, id).Scan(&ly); err != nil || ly != "a"+string(rune(0x1f600))+"b" {
					t.Errorf("reason trong audit = %q, %v; muốn a + U+1F600 + b", ly, err)
				}
				return
			}
			if err := tx.rollback(ctx); err != nil {
				t.Fatal(err)
			}
			kiemVetTx(t, vet.vetSQLTx, "begin", "UserChoAnDanh", "AnDanhUser", "GhiAuditAnDanh/"+ca.ma, "rollback")
			kiemTraAD(t, vet, "I sau rollback")
			if got, muon := docNanNhan(t, db, id), dongNanNhanGoc(email); got != muon {
				t.Errorf("dòng nạn nhân %+v, muốn %+v (UPDATE phải bị ROLLBACK)", got, muon)
			}
		})
	}
	if got := docAuditAD(t, db); len(got) != 1 {
		t.Errorf("audit %+v, muốn đúng một dòng (ca đối chứng)", got)
	}
}

// COMMIT lỗi (constraint trigger hoãn trên platform.audit_logs ⇒ P0001 lúc
// COMMIT; spec SP2 §13.1 M6): commit trả nguyên lỗi PG; PG đã kết thúc
// transaction nên kết nối về pool sạch; rollback sau đó không gửi gì; nạn nhân
// không đổi, không audit. Trigger chỉ tạo trên database schema_selftest_*.
func TestStore_AnDanh_CommitLoi_Rollback(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres")
	}
	ctx := context.Background()
	db, pool, vet := poolAD(t, 2)
	if !mauTenDBThuStore.MatchString(db.Ten) {
		t.Fatalf("database %q không phải database thử", db.Ten)
	}
	for _, cau := range []string{
		`CREATE FUNCTION public.thu_2c_commit_loi() RETURNS trigger LANGUAGE plpgsql ` +
			`AS $$ BEGIN RAISE EXCEPTION 'thu 2c: commit loi'; END $$`,
		`CREATE CONSTRAINT TRIGGER thu_2c_commit_loi AFTER INSERT ON platform.audit_logs ` +
			`DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION public.thu_2c_commit_loi()`,
	} {
		if _, err := db.Conn.Exec(ctx, cau); err != nil {
			t.Fatal(err)
		}
	}
	id, email, emailMoi := nanNhanAD(1)
	chenNanNhanThu(t, pool, id, email)
	vet.xoaAD()
	s := &store{pool: pool, han: pg.HanLayKetNoi}
	tx := moTxAD(t, s)
	luc := time.Date(2026, 10, 11, 10, 0, 0, 0, time.UTC)
	if _, _, co, err := tx.userChoAnDanh(ctx, id); err != nil || !co {
		t.Fatalf("userChoAnDanh = (%v, %v)", co, err)
	}
	if n, err := tx.anDanhUser(ctx, id, emailMoi, luc); err != nil || n != 1 {
		t.Fatalf("anDanhUser = (%d, %v)", n, err)
	}
	if err := tx.ghiAuditAnDanh(ctx, id, []byte(`{"anonymizedAt":"2026-10-11T10:00:00.000Z"}`), luc); err != nil {
		t.Fatalf("INSERT phải qua (trigger hoãn tới COMMIT): %v", err)
	}
	if err := tx.commit(ctx); maLoiAD(err) != "P0001" {
		t.Fatalf("commit: %v, muốn SQLSTATE P0001", err)
	}
	kiemVetTx(t, vet.vetSQLTx, "begin", "UserChoAnDanh", "AnDanhUser", "GhiAuditAnDanh", "commit/P0001")
	kiemTraAD(t, vet, "I sau commit/P0001")
	kiemKetNoiDaTraTx(t, pool)
	vet.xoaAD()
	if err := tx.rollback(ctx); err != nil {
		t.Errorf("rollback sau commit lỗi: %v, muốn nil", err)
	}
	kiemVetTx(t, vet.vetSQLTx)
	for range 2 {
		c, err := layKetNoiCoHan(pool)
		if err != nil {
			t.Fatal(err)
		}
		if st := c.Conn().PgConn().TxStatus(); st != 'I' {
			t.Errorf("kết nối của pool ở trạng thái tx %q, muốn 'I'", st)
		}
		defer c.Release()
	}
	if got, muon := docNanNhan(t, db, id), dongNanNhanGoc(email); got != muon {
		t.Errorf("dòng nạn nhân %+v, muốn %+v", got, muon)
	}
	if got := docAuditAD(t, db); len(got) != 0 {
		t.Errorf("audit %+v, muốn không dòng nào", got)
	}
}

// UPDATE 0 dòng (spec SP2 §13.1 M6: bên gọi coi là 500 như P2025): phiên khác
// xoá cứng dòng và COMMIT giữa SELECT và UPDATE — không FOR UPDATE nên DELETE
// không phải chờ; READ COMMITTED nên UPDATE không thấy dòng ⇒ (0, nil). Cùng
// kết quả với uuid không có dòng.
func TestStore_AnDanh_UpdateKhongDong(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres")
	}
	ctx := context.Background()
	db, pool, vet := poolAD(t, 2)
	if !mauTenDBThuStore.MatchString(db.Ten) {
		t.Fatalf("database %q không phải database thử", db.Ten)
	}
	id, email, emailMoi := nanNhanAD(1)
	chenNanNhanThu(t, pool, id, email)
	vet.xoaAD()
	luc := time.Date(2026, 10, 11, 10, 0, 0, 0, time.UTC)
	s := &store{pool: pool, han: pg.HanLayKetNoi}
	tx := moTxAD(t, s)
	if _, _, co, err := tx.userChoAnDanh(ctx, id); err != nil || !co {
		t.Fatalf("userChoAnDanh = (%v, %v)", co, err)
	}
	if _, err := db.Conn.Exec(ctx, `SET lock_timeout = '2s'`); err != nil {
		t.Fatal(err)
	}
	if tag, err := db.Conn.Exec(ctx, `DELETE FROM iam.users WHERE id = $1::text::uuid`, id); err != nil ||
		tag.RowsAffected() != 1 {
		t.Fatalf("phiên khác xoá dòng: (%v, %v)", tag, err)
	}
	if n, err := tx.anDanhUser(ctx, id, emailMoi, luc); err != nil || n != 0 {
		t.Fatalf("anDanhUser sau khi dòng bị xoá = (%d, %v), muốn (0, nil)", n, err)
	}
	vang, _, _ := nanNhanAD(0xfff)
	if n, err := tx.anDanhUser(ctx, vang, "deleted-vang@anonymized.local", luc); err != nil || n != 0 {
		t.Fatalf("anDanhUser uuid không có dòng = (%d, %v), muốn (0, nil)", n, err)
	}
	if err := tx.rollback(ctx); err != nil {
		t.Fatal(err)
	}
	kiemVetTx(t, vet.vetSQLTx, "begin", "UserChoAnDanh", "AnDanhUser", "AnDanhUser", "rollback")
	kiemTraAD(t, vet, "I sau rollback")
	if got := docAuditAD(t, db); len(got) != 0 {
		t.Errorf("audit %+v, muốn không dòng nào", got)
	}
}

// Pool cạn (ID-035; spec SP2 §13.1 M6, §13.2 "Transaction và thời hạn"): kết
// nối duy nhất bị giữ ⇒ Acquire hết hạn hanLayAnDanh ⇒ context.DeadlineExceeded
// trong [hạn, hạn + 2 s] dù ctx không có hạn (WithoutCancel), KHÔNG câu SQL nào,
// không kết nối nào được trả. hanLayAnDanh = 0 ⇒ hạn của Acquire là
// pg.HanLayKetNoi (10 s), không phải store.han: đọc hạn của ctx lúc Acquire
// bắt đầu (AcquireTracer), không chờ.
func TestBatDauAnDanh_PoolCan_QuaHanKhongSQL(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres")
	}
	ctx := context.Background()
	_, pool, vet := poolAD(t, 1)
	giu, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	vet.xoaAD()
	const han = 200 * time.Millisecond
	s := &store{pool: pool, han: pg.HanLayKetNoi, hanLayAnDanh: han}
	dau := time.Now()
	tx, err := s.batDauAnDanh(context.WithoutCancel(ctx))
	troi := time.Since(dau)
	if tx != nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("pool cạn: (%v, %v), muốn (nil, context.DeadlineExceeded)", tx, err)
	}
	if troi < han || troi > han+2*time.Second {
		t.Errorf("chờ %v, muốn trong [%v, %v]", troi, han, han+2*time.Second)
	}
	kiemVetTx(t, vet.vetSQLTx)
	if hanLay, tra := vet.layAD(); len(hanLay) != 1 || hanLay[0] <= 0 || hanLay[0] > han || len(tra) != 0 {
		t.Errorf("Acquire với hạn còn %v, trả kết nối %q; muốn một Acquire hạn ≤ %v, không trả", hanLay, tra, han)
	}
	giu.Release()

	t.Run("han-mac-dinh", func(t *testing.T) {
		vet.xoaAD()
		s := &store{pool: pool, han: 3 * time.Second}
		tx := moTxAD(t, s)
		if hanLay, _ := vet.layAD(); len(hanLay) != 1 || hanLay[0] <= pg.HanLayKetNoi-2*time.Second ||
			hanLay[0] > pg.HanLayKetNoi {
			t.Errorf("Acquire với hạn còn %v, muốn một Acquire hạn ≈ pg.HanLayKetNoi (%v)", hanLay, pg.HanLayKetNoi)
		}
		if err := tx.rollback(ctx); err != nil {
			t.Fatal(err)
		}
		kiemVetTx(t, vet.vetSQLTx, "begin", "rollback")
		kiemTraAD(t, vet, "I sau rollback")
	})
}

// Mọi lỗi trong tx ⇒ bên gọi ROLLBACK rồi MỚI trả kết nối (ID-035; spec SP2
// §13.1 M6). Pool một kết nối: sau câu lỗi (SELECT 22P02, UPDATE 23505, INSERT
// 22P05, INSERT JSON hỏng 22P02) kết nối vẫn bị mượn, ở trạng thái 'E', chưa
// trả; rollback gửi ROLLBACK, kết nối trả ở trạng thái 'I' ngay sau ROLLBACK và
// được pool dùng lại (cùng PID, không bị huỷ), không phiên nào "idle in
// transaction", nạn nhân không đổi. ROLLBACK lỗi (phiên chết): pgx đóng kết
// nối, pool huỷ nó, đúng một warn msgRollbackLoiAD chỉ mang sqlstate/loai;
// rollback lần hai không làm gì. BEGIN lỗi: batDauAnDanh trả lỗi, kết nối hỏng
// bị huỷ, không log.
func TestBatDauAnDanh_LoiLuonRollbackTruocTraKetNoi(t *testing.T) {
	if testing.Short() {
		t.Skip("cần Postgres")
	}
	ctx := context.Background()
	db, pool, vet := poolAD(t, 1)
	id, email, emailMoi := nanNhanAD(1)
	idB, _, _ := nanNhanAD(2)
	chenNanNhanThu(t, pool, id, email)
	chenNanNhanThu(t, pool, idB, emailMoi)
	luc := time.Date(2026, 10, 11, 10, 0, 0, 0, time.UTC)
	pidAD := func() uint32 {
		c, err := layKetNoiCoHan(pool)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Release()
		return c.Conn().PgConn().PID()
	}
	chonSelect := func(tx txAnDanh) error {
		if _, _, co, err := tx.userChoAnDanh(ctx, id); err != nil || !co {
			t.Fatalf("userChoAnDanh = (%v, %v)", co, err)
		}
		return nil
	}
	chonUpdate := func(tx txAnDanh) {
		_ = chonSelect(tx)
		if n, err := tx.anDanhUser(ctx, id, "deleted-moi@anonymized.local", luc); err != nil || n != 1 {
			t.Fatalf("anDanhUser = (%d, %v)", n, err)
		}
	}
	for _, ca := range []struct {
		ten  string
		chay func(tx txAnDanh) error
		ma   string
		vet  []string
	}{
		{"select-22P02", func(tx txAnDanh) error {
			_, _, _, err := tx.userChoAnDanh(ctx, "khong-phai-uuid")
			return err
		}, "22P02", []string{"begin", "UserChoAnDanh/22P02", "rollback"}},
		{"update-23505", func(tx txAnDanh) error {
			_ = chonSelect(tx)
			_, err := tx.anDanhUser(ctx, id, emailMoi, luc)
			return err
		}, "23505", []string{"begin", "UserChoAnDanh", "AnDanhUser/23505", "rollback"}},
		{"insert-22P05", func(tx txAnDanh) error {
			chonUpdate(tx)
			return tx.ghiAuditAnDanh(ctx, id, []byte(`{"reason":"`+escAD("0000")+`"}`), luc)
		}, "22P05", []string{"begin", "UserChoAnDanh", "AnDanhUser", "GhiAuditAnDanh/22P05", "rollback"}},
		{"insert-json-hong", func(tx txAnDanh) error {
			chonUpdate(tx)
			return tx.ghiAuditAnDanh(ctx, id, []byte(`{`), luc)
		}, "22P02", []string{"begin", "UserChoAnDanh", "AnDanhUser", "GhiAuditAnDanh/22P02", "rollback"}},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			pid := pidAD()
			vet.xoaAD()
			s := &store{pool: pool, han: pg.HanLayKetNoi}
			tx := moTxAD(t, s)
			if err := ca.chay(tx); maLoiAD(err) != ca.ma {
				t.Fatalf("câu lỗi = %v, muốn SQLSTATE %s", err, ca.ma)
			}
			if n := pool.Stat().AcquiredConns(); n != 1 {
				t.Errorf("sau câu lỗi pool còn %d kết nối đang mượn, muốn 1 (chưa trả trước ROLLBACK)", n)
			}
			if st := tx.(*txAD).c.Conn().PgConn().TxStatus(); st != 'E' {
				t.Errorf("sau câu lỗi kết nối ở trạng thái tx %q, muốn 'E'", st)
			}
			kiemTraAD(t, vet)
			if err := tx.rollback(ctx); err != nil {
				t.Fatal(err)
			}
			kiemVetTx(t, vet.vetSQLTx, ca.vet...)
			kiemTraAD(t, vet, "I sau rollback")
			kiemKetNoiDaTraTx(t, pool)
			if p := pidAD(); p != pid {
				t.Errorf("kết nối sau ROLLBACK có PID %d, muốn %d (dùng lại, không bị huỷ)", p, pid)
			}
			if n := soIdleTrongTxDK(t, db); n != 0 {
				t.Errorf("%d phiên idle in transaction, muốn 0", n)
			}
			if got, muon := docNanNhan(t, db, id), dongNanNhanGoc(email); got != muon {
				t.Errorf("dòng nạn nhân %+v, muốn %+v", got, muon)
			}
		})
	}

	t.Run("rollback-loi", func(t *testing.T) {
		vet.xoaAD()
		nk := &ghiLog{}
		s := &store{pool: pool, han: pg.HanLayKetNoi, log: slog.New(nk)}
		tx := moTxAD(t, s)
		chonUpdate(tx)
		pid := tx.(*txAD).c.Conn().PgConn().PID()
		gietKetNoiTx(t, db, pid)
		if err := tx.rollback(ctx); err == nil {
			t.Fatal("rollback trên phiên đã chết trả nil, muốn lỗi")
		}
		choKetNoiHuyXong(t, pool)
		if _, tra := vet.layAD(); len(tra) != 1 || !strings.HasPrefix(tra[0], "dong sau rollback") {
			t.Errorf("trả kết nối %q, muốn đúng một lần, kết nối đã đóng sau ROLLBACK", tra)
		}
		if err := tx.rollback(ctx); err != nil {
			t.Errorf("rollback lần hai: %v, muốn nil", err)
		}
		d := nk.lay()
		if len(d) != 1 || d[0].msg != msgRollbackLoiAD {
			t.Fatalf("log %+v, muốn đúng một warn %q", d, msgRollbackLoiAD)
		}
		if a := d[0].attr; len(a) > 2 || (a["sqlstate"] == "") == (a["loai"] == "") ||
			(len(a) == 2 && a["loai"] == "") {
			t.Errorf("warn mang %v, muốn chỉ sqlstate (lỗi PG) hay sqlstate rỗng + loai", a)
		}
		if p := pidAD(); p == pid {
			t.Error("pool trả lại kết nối đã chết, muốn kết nối mới")
		}
		if got, muon := docNanNhan(t, db, id), dongNanNhanGoc(email); got != muon {
			t.Errorf("dòng nạn nhân %+v, muốn %+v", got, muon)
		}
		if n := soIdleTrongTxDK(t, db); n != 0 {
			t.Errorf("%d phiên idle in transaction, muốn 0", n)
		}
	})

	t.Run("begin-loi", func(t *testing.T) {
		pid := pidAD()
		vet.xoaAD()
		vet.mu.Lock()
		vet.khiBatDau = func(nhan string) {
			if nhan == "begin" {
				gietKetNoiTx(t, db, pid)
			}
		}
		vet.mu.Unlock()
		nk := &ghiLog{}
		s := &store{pool: pool, han: pg.HanLayKetNoi, log: slog.New(nk)}
		tx, err := s.batDauAnDanh(ctx)
		vet.mu.Lock()
		vet.khiBatDau = nil
		vet.mu.Unlock()
		if err == nil || tx != nil {
			t.Fatalf("batDauAnDanh khi BEGIN lỗi = (%v, %v), muốn lỗi", tx, err)
		}
		choKetNoiHuyXong(t, pool)
		if _, tra := vet.layAD(); len(tra) != 1 {
			t.Errorf("trả kết nối %q, muốn đúng một lần", tra)
		}
		if p := pidAD(); p == pid {
			t.Error("pool trả lại kết nối đã chết, muốn kết nối mới")
		}
		if d := nk.lay(); len(d) != 0 {
			t.Errorf("store log %+v khi BEGIN lỗi, muốn không (lỗi về bên gọi)", d)
		}
	})
}
