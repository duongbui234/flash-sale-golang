package replaydiff

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

func sp(s string) *string { return &s }

func TestThayNowServer_TrongCuaSo(t *testing.T) {
	ao := time.Date(2026, 11, 14, 3, 4, 5, 678_000_000, time.UTC)
	t0 := time.Date(2026, 11, 14, 9, 0, 0, 0, time.UTC)
	truoc := Dump{"b": {{"id": sp("1"), "u": sp("2026-01-01 00:00:00")}}}
	sau := Dump{"b": {
		{"id": sp("1"), "u": sp("2026-11-14 09:00:00.5"), "c": sp("2026-01-01 00:00:00"), "n": nil},
		{"id": sp("2"), "u": sp("2026-11-14 03:04:05.678"), "c": sp("2026-11-14 03:04:05.678"), "n": nil},
		{"id": sp("3"), "u": sp("2026-11-14 11:00:00"), "c": sp("x"), "n": nil},
	}}
	ThayNowServer(truoc, sau, map[string][]string{"b": {"u", "c", "n"}}, ao, t0, t0.Add(time.Second))
	muon := []string{"<now-server>", "2026-01-01 00:00:00", "2026-11-14 03:04:05.678", "2026-11-14 03:04:05.678", "2026-11-14 11:00:00", "x"}
	got := []string{*sau["b"][0]["u"], *sau["b"][0]["c"], *sau["b"][1]["u"], *sau["b"][1]["c"], *sau["b"][2]["u"], *sau["b"][2]["c"]}
	for i := range muon {
		if got[i] != muon[i] {
			t.Errorf("[%d] = %q, muốn %q", i, got[i], muon[i])
		}
	}
}

func TestVanBanTimestamp(t *testing.T) {
	for ms, muon := range map[int64]string{
		1794625445678: "2026-11-14 03:04:05.678",
		1794625445600: "2026-11-14 03:04:05.6",
		1794625445000: "2026-11-14 03:04:05",
	} {
		if g := VanBanTimestamp(time.UnixMilli(ms)); g != muon {
			t.Errorf("%d ⇒ %q, muốn %q", ms, g, muon)
		}
	}
}

func poolKS3(t *testing.T) *pgxpool.Pool {
	t.Helper()
	db := testdb.TaoDatabaseIDTatDinh(t)
	for _, s := range []string{"rbac.sql", "auth-seed.sql", "category-ks3.sql"} {
		testdb.NapSeed(t, db, s)
	}
	p, err := pgxpool.New(context.Background(), db.URL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

var bang3a = []Bang{
	{Ten: "catalog.categories", SapTheo: []string{"id"}},
	{Ten: "catalog.category_closures", SapTheo: []string{"ancestor_id", "descendant_id"}},
}

func TestDumpBang_SapTheoKhoa(t *testing.T) {
	p := poolKS3(t)
	d, err := DumpBang(context.Background(), p, bang3a)
	if err != nil {
		t.Fatal(err)
	}
	cat := d["catalog.categories"]
	if len(cat) != 7 || *cat[0]["id"] != "01900000-0000-7000-8000-00000000000a" || *cat[0]["created_at"] != "2026-01-01 00:00:00" ||
		cat[0]["parent_id"] != nil || *cat[0]["is_active"] != "true" {
		t.Fatalf("categories %v", cat[0])
	}
	if len(d["catalog.category_closures"]) != 11 {
		t.Fatalf("%d closure", len(d["catalog.category_closures"]))
	}
	tg, err := CotThoiGian(context.Background(), p, bang3a)
	if err != nil || len(tg["catalog.categories"]) != 2 || len(tg["catalog.category_closures"]) != 0 {
		t.Fatalf("cột thời gian %v %v", tg, err)
	}
}

func TestDemMoiBang_BatGhiNgoaiDanhSach(t *testing.T) {
	p := poolKS3(t)
	ctx := context.Background()
	truoc, err := DemMoiBang(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Exec(ctx, `INSERT INTO catalog.shops (id, owner_id, name, updated_at)
		SELECT '01900000-0000-7000-8000-00000000500b', id, 'S2', now() FROM iam.users WHERE email = 'sp2-admin@flashsale.test'`); err != nil {
		t.Fatal(err)
	}
	sau, err := DemMoiBang(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if doi := BangDoiSoDong(truoc, sau); len(doi) != 1 || doi[0] != "catalog.shops" {
		t.Fatalf("bảng đổi %v", doi)
	}
}
