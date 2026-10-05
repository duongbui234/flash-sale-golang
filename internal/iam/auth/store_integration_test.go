package auth

// Integration test mức store của iam/auth (ADR-004 §5): Postgres thật, database
// test tự tạo và tự xoá (test/testdb). Skip khi -short.

import (
	"context"
	"errors"
	"net/url"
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
