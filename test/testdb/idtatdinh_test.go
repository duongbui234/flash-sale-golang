package testdb

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

func baUUID(t *testing.T, conn *pgx.Conn) []string {
	t.Helper()
	var ra []string
	for range 3 {
		var s string
		if err := conn.QueryRow(context.Background(), "SELECT public.uuid_generate_v7()::text").Scan(&s); err != nil {
			t.Fatal(err)
		}
		ra = append(ra, s)
	}
	return ra
}

// TestIDTatDinh_HaiDatabaseCungChuoi: hai database id tất định sinh cùng chuỗi
// id; DatLaiIDTatDinh quay về đầu chuỗi (spec SP3 §4.2, QĐ3-3).
func TestIDTatDinh_HaiDatabaseCungChuoi(t *testing.T) {
	muon := []string{"01a00000-0000-7000-8000-000000000001", "01a00000-0000-7000-8000-000000000002", "01a00000-0000-7000-8000-000000000003"}
	a, b := TaoDatabaseIDTatDinh(t), TaoDatabaseIDTatDinh(t)
	for _, db := range []*DB{a, b} {
		if g := baUUID(t, db.Conn); g[0] != muon[0] || g[1] != muon[1] || g[2] != muon[2] {
			t.Fatalf("%s: %v, muốn %v", db.Ten, g, muon)
		}
	}
	if err := DatLaiIDTatDinh(context.Background(), a.Conn); err != nil {
		t.Fatal(err)
	}
	if g := baUUID(t, a.Conn); g[0] != muon[0] {
		t.Fatalf("sau DatLai: %v", g)
	}
	// Default của cột id dùng hàm đã thay.
	var id string
	if err := a.Conn.QueryRow(context.Background(),
		`INSERT INTO catalog.categories (name, slug, updated_at) VALUES ('x','x',now()) RETURNING id::text`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if id != "01a00000-0000-7000-8000-000000000004" {
		t.Fatalf("id cột = %s", id)
	}
}

// TestDatLaiIDTatDinh_TuChoiDBKhac: database có tên ngoài mẫu
// schema_selftest_<12 hex> ⇒ lỗi, không ALTER.
func TestDatLaiIDTatDinh_TuChoiDBKhac(t *testing.T) {
	db := TaoDatabaseTrang(t)
	ctx := context.Background()
	if _, err := db.Conn.Exec(ctx, "CREATE DATABASE "+db.Ten+"_khac TEMPLATE template0"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = db.Conn.Exec(ctx, "DROP DATABASE IF EXISTS "+db.Ten+"_khac WITH (FORCE)") })
	u := db.URL + "_khac"
	c, err := pgx.Connect(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(ctx)
	if _, err := c.Exec(ctx, "CREATE SEQUENCE public.thu_uuid_seq; SELECT nextval('public.thu_uuid_seq')"); err != nil {
		t.Fatal(err)
	}
	if err := DatLaiIDTatDinh(ctx, c); err == nil {
		t.Fatal("muốn lỗi với database ngoài mẫu")
	}
	var n int64
	if err := c.QueryRow(ctx, "SELECT last_value FROM public.thu_uuid_seq").Scan(&n); err != nil || n != 1 {
		t.Fatalf("sequence bị đụng: %d %v", n, err)
	}
}
