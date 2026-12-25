package order

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

func chuyenThu(rdb *goredis.Client) *Chuyen {
	return NewChuyen(ChuyenDeps{Redis: rdb, Now: dongHoThu, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
}

func yeuCauThu(don uuid.UUID, sang string) YeuCauChuyen {
	return YeuCauChuyen{DonID: don, Sang: sang, NguoiDoi: "PAYMENT_WEBHOOK", LyDo: "ly do thử", Metadata: json.RawMessage(`{"paymentId":"p1"}`)}
}

// trongTx chạy f trong một tx; f lỗi thì rollback.
func (k *kho) trongTx(f func(context.Context, pgx.Tx) error) error {
	return pgx.BeginFunc(context.Background(), k.pool, func(tx pgx.Tx) error { return f(context.Background(), tx) })
}

func (k *kho) mot(ra any, sql string, args ...any) {
	k.t.Helper()
	if err := k.pool.QueryRow(context.Background(), sql, args...).Scan(ra); err != nil {
		k.t.Fatalf("%s: %v", sql, err)
	}
}

func TestChuyen_PendingSangPaid(t *testing.T) {
	rdb := testredis.DB15(t)
	k, ctx := moKho(t, rdb), context.Background()
	mua, chu := k.nguoi(), k.nguoi()
	truoc := dongHoThu().Add(-time.Hour)
	don := k.don(k.shop(chu), &mua, func(o *donTuy) { o.tao, o.sua = truoc, truoc })
	sku := uuid.New()
	k.hang(don, sku)
	khoa := appredis.Keys.StatsSeller(chu.String())
	if err := rdb.Set(ctx, khoa, "{}", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}

	if err := k.trongTx(func(ctx context.Context, tx pgx.Tx) error {
		return chuyenThu(rdb).TrongTx(ctx, tx, yeuCauThu(don, "PAID"))
	}); err != nil {
		t.Fatal(err)
	}

	var st string
	var ver int
	var sua time.Time
	if err := k.pool.QueryRow(ctx, `SELECT status::text, version, updated_at FROM trading.orders WHERE id = $1`, don).Scan(&st, &ver, &sua); err != nil {
		t.Fatal(err)
	}
	if st != "PAID" || ver != 1 || !sua.Equal(dongHoThu()) {
		t.Errorf("đơn: %s v%d %v", st, ver, sua)
	}
	var tu, sang, lyDo, nguoi, meta string
	var tao time.Time
	if err := k.pool.QueryRow(ctx, `SELECT from_status::text, to_status::text, reason, changed_by, metadata::text, created_at
		FROM trading.order_status_histories WHERE order_id = $1`, don).Scan(&tu, &sang, &lyDo, &nguoi, &meta, &tao); err != nil {
		t.Fatal(err)
	}
	if tu != "PENDING" || sang != "PAID" || lyDo != "ly do thử" || nguoi != "PAYMENT_WEBHOOK" || meta != `{"paymentId": "p1"}` || !tao.Equal(dongHoThu()) {
		t.Errorf("lịch sử: %s %s %q %s %s %v", tu, sang, lyDo, nguoi, meta, tao)
	}
	var loai, ma, su string
	var than []byte
	if err := k.pool.QueryRow(ctx, `SELECT aggregate_type, aggregate_id, event_type, payload FROM platform.outbox_events`).Scan(&loai, &ma, &su, &than); err != nil {
		t.Fatal(err)
	}
	var co, muon any
	_ = json.Unmarshal(than, &co)
	_ = json.Unmarshal([]byte(`{"orderId":"`+don.String()+`","orderNumber":"ORD-1","fromStatus":"PENDING","toStatus":"PAID","actorId":"PAYMENT_WEBHOOK",
		"reason":"ly do thử","items":[{"skuId":"`+sku.String()+`","qty":1}],"metadata":{"paymentId":"p1"}}`), &muon)
	if loai != "Order" || ma != don.String() || su != "order.paid" || !reflect.DeepEqual(co, muon) {
		t.Errorf("outbox: %s %s %s %s", loai, ma, su, than)
	}
	if n := rdb.Exists(ctx, khoa).Val(); n != 0 {
		t.Error("cache thống kê của chủ shop chưa bị xoá")
	}
}

func TestChuyen_Loi(t *testing.T) {
	k := moKho(t, nil)
	mua, shop := k.nguoi(), k.shop(k.nguoi())
	giao, huy := k.don(shop, &mua, func(o *donTuy) { o.trangThai = "SHIPPED" }), k.don(shop, &mua, func(o *donTuy) { o.trangThai = "CANCELLED" })
	vang := uuid.New()
	chay := func(id uuid.UUID, sang string) error {
		return k.trongTx(func(ctx context.Context, tx pgx.Tx) error {
			return chuyenThu(nil).TrongTx(ctx, tx, yeuCauThu(id, sang))
		})
	}
	muonMa(t, chay(vang, "PAID"), 404, "ORDER_NOT_FOUND", "Order "+vang.String()+" không tồn tại")
	muonMa(t, chay(huy, "PAID"), 400, "INVALID_ORDER_TRANSITION", "Order CANCELLED là terminal state — không thể transition sang PAID")
	// DELIVERED và COMPLETED còn tác dụng phụ chưa port (lát 4): không ghi nửa vời.
	if err := chay(giao, "DELIVERED"); !errors.Is(err, errChuaPort) {
		t.Errorf("DELIVERED: %v", err)
	}
	var n int
	k.mot(&n, `SELECT count(*) FROM trading.order_status_histories`)
	if n != 0 {
		t.Errorf("lỗi mà vẫn ghi %d dòng lịch sử", n)
	}
}

// §5.5: huỷ đơn đã trả tiền tự tạo yêu cầu hoàn PENDING cho người mua.
func TestChuyen_HuyDonDaTra(t *testing.T) {
	k, ctx := moKho(t, nil), context.Background()
	mua, shop, nhom := k.nguoi(), k.shop(k.nguoi()), uuid.New()
	pay := func(nguoi uuid.UUID, tao time.Time) uuid.UUID {
		id := uuid.New()
		k.chay(`INSERT INTO trading.payments (id, group_id, user_id, amount, provider, status, expired_at, created_at, updated_at)
			VALUES ($1, $2, $3, 1000, 'MOCK', 'FAILED', $4, $4, $4)`, id, nhom, nguoi, tao)
		return id
	}
	pay(mua, dongHoThu().Add(-time.Hour))
	moi := pay(mua, dongHoThu())
	pay(k.nguoi(), dongHoThu().Add(time.Hour)) // của người khác: không lấy
	huy := func(id uuid.UUID) {
		t.Helper()
		if err := k.trongTx(func(ctx context.Context, tx pgx.Tx) error {
			return chuyenThu(nil).TrongTx(ctx, tx, yeuCauThu(id, "CANCELLED"))
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range []string{"PAID", "PROCESSING"} {
		id := k.don(shop, &mua, func(o *donTuy) { o.trangThai, o.nhom = tt, &nhom })
		huy(id)
		var nguoi, p uuid.UUID
		var ma, chu, st string
		var tao time.Time
		if err := k.pool.QueryRow(ctx, `SELECT user_id, payment_id, reason_code::text, reason_text, status::text, created_at
			FROM trading.refund_requests WHERE order_id = $1`, id).Scan(&nguoi, &p, &ma, &chu, &st, &tao); err != nil {
			t.Fatalf("%s: %v", tt, err)
		}
		if nguoi != mua || p != moi || ma != "OTHER" || chu != "ly do thử" || st != "PENDING" || !tao.Equal(dongHoThu()) {
			t.Errorf("%s: %v %v %s %q %s %v", tt, nguoi, p, ma, chu, st, tao)
		}
	}
	// Đã có yêu cầu PENDING, đơn PENDING và đơn không người mua: không tạo thêm.
	coSan := k.don(shop, &mua, func(o *donTuy) { o.trangThai = "PAID" })
	k.chay(`INSERT INTO trading.refund_requests (order_id, user_id, reason_code, reason_text) VALUES ($1, $2, 'OTHER', 'x')`, coSan, mua)
	huy(coSan)
	huy(k.don(shop, &mua, nil))
	huy(k.don(shop, nil, func(o *donTuy) { o.trangThai = "PAID" }))
	var n int
	k.mot(&n, `SELECT count(*) FROM trading.refund_requests`)
	if n != 3 {
		t.Errorf("có %d yêu cầu hoàn, muốn 3", n)
	}
}

// Hai bên cùng đọc đơn PENDING rồi cùng đổi: đúng một bên thắng, lịch sử một dòng.
func TestChuyen_HaiLuotSongSong(t *testing.T) {
	k := moKho(t, nil)
	mua, shop := k.nguoi(), k.shop(k.nguoi())
	for range 20 {
		don := k.don(shop, &mua, nil)
		loi := make([]error, 2)
		var wg sync.WaitGroup
		for i, sang := range []string{"PAID", "CANCELLED"} {
			wg.Go(func() {
				loi[i] = k.trongTx(func(ctx context.Context, tx pgx.Tx) error {
					return chuyenThu(nil).TrongTx(ctx, tx, yeuCauThu(don, sang))
				})
			})
		}
		wg.Wait()
		thang := 0
		for _, err := range loi {
			if err == nil {
				thang++
				continue
			}
			if than := httpx.ThanLoiTu(err); than.Code != "ORDER_VERSION_MISMATCH" && than.Code != "INVALID_ORDER_TRANSITION" {
				t.Errorf("bên thua: %d %s (%v)", than.Status, than.Code, err)
			}
		}
		var n int
		k.mot(&n, `SELECT count(*) FROM trading.order_status_histories WHERE order_id = $1`, don)
		// PAID rồi CANCELLED nối tiếp nhau là hợp lệ (PAID → CANCELLED); hai dòng khi đó.
		if thang == 0 || n != thang {
			t.Errorf("%d bên thắng, %d dòng lịch sử", thang, n)
		}
	}
}

func TestChuyen_ThuaVersion(t *testing.T) {
	k, ctx := moKho(t, nil), context.Background()
	mua := k.nguoi()
	don := k.don(k.shop(k.nguoi()), &mua, nil)
	tx1, err := k.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx1.Rollback(ctx) }()
	if err := chuyenThu(nil).TrongTx(ctx, tx1, yeuCauThu(don, "PAID")); err != nil {
		t.Fatal(err)
	}
	xong := make(chan error, 1)
	go func() {
		xong <- k.trongTx(func(ctx context.Context, tx pgx.Tx) error {
			return chuyenThu(nil).TrongTx(ctx, tx, yeuCauThu(don, "CANCELLED"))
		})
	}()
	for { // chờ bên kia đọc PENDING xong và bị khoá dòng ở UPDATE
		var n int
		k.mot(&n, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`)
		if n == 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := tx1.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	muonMa(t, <-xong, 409, "ORDER_VERSION_MISMATCH", "Order đã bị thay đổi đồng thời — vui lòng retry")
}

func TestChuyen_RedisChet_VanXong(t *testing.T) {
	k := moKho(t, nil)
	mua := k.nguoi()
	don := k.don(k.shop(k.nguoi()), &mua, nil)
	chet := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:9", MaxRetries: -1})
	defer chet.Close()
	var log strings.Builder
	c := NewChuyen(ChuyenDeps{Redis: chet, Now: dongHoThu, Logger: slog.New(slog.NewTextHandler(&log, nil))})
	if err := k.trongTx(func(ctx context.Context, tx pgx.Tx) error { return c.TrongTx(ctx, tx, yeuCauThu(don, "PAID")) }); err != nil {
		t.Fatalf("Redis chết mà đơn không đổi được: %v", err)
	}
	if !strings.Contains(log.String(), "level=WARN") {
		t.Errorf("không cảnh báo: %s", log.String())
	}
}

func TestChuyen_BenGoiRollback(t *testing.T) {
	k := moKho(t, nil)
	mua := k.nguoi()
	don := k.don(k.shop(k.nguoi()), &mua, func(o *donTuy) { o.trangThai = "PAID" })
	huy := errors.New("bên gọi hỏng")
	if err := k.trongTx(func(ctx context.Context, tx pgx.Tx) error {
		if err := chuyenThu(nil).TrongTx(ctx, tx, yeuCauThu(don, "CANCELLED")); err != nil {
			return err
		}
		return huy
	}); !errors.Is(err, huy) {
		t.Fatal(err)
	}
	for _, bang := range []string{"trading.order_status_histories", "trading.refund_requests", "platform.outbox_events"} {
		var n int
		k.mot(&n, `SELECT count(*) FROM `+bang)
		if n != 0 {
			t.Errorf("%s còn %d dòng sau rollback", bang, n)
		}
	}
	var st string
	k.mot(&st, `SELECT status::text FROM trading.orders`)
	if st != "PAID" {
		t.Errorf("đơn = %s", st)
	}
}
