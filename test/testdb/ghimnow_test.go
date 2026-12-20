package testdb

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// TestGhimNow: connection mở sau GhimNow thấy NOW() ghim, kể cả qua nhiều
// transaction cách nhau thời gian thật.
func TestGhimNow(t *testing.T) {
	db := TaoDatabaseTrang(t)
	GhimNow(t, db, "2026-11-14 12:00:00+00")
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, db.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	muon := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	for i := range 2 {
		var g time.Time
		if err := conn.QueryRow(ctx, `SELECT NOW()`).Scan(&g); err != nil {
			t.Fatal(err)
		}
		if !g.Equal(muon) {
			t.Fatalf("lần %d: NOW() = %v, muốn %v", i, g, muon)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
