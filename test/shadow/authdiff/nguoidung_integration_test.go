package authdiff

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

// DatMatKhauSeed rồi DocUser trên database test nạp rbac.sql + auth-seed.sql:
// mọi dòng iam.users nhận cùng một hash bcrypt chữ phụ 2b, đúng cost; DocUser
// so email phân biệt hoa thường (findUnique), đọc đủ cột, created_at UTC theo
// seed, password dạng MatKhauChuan. Skip khi -short.
func TestDocUser_DatMatKhauSeed(t *testing.T) {
	if testing.Short() {
		t.Skip("bỏ qua integration test ở chế độ -short")
	}
	ctx := context.Background()
	db := testdb.TaoDatabaseCoSchema(t)
	testdb.NapSeed(t, db, "rbac.sql")
	testdb.NapSeed(t, db, "auth-seed.sql")
	pool, err := pgxpool.New(ctx, db.URL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	const mk = "P0123456789abcdef0123456789abcdef1"
	if err := DatMatKhauSeed(ctx, pool, mk, 4); err != nil {
		t.Fatal(err)
	}
	var tong, bcrypt2b, khacNhau int
	if err := pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE left(password, 7) = $1),
		count(DISTINCT password) FROM iam.users`, tienToBcrypt+"b$04$").Scan(&tong, &bcrypt2b, &khacNhau); err != nil {
		t.Fatal(err)
	}
	if tong < 33 || bcrypt2b != tong || khacNhau != 1 {
		t.Errorf("sau DatMatKhauSeed: %d dòng, %d dòng bcrypt 2b cost 4, %d hash khác nhau; muốn mọi dòng, một hash", tong, bcrypt2b, khacNhau)
	}
	ds, err := DocUser(ctx, pool, "user_049941@flashsale.com", mk)
	if err != nil {
		t.Fatal(err)
	}
	moc := time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)
	if len(ds) != 1 {
		t.Fatalf("DocUser(user_049941) = %d dòng, muốn 1", len(ds))
	}
	d := ds[0]
	if d.ID != "5b2c0000-0000-7000-8000-000000049941" || d.Email != "user_049941@flashsale.com" || d.Name == nil ||
		*d.Name != "sp2 authdiff 049941" || d.Role != "USER" || d.Status != 1 || d.Deleted != 0 ||
		d.MatKhau != (MatKhauChuan{PhienBan: "2b", Cost: 4, KhopMatKhauThu: true, Khop72Dau: true}) ||
		!d.CreatedAt.Equal(moc) || !d.UpdatedAt.Equal(moc) || d.CreatedAt.Location() != time.UTC {
		t.Errorf("DocUser(user_049941) = %+v", d)
	}
	if sai, err := DocUser(ctx, pool, "user_049941@flashsale.com", "SaiMatKhau1"); err != nil || len(sai) != 1 ||
		sai[0].MatKhau != (MatKhauChuan{PhienBan: "2b", Cost: 4}) {
		t.Errorf("DocUser với mật khẩu thử sai = %+v, %v", sai, err)
	}
	if hoa, err := DocUser(ctx, pool, "User_049941@flashsale.com", mk); err != nil || len(hoa) != 0 {
		t.Errorf("DocUser email khác hoa = %d dòng, %v; muốn 0 (so phân biệt hoa thường)", len(hoa), err)
	}
}
