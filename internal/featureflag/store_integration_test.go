package featureflag

// Integration các câu sqlc (plan sp3b Task 3) trên seed KS3b
// (test/testdb/seed/feature-flags-ks3b.sql).

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/featureflag/internal/featureflagdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

const idAdminSeed = "5b2c0000-0000-7000-8000-000000000a01"

func poolKS3b(t *testing.T) *pgxpool.Pool {
	t.Helper()
	db := testdb.TaoDatabaseIDTatDinh(t)
	testdb.NapSeed(t, db, "rbac.sql")
	testdb.NapSeed(t, db, "auth-seed.sql")
	testdb.NapSeed(t, db, "feature-flags-ks3b.sql")
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func maPG(err error) string {
	var e *pgconn.PgError
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

var lucThu = time.Date(2026, 11, 14, 1, 2, 3, 456_000_000, time.UTC)

func TestStore_Seed_TamFlagSapTheoTen(t *testing.T) {
	q := featureflagdb.New(poolKS3b(t))
	ds, err := q.ListFlags(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var ten []string
	for _, f := range ds {
		ten = append(ten, f.Name)
	}
	muon := []string{"enable_review_images", "flash_sale_kill_switch", "ks_a", "ks_b", "ks_kill", "loyalty_program", "new_checkout_flow", "new_search_algorithm"}
	if len(ten) != len(muon) {
		t.Fatalf("flag %v", ten)
	}
	for i := range muon {
		if ten[i] != muon[i] {
			t.Fatalf("thứ tự %v, muốn %v", ten, muon)
		}
	}
}

func TestStore_UpdateVersioned_DieuKienVersion(t *testing.T) {
	ctx := context.Background()
	q := featureflagdb.New(poolKS3b(t))
	n, err := q.UpdateFlagVersioned(ctx, featureflagdb.UpdateFlagVersionedParams{Name: "ks_b", Expected: 1, Luc: lucThu, UserID: idAdminSeed, SetEnabled: true, Enabled: ptr(false)})
	if err != nil || n != 0 {
		t.Fatalf("version lệch: n=%d err=%v", n, err)
	}
	n, err = q.UpdateFlagVersioned(ctx, featureflagdb.UpdateFlagVersionedParams{Name: "ks_b", Expected: 3, Luc: lucThu, UserID: idAdminSeed, SetEnabled: true, Enabled: ptr(false)})
	if err != nil || n != 1 {
		t.Fatalf("version khớp: n=%d err=%v", n, err)
	}
	f, err := q.GetFlagByName(ctx, "ks_b")
	if err != nil {
		t.Fatal(err)
	}
	if f.Version != 4 || f.Enabled || !f.UpdatedAt.Equal(lucThu) || f.UpdatedByID.String() != idAdminSeed || f.RolloutPercentage != 30 {
		t.Fatalf("sau update: %+v", f)
	}
}

func TestStore_Insert_TrungTen_23505(t *testing.T) {
	q := featureflagdb.New(poolKS3b(t))
	_, err := q.InsertFlag(context.Background(), thamSoInsert("ks_a", "x"))
	if maPG(err) != "23505" {
		t.Fatalf("muốn 23505, được %v", err)
	}
}

func TestStore_Insert_NUL_22021(t *testing.T) {
	q := featureflagdb.New(poolKS3b(t))
	_, err := q.InsertFlag(context.Background(), thamSoInsert("ks_nul", "a\x00b"))
	if maPG(err) != "22021" {
		t.Fatalf("muốn 22021, được %v", err)
	}
}

func TestStore_Update_VersionTranInt32_22003(t *testing.T) {
	q := featureflagdb.New(poolKS3b(t))
	_, err := q.UpdateFlagVersioned(context.Background(), featureflagdb.UpdateFlagVersionedParams{Name: "ks_a", Expected: 2147483648, Luc: lucThu, UserID: idAdminSeed})
	if maPG(err) != "22003" {
		t.Fatalf("muốn 22003, được %v", err)
	}
}

func TestStore_Insert_MacDinhVaIDTatDinh(t *testing.T) {
	q := featureflagdb.New(poolKS3b(t))
	f, err := q.InsertFlag(context.Background(), thamSoInsert("ks_moi", ""))
	if err != nil {
		t.Fatal(err)
	}
	if f.ID.String() != "01a00000-0000-7000-8000-000000000001" || f.Version != 1 || !f.CreatedAt.Equal(lucThu) || f.Description != nil {
		t.Fatalf("insert: %+v", f)
	}
}

func TestStore_Delete_SoDong(t *testing.T) {
	ctx := context.Background()
	q := featureflagdb.New(poolKS3b(t))
	if n, err := q.DeleteFlagByName(ctx, "ks_a"); err != nil || n != 1 {
		t.Fatalf("xoá: %d %v", n, err)
	}
	if n, err := q.DeleteFlagByName(ctx, "ks_a"); err != nil || n != 0 {
		t.Fatalf("xoá lần hai: %d %v", n, err)
	}
}

func ptr[T any](v T) *T { return &v }

// thamSoInsert: desc "" ⇒ NULL.
func thamSoInsert(ten, desc string) featureflagdb.InsertFlagParams {
	p := featureflagdb.InsertFlagParams{Name: ten, RolloutPercentage: 0, AllowedUserIds: []string{}, AllowedRoles: []string{}, Luc: lucThu, UserID: idAdminSeed}
	if desc != "" {
		p.Description = &desc
	}
	return p
}
