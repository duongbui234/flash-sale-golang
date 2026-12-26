package flashsale

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/inbox"
	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
	"github.com/ddevtk/flash-sale-golang/internal/platform/realtime"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

// chayLich bật n vòng lặp thật trên cùng DB và Redis, như n process; tắt khi test xong.
func (b *bo) chayLich(n int, sua func(*DepsNgam)) {
	b.t.Helper()
	for range n {
		d := b.deps(nil)
		if sua != nil {
			sua(&d)
		}
		w := NewLich(d).Worker(lifecycle.NewDrainTracker())
		if err := w.Chay(context.Background()); err != nil {
			b.t.Fatal(err)
		}
		b.t.Cleanup(func() {
			if err := w.Cho(context.Background()); err != nil {
				b.t.Error(err)
			}
		})
	}
}

// cho đợi tới khi dk đúng.
func (b *bo) cho(ten string, han time.Duration, dk func() bool) {
	b.t.Helper()
	for het := time.Now().Add(han); !dk(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(het) {
			b.t.Fatalf("quá %v mà chưa: %s\n%s", han, ten, b.nhat)
		}
	}
}

// lamViecToiHan làm một việc tới hạn của một chiến dịch, tuần tự, như một nhịp của vòng lặp.
func (l *Lich) lamViecToiHan(ctx context.Context, cd uuid.UUID) (bool, error) {
	ds, err := l.theoDoi(ctx)
	if err != nil {
		return false, err
	}
	for _, c := range ds {
		if c.ID == cd {
			v, luot, _ := viecCua(c, l.d.Now())
			return l.lam(ctx, cd, v, luot)
		}
	}
	return false, nil
}

func gio(d time.Duration) time.Time { return time.Now().UTC().Add(d).Truncate(time.Millisecond) }

func TestLich_VongDoi(t *testing.T) {
	b := moBo(t)
	s := b.sku(50)
	mo, ket := gio(time.Second), gio(4*time.Second)
	cd := b.chienDich("SCHEDULED", mo, ket, 10, s)
	b.chayLich(1, nil)
	b.cho("nạp sẵn", 5*time.Second, func() bool { return b.trangThai(cd) == "PRE_WARMING" })
	if time.Now().Before(mo) && b.demOutbox("flash_sale.campaign.activated", cd) != 0 {
		t.Error("mở trước giờ")
	}
	b.xep(cd, "u1", "u2", "u3", "u4", "u5")
	b.cho("mở bán", 5*time.Second, func() bool { return b.trangThai(cd) == "ACTIVE" })
	if tre := time.Since(mo); tre < 0 || tre > 2*time.Second {
		t.Errorf("mở lệch %v so với giờ mở", tre)
	}
	b.cho("hai lượt phát vé", 5*time.Second, func() bool { return b.phat.dem("user:") == 5 })
	b.cho("kết thúc", 6*time.Second, func() bool { return b.trangThai(cd) == "ENDED" })
	if tre := time.Since(ket); tre < 0 || tre > 2*time.Second {
		t.Errorf("kết thúc lệch %v", tre)
	}
	b.cho("dọn", 5*time.Second, func() bool { return len(b.khoaFlash()) == 0 })
	if b.kho(s) != "50/0/0" || b.demOutbox("flash_sale.campaign.activated", cd) != 1 || b.demOutbox("flash_sale.campaign.ended", cd) != 1 {
		t.Errorf("kho %s, outbox %q", b.kho(s), b.outbox())
	}
	if n := b.phat.dem("campaign:" + cd.String() + " campaign_ended"); n != 1 {
		t.Errorf("%d campaign_ended", n)
	}
}

// Review Focus 3: Go tắt suốt giờ mở rồi bật lại.
func TestLich_BatMuon(t *testing.T) {
	b := moBo(t)
	s1, s2 := b.sku(50), b.sku(50)
	con := b.chienDich("SCHEDULED", gio(-time.Minute), gio(time.Hour), 10, s1)
	qua := b.chienDich("SCHEDULED", gio(-time.Hour), gio(-time.Minute), 10, s2)
	b.chayLich(1, nil)
	b.cho("mở ngay", 5*time.Second, func() bool { return b.trangThai(con) == "ACTIVE" })
	b.cho("đóng ngay", 5*time.Second, func() bool { return b.trangThai(qua) == "ENDED" })
	if b.kho(s2) != "50/0/0" || b.demOutbox("flash_sale.campaign.activated", qua) != 0 || b.demOutbox("flash_sale.campaign.ended", qua) != 1 {
		t.Errorf("chiến dịch quá giờ: kho %s, outbox %q", b.kho(s2), b.outbox())
	}
}

// huyNhuNest là cancel() của Nest b3212fc: khoá dòng chiến dịch, còn SCHEDULED thì huỷ.
func (b *bo) huyNhuNest(cd uuid.UUID) error {
	return pgx.BeginFunc(context.Background(), b.pool, func(tx pgx.Tx) error {
		var tt string
		if err := tx.QueryRow(context.Background(), `SELECT status::text FROM marketing.flash_sale_campaigns WHERE id = $1 FOR UPDATE`, cd).Scan(&tt); err != nil {
			return err
		}
		if tt != "SCHEDULED" {
			return errors.New("quá muộn để huỷ")
		}
		_, err := tx.Exec(context.Background(), `UPDATE marketing.flash_sale_campaigns SET status = 'CANCELLED' WHERE id = $1`, cd)
		return err
	})
}

// Admin huỷ trước, sau và đúng lúc nạp sẵn: huỷ được thì không bao giờ mở và không để lại
// cấu hình; không huỷ được thì mở bình thường.
func TestLich_AdminHuy(t *testing.T) {
	b := moBo(t)
	var cds []uuid.UUID
	for range 30 {
		cds = append(cds, b.chienDich("SCHEDULED", gio(time.Second), gio(time.Hour), 10, b.sku(50)))
	}
	for _, cd := range cds[:10] {
		if err := b.huyNhuNest(cd); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	b.chayLich(1, nil)
	for i, cd := range cds[10:20] {
		wg.Go(func() { time.Sleep(time.Duration(i) * 3 * time.Millisecond); _ = b.huyNhuNest(cd) })
	}
	wg.Wait()
	for _, cd := range cds[20:] {
		b.cho("nạp sẵn", 5*time.Second, func() bool { return b.trangThai(cd) != "SCHEDULED" })
		if b.huyNhuNest(cd) == nil {
			t.Errorf("huỷ được chiến dịch đã nạp sẵn")
		}
	}
	b.cho("mọi chiến dịch còn lại đã mở", 5*time.Second, func() bool {
		return !slices.ContainsFunc(cds, func(cd uuid.UUID) bool { tt := b.trangThai(cd); return tt != "ACTIVE" && tt != "CANCELLED" })
	})
	for i, cd := range cds {
		tt := b.trangThai(cd)
		if i < 10 && tt != "CANCELLED" || i >= 20 && tt != "ACTIVE" {
			t.Errorf("chiến dịch %d: %s", i, tt)
		}
		if tt == "CANCELLED" && (b.demOutbox("flash_sale.campaign.activated", cd) != 0 || b.redisLay(appredis.Keys.FlashCampaign(cd.String())) != "<không có>") {
			t.Errorf("chiến dịch %d đã huỷ mà vẫn mở hay còn cấu hình", i)
		}
	}
}

// phatNo panic khi phát cho một chiến dịch.
type phatNo struct {
	*ghiSuKien
	cd string
}

func (p phatNo) Phat(ctx context.Context, nsp string, ds ...realtime.SuKien) {
	for _, s := range ds {
		if strings.Contains(vanBan(s.DuLieu), p.cd) {
			panic("phát hỏng")
		}
	}
	p.ghiSuKien.Phat(ctx, nsp, ds...)
}

// Review Focus 5: một chiến dịch bị giữ khoá, một chiến dịch panic; cái thứ ba vẫn đúng giờ.
func TestLich_MotCaiKet(t *testing.T) {
	b := moBo(t)
	ket := b.chienDich("SCHEDULED", gio(300*time.Millisecond), gio(time.Hour), 10, b.sku(50))
	no := b.chienDich("PRE_WARMING", gio(0), gio(time.Hour), 10, b.sku(50))
	tot := b.chienDich("SCHEDULED", gio(300*time.Millisecond), gio(2500*time.Millisecond), 10, b.sku(50))
	tx, err := b.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(t.Context(), `SELECT 1 FROM marketing.flash_sale_campaigns WHERE id = $1 FOR UPDATE`, ket); err != nil {
		t.Fatal(err)
	}
	b.xep(no, "u1")
	b.xep(tot, "u2")
	b.chayLich(1, func(d *DepsNgam) { d.Phat = phatNo{b.phat, no.String()} })
	b.cho("chiến dịch lành phát vé", 2*time.Second, func() bool { return b.phat.dem("user:u2 checkout_ready") == 1 })
	b.cho("chiến dịch lành kết thúc", 6*time.Second, func() bool { return b.trangThai(tot) == "ENDED" })
	if b.trangThai(ket) != "SCHEDULED" || !strings.Contains(b.nhat.String(), "panic") {
		t.Errorf("chiến dịch bị giữ khoá: %s\n%s", b.trangThai(ket), b.nhat)
	}
	_ = tx.Rollback(t.Context())
	b.cho("nhả khoá thì chạy tiếp", 5*time.Second, func() bool { return b.trangThai(ket) == "ACTIVE" })
}

// Review Focus 2: ba process cùng chạy. Mỗi việc một lần, mỗi người gọi đúng một lần, mỗi
// lượt không quá một lô.
func TestLich_HaiTienTrinh(t *testing.T) {
	b := moBo(t)
	const soCD, soNguoi, lo = 5, 130, 50
	var cds, skus []uuid.UUID
	for range soCD {
		s := b.sku(50)
		cd := b.chienDich("SCHEDULED", gio(time.Second), gio(4500*time.Millisecond), 10, s)
		b.chay(`UPDATE marketing.flash_sale_campaigns SET queue_batch_size = $2 WHERE id = $1`, cd, lo)
		var nguoi []string
		for i := range soNguoi {
			nguoi = append(nguoi, fmt.Sprintf("%s-%d", cd, i))
		}
		b.xep(cd, nguoi...)
		cds, skus = append(cds, cd), append(skus, s)
	}
	b.chayLich(3, nil)
	b.cho("tất cả kết thúc và dọn xong", 15*time.Second, func() bool {
		return !slices.ContainsFunc(cds, func(cd uuid.UUID) bool { return b.trangThai(cd) != "ENDED" }) && len(b.khoaFlash()) == 0
	})
	time.Sleep(1200 * time.Millisecond) // thêm một nhịp: không bên nào làm lại
	lan := map[string]int{}
	for _, s := range b.phat.lay() {
		f := strings.SplitN(s, " ", 3)
		if f[1] == "checkout_ready" {
			lan[f[0]]++
		}
		if f[1] == "queue_position" && !strings.Contains(f[2], fmt.Sprintf("lastBatchSize:%d}", lo)) && !strings.Contains(f[2], fmt.Sprintf("lastBatchSize:%d}", soNguoi-2*lo)) {
			t.Errorf("lượt sai cỡ: %s", s)
		}
	}
	// Ba process cùng lấy trong một lượt thì ba queue_position tới cùng lúc.
	for _, cd := range cds {
		luc := b.phat.lucCua("campaign:" + cd.String() + " queue_position")
		if len(luc) != 3 {
			t.Errorf("%s: %d lượt có người, muốn 3", cd, len(luc))
		}
		for i := 1; i < len(luc); i++ {
			if cach := luc[i].Sub(luc[i-1]); cach < 500*time.Millisecond {
				t.Errorf("%s: hai lượt cách nhau %v, nhịp là 1 s", cd, cach)
			}
		}
	}
	if len(lan) != soCD*soNguoi {
		t.Errorf("gọi %d người, muốn %d", len(lan), soCD*soNguoi)
	}
	for u, n := range lan {
		if n != 1 {
			t.Errorf("%s được gọi %d lần", u, n)
		}
	}
	for i, cd := range cds {
		if a, e, k := b.demOutbox("flash_sale.campaign.activated", cd), b.demOutbox("flash_sale.campaign.ended", cd), b.phat.dem("campaign:"+cd.String()+" campaign_ended"); a != 1 || e != 1 || k != 1 {
			t.Errorf("%s: %d activated, %d ended, %d campaign_ended", cd, a, e, k)
		}
		if b.kho(skus[i]) != "50/0/0" {
			t.Errorf("kho %s", b.kho(skus[i]))
		}
	}
}

// ── Chết giữa chừng ─────────────────────────────────────────────────────────

var errChet = errors.New("process chết ở đây")

// chetRedis làm hỏng mọi lệnh Redis từ lệnh thứ n: trước khi gửi, hay sau khi Redis đã làm
// xong (sauKhiLam) — hai kiểu chết khác nhau của một process.
type chetRedis struct {
	n, dem    atomic.Int64
	sauKhiLam bool
}

func (c *chetRedis) toi(k int) bool { return c.dem.Add(int64(k)) >= c.n.Load() }

func (c *chetRedis) DialHook(next goredis.DialHook) goredis.DialHook {
	return func(ctx context.Context, m, a string) (net.Conn, error) { return next(ctx, m, a) }
}

func (c *chetRedis) ProcessHook(next goredis.ProcessHook) goredis.ProcessHook {
	return func(ctx context.Context, cmd goredis.Cmder) error {
		dung := c.dem.Load()+1 == c.n.Load()
		if !c.toi(1) {
			return next(ctx, cmd)
		}
		if dung && c.sauKhiLam {
			_ = next(ctx, cmd)
		}
		cmd.SetErr(errChet)
		return errChet
	}
}

func (c *chetRedis) ProcessPipelineHook(next goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return func(ctx context.Context, cmds []goredis.Cmder) error {
		dung := c.dem.Load()+1 == c.n.Load()
		if !c.toi(1) {
			return next(ctx, cmds)
		}
		if dung && c.sauKhiLam {
			_ = next(ctx, cmds)
		}
		for _, cmd := range cmds {
			cmd.SetErr(errChet)
		}
		return errChet
	}
}

// chetDB huỷ mọi câu SQL từ câu thứ n (kể cả BEGIN, COMMIT): pgx đóng kết nối, Postgres
// rollback, như khi process mất.
type chetDB struct{ n, dem atomic.Int64 }

func (c *chetDB) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	if c.dem.Add(1) < c.n.Load() {
		return ctx
	}
	ctx, huy := context.WithCancel(ctx)
	huy()
	return ctx
}
func (c *chetDB) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// Hỏng ở lệnh thứ n của mỗi việc, với mọi n, rồi cho chạy bình thường: kết quả cuối phải
// giống lượt không hỏng.
func TestLich_ChetGiuaChung(t *testing.T) {
	b := moBo(t)
	luc := gioThu
	now := func() time.Time { return luc }
	moiCD := func() (uuid.UUID, uuid.UUID) {
		s := b.sku(50)
		cd := b.chienDich("SCHEDULED", gioThu, gioThu.Add(time.Hour), 10, s)
		return cd, s
	}
	// lamHet chạy hết các việc tới hạn của một chiến dịch như vòng lặp sẽ làm.
	lamHet := func(l *Lich, cd uuid.UUID) error {
		for range 6 {
			if _, err := l.lamViecToiHan(t.Context(), cd); err != nil {
				return err
			}
		}
		return nil
	}
	ketQua := func(cd, s uuid.UUID) (db string, khoaSot int) {
		return fmt.Sprint(b.trangThai(cd), b.kho(s), b.daBan(cd, s), b.demOutbox("flash_sale.campaign.activated", cd), b.demOutbox("flash_sale.campaign.ended", cd),
			b.demOutbox("inventory.changed", s)), len(slices.DeleteFunc(b.khoaFlash(), func(k string) bool { return !strings.Contains(k, cd.String()) }))
	}
	doi := func(cd, s uuid.UUID) { // một đơn 2 suất, một đơn đã huỷ mà chưa trả
		b.ban(cd, s, b.nguoi(), 2)
		b.huy(b.ban(cd, s, b.nguoi(), 1))
	}
	for _, giaiDoan := range []struct {
		ten string
		luc time.Time
	}{{"nạp sẵn rồi mở", gioThu}, {"kết thúc rồi dọn", gioThu.Add(time.Hour)}, {"kết thúc khi Redis đã mất cấu hình", gioThu.Add(time.Hour)}} {
		chuanBi := func() (uuid.UUID, uuid.UUID) {
			luc = gioThu
			cd, s := moiCD()
			if giaiDoan.luc != gioThu {
				if err := lamHet(NewLich(b.deps(now)), cd); err != nil || b.trangThai(cd) != "ACTIVE" {
					t.Fatal(err, b.trangThai(cd))
				}
				doi(cd, s)
				b.redisDat(appredis.Keys.FlashUserLimit(cd.String(), "u1", s.String()), 2)
				if strings.Contains(giaiDoan.ten, "mất cấu hình") {
					b.rdb.Del(t.Context(), appredis.Keys.FlashCampaign(cd.String()))
				}
			}
			luc = giaiDoan.luc
			return cd, s
		}
		cd, s := chuanBi()
		if err := lamHet(NewLich(b.deps(now)), cd); err != nil {
			t.Fatal(err)
		}
		want, wantSot := ketQua(cd, s)
		t.Logf("%s, không hỏng: %s, %d khoá", giaiDoan.ten, want, wantSot)

		for _, kieu := range []string{"redis trước", "redis sau", "db"} {
			soDiem, khongDau := 0, 0
			for n := int64(1); ; n++ {
				cd, s := chuanBi()
				d := b.deps(now)
				hR, hD := &chetRedis{sauKhiLam: kieu == "redis sau"}, &chetDB{}
				hR.n.Store(1 << 40)
				hD.n.Store(1 << 40)
				if kieu == "db" {
					cfg := b.pool.Config().Copy()
					cfg.ConnConfig.Tracer, cfg.MinConns = hD, 0
					p, err := pgxpool.NewWithConfig(t.Context(), cfg)
					if err != nil {
						t.Fatal(err)
					}
					if err := p.Ping(t.Context()); err != nil {
						t.Fatal(err)
					}
					d.DB = p
					hD.dem.Store(0)
					hD.n.Store(n)
				} else {
					r := goredis.NewClient(&goredis.Options{Addr: b.rdb.Options().Addr, Password: b.rdb.Options().Password, DB: b.rdb.Options().DB, MaxRetries: -1})
					r.AddHook(hR)
					d.Redis = r
					hR.dem.Store(0)
					hR.n.Store(n)
				}
				_ = lamHet(NewLich(d), cd)
				daChet := hR.dem.Load() >= hR.n.Load() || hD.dem.Load() >= hD.n.Load()
				if d.DB != b.pool {
					d.DB.Close()
				} else {
					_ = d.Redis.Close()
				}
				if !daChet {
					break
				}
				soDiem++
				// Khoá dọn của process đã chết hết hạn sau 15 giây; ở đây xoá luôn.
				b.rdb.Del(t.Context(), appredis.Keys.Lock("flash-sale-don:"+cd.String()))
				coDau := b.redisLay(appredis.Keys.FlashCampaign(cd.String())) != "<không có>"
				if err := lamHet(NewLich(b.deps(now)), cd); err != nil {
					t.Fatalf("%s, %s, lệnh %d: chạy lại: %v", giaiDoan.ten, kieu, n, err)
				}
				got, sot := ketQua(cd, s)
				if got != want {
					t.Errorf("%s, %s, chết ở lệnh %d:\n được %s muốn %s", giaiDoan.ten, kieu, n, got, want)
				}
				baoHet := giaiDoan.luc == gioThu || b.phat.dem("campaign:"+cd.String()+" campaign_ended") > 0
				if sot == wantSot && baoHet {
					continue
				}
				// Redis vừa mất dữ liệu vừa hỏng trước khi ghi được dấu "chưa dọn": không còn gì
				// để nhịp sau biết phải dọn và báo. Kho vẫn đúng, khoá sót tự hết hạn, trang web
				// tự đếm giờ kết thúc.
				if khongDau++; coDau || kieu == "db" || !strings.Contains(giaiDoan.ten, "mất cấu hình") {
					t.Errorf("%s, %s, lệnh %d: còn %d khoá, muốn %d; đã báo kết thúc: %v", giaiDoan.ten, kieu, n, sot, wantSot, baoHet)
				}
			}
			if khongDau*2 > soDiem {
				t.Errorf("%s, %s: %d/%d điểm chết không ghi được dấu chưa dọn", giaiDoan.ten, kieu, khongDau, soDiem)
			}
			if soDiem < 5 {
				t.Errorf("%s, %s: chỉ thử được %d điểm", giaiDoan.ten, kieu, soDiem)
			}
			t.Logf("%s, %s: %d điểm chết", giaiDoan.ten, kieu, soDiem)
		}
	}
}

// Review Focus 4: khách huỷ đơn đúng lúc chiến dịch kết thúc.
func TestKetThuc_SongSongHuyDon(t *testing.T) {
	b := moBo(t)
	c := ConsumerTraKho(b.deps(nil))
	for vong := range 10 {
		s := b.sku(200)
		cd := b.chienDich("PRE_WARMING", gioThu.Add(-time.Hour), gioThu, 100, s)
		l := b.lich()
		if ok, err := l.MoBan(t.Context(), cd); !ok || err != nil {
			t.Fatal(ok, err)
		}
		var don []uuid.UUID
		for range 40 {
			don = append(don, b.ban(cd, s, b.nguoi(), 1))
		}
		var wg sync.WaitGroup
		for i, id := range don[:30] {
			b.huy(id)
			wg.Go(func() {
				if kq := b.tin(c, fmt.Sprintf("v%d-%d", vong, i), tinHuy(id, dongHuy{s, 1})); kq != inbox.Ack {
					t.Errorf("huỷ: %v", kq)
				}
			})
		}
		wg.Go(func() {
			for { // như vòng lặp: đang bị giữ khoá thì nhịp sau thử lại
				ok, err := l.KetThuc(t.Context(), cd)
				if err != nil {
					t.Error(err)
					return
				}
				if ok {
					return
				}
				time.Sleep(time.Millisecond)
			}
		})
		wg.Wait()
		if b.kho(s) != "190/0/10" || b.daBan(cd, s) != 10 {
			t.Fatalf("vòng %d: kho %s, đã bán %d; muốn 190/0/10, 10", vong, b.kho(s), b.daBan(cd, s))
		}
	}
}

// chanCau dừng ở câu SQL chứa doan tới khi được nhả.
type chanCau struct {
	doan     string
	toi, nha chan struct{}
	mot      sync.Once
}

func (c *chanCau) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	if strings.Contains(d.SQL, c.doan) {
		c.mot.Do(func() { close(c.toi); <-c.nha })
	}
	return ctx
}
func (c *chanCau) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// Ca hẹp nhất của Review Focus 4: lượt kết thúc đã đếm và trả suất nhưng chưa COMMIT thì một
// đơn bị huỷ. Consumer phải chờ (FOR SHARE) rồi thấy ENDED và trả về ngân sách; không chờ
// thì nó thấy ACTIVE và suất kẹt ở ngăn giữ chỗ của một chiến dịch đã đóng.
func TestKetThuc_HuyDonGiuaChung(t *testing.T) {
	b := moBo(t)
	s := b.sku(50)
	cd := b.chienDich("ACTIVE", gioThu.Add(-time.Hour), gioThu, 10, s)
	don := b.ban(cd, s, b.nguoi(), 2)
	chan1 := &chanCau{doan: "UPDATE marketing.flash_sale_campaigns", toi: make(chan struct{}), nha: make(chan struct{})}
	cfg := b.pool.Config().Copy()
	cfg.ConnConfig.Tracer = chan1
	p, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	d := b.deps(func() time.Time { return gioThu })
	d.DB = p
	ket, huy := make(chan error, 1), make(chan inbox.KetQua, 1)
	go func() {
		ok, err := NewLich(d).KetThuc(context.Background(), cd)
		if !ok && err == nil {
			err = errors.New("không làm")
		}
		ket <- err
	}()
	<-chan1.toi
	b.huy(don)
	go func() { huy <- b.tin(ConsumerTraKho(b.deps(nil)), "e1", tinHuy(don, dongHuy{s, 2})) }()
	select {
	case <-huy:
		t.Error("consumer không chờ lượt kết thúc")
	case <-time.After(300 * time.Millisecond):
	}
	close(chan1.nha)
	if err := <-ket; err != nil {
		t.Fatal(err)
	}
	if kq := <-huy; kq != inbox.Ack {
		t.Fatal(kq)
	}
	if b.kho(s) != "50/0/0" || b.daBan(cd, s) != 0 {
		t.Errorf("kho %s, đã bán %d; muốn 50/0/0, 0", b.kho(s), b.daBan(cd, s))
	}
}

// Kết thúc khoá kho theo SKU tăng dần dù item nằm thứ tự khác: consumer trả kho khoá theo
// thứ tự đó, khoá ngược nhau là deadlock.
func TestKetThuc_ThuTuKhoaKho(t *testing.T) {
	b := moBo(t)
	s1, s2 := b.sku(50), b.sku(50)
	if s1.String() > s2.String() {
		s1, s2 = s2, s1
	}
	cd := b.chienDich("ACTIVE", gioThu.Add(-time.Hour), gioThu, 10, s2, s1) // Postgres trả s2 trước
	tx, err := b.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(t.Context(), `SELECT 1 FROM catalog.inventories WHERE sku_id = $1 FOR UPDATE`, s1); err != nil {
		t.Fatal(err)
	}
	xong := make(chan error, 1)
	go func() {
		_, err := NewLich(b.deps(func() time.Time { return gioThu })).KetThuc(context.Background(), cd)
		xong <- err
	}()
	time.Sleep(300 * time.Millisecond) // đang chờ s1
	if _, err := tx.Exec(t.Context(), `SELECT 1 FROM catalog.inventories WHERE sku_id = $1 FOR UPDATE NOWAIT`, s2); err != nil {
		t.Errorf("chờ s1 mà đã giữ s2: %v", err)
	}
	_ = tx.Rollback(t.Context())
	if err := <-xong; err != nil || b.kho(s1) != "50/0/0" || b.kho(s2) != "50/0/0" {
		t.Errorf("%v, kho %s, %s", err, b.kho(s1), b.kho(s2))
	}
}

// Câu đọc lịch treo (kết nối DB chết nửa chừng) không được làm đứng vòng lặp mãi.
func TestLich_DocLichTreo(t *testing.T) {
	b := moBo(t)
	tx, err := b.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), `LOCK TABLE marketing.flash_sale_campaigns IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	bd := time.Now()
	if _, err := b.lich().theoDoi(context.Background()); err == nil || time.Since(bd) > 8*time.Second {
		t.Errorf("%v sau %v; muốn lỗi hết hạn", err, time.Since(bd))
	}
	_ = tx.Rollback(t.Context())
}

// phatCham giữ việc phát vé tới khi được nhả.
type phatCham struct {
	*ghiSuKien
	vao, nha chan struct{}
	mot      sync.Once
}

func (p *phatCham) Phat(ctx context.Context, nsp string, ds ...realtime.SuKien) {
	p.mot.Do(func() { close(p.vao); <-p.nha })
	p.ghiSuKien.Phat(ctx, nsp, ds...)
}

// Việc của một chiến dịch chậm hơn nhịp của nó thì các lượt sau bị bỏ, không chồng lên
// nhau: chồng thì mỗi giây thêm một goroutine giữ kết nối.
func TestLich_MotViecMotLuc(t *testing.T) {
	b := moBo(t)
	cd := b.chienDich("PRE_WARMING", gio(0), gio(time.Hour), 10, b.sku(50))
	b.xep(cd, "u1", "u2", "u3", "u4", "u5", "u6") // hai lô
	p := &phatCham{ghiSuKien: b.phat, vao: make(chan struct{}), nha: make(chan struct{})}
	b.chayLich(1, func(d *DepsNgam) { d.Phat = p })
	<-p.vao
	time.Sleep(2200 * time.Millisecond) // hai lượt nữa đã tới hạn
	if n := b.phat.dem("user:"); n != 0 || b.rdb.ZCard(t.Context(), appredis.Keys.FlashQueue(cd.String())).Val() != 3 {
		t.Errorf("lượt sau chạy chồng: %q", b.phat.lay())
	}
	close(p.nha)
	b.cho("lượt kế gọi nốt", 5*time.Second, func() bool { return b.phat.dem("user:") == 6 })
}

func TestLich_TatMay(t *testing.T) {
	b := moBo(t)
	cd := b.chienDich("PRE_WARMING", gio(0), gio(time.Hour), 10, b.sku(50))
	b.xep(cd, "u1")
	p := &phatCham{ghiSuKien: b.phat, vao: make(chan struct{}), nha: make(chan struct{})}
	d := b.deps(nil)
	d.Phat = p
	w := NewLich(d).Worker(lifecycle.NewDrainTracker())
	if err := w.Chay(t.Context()); err != nil {
		t.Fatal(err)
	}
	<-p.vao
	if err := w.Dung(t.Context()); err != nil {
		t.Fatal(err)
	}
	sau := b.chienDich("PRE_WARMING", gio(0), gio(time.Hour), 10, b.sku(50)) // tới hạn sau khi Dung
	xong := make(chan error, 1)
	go func() { xong <- w.Cho(context.Background()) }()
	select {
	case err := <-xong:
		t.Fatalf("Cho về khi việc còn chạy: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	close(p.nha)
	if err := <-xong; err != nil {
		t.Fatal(err)
	}
	if b.phat.dem("user:u1 checkout_ready") != 1 || b.phat.dem("campaign:"+cd.String()+" queue_position") != 1 {
		t.Errorf("việc đang chạy phải xong: %q", b.phat.lay())
	}
	time.Sleep(1200 * time.Millisecond)
	if b.trangThai(sau) != "PRE_WARMING" {
		t.Error("vẫn nhận việc mới sau khi Dung")
	}
}
