package featureflag

// Postgres thật (database trắng dựng từ db/schema.sql); skip khi -short.

import (
	"context"
	"log/slog"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

// Bảng sinh bằng evaluateFlag của dist Nest (b3212fc) với ctx { userId }: purchase
// không truyền role nên danh sách role không bao giờ khớp. Sáu người dùng có
// hashBucket("flash_sale_kill_switch", u) lần lượt 0, 1, 39, 76, 88, 99.
func TestDanhGia_KhopNest(t *testing.T) {
	db := testdb.TaoDatabaseCoSchema(t)
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	ctx := context.Background()
	d := NewDanhGia(pool, slog.New(slog.DiscardHandler), nil)

	const ten = "flash_sale_kill_switch"
	var u []string
	for _, duoi := range []string{"01", "04", "07", "08", "0a", "0d"} {
		u = append(u, "5b2c0000-0000-7000-8000-000000000a"+duoi)
	}
	bang := func() (ra string) {
		for _, x := range u {
			if d.Bat(ctx, ten, x) {
				ra += "1"
			} else {
				ra += "0"
			}
		}
		return ra
	}
	if got := bang(); got != "000000" {
		t.Fatalf("không có cờ ⇒ %s", got)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO platform.feature_flags (name, allowed_roles, updated_at, created_by_id, updated_by_id)
		VALUES ($1, '{USER,ADMIN}', now(), $2, $2)`, ten, u[0]); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		bat   bool
		phan  int
		rieng []string
		muon  string
	}{
		{false, 100, []string{u[0]}, "000000"},
		{true, 0, []string{}, "000000"},
		{true, 0, []string{u[3]}, "000100"},
		{true, 0, nil, "000000"}, // cột NULL đọc ra mảng rỗng
		{true, 1, []string{}, "100000"},
		{true, 50, []string{}, "111000"},
		{true, 50, []string{u[3]}, "111100"},
		{true, 100, []string{}, "111111"},
	} {
		if _, err := pool.Exec(ctx, `UPDATE platform.feature_flags SET enabled = $2, rollout_percentage = $3, allowed_user_ids = $4 WHERE name = $1`,
			ten, c.bat, c.phan, c.rieng); err != nil {
			t.Fatal(err)
		}
		if got := bang(); got != c.muon {
			t.Errorf("enabled=%v %d%% %v ⇒ %s, Nest %s", c.bat, c.phan, c.rieng, got, c.muon)
		}
	}
	// PG hỏng thì coi như tắt: cache của Nest cũng trả null.
	pool.Close()
	if d.Bat(ctx, ten, u[0]) {
		t.Error("PG đã đóng mà công tắc vẫn bật")
	}
}
