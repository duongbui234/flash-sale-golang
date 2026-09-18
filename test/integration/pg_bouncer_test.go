package integration

import (
	"context"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

// Port của scripts/smoke/phase-13/12-prisma-via-bouncer.ts.
// Chứng minh QueryExecModeCacheDescribe đi qua được PgBouncer transaction mode.
func TestPgBouncer_QueryDiQuaDuoc(t *testing.T) {
	pool := newPool(t)
	ctx := context.Background()

	// Chạy nhiều query liên tiếp: mỗi cái có thể rơi vào connection khác nhau
	// phía sau bouncer. Nếu exec mode sai, cái thứ hai trở đi sẽ lỗi
	// "prepared statement does not exist".
	for i := 0; i < 20; i++ {
		var n int
		if err := pool.QueryRow(ctx, `SELECT $1::int + 1`, i).Scan(&n); err != nil {
			t.Fatalf("query thứ %d lỗi (nghi exec mode sai): %v", i, err)
		}
		if n != i+1 {
			t.Fatalf("query thứ %d trả %d, muốn %d", i, n, i+1)
		}
	}
}

func TestPgBouncer_SelfTestPass(t *testing.T) {
	pool := newPool(t)
	if err := pg.SelfTest(context.Background(), pool); err != nil {
		t.Fatalf("self-test fail — service sẽ từ chối nhận traffic: %v", err)
	}
}
