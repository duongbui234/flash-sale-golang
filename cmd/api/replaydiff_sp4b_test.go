// cmd/api/replaydiff_sp4b_test.go
//
// Parallel replay của SP4b (spec SP4b §8, quy trình SP3 §4.4): app Nest offline
// (p-offline.mjs trên dist thật) và router Go trên cùng seed. Bật bằng
// RUN_REPLAYDIFF=1; bảng in ra là bảng của runbook cắt route.
package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/realtime"
	"github.com/ddevtk/flash-sale-golang/internal/platform/uuidv7"
	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/shadow/replaydiff"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

var bangGio = []replaydiff.Bang{
	{Ten: "trading.carts", SapTheo: []string{"id"}},
	{Ten: "trading.cart_items", SapTheo: []string{"id"}},
	{Ten: "platform.audit_logs", SapTheo: []string{"created_at", "id"}},
}

var bangTrading = []replaydiff.Bang{
	{Ten: "trading.orders", SapTheo: []string{"id"}},
	{Ten: "trading.order_items", SapTheo: []string{"id"}},
	{Ten: "trading.order_status_histories", SapTheo: []string{"id"}},
	{Ten: "trading.payments", SapTheo: []string{"id"}},
	{Ten: "trading.payment_transactions", SapTheo: []string{"id"}},
	{Ten: "trading.refund_requests", SapTheo: []string{"id"}},
}

// bangTien là mọi bảng mà lát 3 đụng tới (mục tien của p-offline.mjs).
var bangTien = append([]replaydiff.Bang{
	{Ten: "trading.carts", SapTheo: []string{"id"}},
	{Ten: "trading.cart_items", SapTheo: []string{"id"}},
	{Ten: "trading.saga_states", SapTheo: []string{"aggregate_id"}, Bo: []string{"id"}},
	{Ten: "catalog.inventories", SapTheo: []string{"id"}},
	{Ten: "catalog.inventory_ledger", SapTheo: []string{"id"}},
	{Ten: "marketing.coupons", SapTheo: []string{"id"}},
	{Ten: "marketing.voucher_wallets", SapTheo: []string{"id"}},
	{Ten: "marketing.payment_discounts", SapTheo: []string{"id"}},
	{Ten: "platform.outbox_events", SapTheo: []string{"id"}},
	{Ten: "platform.idempotency_keys", SapTheo: []string{"user_id", "endpoint", "key"}},
	{Ten: "platform.audit_logs", SapTheo: []string{"action", "entity_id"}, Bo: []string{"id"}},
}, bangTrading...)

// TestReplaydiff_4b1: 7 route giỏ hàng — CartService và CartValidationService
// thật của Nest so với module trading/cart trên seed cart-ks4b1.sql (+
// cart-ks4b1.redis.json).
func TestReplaydiff_4b1(t *testing.T) {
	replaydiff4b(t, "cart", "cart-ks4b1.sql", bangGio, replaydiff.KichBan4b1)
}

// TestReplaydiff_4b2: 13 route chỉ đọc của đơn, thanh toán, hoàn tiền — service
// thật của ba module Nest so với trading/{order,payment,refund} trên seed
// trading-ks4b2.sql (+ trading-ks4b2.redis.json). bangTrading chứng minh không
// bên nào ghi; cache thống kê nằm trong phần so Redis. Node chạy cùng TZ với
// process test ⇒ Loc nil (time.Local).
func TestReplaydiff_4b2(t *testing.T) {
	replaydiff4b(t, "trading", "trading-ks4b2.sql", bangTrading, replaydiff.KichBan4b2)
}

// TestReplaydiff_4b3: route lõi tiền (hai route checkout, POST /payments, ba IPN)
// trên seed trading-ks4b3.sql (+ trading-ks4b3.redis.json), MoMo là cổng giả
// chung cho hai bên.
func TestReplaydiff_4b3(t *testing.T) {
	momo := replaydiff.MoCongGia()
	t.Cleanup(momo.Close)
	t.Setenv("PROBE_MOMO_ENDPOINT", momo.URL+"/v2/gateway/api/create")
	t.Setenv("RESILIENCE_MOMO_CHARGE_TIMEOUT_MS", fmt.Sprint(replaydiff.HanBreakerCongGia))
	t.Setenv("RESILIENCE_MOMO_CHARGE_ERROR_THR_PCT", "50")
	replaydiff4b(t, "tien", "trading-ks4b3.sql", bangTien, replaydiff.KichBan4b3)
}

// bangDon thêm các bảng mà thao tác đơn ghi hay không được đụng tới.
var bangDon = append([]replaydiff.Bang{
	{Ten: "catalog.inventories", SapTheo: []string{"id"}},
	{Ten: "catalog.inventory_ledger", SapTheo: []string{"id"}},
	{Ten: "platform.outbox_events", SapTheo: []string{"id"}},
	{Ten: "platform.idempotency_keys", SapTheo: []string{"user_id", "endpoint", "key"}},
	{Ten: "platform.audit_logs", SapTheo: []string{"action", "entity_id"}, Bo: []string{"id"}},
}, bangTrading...)

// TestReplaydiff_4b4: bốn thao tác đơn trên seed trading-ks4b4.sql
// (+ trading-ks4b4.redis.json).
func TestReplaydiff_4b4(t *testing.T) {
	replaydiff4b(t, "don", "trading-ks4b4.sql", bangDon, replaydiff.KichBan4b4)
}

// TestReplaydiff_4b5: sáu route hoàn tiền trên seed trading-ks4b5.sql
// (+ trading-ks4b5.redis.json); API hoàn của VNPay và MoMo là cổng giả chung.
func TestReplaydiff_4b5(t *testing.T) {
	hoan := replaydiff.MoCongHoanGia()
	t.Cleanup(hoan.Close)
	t.Setenv("PROBE_HOAN_ENDPOINT", hoan.URL)
	for _, c := range []string{"MOMO", "VNPAY"} {
		t.Setenv("RESILIENCE_"+c+"_CHARGE_TIMEOUT_MS", fmt.Sprint(replaydiff.HanBreakerCongGia))
		t.Setenv("RESILIENCE_"+c+"_CHARGE_ERROR_THR_PCT", "50")
	}
	replaydiff4b(t, "hoan", "trading-ks4b5.sql", bangTien, replaydiff.KichBan4b5)
}

// datCongThu đặt cấu hình thử của ba cổng (ENV của mục tien ở p-offline.mjs).
func datCongThu(c *config.Config) {
	con := func(s string) *string { return &s }
	c.PaymentTimeoutMinutes = 15
	c.VNPayTmnCode, c.VNPayHashSecret, c.VNPayBaseURL = con("THU4B3"), con("bi-mat-thu-vnpay-4b3"), "https://vnpay.thu/pay"
	c.VNPayLocale, c.VNPayIPNURL = "vn", "https://api.thu/ipn?a=1"
	c.MoMoPartnerCode, c.MoMoAccessKey, c.MoMoSecretKey = con("MOMOTHU"), con("khoa-truy-cap-thu"), con("bi-mat-thu-momo-4b3")
	c.MoMoEndpoint, c.MoMoIPNURL, c.MoMoRedirectURL = con(os.Getenv("PROBE_MOMO_ENDPOINT")), con("https://api.thu/momo?a=1&b=2"), con("https://fe.thu/trả về")
	hoan := os.Getenv("PROBE_HOAN_ENDPOINT")
	c.VNPayAPIURL, c.VNPayAPITimeoutMS, c.MoMoRefundEndpoint = hoan+"/vnpay/hoan", 30000, con(hoan+"/momo/hoan")
	c.ResilienceMoMoChargeTimeoutMS, c.ResilienceVNPayChargeTimeoutMS = replaydiff.HanBreakerCongGia, replaydiff.HanBreakerCongGia
	c.MockHashSecret, c.MockPaymentDelayMS = "bi-mat-thu-mock-4b3", 0
	c.ThrottlerCheckoutRate, c.ThrottlerCheckoutCap = 0.166, 10
}

// themReplay là phần riêng của một lượt replay cần hạ tầng ngoài Postgres và Redis.
type themReplay struct {
	deps   func(*routerDeps)                                    // sửa deps trước khi dựng router
	datLai func()                                               // trạng thái cấp process, mỗi lần dựng lại router
	boc    func(replaydiff.Ben, *goredis.Client) replaydiff.Ben // bọc cả hai bên
}

func replaydiff4b(t *testing.T, module, seed string, bangDump []replaydiff.Bang, kichBan func(string) ([]replaydiff.BienThe, error), them ...themReplay) {
	t.Helper()
	if os.Getenv("RUN_REPLAYDIFF") != "1" {
		t.Skip("cần RUN_REPLAYDIFF=1, Node dist, PG, Redis DB15")
	}
	ctx := context.Background()
	rdb := testredis.DB15(t)
	dbN, poolN := moDatabaseReplay(t)
	dbG, poolG := moDatabaseReplay(t)
	testdb.NapSeed(t, dbN, seed)
	testdb.NapSeed(t, dbG, seed)
	var n replaydiff.Ben = replaydiff.MoAppNest(t, "../..", module, dbN.URL)
	var ms atomic.Int64
	d := testDeps()
	cfg := *d.Cfg
	cfg.Env, cfg.JWTSecret, cfg.JWTRefreshSecret = "development", secretCIAccess, secretCIRefresh
	datCongThu(&cfg)
	d.Cfg, d.Pool, d.Redis, d.Quyen = &cfg, poolG, rdb, nil
	// Đường mua flash sale: client không gửi lại, sự kiện ghi vào kich:pub để so với Nest.
	ngam := *rdb.Options()
	ngam.MaxRetries = -1
	d.RedisNgam = goredis.NewClient(&ngam)
	t.Cleanup(func() { _ = d.RedisNgam.Close() })
	d.PhatSuKien = ghiPhat{rdb}
	d.Now = func() time.Time { return time.UnixMilli(ms.Load()).UTC() }
	d.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	// Router dựng lại ở mỗi Xoa: breaker momo-charge và mọi bộ đếm về như mới, như
	// xoa() của p-offline.mjs. Riêng trạng thái uuidv7 (msecs, seq) giữ cả lượt như
	// gói uuid của Node.
	var (
		h      atomic.Pointer[http.Handler]
		viec   []func(context.Context) error
		demRng atomic.Uint64
	)
	d.SinhV7 = uuidv7.Moi(d.Now, func(b *[16]byte) {
		*b = [16]byte{}
		binary.BigEndian.PutUint32(b[12:], uint32(demRng.Add(1)))
	})
	for _, x := range them {
		x.deps(&d)
	}
	dung := func() {
		for _, x := range them {
			x.datLai()
		}
		dd, dem, demNhom, demSo := voiObsMoi(d), 0, 0, 0
		demRng.Store(0)
		viec = nil
		dd.ChoPha2 = func(ten string, f func(context.Context) error) {
			if ten == "drain-audit" || ten == "drain-mock-payment" {
				viec = append(viec, f)
			}
		}
		dd.SinhUUID = func() string { dem++; return fmt.Sprintf("0b%06x-0000-4000-8000-000000000000", dem) }
		dd.NhomDon = func() uuid.UUID {
			demNhom++
			return uuid.MustParse(fmt.Sprintf("0c%06x-0000-4000-8000-000000000000", demNhom))
		}
		dd.Ngau3 = func() [3]byte { demSo++; return [3]byte{byte(demSo >> 16), byte(demSo >> 8), byte(demSo)} }
		x := buildRouter(dd)
		h.Store(&x)
	}
	dung()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { (*h.Load()).ServeHTTP(w, r) }))
	t.Cleanup(srv.Close)
	var g replaydiff.Ben = benDatLai{datLai: dung, Ben: &replaydiff.BenGo{URL: srv.URL, Pool: poolG, Redis: rdb, Seed: seed, DatNow: ms.Store,
		Cho: func(ctx context.Context) error {
			for _, f := range viec {
				if err := f(ctx); err != nil {
					return err
				}
			}
			return nil
		}}}
	for _, x := range them {
		n, g = x.boc(n, rdb), x.boc(g, rdb)
	}
	ds, err := kichBan(filepath.Join(golden.OfflineDir(), module+".muc.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	// REPLAYDIFF_ROUTE=<đoạn của route>: chỉ chạy các route đó, để chia một lượt
	// dài ra nhiều process (mỗi process một Redis riêng). "$" ở cuối là hết route.
	if loc := os.Getenv("REPLAYDIFF_ROUTE"); loc != "" {
		ds = slices.DeleteFunc(ds, func(b replaydiff.BienThe) bool { return !strings.Contains(b.Route+"$", loc) })
		if len(ds) == 0 {
			t.Fatalf("REPLAYDIFF_ROUTE=%q không khớp route nào", loc)
		}
	}
	// REPLAYDIFF_PHAN=<i>/<n>: phần i (từ 0) khi chia tiếp các biến thể đó làm n;
	// mỗi phần vẫn tự đạt ngưỡng số cặp.
	if s := os.Getenv("REPLAYDIFF_PHAN"); s != "" {
		var i, n int
		if _, err := fmt.Sscanf(s, "%d/%d", &i, &n); err != nil || n < 1 || i < 0 || i >= n {
			t.Fatalf("REPLAYDIFF_PHAN=%q", s)
		}
		var con []replaydiff.BienThe
		for j := i; j < len(ds); j += n {
			con = append(con, ds[j])
		}
		ds = con
	}
	toiThieu := 100
	if s := os.Getenv("REPLAYDIFF_TOI_THIEU_ROUTE"); s != "" { // chạy thử nhanh khi dò lệch
		fmt.Sscan(s, &toiThieu)
	}
	moiBienThe := 5
	if s := os.Getenv("REPLAYDIFF_TOI_THIEU_BIEN_THE"); s != "" {
		fmt.Sscan(s, &moiBienThe)
	}
	st := replaydiff.NoiTrangThai{PoolN: poolN, PoolG: poolG, Redis: rdb, Bang: bangDump}
	b, err := replaydiff.Chay(ctx, n, g, st, ds, toiThieu, moiBienThe)
	if err != nil {
		t.Fatal(err)
	}
	var bang strings.Builder
	b.In(&bang)
	t.Logf("\n%s", bang.String())
	if err := b.Dat(100, 5); err != nil {
		t.Fatal(err)
	}
}

// ghiPhat thay BoPhat trong replay: mỗi sự kiện là một phần tử
// JSON.stringify([phòng, tên, thân]) của danh sách kich:pub, như gateway giả của p-offline.
type ghiPhat struct{ rdb *goredis.Client }

func (g ghiPhat) Phat(ctx context.Context, _ string, ds ...realtime.SuKien) {
	for _, s := range ds {
		b := jsjson.AppendChuoi([]byte{'['}, s.Phong)
		b = jsjson.AppendChuoi(append(b, ','), s.Ten)
		b = append(b, ',', '{')
		for i, c := range s.DuLieu {
			if i > 0 {
				b = append(b, ',')
			}
			b = append(jsjson.AppendChuoi(b, c.Khoa), ':')
			if chu, ok := c.GiaTri.(string); ok {
				b = jsjson.AppendChuoi(b, chu)
				continue
			}
			v, err := json.Marshal(c.GiaTri)
			if err != nil {
				panic(err)
			}
			b = append(b, v...)
		}
		g.rdb.RPush(ctx, "kich:pub", append(b, '}', ']'))
	}
}
