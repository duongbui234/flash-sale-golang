package outbox

// Integration test của outbox publisher và outbox cleanup trên Postgres THẬT
// (database trắng riêng, test/testdb; pool dựng bằng pg.New của production).
// NoiPhat là bộ ghi giả trong test. Skip khi -short.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/ddevtk/flash-sale-golang/internal/platform/breaker"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mq"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

func poolTrang(t *testing.T) *pgxpool.Pool {
	t.Helper()
	return poolTu(t, nil)
}

// poolGhimNow: như poolTrang nhưng NOW() của database ghim ở nowGhim
// (testdb.GhimNow) — test mốc ± 1 s không phụ thuộc thời gian thật trôi giữa
// câu chèn và câu xoá.
func poolGhimNow(t *testing.T) *pgxpool.Pool {
	t.Helper()
	return poolTu(t, func(db *testdb.DB) { testdb.GhimNow(t, db, nowGhim) })
}

const nowGhim = "2026-11-14 12:00:00+00"

func poolTu(t *testing.T, chuanBi func(*testdb.DB)) *pgxpool.Pool {
	t.Helper()
	if testing.Short() {
		t.Skip("integration: cần Postgres")
	}
	db := testdb.TaoDatabaseCoSchema(t)
	if chuanBi != nil {
		chuanBi(db)
	}
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	t.Cleanup(pool.Close) // chạy TRƯỚC cleanup DROP của testdb
	return pool
}

// demCau là pgx.QueryTracer đếm câu SQL (sau khi bỏ dòng chú thích
// "-- name:" của sqlc) bắt đầu bằng tienTo.
type demCau struct {
	tienTo string
	n      atomic.Int64
}

func (d *demCau) TraceQueryStart(ctx context.Context, _ *pgx.Conn, q pgx.TraceQueryStartData) context.Context {
	sql := strings.TrimSpace(q.SQL)
	if strings.HasPrefix(sql, "-- name:") {
		if i := strings.IndexByte(sql, '\n'); i >= 0 {
			sql = strings.TrimSpace(sql[i+1:])
		}
	}
	if strings.HasPrefix(strings.Join(strings.Fields(sql), " "), d.tienTo) {
		d.n.Add(1)
	}
	return ctx
}

func (*demCau) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// tracerGop gọi lần lượt từng tracer.
type tracerGop []*demCau

func (g tracerGop) TraceQueryStart(ctx context.Context, c *pgx.Conn, q pgx.TraceQueryStartData) context.Context {
	for _, d := range g {
		ctx = d.TraceQueryStart(ctx, c, q)
	}
	return ctx
}

func (tracerGop) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// poolTheoDoi: pool thứ hai trên cùng database với cấu hình của pool (AfterConnect
// nạp enum giữ nguyên) và tracer tr.
func poolTheoDoi(t *testing.T, pool *pgxpool.Pool, tr pgx.QueryTracer) *pgxpool.Pool {
	t.Helper()
	cfg := pool.Config()
	cfg.ConnConfig.Tracer = tr
	p, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

func logIm() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// noiGhi là NoiPhat giả: ghi mọi TinNhan; loi khác nil ⇒ trả lỗi đó (sau khi
// ghi); matKetNoi ⇒ Connected false; treo ⇒ Publish chặn tới khi nha đóng,
// bỏ qua ctx (như lệnh ghi socket khi broker chặn connection). biChan là cờ
// BiChan (connection.blocked); moiLuot (nếu có) được gọi với số thứ tự lượt
// Publish (từ 1) TRƯỚC khi ghi: trả lỗi khác nil ⇒ lượt đó trả lỗi ấy và
// không ghi tin.
type noiGhi struct {
	mu        sync.Mutex
	ghi       []mq.TinNhan
	loi       error
	matKetNoi bool
	treo      chan struct{}
	biChan    atomic.Bool
	moiLuot   func(n int) error
	soLuot    int
}

func (n *noiGhi) Connected() bool { return !n.matKetNoi }

func (n *noiGhi) BiChan() bool { return n.biChan.Load() }

func (n *noiGhi) Publish(_ context.Context, m mq.TinNhan) error {
	if n.treo != nil {
		<-n.treo
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.soLuot++
	if n.moiLuot != nil {
		if err := n.moiLuot(n.soLuot); err != nil {
			return err
		}
	}
	n.ghi = append(n.ghi, m)
	return n.loi
}

func (n *noiGhi) lay() []mq.TinNhan {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]mq.TinNhan(nil), n.ghi...)
}

func (n *noiGhi) luot() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.soLuot
}

func moiPublisher(pool *pgxpool.Pool, n NoiPhat) *Publisher {
	return NewPublisher(pool, n, breaker.New(CauHinhBreaker(0, 0), logIm(), nil), logIm())
}

func exec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// themSuKien chèn một dòng outbox PENDING; created_at cố định theo id để thứ
// tự chọn tất định.
func themSuKien(t *testing.T, pool *pgxpool.Pool, id int64, aggType, payload string) {
	t.Helper()
	exec(t, pool, `INSERT INTO platform.outbox_events (id, aggregate_type, aggregate_id, event_type, payload, created_at)
		VALUES ($1::bigint, $2, 'agg-' || $1::bigint::text, 'thu.su-kien', $3::jsonb, TIMESTAMP '2026-11-14 00:00:00' + $1::bigint * INTERVAL '1 second')`,
		id, aggType, payload)
}

type dongOutbox struct {
	status, lastError        string
	retry                    int
	coPublished, coNextRetry bool
	publishedAt              time.Time
	troiNextRetry            float64 // next_retry_at − NOW() (giây)
}

func docDong(t *testing.T, pool *pgxpool.Pool, id int64) dongOutbox {
	t.Helper()
	var d dongOutbox
	var pub *time.Time
	var troi *float64
	err := pool.QueryRow(context.Background(), `SELECT status::text, COALESCE(last_error, ''), retry_count,
		published_at, EXTRACT(EPOCH FROM (next_retry_at - NOW()::timestamp(3)))::float8
		FROM platform.outbox_events WHERE id = $1`, id).Scan(&d.status, &d.lastError, &d.retry, &pub, &troi)
	if err != nil {
		t.Fatalf("đọc dòng %d: %v", id, err)
	}
	if pub != nil {
		d.coPublished, d.publishedAt = true, *pub
	}
	if troi != nil {
		d.coNextRetry, d.troiNextRetry = true, *troi
	}
	return d
}

func TestMotNhip_PhatCaLo_MotUpdate(t *testing.T) {
	pool := poolTrang(t)
	themSuKien(t, pool, 1, "ProductWrite", `{"a": 1}`)
	themSuKien(t, pool, 2, "SearchSync", `{"categoryId": "c1"}`)
	themSuKien(t, pool, 3, "LoaiLa", `{}`)
	n := &noiGhi{}
	// QĐ4-8: đúng MỘT câu UPDATE thành công cho cả lô, không UPDATE nào khác.
	demPhat := &demCau{tienTo: "UPDATE platform.outbox_events SET status = 'PUBLISHED'"}
	demUpdate := &demCau{tienTo: "UPDATE platform.outbox_events"}
	tr := &tracerGop{demPhat, demUpdate}

	daPhat, thatBai, err := moiPublisher(poolTheoDoi(t, pool, tr), n).MotNhip(context.Background())
	if err != nil || daPhat != 3 || thatBai != 0 {
		t.Fatalf("MotNhip = (%d, %d, %v), muốn (3, 0, nil)", daPhat, thatBai, err)
	}
	if demPhat.n.Load() != 1 || demUpdate.n.Load() != 1 {
		t.Fatalf("câu UPDATE PUBLISHED = %d, UPDATE outbox = %d; muốn 1 và 1 cho lô 3 dòng",
			demPhat.n.Load(), demUpdate.n.Load())
	}
	ghi := n.lay()
	if len(ghi) != 3 {
		t.Fatalf("NoiPhat nhận %d tin, muốn 3", len(ghi))
	}
	muonEx := []string{"product.events", "search.events", "orders.events"}
	muonThan := []string{`{"a":1}`, `{"categoryId":"c1"}`, `{}`}
	for i, m := range ghi {
		id := []string{"1", "2", "3"}[i]
		if m.Exchange != muonEx[i] || m.RoutingKey != "thu.su-kien" || m.Type != "thu.su-kien" || m.MessageID != id ||
			string(m.Body) != muonThan[i] {
			t.Errorf("tin %d = %+v", i, m)
		}
		if m.Headers["x-event-id"] != id || m.Headers["x-aggregate-id"] != "agg-"+id ||
			m.Headers["x-aggregate-type"] != []string{"ProductWrite", "SearchSync", "LoaiLa"}[i] || len(m.Headers) != 3 {
			t.Errorf("headers tin %d = %v", i, m.Headers)
		}
	}
	d1 := docDong(t, pool, 1)
	for id := int64(1); id <= 3; id++ {
		d := docDong(t, pool, id)
		if d.status != "PUBLISHED" || !d.coPublished || d.publishedAt != d1.publishedAt || d.retry != 0 || d.coNextRetry {
			t.Errorf("dòng %d = %+v, muốn PUBLISHED cùng published_at %v", id, d, d1.publishedAt)
		}
	}
}

func TestMotNhip_ThatBai_ThuLai(t *testing.T) {
	pool := poolTrang(t)
	themSuKien(t, pool, 1, "Order", `{}`)
	themSuKien(t, pool, 2, "Order", `{}`)
	exec(t, pool, `UPDATE platform.outbox_events SET retry_count = max_retries - 1 WHERE id = 2`)
	n := &noiGhi{loi: errors.New("message nacked")}

	daPhat, thatBai, err := moiPublisher(pool, n).MotNhip(context.Background())
	if err != nil || daPhat != 0 || thatBai != 2 {
		t.Fatalf("MotNhip = (%d, %d, %v), muốn (0, 2, nil)", daPhat, thatBai, err)
	}
	if len(n.lay()) != 2 {
		t.Fatalf("nack không thử lại (error-classifier: không retryable): %d lượt, muốn 2", len(n.lay()))
	}
	d := docDong(t, pool, 1)
	if d.status != "PENDING" || d.retry != 1 || d.lastError != "AMQP publish returned false" || d.coPublished ||
		!d.coNextRetry || d.troiNextRetry < 0 || d.troiNextRetry > 2 {
		t.Errorf("dòng 1 = %+v, muốn PENDING, retry 1, next_retry_at = NOW()+1s (±1s)", d)
	}
	d = docDong(t, pool, 2)
	if d.status != "FAILED" || d.retry != 5 || d.lastError != "AMQP publish returned false" ||
		!d.coNextRetry || d.troiNextRetry < 24 || d.troiNextRetry > 26 {
		t.Errorf("dòng 2 = %+v, muốn FAILED, retry 5, next_retry_at = NOW()+25s", d)
	}
}

// Mất kết nối: không gọi Publish (và không đi qua breaker), event về nhánh retry.
func TestMotNhip_MatKetNoi_KhongPublish(t *testing.T) {
	pool := poolTrang(t)
	themSuKien(t, pool, 1, "Order", `{}`)
	n := &noiGhi{matKetNoi: true}
	daPhat, thatBai, err := moiPublisher(pool, n).MotNhip(context.Background())
	if err != nil || daPhat != 0 || thatBai != 1 || len(n.lay()) != 0 {
		t.Fatalf("MotNhip = (%d, %d, %v), %d lượt publish; muốn (0, 1, nil), 0", daPhat, thatBai, err, len(n.lay()))
	}
	if d := docDong(t, pool, 1); d.status != "PENDING" || d.retry != 1 {
		t.Errorf("dòng 1 = %+v", d)
	}
}

// Review Focus 2 (T2 hoãn (b)): NoiPhat treo không nhìn ctx ⇒ breaker trả
// lỗi hết giờ đúng Timeout, nhịp không treo, event về nhánh retry.
func TestMotNhip_NoiPhatTreo_HetGioBreaker(t *testing.T) {
	pool := poolTrang(t)
	themSuKien(t, pool, 1, "Order", `{}`)
	n := &noiGhi{treo: make(chan struct{})}
	defer close(n.treo)
	cfg := CauHinhBreaker(0, 0)
	cfg.Timeout = 200 * time.Millisecond
	p := NewPublisher(pool, n, breaker.New(cfg, logIm(), nil), logIm())

	batDau := time.Now()
	daPhat, thatBai, err := p.MotNhip(context.Background())
	if troi := time.Since(batDau); troi > 2*time.Second {
		t.Fatalf("MotNhip mất %v, muốn ≈ timeout breaker 200ms", troi)
	}
	if err != nil || daPhat != 0 || thatBai != 1 {
		t.Fatalf("MotNhip = (%d, %d, %v), muốn (0, 1, nil)", daPhat, thatBai, err)
	}
	if d := docDong(t, pool, 1); d.status != "PENDING" || d.retry != 1 {
		t.Errorf("dòng 1 = %+v", d)
	}
}

// goiBreaker đọc cb_calls_total{name="rabbitmq-publish"} theo outcome từ reg.
func goiBreaker(t *testing.T, reg *prometheus.Registry) map[string]float64 {
	t.Helper()
	mfs, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	kq := map[string]float64{}
	for _, mf := range mfs {
		if mf.GetName() != "cb_calls_total" {
			continue
		}
		for _, m := range mf.GetMetric() {
			var ten, kc string
			for _, l := range m.GetLabel() {
				switch l.GetName() {
				case "name":
					ten = l.GetValue()
				case "outcome":
					kc = l.GetValue()
				}
			}
			if ten == "rabbitmq-publish" {
				kq[kc] += m.GetCounter().GetValue()
			}
		}
	}
	return kq
}

// logDem là slog.Handler đếm bản ghi theo (level, message).
type logDem struct {
	mu  sync.Mutex
	dem map[string]int
}

func (l *logDem) Enabled(context.Context, slog.Level) bool { return true }
func (l *logDem) Handle(_ context.Context, r slog.Record) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.dem == nil {
		l.dem = map[string]int{}
	}
	l.dem[r.Level.String()+" "+r.Message]++
	return nil
}
func (l *logDem) WithAttrs([]slog.Attr) slog.Handler { return l }
func (l *logDem) WithGroup(string) slog.Handler      { return l }

func (l *logDem) so(level slog.Level, tienTo string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for k, v := range l.dem {
		if strings.HasPrefix(k, level.String()+" "+tienTo) {
			n += v
		}
	}
	return n
}

// publisherDo: publisher có breaker gắn metric trên registry riêng và log đếm.
func publisherDo(pool *pgxpool.Pool, n NoiPhat) (*Publisher, *prometheus.Registry, *logDem) {
	reg := prometheus.NewRegistry()
	ld := &logDem{}
	lg := slog.New(ld)
	return NewPublisher(pool, n, breaker.New(CauHinhBreaker(0, 0), lg, breaker.DangKyMetric(reg)), lg), reg, ld
}

// dongNguyen: dòng chưa bị nhịp nào chạm (PENDING, retry 0, không hẹn lại,
// không last_error, chưa publish).
func kiemNguyen(t *testing.T, pool *pgxpool.Pool, ids ...int64) {
	t.Helper()
	for _, id := range ids {
		if d := docDong(t, pool, id); d.status != "PENDING" || d.retry != 0 || d.coNextRetry || d.lastError != "" || d.coPublished {
			t.Errorf("dòng %d = %+v, muốn nguyên (PENDING, retry 0, không next_retry_at)", id, d)
		}
	}
}

// ID-042 (user chọn "Bỏ qua nhịp"): broker chặn connection ⇒ nhịp không làm
// gì: không mở tx, không chọn/khoá event, không gọi Publish, không chạm
// breaker; event ở nguyên PENDING retry 0. Log warn MỘT lần cho cả đợt bị
// chặn, info một lần khi chạy lại; bỏ chặn ⇒ nhịp kế publish hết.
func TestMotNhip_BrokerChan_BoQuaNhip(t *testing.T) {
	pool := poolTrang(t)
	for id := int64(1); id <= 12; id++ {
		themSuKien(t, pool, id, "Order", `{}`)
	}
	n := &noiGhi{}
	n.biChan.Store(true)
	moiCau := &demCau{tienTo: ""}
	p, reg, ld := publisherDo(poolTheoDoi(t, pool, tracerGop{moiCau}), n)

	for i := 0; i < 3; i++ {
		batDau := time.Now()
		daPhat, thatBai, err := p.MotNhip(context.Background())
		if troi := time.Since(batDau); troi > 100*time.Millisecond {
			t.Errorf("nhịp bị chặn %d mất %v, muốn trả ngay", i, troi)
		}
		if err != nil || daPhat != 0 || thatBai != 0 {
			t.Fatalf("nhịp bị chặn %d: MotNhip = (%d, %d, %v), muốn (0, 0, nil)", i, daPhat, thatBai, err)
		}
	}
	if c := moiCau.n.Load(); c != 0 {
		t.Errorf("nhịp bị chặn chạy %d câu SQL, muốn 0 (không mở tx, không chọn event)", c)
	}
	if l := n.luot(); l != 0 {
		t.Errorf("Publish được gọi %d lần khi bị chặn, muốn 0", l)
	}
	if g := goiBreaker(t, reg); len(g) != 0 {
		t.Errorf("breaker nhận lời gọi khi bị chặn: %v, muốn không có", g)
	}
	kiemNguyen(t, pool, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12)
	if w := ld.so(slog.LevelWarn, "Outbox publish paused"); w != 1 {
		t.Errorf("log warn tạm dừng %d lần sau 3 nhịp bị chặn, muốn 1 (một lần mỗi đợt)", w)
	}
	if i := ld.so(slog.LevelInfo, "Outbox publish resumed"); i != 0 {
		t.Errorf("log info chạy lại %d lần khi còn bị chặn, muốn 0", i)
	}

	n.biChan.Store(false)
	daPhat, thatBai, err := p.MotNhip(context.Background())
	if err != nil || daPhat != 12 || thatBai != 0 {
		t.Fatalf("nhịp sau bỏ chặn: MotNhip = (%d, %d, %v), muốn (12, 0, nil)", daPhat, thatBai, err)
	}
	if i := ld.so(slog.LevelInfo, "Outbox publish resumed"); i != 1 {
		t.Errorf("log info chạy lại %d lần, muốn 1", i)
	}
	if _, _, err := p.MotNhip(context.Background()); err != nil {
		t.Fatal(err)
	}
	if i := ld.so(slog.LevelInfo, "Outbox publish resumed"); i != 1 {
		t.Errorf("log info chạy lại %d lần sau hai nhịp thông, muốn 1", i)
	}
	if g := goiBreaker(t, reg); g["success"] != 12 || len(g) != 1 {
		t.Errorf("breaker = %v, muốn đúng 12 success", g)
	}
	for id := int64(1); id <= 12; id++ {
		if d := docDong(t, pool, id); d.status != "PUBLISHED" || d.retry != 0 {
			t.Errorf("dòng %d = %+v, muốn PUBLISHED retry 0", id, d)
		}
	}
}

// Mất kết nối thắng cờ chặn cũ: mq.Conn giữ BiChan của connection đã đứt tới
// khi nối lại, nhưng mất kết nối đi nhánh của Nest (retry_count + 1), không
// bỏ qua nhịp.
func TestMotNhip_MatKetNoiKhiConCoChan_DiNhanhRetry(t *testing.T) {
	pool := poolTrang(t)
	themSuKien(t, pool, 1, "Order", `{}`)
	n := &noiGhi{matKetNoi: true}
	n.biChan.Store(true)
	daPhat, thatBai, err := moiPublisher(pool, n).MotNhip(context.Background())
	if err != nil || daPhat != 0 || thatBai != 1 || n.luot() != 0 {
		t.Fatalf("MotNhip = (%d, %d, %v), %d lượt; muốn (0, 1, nil), 0", daPhat, thatBai, err, n.luot())
	}
	if d := docDong(t, pool, 1); d.status != "PENDING" || d.retry != 1 {
		t.Errorf("dòng 1 = %+v, muốn PENDING retry 1", d)
	}
}

// Bị chặn giữa lô: event đã được broker confirm vẫn PUBLISHED, event hỏng vì
// lý do khác trước đó vẫn đi nhánh retry; từ event gặp chặn trở đi, lô dừng
// và các dòng đó ở nguyên (không retry_count + 1). Nhịp sau khi bỏ chặn
// publish phần còn lại.
//
//   - truoc-luot: cờ BiChan bật giữa hai event (đã thấy connection.blocked) ⇒
//     event kế không vào breaker, breaker không có failure nào.
//   - dang-gui: lượt đang chờ confirm thì bị chặn (mq.Publisher trả
//     mq.ErrBiChan) ⇒ lượt đó đã ở trong breaker nên là MỘT failure (như Nest:
//     lượt bị chặn của Nest hết giờ ở breaker), không thử lại; event đó ở
//     nguyên PENDING retry 0.
func TestMotNhip_ChanGiuaLo_DungLo(t *testing.T) {
	loiChan := fmt.Errorf("mq: publish orders.events/thu.su-kien: %w: low on memory", mq.ErrBiChan)
	for _, ca := range []struct {
		ten      string
		moiLuot  func(n *noiGhi) func(int) error
		soLuot   int
		muonBrkr map[string]float64
	}{
		{"truoc-luot", func(n *noiGhi) func(int) error {
			return func(l int) error {
				switch l {
				case 2:
					return errors.New("message nacked")
				case 3:
					n.biChan.Store(true) // tin 3 được confirm, rồi connection.blocked tới
				}
				return nil
			}
		}, 3, map[string]float64{"success": 2, "fail": 1}},
		{"dang-gui", func(n *noiGhi) func(int) error {
			return func(l int) error {
				switch l {
				case 2:
					return errors.New("message nacked")
				case 4:
					n.biChan.Store(true)
					return loiChan
				}
				return nil
			}
		}, 4, map[string]float64{"success": 2, "fail": 2}},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			pool := poolTrang(t)
			for id := int64(1); id <= 7; id++ {
				themSuKien(t, pool, id, "Order", `{}`)
			}
			n := &noiGhi{}
			n.moiLuot = ca.moiLuot(n)
			p, reg, ld := publisherDo(pool, n)

			daPhat, thatBai, err := p.MotNhip(context.Background())
			if err != nil || daPhat != 2 || thatBai != 1 {
				t.Fatalf("MotNhip = (%d, %d, %v), muốn (2, 1, nil)", daPhat, thatBai, err)
			}
			if l := n.luot(); l != ca.soLuot {
				t.Errorf("Publish được gọi %d lần, muốn %d", l, ca.soLuot)
			}
			if g := goiBreaker(t, reg); fmt.Sprint(g) != fmt.Sprint(ca.muonBrkr) {
				t.Errorf("breaker = %v, muốn %v", g, ca.muonBrkr)
			}
			for _, id := range []int64{1, 3} {
				if d := docDong(t, pool, id); d.status != "PUBLISHED" {
					t.Errorf("dòng %d = %+v, muốn PUBLISHED (broker đã confirm trước khi bị chặn)", id, d)
				}
			}
			if d := docDong(t, pool, 2); d.status != "PENDING" || d.retry != 1 || d.lastError != "AMQP publish returned false" {
				t.Errorf("dòng 2 (nack trước khi bị chặn) = %+v, muốn PENDING retry 1", d)
			}
			kiemNguyen(t, pool, 4, 5, 6, 7)
			if w := ld.so(slog.LevelWarn, "Outbox publish paused"); w != 1 {
				t.Errorf("log warn tạm dừng %d lần, muốn 1", w)
			}

			// Còn bị chặn: nhịp kế bỏ qua, không log lại.
			if _, _, err := p.MotNhip(context.Background()); err != nil {
				t.Fatal(err)
			}
			kiemNguyen(t, pool, 4, 5, 6, 7)
			if w := ld.so(slog.LevelWarn, "Outbox publish paused"); w != 1 {
				t.Errorf("log warn tạm dừng %d lần sau nhịp bị chặn kế, muốn 1", w)
			}

			n.biChan.Store(false)
			n.mu.Lock()
			n.moiLuot = nil
			n.mu.Unlock()
			daPhat, _, err = p.MotNhip(context.Background())
			if err != nil || daPhat != 4 {
				t.Fatalf("nhịp sau bỏ chặn: daPhat=%d err=%v, muốn 4 (dòng 4..7; dòng 2 chờ next_retry_at)", daPhat, err)
			}
			for id := int64(4); id <= 7; id++ {
				if d := docDong(t, pool, id); d.status != "PUBLISHED" || d.retry != 0 {
					t.Errorf("dòng %d = %+v, muốn PUBLISHED retry 0", id, d)
				}
			}
		})
	}
}

func TestMotNhip_NextRetryTuongLai_KhongChon(t *testing.T) {
	pool := poolTrang(t)
	themSuKien(t, pool, 1, "Order", `{}`)
	themSuKien(t, pool, 2, "Order", `{}`)
	themSuKien(t, pool, 3, "Order", `{}`)
	exec(t, pool, `UPDATE platform.outbox_events SET next_retry_at = NOW() + INTERVAL '1 hour', retry_count = 1 WHERE id = 1`)
	exec(t, pool, `UPDATE platform.outbox_events SET next_retry_at = NOW() - INTERVAL '1 second', retry_count = 1 WHERE id = 2`)
	exec(t, pool, `UPDATE platform.outbox_events SET status = 'FAILED' WHERE id = 3`)
	n := &noiGhi{}
	daPhat, _, err := moiPublisher(pool, n).MotNhip(context.Background())
	if err != nil || daPhat != 1 || len(n.lay()) != 1 || n.lay()[0].MessageID != "2" {
		t.Fatalf("MotNhip = (%d, %v), tin %+v; muốn chỉ id 2", daPhat, err, n.lay())
	}
	if d := docDong(t, pool, 1); d.status != "PENDING" || d.coPublished {
		t.Errorf("dòng 1 (next_retry_at tương lai) = %+v, muốn không đụng", d)
	}
}

func TestMotNhip_101Dong_ChiLay100(t *testing.T) {
	pool := poolTrang(t)
	exec(t, pool, `INSERT INTO platform.outbox_events (id, aggregate_type, aggregate_id, event_type, payload, created_at)
		SELECT g, 'Order', g::text, 'thu.su-kien', '{}'::jsonb, TIMESTAMP '2026-11-14 00:00:00' + g * INTERVAL '1 second'
		FROM generate_series(1, 101) g`)
	n := &noiGhi{}
	daPhat, _, err := moiPublisher(pool, n).MotNhip(context.Background())
	if err != nil || daPhat != 100 {
		t.Fatalf("MotNhip = (%d, %v), muốn 100", daPhat, err)
	}
	if d := docDong(t, pool, 101); d.status != "PENDING" {
		t.Errorf("dòng 101 (mới nhất) = %+v, muốn còn PENDING", d)
	}
	if g := n.lay(); g[0].MessageID != "1" || g[99].MessageID != "100" {
		t.Errorf("thứ tự publish: đầu %s, cuối %s; muốn theo created_at 1..100", g[0].MessageID, g[99].MessageID)
	}
}

// thanNestSoLon là body Nest 475ac71 publish cho payload jsonb
// {"n": 12345678901234567, "p": "100.0000"}, chụp từ p-offline (module
// worker-outbox-publisher, AmqpConnection giả ghi đúng Buffer mà golevelup
// gửi; biến thể worker-outbox-publisher-so-lon, 2026-12-20): Prisma đọc jsonb
// qua JSON.parse (số > 2^53 làm tròn tới double gần nhất) rồi JSON.stringify.
const thanNestSoLon = `{"n":12345678901234568,"p":"100.0000"}`

// TestThanAMQP_SoLon_KhopNest (Review Focus 5): body Go đúng từng byte body
// Nest (chặt hơn so D12).
func TestThanAMQP_SoLon_KhopNest(t *testing.T) {
	pool := poolTrang(t)
	themSuKien(t, pool, 1, "Order", `{"n": 12345678901234567, "p": "100.0000"}`)
	n := &noiGhi{}
	if _, _, err := moiPublisher(pool, n).MotNhip(context.Background()); err != nil {
		t.Fatal(err)
	}
	if g := n.lay(); len(g) != 1 || string(g[0].Body) != thanNestSoLon {
		t.Fatalf("body = %q, muốn %q (Nest)", g[0].Body, thanNestSoLon)
	}
}

func TestDonDep_KhoaDangGiu_BoQua(t *testing.T) {
	pool := poolTrang(t)
	ctx := context.Background()
	themSuKien(t, pool, 1, "Order", `{}`)
	exec(t, pool, `UPDATE platform.outbox_events SET status = 'PUBLISHED', published_at = NOW() - INTERVAL '8 days'`)
	giu, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = giu.Rollback(ctx) }()
	if _, err := giu.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('outbox-cleanup-cron'))`); err != nil {
		t.Fatal(err)
	}
	if n, err := DonDep(ctx, pool, pg.HanTxTheoEnv("test"), logIm()); err != nil || n != 0 {
		t.Fatalf("DonDep khi khoá đang giữ = (%d, %v), muốn (0, nil)", n, err)
	}
	if d := docDong(t, pool, 1); d.status != "PUBLISHED" {
		t.Fatalf("dòng bị xoá dù khoá đang giữ")
	}
	_ = giu.Rollback(ctx)
	if n, err := DonDep(ctx, pool, pg.HanTxTheoEnv("test"), logIm()); err != nil || n != 1 {
		t.Fatalf("DonDep sau khi nhả khoá = (%d, %v), muốn (1, nil)", n, err)
	}
}

// TestDonDep_QuaHanTx_RollbackKhongXoa: DELETE chờ khoá dòng do phiên khác giữ
// lâu hơn hạn tx ⇒ lỗi (như P2028 của Prisma), tx rollback, không dòng nào bị
// xoá; DonDep trả về theo hạn, không treo theo ctx (cron không bao giờ huỷ).
func TestDonDep_QuaHanTx_RollbackKhongXoa(t *testing.T) {
	pool := poolTrang(t)
	ctx := context.Background()
	themSuKien(t, pool, 1, "Order", `{}`)
	themSuKien(t, pool, 2, "Order", `{}`)
	exec(t, pool, `UPDATE platform.outbox_events SET status = 'PUBLISHED', published_at = NOW() - INTERVAL '8 days'`)
	giu, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = giu.Rollback(ctx) }()
	if _, err := giu.Exec(ctx, `SELECT id FROM platform.outbox_events WHERE id = 2 FOR UPDATE`); err != nil {
		t.Fatal(err)
	}

	batDau := time.Now()
	n, err := DonDep(ctx, pool, pg.HanTx{Cho: 2 * time.Second, Tong: 300 * time.Millisecond}, logIm())
	troi := time.Since(batDau)
	if err == nil || n != 0 {
		t.Fatalf("DonDep khi DELETE quá hạn = (%d, %v), muốn (0, lỗi)", n, err)
	}
	if troi > 3*time.Second {
		t.Fatalf("DonDep trả về sau %v, muốn ngay sau hạn 300ms", troi)
	}
	_ = giu.Rollback(ctx)
	// pgx huỷ câu bằng cách bỏ kết nối; backend phía server còn sống tới khi
	// thấy client đi (có thể kịp chạy DELETE sau khi khoá dòng nhả, nhưng
	// không bao giờ nhận COMMIT). Chờ backend đó nhả khoá advisory rồi mới
	// kiểm dữ liệu.
	for i := 0; ; i++ {
		var con int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory'
			AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`).Scan(&con); err != nil {
			t.Fatal(err)
		}
		if con == 0 {
			break
		}
		if i == 100 {
			t.Fatalf("khoá advisory vẫn bị giữ sau 5 s")
		}
		time.Sleep(50 * time.Millisecond)
	}
	for id := int64(1); id <= 2; id++ {
		if d := docDong(t, pool, id); d.status != "PUBLISHED" {
			t.Fatalf("dòng %d = %+v, muốn còn nguyên (tx quá hạn phải rollback)", id, d)
		}
	}
	if n, err := DonDep(ctx, pool, pg.HanTxTheoEnv("test"), logIm()); err != nil || n != 2 {
		t.Fatalf("DonDep sau khi tx quá hạn đã rollback = (%d, %v), muốn (2, nil)", n, err)
	}
}

// TestDonDep_MocBayNgay: chỉ PUBLISHED có published_at < NOW() − 7 ngày.
// NOW() ghim (poolGhimNow) nên mốc ± 1 s tất định.
func TestDonDep_MocBayNgay(t *testing.T) {
	pool := poolGhimNow(t)
	for id := int64(1); id <= 6; id++ {
		themSuKien(t, pool, id, "Order", `{}`)
	}
	exec(t, pool, `UPDATE platform.outbox_events SET status = 'PUBLISHED', published_at = NOW() - INTERVAL '7 days' - INTERVAL '1 second' WHERE id = 1`)
	exec(t, pool, `UPDATE platform.outbox_events SET status = 'PUBLISHED', published_at = NOW() - INTERVAL '7 days' + INTERVAL '1 second' WHERE id = 2`)
	exec(t, pool, `UPDATE platform.outbox_events SET status = 'FAILED', published_at = NOW() - INTERVAL '30 days' WHERE id = 3`)
	exec(t, pool, `UPDATE platform.outbox_events SET published_at = NOW() - INTERVAL '30 days' WHERE id = 4`)
	exec(t, pool, `UPDATE platform.outbox_events SET status = 'PUBLISHED' WHERE id = 5`) // published_at NULL
	exec(t, pool, `UPDATE platform.outbox_events SET status = 'PUBLISHED', published_at = NOW() - INTERVAL '90 days' WHERE id = 6`)
	n, err := DonDep(context.Background(), pool, pg.HanTxTheoEnv("test"), logIm())
	if err != nil || n != 2 {
		t.Fatalf("DonDep = (%d, %v), muốn (2, nil): id 1 và 6", n, err)
	}
	var con []int64
	rows, _ := pool.Query(context.Background(), `SELECT id FROM platform.outbox_events ORDER BY id`)
	for rows.Next() {
		var id int64
		_ = rows.Scan(&id)
		con = append(con, id)
	}
	if len(con) != 4 || con[0] != 2 || con[1] != 3 || con[2] != 4 || con[3] != 5 {
		t.Fatalf("còn %v, muốn [2 3 4 5]", con)
	}
}
