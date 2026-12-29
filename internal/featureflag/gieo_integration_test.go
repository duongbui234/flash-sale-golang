package featureflag

// GieoMacDinh trên Postgres thật (SP6 lát 4).

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

func poolCoTrong(t *testing.T, db *testdb.DB) *pgxpool.Pool {
	t.Helper()
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// dongCo: mọi cột của một cờ trừ id, dạng text.
func dongCo(t *testing.T, pool *pgxpool.Pool, ten string) string {
	t.Helper()
	var s string
	if err := pool.QueryRow(context.Background(), `SELECT concat_ws('|', description, enabled, rollout_percentage,
		allowed_user_ids, allowed_roles, client_visible, kill_switch, version, created_at, updated_at, created_by_id, updated_by_id)
		FROM platform.feature_flags WHERE name = $1`, ten).Scan(&s); err != nil {
		t.Fatalf("%s: %v", ten, err)
	}
	return s
}

const khongNguoi = "00000000-0000-0000-0000-000000000000"

func TestGieo_DBTrong(t *testing.T) {
	pool := poolCoTrong(t, testdb.TaoDatabaseCoSchema(t))
	if err := GieoMacDinh(context.Background(), pool, func() time.Time { return lucThu.Add(789 * time.Microsecond) }); err != nil {
		t.Fatal(err)
	}
	const cuoi = "|1|2026-11-14 01:02:03.456|2026-11-14 01:02:03.456|" + khongNguoi + "|" + khongNguoi
	for ten, muon := range map[string]string{
		"flash_sale_kill_switch": "Kill switch — set enabled=false khi phát hiện oversell|t|100|{}|{}|f|t",
		"new_search_algorithm":   "Elasticsearch v2 ranking (canary)|f|0|{}|{}|f|f",
		"loyalty_program":        "Loyalty cho seller (role-gated)|t|0|{}|{SELLER}|t|f",
		"enable_review_images":   "Upload ảnh review (gradual rollout)|t|50|{}|{}|t|f",
		"new_checkout_flow":      "A/B test checkout flow mới|t|50|{}|{}|t|f",
	} {
		if got := dongCo(t, pool, ten); got != muon+cuoi {
			t.Errorf("%s =\n %s\nmuốn\n %s", ten, got, muon+cuoi)
		}
	}
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM platform.feature_flags`).Scan(&n); err != nil || n != 5 {
		t.Errorf("có %d cờ (%v), muốn 5", n, err)
	}
}

// TestGieo_CoRoi_ChiDoiMoTa: admin đã tắt công tắc khẩn cấp và chỉnh mọi cột;
// boot lại không được đưa cờ về mặc định. Cờ ngoài danh sách không bị đụng.
func TestGieo_CoRoi_ChiDoiMoTa(t *testing.T) {
	ctx := context.Background()
	pool := poolCoTrong(t, testdb.TaoDatabaseCoSchema(t))
	const admin = "5b2c0000-0000-7000-8000-000000000a01"
	if _, err := pool.Exec(ctx, `INSERT INTO platform.feature_flags (name, description, enabled, rollout_percentage, allowed_user_ids,
		allowed_roles, client_visible, kill_switch, version, created_at, updated_at, created_by_id, updated_by_id)
		SELECT ten, 'chữ cũ', false, 7, '{u1}', '{USER}', true, false, 9, '2026-01-01', '2026-01-02', '`+admin+`', '`+admin+`'
		FROM unnest('{flash_sale_kill_switch,co_rieng}'::text[]) ten`); err != nil {
		t.Fatal(err)
	}
	if err := GieoMacDinh(ctx, pool, func() time.Time { return lucThu }); err != nil {
		t.Fatal(err)
	}
	const giua = "|f|7|{u1}|{USER}|t|f|9|2026-01-01 00:00:00|"
	for ten, muon := range map[string]string{
		"flash_sale_kill_switch": "Kill switch — set enabled=false khi phát hiện oversell" + giua + "2026-11-14 01:02:03.456|" + admin + "|" + admin,
		"co_rieng":               "chữ cũ" + giua + "2026-01-02 00:00:00|" + admin + "|" + admin,
	} {
		if got := dongCo(t, pool, ten); got != muon {
			t.Errorf("%s =\n %s\nmuốn\n %s", ten, got, muon)
		}
	}
}

func TestGieo_NhieuProcess(t *testing.T) {
	db := testdb.TaoDatabaseCoSchema(t)
	loi := make([]error, 8)
	pools := make([]*pgxpool.Pool, len(loi))
	for i := range pools {
		pools[i] = poolCoTrong(t, db)
	}
	var wg sync.WaitGroup
	bat := make(chan struct{})
	for i := range pools {
		wg.Go(func() {
			<-bat
			loi[i] = GieoMacDinh(context.Background(), pools[i], nil)
		})
	}
	close(bat)
	wg.Wait()
	if err := errors.Join(loi...); err != nil {
		t.Fatal(err)
	}
	var n, v int
	if err := pools[0].QueryRow(context.Background(), `SELECT count(*), max(version) FROM platform.feature_flags`).Scan(&n, &v); err != nil || n != 5 || v != 1 {
		t.Errorf("có %d cờ, version lớn nhất %d (%v); muốn 5 và 1", n, v, err)
	}
}

func TestGieo_DBLoi_TraLoi(t *testing.T) {
	pool := poolCoTrong(t, testdb.TaoDatabaseCoSchema(t))
	if _, err := pool.Exec(context.Background(), `DROP TABLE platform.feature_flags`); err != nil {
		t.Fatal(err)
	}
	if err := GieoMacDinh(context.Background(), pool, nil); err == nil {
		t.Fatal("mất bảng mà GieoMacDinh không trả lỗi")
	}
}
