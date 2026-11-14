package pg

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
)

// HanTx là cặp hạn của interactive transaction Prisma ($transaction(async tx
// => …)): Cho = maxWait (chờ lấy kết nối), Tong = timeout (từ lúc BEGIN xong
// tới COMMIT). Chép hành vi của tx đăng ký ở internal/iam/auth/store.go
// (batDauDangKy, txDK; spec SP2 §12.3, ID-035) để module SP3 dùng chung (spec
// SP3 §6.1; plan sp3a Task 4). iam/auth chưa chuyển sang bản này.
type HanTx struct{ Cho, Tong time.Duration }

// HanTxTheoEnv: transactionOptions của PrismaService (prisma.service.ts:20-31)
// theo NODE_ENV — đúng chữ "production" ⇒ mặc định Prisma 7.8 (maxWait 2 s,
// timeout 5 s); khác ⇒ {maxWait 10 s, timeout 5 phút}.
func HanTxTheoEnv(env string) HanTx {
	if env == "production" {
		return HanTx{Cho: 2 * time.Second, Tong: 5 * time.Second}
	}
	return HanTx{Cho: 10 * time.Second, Tong: 300 * time.Second}
}

var (
	// ErrTxHetHan: câu hay COMMIT sau khi tx đã quá Tong — không gửi SQL
	// (Prisma ném P2028 "… expired transaction") ⇒ 500.
	ErrTxHetHan = errors.New("pg: transaction quá thời hạn")
	// ErrTxDaDong: câu hay COMMIT sau khi bên gọi đã commit/rollback (lỗi lập
	// trình).
	ErrTxDaDong = errors.New("pg: transaction đã đóng")
)

// msgRollbackLoi: warn khi ROLLBACK lỗi — ở hạn (nguon hen_gio) hay do bên
// gọi (nguon ben_goi). pgx đã đóng kết nối và Release huỷ nó: không kết nối
// nào về pool trong transaction.
const msgRollbackLoi = "pg: ROLLBACK tx có hạn lỗi"

// TxHan là một transaction trên một kết nối của pool, có hạn tổng kiểu Prisma.
// pgx.Conn không dùng đồng thời được nên MỌI thao tác — Chay, Commit,
// Rollback và bộ hẹn giờ — đi qua mu.
//
// Tới hạn: đặt toiHan, chờ mu (câu đang chạy trả kết quả thật), ROLLBACK rồi
// trả kết nối. Method nào lấy mu khi toiHan đã đặt mà hẹn giờ chưa làm thì tự
// làm trước (xuLyHan). Câu trong Chay chạy dưới ctx có hạn nên cũng dừng ở hạn.
type TxHan struct {
	mu     sync.Mutex
	c      *pgxpool.Conn
	tx     pgx.Tx
	hen    *time.Timer
	hanLuc time.Time // BEGIN xong + Tong: hạn của ctx mà Chay đưa cho f
	ctxHan context.Context
	log    *slog.Logger
	dong   bool
	toiHan atomic.Bool
	hetHan atomic.Bool
}

// BatDauTxHan mở transaction (ID-035):
//  1. Acquire với hạn h.Cho. Quá hạn ⇒ lỗi, KHÔNG câu SQL nào (Prisma 7.8 vẫn
//     BEGIN muộn rồi trả kết nối không ROLLBACK — NB-056, không port).
//  2. BEGIN dưới ctx gốc, READ COMMITTED mặc định như Prisma. Lỗi ⇒ trả kết
//     nối, trả lỗi.
//  3. Hẹn giờ h.Tong từ lúc BEGIN xong (thời gian thật, như setTimeout của
//     Prisma).
//
// log nil ⇒ slog.Default().
func BatDauTxHan(ctx context.Context, pool *pgxpool.Pool, h HanTx, log *slog.Logger) (*TxHan, error) {
	ctxCho, huy := context.WithTimeout(ctx, h.Cho)
	c, err := pool.Acquire(ctxCho)
	huy()
	if err != nil {
		return nil, err
	}
	tx, err := c.Begin(ctx)
	if err != nil {
		c.Release()
		return nil, err
	}
	if log == nil {
		log = slog.Default()
	}
	t := &TxHan{c: c, tx: tx, ctxHan: context.WithoutCancel(ctx), log: log}
	t.mu.Lock()
	t.hanLuc = clock.NowMono().Add(h.Tong) // đồng hồ đơn điệu: hạn là thời gian trôi, không ghi ra dữ liệu
	t.hen = time.AfterFunc(h.Tong, t.toiHanTx)
	t.mu.Unlock()
	return t, nil
}

func (t *TxHan) toiHanTx() {
	t.toiHan.Store(true)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.xuLyHan()
}

// xuLyHan (dưới mu): đã tới hạn mà tx còn mở ⇒ ROLLBACK rồi trả kết nối.
func (t *TxHan) xuLyHan() {
	if !t.toiHan.Load() || t.dong {
		return
	}
	t.dong = true
	if err := t.tx.Rollback(t.ctxHan); err != nil {
		t.canhBao(t.ctxHan, "hen_gio", err)
	}
	t.c.Release()
	t.hetHan.Store(true)
}

func (t *TxHan) canhBao(ctx context.Context, nguon string, err error) {
	sqlstate, loai := NhanLoi(err)
	tt := []any{slog.String("nguon", nguon), slog.String("sqlstate", sqlstate)}
	if loai != "" {
		tt = append(tt, slog.String("loai", loai))
	}
	t.log.WarnContext(ctx, msgRollbackLoi, tt...)
}

// moTx (dưới mu, trước mọi câu).
func (t *TxHan) moTx() error {
	t.xuLyHan()
	if t.hetHan.Load() {
		return ErrTxHetHan
	}
	if t.dong {
		return ErrTxDaDong
	}
	return nil
}

// Chay chạy f trên transaction, giữ mu suốt f. f nhận ctx có HẠN = lúc BEGIN
// xong + Tong (review cuối lát 3a): câu đang chạy hay đang chờ khoá (kể cả
// pg_advisory_xact_lock) bị pgx huỷ đúng hạn ⇒ lỗi ⇒ bên gọi ROLLBACK — không
// câu nào chạy quá hạn rồi mới bị bỏ ở Commit. Tx đã quá hạn ⇒ ErrTxHetHan,
// đã đóng ⇒ ErrTxDaDong, f không chạy. f nhận pgx.Tx thật để dựng
// catalogdb.New(tx) — TxHan không tự cài DBTX vì luật L6-sql cấm chuyển tiếp
// chữ SQL dạng tham số (test/arch). f không được giữ tx hay ctx sau khi trả về.
func (t *TxHan) Chay(ctx context.Context, f func(context.Context, pgx.Tx) error) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.moTx(); err != nil {
		return err
	}
	ctxHan, huy := context.WithDeadline(ctx, t.hanLuc)
	defer huy()
	return f(ctxHan, t.tx)
}

// Commit: COMMIT rồi trả kết nối (cả khi COMMIT lỗi).
func (t *TxHan) Commit(ctx context.Context) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.moTx(); err != nil {
		return err
	}
	t.dong = true
	t.hen.Stop()
	err := t.tx.Commit(ctx)
	t.c.Release()
	return err
}

// Rollback: ROLLBACK rồi mới trả kết nối (ID-035); idempotent — sau Commit,
// Rollback hay hạn thì không làm gì, trả nil. Dùng được trong defer.
func (t *TxHan) Rollback(ctx context.Context) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.xuLyHan()
	if t.dong {
		return nil
	}
	t.dong = true
	t.hen.Stop()
	err := t.tx.Rollback(ctx)
	if err != nil {
		t.canhBao(ctx, "ben_goi", err)
	}
	t.c.Release()
	return err
}
