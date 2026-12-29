// cmd/api/mua_xuyen_test.go
//
// SP5 lát 4: đường mua qua router thật (guard, idempotency, KhongHuyCtx) trên
// seed flash-mua.sql. Cần PG và Redis DB15; phần so với Nest bật bằng
// RUN_REPLAYDIFF=1.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/flashsale"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/internal/trading/order"
	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/shadow/replaydiff"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

const (
	msMua  = 1794625445678
	cdMua  = "01900000-0000-7000-8000-0000000cb001" // đang bán, u41 có vé, SKU f0001 còn 10
	skuMua = "01900000-0000-7000-8000-0000000f0001"
)

// muaQuaRouter là router Go trên seed flash-mua; ngam nhận thêm hook của ca test.
type muaQuaRouter struct {
	t    *testing.T
	db   *testdb.DB
	g    *replaydiff.BenGo
	pool *pgxpool.Pool
	rdb  *goredis.Client
	ngam *goredis.Client
}

func moMuaQuaRouter(t *testing.T) *muaQuaRouter {
	t.Helper()
	if testing.Short() {
		t.Skip("cần Postgres và Redis")
	}
	rdb := testredis.DB15(t)
	db, pool := moDatabaseReplay(t)
	d := testDeps()
	cfg := *d.Cfg
	cfg.Env, cfg.JWTSecret, cfg.JWTRefreshSecret = "development", secretCIAccess, secretCIRefresh
	datCongThu(&cfg)
	o := *rdb.Options()
	o.MaxRetries = -1
	ngam := goredis.NewClient(&o)
	t.Cleanup(func() { _ = ngam.Close() })
	d.Cfg, d.Pool, d.Redis, d.RedisNgam, d.Quyen, d.PhatSuKien = &cfg, pool, rdb, ngam, nil, ghiPhat{rdb}
	d.Now = func() time.Time { return time.UnixMilli(msMua).UTC() }
	d.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(buildRouter(d))
	t.Cleanup(srv.Close)
	m := &muaQuaRouter{t: t, db: db, pool: pool, rdb: rdb, ngam: ngam,
		g: &replaydiff.BenGo{URL: srv.URL, Pool: pool, Redis: rdb, Seed: "flash-mua.sql", DatNow: func(int64) {}}}
	testdb.NapSeed(t, db, "flash-mua.sql")
	if err := replaydiff.DatPhienThem(context.Background(), rdb, "flash-mua.sql"); err != nil {
		t.Fatal(err)
	}
	if err := replaydiff.DatPhien(context.Background(), rdb); err != nil {
		t.Fatal(err)
	}
	return m
}

func mucMua(khoa string) golden.MucOffline {
	role, ct := "USER", "application/json"
	than := `{"skuId":"` + skuMua + `","quantity":1}`
	return golden.MucOffline{Module: "flash-mua", Method: http.MethodPost, Path: "/api/v1/flash-sale/campaigns/" + cdMua + "/purchase",
		Auth: &role, Csrf: "co", MsDongHo: msMua, Body: &than, ContentType: &ct, IdemKey: &khoa}
}

func (m *muaQuaRouter) so(cau string) (n int) {
	m.t.Helper()
	if err := m.pool.QueryRow(context.Background(), cau).Scan(&n); err != nil {
		m.t.Fatal(err)
	}
	return n
}

const demDon = `SELECT count(*) FROM trading.orders`

func (m *muaQuaRouter) suat() string {
	return m.rdb.Get(context.Background(), appredis.Keys.FlashStock(cdMua, skuMua)).Val()
}

// sauScript chạy lam một lần, ngay sau khi script mua chạy xong.
type sauScript struct {
	mot sync.Once
	lam func()
}

func (*sauScript) DialHook(next goredis.DialHook) goredis.DialHook { return next }
func (h *sauScript) ProcessHook(next goredis.ProcessHook) goredis.ProcessHook {
	return func(ctx context.Context, c goredis.Cmder) error {
		err := next(ctx, c)
		if err == nil && (c.Name() == "evalsha" || c.Name() == "eval") {
			h.mot.Do(h.lam)
		}
		return err
	}
}
func (*sauScript) ProcessPipelineHook(next goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return next
}

// Client bỏ đi ngay sau khi suất bị trừ: đơn vẫn phải tạo xong.
func TestMua_ClientNgat_VanXong(t *testing.T) {
	m := moMuaQuaRouter(t)
	ctx, ngat := context.WithCancel(context.Background())
	defer ngat()
	m.ngam.AddHook(&sauScript{lam: func() {
		ngat()
		time.Sleep(300 * time.Millisecond) // đủ để server thấy kết nối đóng
	}})
	if ph, err := m.g.Gui(ctx, mucMua("ngat")); err == nil {
		t.Fatalf("client phải thấy lỗi huỷ, lại được %d %s", ph.Status, ph.Than)
	}
	han := time.Now().Add(5 * time.Second)
	for m.so(demDon) == 0 && time.Now().Before(han) {
		time.Sleep(20 * time.Millisecond)
	}
	if n, s := m.so(demDon), m.suat(); n != 1 || s != "9" {
		t.Fatalf("sau khi client ngắt: %d đơn, suất %s", n, s)
	}
	for m.so(`SELECT count(*) FROM platform.idempotency_keys WHERE status_code = 201`) == 0 && time.Now().Before(han) {
		time.Sleep(20 * time.Millisecond)
	}
	// Gửi lại cùng khoá nhận đúng đơn đó.
	ph, err := m.g.Gui(context.Background(), mucMua("ngat"))
	if err != nil || ph.Status != http.StatusCreated || m.so(demDon) != 1 {
		t.Fatalf("gửi lại: %d %s, %v", ph.Status, ph.Than, err)
	}
}

// Một khoá, 20 lượt song song: một đơn. Giới hạn lượt (5 mỗi 10 giây) thì lượt bị
// 429 xoá bộ đếm rồi gửi lại.
func TestMua_BamDup(t *testing.T) {
	m := moMuaQuaRouter(t)
	ctx := context.Background()
	var (
		wg   sync.WaitGroup
		khoa sync.Mutex
		don  = map[string]int{}
		cho  int
	)
	for range 20 {
		wg.Go(func() {
			for range 200 {
				ph, err := m.g.Gui(ctx, mucMua("dup"))
				if err != nil {
					t.Error(err)
					return
				}
				if ph.Status == http.StatusTooManyRequests {
					if ds := m.rdb.Keys(ctx, appredis.Keys.RateLimit("*", "*")).Val(); len(ds) > 0 {
						m.rdb.Del(ctx, ds...)
					}
					continue
				}
				khoa.Lock()
				defer khoa.Unlock()
				switch ph.Status {
				case http.StatusCreated:
					var kq struct{ Data struct{ ID string } }
					if err := json.Unmarshal(ph.Than, &kq); err != nil || kq.Data.ID == "" {
						t.Errorf("%s", ph.Than)
					}
					don[kq.Data.ID]++
				case http.StatusConflict: // lượt đầu đang chạy
					cho++
				default:
					t.Errorf("%d %s", ph.Status, ph.Than)
				}
				return
			}
			t.Error("429 mãi")
		})
	}
	wg.Wait()
	tong := 0
	for _, n := range don {
		tong += n
	}
	t.Logf("%d lượt 201, %d lượt 409", tong, cho)
	if len(don) != 1 || tong+cho != 20 || m.so(demDon) != 1 || m.suat() != "9" {
		t.Errorf("đơn trả về %v, %d đơn trong DB, suất %s", don, m.so(demDon), m.suat())
	}
}

// Khoá idempotency không gắn với chiến dịch (NB-184): cùng khoá, cùng thân mà gọi sang
// chiến dịch khác thì nhận lại đơn cũ, không mua gì thêm.
func TestMua_CungKhoaChienDichKhac(t *testing.T) {
	m := moMuaQuaRouter(t)
	gui := func(cd string) string {
		t.Helper()
		muc := mucMua("chung")
		muc.Path = "/api/v1/flash-sale/campaigns/" + cd + "/purchase"
		ph, err := m.g.Gui(context.Background(), muc)
		if err != nil {
			t.Fatal(err)
		}
		var kq struct{ Data struct{ ID string } }
		if err := json.Unmarshal(ph.Than, &kq); err != nil || ph.Status != http.StatusCreated || kq.Data.ID == "" {
			t.Fatalf("%s: %d %s", cd, ph.Status, ph.Than)
		}
		return kq.Data.ID
	}
	don := gui(cdMua)
	if lai := gui("01900000-0000-7000-8000-0000000cb005"); lai != don || m.so(demDon) != 1 || m.suat() != "9" {
		t.Errorf("đơn %s rồi %s, %d đơn, suất %s", don, lai, m.so(demDon), m.suat())
	}
}

// Đơn đã tạo mà lưu kết quả idempotency hỏng: nhả khoá, và gửi lại không ra đơn thứ
// hai vì vé đã bị xoá.
func TestMua_XongHongThiNha(t *testing.T) {
	m := moMuaQuaRouter(t)
	ctx := context.Background()
	if _, err := m.pool.Exec(ctx, `CREATE FUNCTION platform.chan_xong() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE 'chặn'; END $$;
		CREATE TRIGGER chan_xong BEFORE UPDATE ON platform.idempotency_keys FOR EACH ROW EXECUTE FUNCTION platform.chan_xong()`); err != nil {
		t.Fatal(err)
	}
	ph, err := m.g.Gui(ctx, mucMua("xong"))
	if err != nil || ph.Status != http.StatusInternalServerError {
		t.Fatalf("%d %s, %v", ph.Status, ph.Than, err)
	}
	if n, k := m.so(demDon), m.so(`SELECT count(*) FROM platform.idempotency_keys`); n != 1 || k != 0 {
		t.Fatalf("%d đơn, %d khoá còn giữ", n, k)
	}
	ph, err = m.g.Gui(ctx, mucMua("xong"))
	if err != nil || ph.Status != http.StatusBadRequest || m.so(demDon) != 1 {
		t.Fatalf("gửi lại: %d %s, %v", ph.Status, ph.Than, err)
	}
}

const (
	nguoi45 = "5b2c0000-0000-7000-8000-000000049945" // có vé, chưa mua
	khoFS   = `SELECT concat_ws(' ', i.sold_count, v.flash_sale_reserved, v.flash_sale_sold) FROM marketing.flash_sale_items i
		JOIN catalog.inventories v ON v.sku_id = i.sku_id WHERE i.campaign_id = $1::text::uuid AND i.sku_id = $2::text::uuid`
)

func (m *muaQuaRouter) kho() string { return docXuyen(m.t, m.pool, khoFS, cdMua, skuMua) }

// Đơn flash sale không trả tiền: cron order-expiry huỷ, consumer stock-reservation
// trả suất, người khác mua được; tổng đơn còn sống không vượt số suất.
func TestMua_HetHanRoiNguoiKhacMua(t *testing.T) {
	m := moMuaQuaRouter(t)
	ctx := context.Background()
	m.rdb.Set(ctx, appredis.Keys.FlashStock(cdMua, skuMua), "1", time.Hour)
	khac := mucMua("nguoi-45")
	sub, sid := nguoi45, "off-u45"
	khac.Sub, khac.Sid = &sub, &sid

	don := truong(t, guiGio(t, m.g, "u41 mua", mucMua("nguoi-41"), 201), "id")
	guiGio(t, m.g, "u45 mua khi hết suất", khac, 409)
	if s, k := m.suat(), m.kho(); s != "0" || k != "1 9 1" {
		t.Fatalf("sau khi mua: suất %s, kho %s", s, k)
	}

	log := slog.New(slog.DiscardHandler)
	sau16Phut := func() time.Time { return time.UnixMilli(msMua).UTC().Add(16 * time.Minute) }
	hh := order.NewHetHan(order.DepsHetHan{DB: m.pool, Now: sau16Phut, Logger: log,
		Chuyen: order.NewChuyen(order.ChuyenDeps{Redis: m.rdb, Now: sau16Phut, Logger: log})})
	if n, err := hh.MotNhip(ctx); n != 1 || err != nil {
		t.Fatalf("order-expiry: %d đơn, %v", n, err)
	}
	tin := docXuyen(t, m.pool, `SELECT payload::text FROM platform.outbox_events WHERE event_type = 'order.cancelled' AND aggregate_id = $1`, don)

	c := flashsale.ConsumerTraKho(flashsale.DepsNgam{DB: m.pool, Redis: m.ngam, Env: "development", Now: sau16Phut, Logger: log})
	tx, err := m.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	sau, err := c.HandlerSau(ctx, tx, []byte(tin))
	if err != nil || sau == nil {
		t.Fatalf("stock-reservation: %v, tin %s", err, tin)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	sau(ctx)
	if s, k := m.suat(), m.kho(); s != "1" || k != "0 10 0" {
		t.Fatalf("sau khi trả suất: suất %s, kho %s", s, k)
	}

	guiGio(t, m.g, "u45 mua lại", khac, 201)
	if n, s, k := m.so(demDon+` WHERE status <> 'CANCELLED'`), m.suat(), m.kho(); n != 1 || s != "0" || k != "1 9 1" {
		t.Errorf("%d đơn còn sống, suất %s, kho %s", n, s, k)
	}
}

// Đơn flash sale đi trọn vòng: trả tiền bằng cổng MOCK (IPN tự gửi), xác nhận, giao,
// nhận, và đọc được đơn có địa chỉ rỗng.
func TestMua_TraTienDuoc(t *testing.T) {
	m := moMuaQuaRouter(t)
	mua := guiGio(t, m.g, "mua", mucMua("tra-tien"), 201)
	don, nhom := truong(t, mua, "id"), truong(t, mua, "groupId")
	// Tạo payment đòi vừa đăng nhập (recent-auth) nên người mua cần phiên mới.
	if err := testauth.SeedSession(context.Background(), m.rdb, "xuyen-"+muaXuyen, muaXuyen, "USER", time.UnixMilli(msMua), time.Hour); err != nil {
		t.Fatal(err)
	}

	goi := func(role, method, path, khoa, than string) golden.MucOffline {
		x := golden.MucOffline{Module: "tien", Method: method, Path: "/api/v1" + path, Auth: &role, Csrf: "co", MsDongHo: msMua}
		if khoa != "" {
			x.IdemKey = &khoa
		}
		if than != "" {
			ct := "application/json"
			x.ContentType, x.Body = &ct, &than
		}
		return x
	}
	guiGio(t, m.g, "tạo payment", yeuCauTien(muaXuyen, "POST", "/payments", "tra-tien-pay",
		map[string]string{"groupId": nhom, "provider": "MOCK", "returnUrl": "http://localhost:3000/tra"}), 201)

	const trangThai = `SELECT status::text FROM trading.orders WHERE id = $1::text::uuid`
	han := time.Now().Add(5 * time.Second)
	for docXuyen(t, m.pool, trangThai, don) != "PAID" && time.Now().Before(han) {
		time.Sleep(20 * time.Millisecond)
	}
	if co := docXuyen(t, m.pool, trangThai, don); co != "PAID" {
		t.Fatalf("sau IPN mock: đơn %s", co)
	}

	guiGio(t, m.g, "xác nhận", goi("SELLER", "PATCH", "/orders/"+don+"/confirm", "tra-tien-xn", ""), 200)
	guiGio(t, m.g, "giao", goi("SELLER", "PATCH", "/orders/"+don+"/ship", "tra-tien-gh", `{"trackingNumber":"T","provider":"GHN"}`), 200)
	guiGio(t, m.g, "nhận", goi("USER", "POST", "/orders/"+don+"/confirm-delivered", "tra-tien-nhan", ""), 201)

	xem := guiGio(t, m.g, "xem đơn", goi("USER", "GET", "/orders/"+don, "", ""), 200)
	var kq struct {
		Data struct {
			Status          string
			ShippingAddress json.RawMessage
		}
	}
	if err := json.Unmarshal(xem.Than, &kq); err != nil || kq.Data.Status != "DELIVERED" || string(kq.Data.ShippingAddress) != "{}" {
		t.Errorf("xem đơn: %s", xem.Than)
	}
}

// motDotBan: 200 người vào hàng, được phát vé rồi mua cùng lúc 50 suất, mỗi người
// qua backend chon(i) trả về; database và Redis dùng chung với app Nest. Trả thời
// gian của 200 lượt mua.
func motDotBan(t *testing.T, chon func(i int, g, n replaydiff.Ben) replaydiff.Ben, phatLai bool) []time.Duration {
	const soNguoi, soSuat = 200, 50
	m := moMuaQuaRouter(t)
	ctx := context.Background()
	n := replaydiff.MoAppNest(t, "../..", "flash-mua", m.db.URL)
	if err := m.g.Xoa(ctx); err != nil { // nạp lại seed và phiên sau khi app Nest đã lên
		t.Fatal(err)
	}
	if err := n.DatDongHo(msMua); err != nil {
		t.Fatal(err)
	}

	if _, err := m.pool.Exec(ctx, `UPDATE platform.feature_flags SET rollout_percentage = 100`); err != nil {
		t.Fatal(err)
	}
	for _, cau := range []string{
		`UPDATE marketing.flash_sale_items SET allocated_stock = 50 WHERE campaign_id = $1::text::uuid AND sku_id = $2::text::uuid`,
		`UPDATE catalog.inventories SET flash_sale_reserved = 50 WHERE sku_id = $2::text::uuid AND $1 <> ''`,
	} {
		if _, err := m.pool.Exec(ctx, cau, cdMua, skuMua); err != nil {
			t.Fatal(err)
		}
	}
	cauHinh := appredis.Keys.FlashCampaign(cdMua)
	m.rdb.Set(ctx, cauHinh, strings.Replace(m.rdb.Get(ctx, cauHinh).Val(), `"queueBatchSize":3`, `"queueBatchSize":1000`, 1), time.Hour)
	m.rdb.Set(ctx, appredis.Keys.FlashStock(cdMua, skuMua), "50", time.Hour)
	// Phòng chờ của seed có sẵn người; đợt bán này chỉ có 200 người mới.
	m.rdb.Del(ctx, appredis.Keys.FlashQueue(cdMua))

	nguoi := make([]string, soNguoi)
	for i := range nguoi {
		nguoi[i] = fmt.Sprintf("5b2c0000-0000-7000-8000-bb%010d", i)
		if _, err := m.pool.Exec(ctx, `INSERT INTO iam.users (id, email, password, updated_at) VALUES ($1, $2, '!', now())`, nguoi[i], nguoi[i]+"@mua.test"); err != nil {
			t.Fatal(err)
		}
		if err := testauth.SeedSession(ctx, m.rdb, "xuyen-"+nguoi[i], nguoi[i], "USER", time.UnixMilli(msMua), time.Hour); err != nil {
			t.Fatal(err)
		}
	}
	muc := func(i int, duoi, khoa, than string) golden.MucOffline {
		x := yeuCauTien(nguoi[i], "POST", "/flash-sale/campaigns/"+cdMua+duoi, khoa, nil)
		x.Module, x.MsDongHo = "flash-mua", msMua
		if than != "" {
			ct := "application/json"
			x.ContentType, x.Body = &ct, &than
		}
		return x
	}
	mua := func(i int) golden.MucOffline {
		return muc(i, "/purchase", fmt.Sprint("dot-", i), `{"skuId":"`+skuMua+`","quantity":1}`)
	}
	dongThoi := func(lam func(i int)) {
		var wg sync.WaitGroup
		bat := make(chan struct{})
		for i := range soNguoi {
			wg.Go(func() {
				<-bat
				lam(i)
			})
		}
		close(bat)
		wg.Wait()
	}

	// Làm ấm perms:USER ở cả hai bên (NB-049).
	guiGio(t, m.g, "làm ấm Go", muc(0, "/queue/join", "", ""), 201)
	guiGio(t, n, "làm ấm Nest", muc(0, "/queue/join", "", ""), 201)
	dongThoi(func(i int) {
		if ph, err := chon(i, m.g, n).Gui(ctx, muc(i, "/queue/join", "", "")); err != nil || ph.Status != http.StatusCreated {
			t.Errorf("vào hàng %d: %d %s, %v", i, ph.Status, ph.Than, err)
		}
	})
	lich := flashsale.NewLich(flashsale.DepsNgam{DB: m.pool, Redis: m.rdb, Phat: ghiPhat{m.rdb}, Env: "development",
		Now: func() time.Time { return time.UnixMilli(msMua).UTC() }, Logger: slog.New(slog.DiscardHandler)})
	if so, err := lich.PhatVe(ctx, uuid.MustParse(cdMua), 1); so != soNguoi || err != nil {
		t.Fatalf("phát %d vé, %v", so, err)
	}

	var (
		khoa sync.Mutex
		tg   = make([]time.Duration, soNguoi)
		don  = map[int]string{} // người → id đơn
		het  int
	)
	idDon := func(than []byte) string {
		var kq struct{ Data struct{ ID string } }
		_ = json.Unmarshal(than, &kq)
		return kq.Data.ID
	}
	dongThoi(func(i int) {
		bd := time.Now()
		ph, err := chon(i, m.g, n).Gui(ctx, mua(i))
		tg[i] = time.Since(bd)
		khoa.Lock()
		defer khoa.Unlock()
		switch {
		case err == nil && ph.Status == http.StatusCreated && idDon(ph.Than) != "":
			don[i] = idDon(ph.Than)
		case err == nil && ph.Status == http.StatusConflict && strings.Contains(string(ph.Than), "FLASH_SALE_OUT_OF_STOCK"):
			het++
		default:
			t.Errorf("mua %d: %d %s, %v", i, ph.Status, ph.Than, err)
		}
	})
	if len(don) != soSuat || het != soNguoi-soSuat {
		t.Errorf("%d đơn, %d lượt hết suất", len(don), het)
	}
	kiem := func(luc string) {
		t.Helper()
		co := docXuyen(t, m.pool, `SELECT concat_ws(' ', count(*), count(DISTINCT user_id), count(DISTINCT order_number),
			(SELECT count(*) FROM platform.outbox_events)) FROM trading.orders`)
		if s, k := m.suat(), m.kho(); co != "50 50 50 100" || s != "0" || k != "50 0 50" {
			t.Errorf("%s: đơn, người, mã, sự kiện = %s; suất %s; kho %s", luc, co, s, k)
		}
	}
	kiem("sau đợt bán")

	// Gửi lại cùng khoá ở backend KIA: đúng đơn cũ, không thêm đơn.
	if phatLai {
		for i, id := range don {
			kia := chon(i+1, m.g, n)
			if ph, err := kia.Gui(ctx, mua(i)); err != nil || ph.Status != http.StatusCreated || idDon(ph.Than) != id {
				t.Errorf("phát lại %d: %d %s, %v; muốn đơn %s", i, ph.Status, ph.Than, err, id)
			}
		}
		kiem("sau phát lại")
	}
	return tg
}

// Lúc cắt dở: hai backend cùng bán một chiến dịch trên chung DB và Redis. Hai đợt
// thuần một bên để đo thời gian mua (cùng máy, pool 30 kết nối mỗi bên; app Nest
// chạy qua p-offline nên số đo chỉ để so thô).
func TestMua_GoVaNest(t *testing.T) {
	if os.Getenv("RUN_REPLAYDIFF") != "1" {
		t.Skip("cần RUN_REPLAYDIFF=1, Node dist, PG, Redis DB15")
	}
	do := func(t *testing.T, tg []time.Duration) {
		slices.Sort(tg)
		t.Logf("purchase 200 người cùng lúc: p50 %v, p99 %v, chậm nhất %v", tg[99], tg[197], tg[199])
	}
	t.Run("chia-doi", func(t *testing.T) {
		motDotBan(t, func(i int, g, n replaydiff.Ben) replaydiff.Ben { return []replaydiff.Ben{g, n}[i%2] }, true)
	})
	for range 3 {
		t.Run("go", func(t *testing.T) {
			do(t, motDotBan(t, func(_ int, g, _ replaydiff.Ben) replaydiff.Ben { return g }, false))
		})
		t.Run("nest", func(t *testing.T) {
			do(t, motDotBan(t, func(_ int, _, n replaydiff.Ben) replaydiff.Ben { return n }, false))
		})
	}
}
