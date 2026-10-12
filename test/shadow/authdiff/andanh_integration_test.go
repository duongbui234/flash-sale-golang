package authdiff

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

// TestDocUserTheoID_PhoneAvatar: DocUserTheoID đọc dòng iam.users THEO id
// (nanNhan), đủ cột của DongUser cộng phone, avatar — nạn nhân anonymize của
// seed có phone 0900000NNN, avatar https://anh.test/NNN.png (lát 2c, spec SP2
// §13.4.3). id không có ⇒ 0 dòng; SoDongUserAD so cả phone, avatar. Skip -short.
func TestDocUserTheoID_PhoneAvatar(t *testing.T) {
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
	// sp2-anon-007: id …b007, phone 0900000007, avatar https://anh.test/007.png.
	ds, err := DocUserTheoID(ctx, pool, "5b2c0000-0000-7000-8000-00000000b007", mk)
	if err != nil {
		t.Fatal(err)
	}
	if len(ds) != 1 {
		t.Fatalf("DocUserTheoID(b007) = %d dòng, muốn 1", len(ds))
	}
	d := ds[0]
	if d.Email != "sp2-anon-007@flashsale.test" || d.Role != "USER" || d.Phone == nil || *d.Phone != "0900000007" ||
		d.Avatar == nil || *d.Avatar != "https://anh.test/007.png" ||
		d.MatKhau != (MatKhauChuan{PhienBan: "2b", Cost: 4, KhopMatKhauThu: true, Khop72Dau: true}) {
		t.Errorf("DocUserTheoID(b007) = %+v (phone=%v avatar=%v)", d, deref(d.Phone), deref(d.Avatar))
	}
	// id không tồn tại ⇒ 0 dòng.
	if r, err := DocUserTheoID(ctx, pool, "5b2c0000-0000-7000-8000-00000000dead", mk); err != nil || len(r) != 0 {
		t.Errorf("DocUserTheoID(dead) = %d dòng, %v; muốn 0", len(r), err)
	}
	// SoDongUserAD bắt lệch phone/avatar.
	khac := ds[0]
	kphone := "0999999999"
	khac.Phone = &kphone
	if lech := SoDongUserAD(ds, []DongUserAD{khac}); len(lech) == 0 {
		t.Error("SoDongUserAD không bắt được lệch phone")
	}
	if lech := SoDongUserAD(ds, ds); len(lech) != 0 {
		t.Errorf("SoDongUserAD của hai dòng bằng nhau = %v", lech)
	}
}

func deref(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}
