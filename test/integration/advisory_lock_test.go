package integration

import (
	"context"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

// Port của scripts/smoke/phase-13/13-advisory-xact-lock.ts.
// Vòng 1: đúng MỘT tx lấy được lock. Vòng 2: sau khi tx trước kết thúc, lock
// lấy lại được. Đây là cơ chế duy nhất chặn cron chạy đôi giữa Go và NestJS.
func TestAdvisoryXactLock_DungMotTxLayDuoc(t *testing.T) {
	pool := newPool(t)
	ctx := context.Background()

	// R-21: KHÔNG dùng "outbox-cleanup-cron" (key thật NestJS dùng) ở đây.
	// NestJS dev server đang chạy sống trên :8100 với cron thật; nếu cron của
	// nó đang giữ đúng key đó lúc test chạy, tx1 bên dưới sẽ không lấy được
	// lock — test đỏ vì trùng key với một tiến trình khác, không phải vì code
	// sai. Dùng key riêng cho test để bài test chỉ phụ thuộc vào chính nó.
	//
	// Hệ quả: test này chứng minh NGỮ NGHĨA của khoá (một tx giữ, tx khác bị
	// chặn, tự nhả khi tx kết thúc) — KHÔNG chứng minh Go và NestJS thoả thuận
	// cùng một key. Việc khớp key là mối quan tâm khác, chỉ kiểm được ở một
	// sub-project sau khi literal key thật xuất hiện ở phía Go.
	const key = "go-int-test-advisory-lock"

	tx1, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin tx1: %v", err)
	}
	// Rollback ngay sau khi Begin thành công, không đợi tới cuối test: nếu một
	// assertion bên dưới gọi t.Fatal giữa chừng, tx1 vẫn phải được đóng lại để
	// connection được trả về pool. Không làm vậy, t.Cleanup(pool.Close) ở
	// newPool sẽ đứng chờ vô thời hạn (Pool.Close block tới khi mọi connection
	// được trả về) — test không chỉ leak mà còn treo cả run.
	defer func() { _ = tx1.Rollback(ctx) }()

	got1, err := pg.TryAdvisoryXactLock(ctx, tx1, key)
	if err != nil {
		t.Fatalf("lock tx1: %v", err)
	}
	if !got1 {
		t.Fatal("tx1 phải lấy được lock khi chưa ai giữ")
	}

	tx2, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin tx2: %v", err)
	}
	defer func() { _ = tx2.Rollback(ctx) }() // cùng lý do như tx1 ở trên.

	got2, err := pg.TryAdvisoryXactLock(ctx, tx2, key)
	if err != nil {
		t.Fatalf("lock tx2: %v", err)
	}
	if got2 {
		t.Fatal("tx2 KHÔNG được lấy lock khi tx1 đang giữ — cron sẽ chạy đôi")
	}
	_ = tx2.Rollback(ctx)

	// Vòng 2 — sau khi tx1 kết thúc, lock phải tự nhả.
	if err := tx1.Rollback(ctx); err != nil {
		t.Fatalf("rollback tx1: %v", err)
	}
	tx3, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin tx3: %v", err)
	}
	defer func() { _ = tx3.Rollback(ctx) }()
	got3, err := pg.TryAdvisoryXactLock(ctx, tx3, key)
	if err != nil {
		t.Fatalf("lock tx3: %v", err)
	}
	if !got3 {
		t.Fatal("lock phải tự nhả khi tx kết thúc — nếu không, cron kẹt vĩnh viễn")
	}
}
