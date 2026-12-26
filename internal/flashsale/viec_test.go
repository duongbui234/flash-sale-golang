package flashsale

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"

	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

// gioThu là "bây giờ" cố định của các test việc: chiến dịch mở lúc gioThu, hết sau 1 giờ.
var gioThu = time.Date(2026, 11, 14, 3, 4, 5, 678e6, time.UTC)

func (b *bo) lich() *Lich { return NewLich(b.deps(func() time.Time { return gioThu })) }

func (b *bo) ttl(khoa string) time.Duration {
	b.t.Helper()
	d, err := b.rdb.TTL(context.Background(), khoa).Result()
	if err != nil {
		b.t.Fatal(err)
	}
	return d
}

func (b *bo) xep(cd uuid.UUID, nguoi ...string) {
	b.t.Helper()
	for i, n := range nguoi {
		if err := b.rdb.ZAdd(context.Background(), appredis.Keys.FlashQueue(cd.String()), goredis.Z{Score: float64(i + 1), Member: n}).Err(); err != nil {
			b.t.Fatal(err)
		}
	}
}

// moi trường hợp trạng thái không hợp: không ghi gì ở DB, Redis, không phát gì.
func (b *bo) khongDoi(ten string, lam func() (bool, error)) {
	b.t.Helper()
	truoc := b.anh()
	if ok, err := lam(); ok || err != nil {
		b.t.Errorf("%s: %v, %v; muốn false, nil", ten, ok, err)
	}
	if sau := b.anh(); sau != truoc {
		b.t.Errorf("%s: đã đổi\ntrước %s\nsau   %s", ten, truoc, sau)
	}
}

// anh chụp mọi thứ mà năm việc có thể đụng tới.
func (b *bo) anh() string {
	b.t.Helper()
	var s string
	b.quet(`SELECT concat_ws(' | ',
		(SELECT string_agg(id || ' ' || status || ' ' || updated_at, ',' ORDER BY id) FROM marketing.flash_sale_campaigns),
		(SELECT string_agg(id || ' ' || sold_count, ',' ORDER BY id) FROM marketing.flash_sale_items),
		(SELECT string_agg(sku_id || ' ' || flash_sale_stock || '/' || flash_sale_reserved || '/' || flash_sale_sold, ',' ORDER BY sku_id) FROM catalog.inventories),
		(SELECT count(*) FROM platform.outbox_events))`, nil, &s)
	for _, k := range b.khoaFlash() {
		s += " " + k
	}
	return s + fmt.Sprint(len(b.phat.lay()))
}

func TestNapSan(t *testing.T) {
	b := moBo(t)
	s1, s2 := b.sku(50), b.sku(50)
	cd := b.chienDich("SCHEDULED", gioThu.Add(5*time.Minute), gioThu.Add(time.Hour), 10, s1, s2)
	b.chay(`UPDATE marketing.flash_sale_campaigns SET name = $2 WHERE id = $1`, cd, "Sale <b>\"lớn\"</b> & \u2028")
	if ok, err := b.lich().NapSan(t.Context(), cd); !ok || err != nil {
		t.Fatalf("%v, %v", ok, err)
	}
	want := fmt.Sprintf(`{"id":"%s","name":"Sale <b>\"lớn\"</b> & `+"\u2028"+`","slug":"%s","startTime":"2026-11-14T03:09:05.678Z","endTime":"2026-11-14T04:04:05.678Z","status":"PRE_WARMING",`+
		`"maxUserPerSku":2,"queueBatchSize":3,"queueIntervalMs":1000,"items":[{"skuId":"%s","flashSalePrice":"900.5","allocatedStock":10},{"skuId":"%s","flashSalePrice":"900.5","allocatedStock":10}]}`, cd, cd, s1, s2)
	if got := b.redisLay(appredis.Keys.FlashCampaign(cd.String())); got != want {
		t.Errorf("cấu hình:\n%s\nmuốn\n%s", got, want)
	}
	if b.trangThai(cd) != "PRE_WARMING" || b.redisLay(appredis.Keys.FlashStock(cd.String(), s1.String())) != "10" || b.redisLay(appredis.Keys.FlashStock(cd.String(), s2.String())) != "10" {
		t.Errorf("trạng thái %s, khoá %q", b.trangThai(cd), b.khoaFlash())
	}
	for _, k := range b.khoaFlash() { // ceil(3600 + 10800)
		if d := b.ttl(k); d < 14398*time.Second || d > 14400*time.Second {
			t.Errorf("TTL %s = %v, muốn 14400s", k, d)
		}
	}
	for _, tt := range []string{"PRE_WARMING", "DRAFT", "ACTIVE", "ENDED", "CANCELLED"} {
		b.chay(`UPDATE marketing.flash_sale_campaigns SET status = $2::text::marketing."FlashSaleCampaignStatus" WHERE id = $1`, cd, tt)
		b.khongDoi("nạp sẵn "+tt, func() (bool, error) { return b.lich().NapSan(t.Context(), cd) })
	}
	b.khongDoi("chiến dịch không có", func() (bool, error) { return b.lich().NapSan(t.Context(), uuid.New()) })
}

// Redis hỏng thì trạng thái lùi lại để nhịp sau làm lại.
func TestNapSan_RedisHong(t *testing.T) {
	b := moBo(t)
	cd := b.chienDich("SCHEDULED", gioThu.Add(5*time.Minute), gioThu.Add(time.Hour), 10, b.sku(50))
	d := b.deps(nil)
	d.Redis = redisChet(t)
	if ok, err := NewLich(d).NapSan(t.Context(), cd); ok || err == nil || b.trangThai(cd) != "SCHEDULED" {
		t.Errorf("%v, %v, trạng thái %s", ok, err, b.trangThai(cd))
	}
}

func TestMoBan(t *testing.T) {
	b := moBo(t)
	s1, s2 := b.sku(50), b.sku(50)
	cd := b.chienDich("SCHEDULED", gioThu, gioThu.Add(time.Hour), 10, s1, s2)
	l := b.lich()
	if ok, err := l.NapSan(t.Context(), cd); !ok || err != nil {
		t.Fatal(ok, err)
	}
	khoa := appredis.Keys.FlashCampaign(cd.String())
	b.rdb.Expire(t.Context(), khoa, 777*time.Second)
	truoc := b.redisLay(khoa)
	if ok, err := l.MoBan(t.Context(), cd); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if got, want := b.redisLay(khoa), strings.Replace(truoc, `"PRE_WARMING"`, `"ACTIVE"`, 1); got != want {
		t.Errorf("cấu hình:\n%s\nmuốn\n%s", got, want)
	}
	if d := b.ttl(khoa); d < 775*time.Second || d > 777*time.Second {
		t.Errorf("TTL = %v, phải giữ 777s", d)
	}
	want := fmt.Sprintf(`FlashSaleCampaign flash_sale.campaign.activated %s {"campaignId": "%s", "affectedProductIds": ["%s"]}`, cd, cd, b.sp)
	if got := b.outbox(); b.trangThai(cd) != "ACTIVE" || len(got) != 1 || got[0] != want {
		t.Errorf("%s, outbox %q\nmuốn %q", b.trangThai(cd), got, want)
	}
	for _, tt := range []string{"ACTIVE", "DRAFT", "SCHEDULED", "ENDED", "CANCELLED"} {
		b.chay(`UPDATE marketing.flash_sale_campaigns SET status = $2::text::marketing."FlashSaleCampaignStatus" WHERE id = $1`, cd, tt)
		b.khongDoi("mở bán "+tt, func() (bool, error) { return l.MoBan(t.Context(), cd) })
	}
}

// ID-047: Redis mất hết trước giờ mở thì nạp lại rồi mở; mất riêng TTL thì đặt lại; Redis
// chết thì chưa mở, DB và outbox nguyên.
func TestMoBan_MatCauHinh(t *testing.T) {
	b := moBo(t)
	s := b.sku(50)
	cd := b.chienDich("PRE_WARMING", gioThu, gioThu.Add(time.Hour), 10, s)
	d := b.deps(nil)
	d.Redis = redisChet(t)
	if ok, err := NewLich(d).MoBan(t.Context(), cd); ok || err == nil || b.trangThai(cd) != "PRE_WARMING" || len(b.outbox()) != 0 {
		t.Fatalf("Redis chết: %v, %v, %s, %q", ok, err, b.trangThai(cd), b.outbox())
	}
	if ok, err := b.lich().MoBan(t.Context(), cd); !ok || err != nil {
		t.Fatal(ok, err)
	}
	khoa := appredis.Keys.FlashCampaign(cd.String())
	if b.redisLay(appredis.Keys.FlashStock(cd.String(), s.String())) != "10" || !strings.Contains(b.redisLay(khoa), `"status":"ACTIVE"`) || b.ttl(khoa) < 14398*time.Second {
		t.Errorf("khoá %q, TTL %v", b.khoaFlash(), b.ttl(khoa))
	}
	// Mất TTL: max(60, ceil(3600)) + 10800, và suất đang có không bị ghi đè.
	s2 := b.sku(50)
	cd2 := b.chienDich("PRE_WARMING", gioThu, gioThu.Add(time.Hour), 10, s2)
	b.rdb.Set(t.Context(), appredis.Keys.FlashCampaign(cd2.String()), `{"status":"PRE_WARMING"}`, 0)
	b.redisDat(appredis.Keys.FlashStock(cd2.String(), s2.String()), 7)
	if ok, err := b.lich().MoBan(t.Context(), cd2); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if d := b.ttl(appredis.Keys.FlashCampaign(cd2.String())); d < 14398*time.Second || d > 14400*time.Second {
		t.Errorf("TTL đặt lại = %v", d)
	}
	if v := b.redisLay(appredis.Keys.FlashStock(cd2.String(), s2.String())); v != "7" {
		t.Errorf("suất bị ghi đè thành %s", v)
	}
}

func TestPhatVe(t *testing.T) {
	b := moBo(t)
	s := b.sku(50)
	cd := b.chienDich("PRE_WARMING", gioThu, gioThu.Add(time.Hour), 10, s)
	l := b.lich()
	if ok, err := l.MoBan(t.Context(), cd); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if n, err := l.PhatVe(t.Context(), cd, 0); n != 0 || err != nil || len(b.phat.lay()) != 0 {
		t.Errorf("phòng rỗng: %d, %v, %q", n, err, b.phat.lay())
	}
	b.xep(cd, "u1", "u2", "u3", "u4", "u5")
	if n, err := l.PhatVe(t.Context(), cd, 1); n != 3 || err != nil { // lô 3
		t.Fatalf("lượt 1: %d, %v", n, err)
	}
	id := cd.String()
	ve := func(u string) string {
		return "user:" + u + " checkout_ready {campaignId:" + id + ",expiresInSeconds:300,message:Đến lượt bạn! Bạn có 5 phút để hoàn tất thanh toán.}"
	}
	want := []string{ve("u1"), ve("u2"), ve("u3"), "campaign:" + id + " queue_position {totalInQueue:2,lastBatchSize:3}",
		"campaign:" + id + " stock_update {campaignId:" + id + ",stocks:{" + s.String() + ":10},updatedAt:2026-11-14T03:04:05.678Z}"}
	if got := b.phat.lay(); !slices.Equal(got, want) {
		t.Errorf("sự kiện:\n%s\nmuốn\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, u := range []string{"u1", "u2", "u3"} {
		if k := appredis.Keys.FlashCheckout(id, u); b.redisLay(k) != "1" || b.ttl(k) < 298*time.Second || b.ttl(k) > 300*time.Second {
			t.Errorf("vé %s = %s, TTL %v", u, b.redisLay(k), b.ttl(k))
		}
	}
	if n, err := l.PhatVe(t.Context(), cd, 1); n != 0 || err != nil {
		t.Errorf("cùng lượt lần hai: %d, %v", n, err)
	}
	if n, err := l.PhatVe(t.Context(), cd, 2); n != 2 || err != nil {
		t.Errorf("lượt 2: %d, %v", n, err)
	}
	// Cấu hình không ACTIVE, hay mất: không gọi ai ra.
	b.xep(cd, "u6")
	b.redisDat(appredis.Keys.FlashCampaign(id), `{"status":"ENDED","queueBatchSize":3,"items":[]}`)
	if n, err := l.PhatVe(t.Context(), cd, 3); n != 0 || err != nil || b.phat.dem("user:u6") != 0 {
		t.Errorf("ENDED: %d, %v", n, err)
	}
	b.rdb.Del(t.Context(), appredis.Keys.FlashCampaign(id))
	if n, err := l.PhatVe(t.Context(), cd, 4); n != 0 || err != nil || b.rdb.ZCard(t.Context(), appredis.Keys.FlashQueue(id)).Val() != 1 {
		t.Errorf("mất cấu hình: %d, %v", n, err)
	}
}

func TestKetThuc(t *testing.T) {
	b := moBo(t)
	s1, s2 := b.sku(50), b.sku(50)
	cd := b.chienDich("PRE_WARMING", gioThu.Add(-time.Hour), gioThu, 10, s1, s2)
	khac := b.chienDich("PRE_WARMING", gioThu.Add(-time.Hour), gioThu.Add(time.Hour), 5, s1)
	l := b.lich()
	for _, id := range []uuid.UUID{cd, khac} {
		if ok, err := l.MoBan(t.Context(), id); !ok || err != nil {
			t.Fatal(ok, err)
		}
	}
	b.xep(cd, "u1")
	b.xep(khac, "u1")
	b.redisDat(appredis.Keys.FlashUserLimit(cd.String(), "u9", s1.String()), 1)
	b.redisDat(appredis.Keys.FlashCheckout(cd.String(), "u9"), 1)
	b.ban(cd, s1, b.nguoi(), 3)
	b.huy(b.ban(cd, s1, b.nguoi(), 2)) // huỷ mà consumer chưa kịp trả
	b.chay(`DELETE FROM platform.outbox_events`)

	if ok, err := l.KetThuc(t.Context(), cd); !ok || err != nil {
		t.Fatalf("%v, %v\n%s", ok, err, b.nhat)
	}
	// s1: ngân sách 50, cấp 10 + 5; bán thật 3 ⇒ 7 suất về ngân sách, chiến dịch kia còn giữ 5.
	if b.trangThai(cd) != "ENDED" || b.kho(s1) != "42/5/3" || b.kho(s2) != "50/0/0" || b.daBan(cd, s1) != 3 {
		t.Errorf("%s, kho %s %s, đã bán %d", b.trangThai(cd), b.kho(s1), b.kho(s2), b.daBan(cd, s1))
	}
	khoDoi := func(s uuid.UUID) string {
		return fmt.Sprintf(`Inventory inventory.changed %s {"skuId": "%s", "productId": "%s"}`, s, s, b.sp)
	}
	want := []string{khoDoi(s1), khoDoi(s1), khoDoi(s2),
		fmt.Sprintf(`FlashSaleCampaign flash_sale.campaign.ended %s {"campaignId": "%s", "affectedProductIds": ["%s"]}`, cd, cd, b.sp)}
	if got := b.outbox(); !slices.Equal(got, want) {
		t.Errorf("outbox:\n%s\nmuốn\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if got := b.phat.lay(); len(got) != 1 || got[0] != "campaign:"+cd.String()+" campaign_ended {campaignId:"+cd.String()+",endedAt:2026-11-14T03:04:05.678Z}" {
		t.Errorf("sự kiện %q", got)
	}
	// Dọn đúng chiến dịch này; chiến dịch kia còn cấu hình, suất, phòng chờ.
	con := b.khoaFlash()
	if len(con) != 3 || slices.ContainsFunc(con, func(k string) bool { return strings.Contains(k, cd.String()) }) {
		t.Errorf("khoá còn lại %q", con)
	}
	if b.redisLay("lock:flash-sale-don:"+cd.String()) != "<không có>" {
		t.Error("khoá dọn chưa nhả")
	}
	for _, tt := range []string{"ENDED", "CANCELLED", "DRAFT"} {
		b.chay(`UPDATE marketing.flash_sale_campaigns SET status = $2::text::marketing."FlashSaleCampaignStatus" WHERE id = $1`, cd, tt)
		b.khongDoi("kết thúc "+tt, func() (bool, error) { return l.KetThuc(t.Context(), cd) })
	}
	// Chưa mở lần nào mà đã quá giờ: vẫn trả đủ suất.
	s3 := b.sku(50)
	cd3 := b.chienDich("SCHEDULED", gioThu.Add(-time.Hour), gioThu, 10, s3)
	if ok, err := l.KetThuc(t.Context(), cd3); !ok || err != nil || b.kho(s3) != "50/0/0" || b.trangThai(cd3) != "ENDED" {
		t.Errorf("SCHEDULED: %v, %v, kho %s, %s", ok, err, b.kho(s3), b.trangThai(cd3))
	}
	// Không item nào.
	cd4 := b.chienDich("ACTIVE", gioThu.Add(-time.Hour), gioThu, 0)
	if ok, err := l.KetThuc(t.Context(), cd4); !ok || err != nil || b.demOutbox("flash_sale.campaign.ended", cd4) != 1 {
		t.Errorf("không item: %v, %v", ok, err)
	}
}

// ID-047: Redis chết lúc kết thúc thì kho vẫn chốt; dọn để nhịp sau.
func TestKetThuc_RedisChet(t *testing.T) {
	b := moBo(t)
	s := b.sku(50)
	cd := b.chienDich("PRE_WARMING", gioThu.Add(-time.Hour), gioThu, 10, s)
	l := b.lich()
	if ok, err := l.MoBan(t.Context(), cd); !ok || err != nil {
		t.Fatal(ok, err)
	}
	d := b.deps(func() time.Time { return gioThu })
	d.Redis = redisChet(t)
	ok, err := NewLich(d).KetThuc(t.Context(), cd)
	if !ok || err == nil || b.trangThai(cd) != "ENDED" || b.kho(s) != "50/0/0" {
		t.Errorf("%v, %v, %s, kho %s; muốn đã chốt kèm lỗi dọn", ok, err, b.trangThai(cd), b.kho(s))
	}
	if len(b.khoaFlash()) != 2 || b.phat.dem("campaign:") != 0 {
		t.Fatalf("khoá %q, sự kiện %q", b.khoaFlash(), b.phat.lay())
	}
	if ok, err := l.Don(t.Context(), cd); !ok || err != nil || len(b.khoaFlash()) != 0 || b.phat.dem("campaign:"+cd.String()+" campaign_ended") != 1 {
		t.Errorf("dọn: %v, %v, khoá %q, sự kiện %q", ok, err, b.khoaFlash(), b.phat.lay())
	}
	b.khongDoi("dọn lần hai", func() (bool, error) { return l.Don(t.Context(), cd) })
}

// Redis nhận kết nối mà không trả lời: không được giữ khoá chiến dịch trong lúc chờ, và
// kho vẫn chốt sau vài giây.
func TestKetThuc_RedisTreo(t *testing.T) {
	b := moBo(t)
	s := b.sku(50)
	cd := b.chienDich("ACTIVE", gioThu.Add(-time.Hour), gioThu, 10, s)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	d := b.deps(func() time.Time { return gioThu })
	d.Redis = goredis.NewClient(&goredis.Options{Addr: ln.Addr().String(), MaxRetries: -1, ContextTimeoutEnabled: true})
	defer func() { _ = d.Redis.Close() }()
	xong, bd := make(chan error, 1), time.Now()
	go func() {
		ok, err := NewLich(d).KetThuc(context.Background(), cd)
		if !ok {
			err = fmt.Errorf("chưa chốt: %w", err)
		} else {
			err = nil
		}
		xong <- err
	}()
	time.Sleep(700 * time.Millisecond)
	if _, err := b.pool.Exec(t.Context(), `SELECT 1 FROM marketing.flash_sale_campaigns WHERE id = $1 FOR SHARE NOWAIT`, cd); err != nil {
		t.Errorf("đang chờ Redis mà giữ khoá chiến dịch: %v", err)
	}
	b.cho("chốt kho", 8*time.Second, func() bool { return b.trangThai(cd) == "ENDED" })
	if err := <-xong; err != nil || b.kho(s) != "50/0/0" || time.Since(bd) > 12*time.Second {
		t.Errorf("%v, kho %s, mất %v", err, b.kho(s), time.Since(bd))
	}
}

// redisDay làm mọi lệnh ghi thêm bộ nhớ bị từ chối, như Redis noeviction đã đầy.
type redisDay struct{}

func (redisDay) DialHook(next goredis.DialHook) goredis.DialHook { return next }
func (redisDay) ProcessHook(next goredis.ProcessHook) goredis.ProcessHook {
	return func(ctx context.Context, cmd goredis.Cmder) error {
		if n := cmd.Name(); n == "set" || n == "setnx" || n == "zadd" {
			err := errOOM{}
			cmd.SetErr(err)
			return err
		}
		return next(ctx, cmd)
	}
}
func (redisDay) ProcessPipelineHook(next goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return next
}

type errOOM struct{}

func (errOOM) Error() string { return "OOM command not allowed when used memory > 'maxmemory'." }
func (errOOM) RedisError()   {}

// Redis đầy thì SET bị từ chối còn DEL thì không: dọn chính là thứ giải phóng bộ nhớ, nên
// không được dừng ở bước SET.
func TestDon_RedisDay(t *testing.T) {
	b := moBo(t)
	cd := b.chienDich("ENDED", gioThu.Add(-time.Hour), gioThu, 10, b.sku(50))
	b.redisDat(appredis.Keys.FlashCampaign(cd.String()), `{"status":"ACTIVE"}`)
	b.redisDat(appredis.Keys.FlashUserLimit(cd.String(), "u1", "s"), 1)
	d := b.deps(func() time.Time { return gioThu })
	opt := *b.rdb.Options()
	d.Redis = goredis.NewClient(&opt)
	defer func() { _ = d.Redis.Close() }()
	d.Redis.AddHook(redisDay{})
	if ok, err := NewLich(d).Don(t.Context(), cd); !ok || err != nil || len(b.khoaFlash()) != 0 || b.phat.dem("campaign:"+cd.String()+" campaign_ended") != 1 {
		t.Errorf("%v, %v, khoá %q, sự kiện %q", ok, err, b.khoaFlash(), b.phat.lay())
	}
}

// Redis đã gọi người và đặt vé nhưng câu trả lời không về: lượt sau phải báo cho đúng
// những người đó, không gọi thêm lô nào thay họ, và không báo hai lần.
func TestPhatVe_MatTraLoi(t *testing.T) {
	for _, luotSau := range []int64{0, 1} { // cùng lượt, hay lượt kế
		b := moBo(t)
		cd := b.chienDich("PRE_WARMING", gioThu, gioThu.Add(time.Hour), 10, b.sku(50))
		if ok, err := b.lich().MoBan(t.Context(), cd); !ok || err != nil {
			t.Fatal(ok, err)
		}
		b.xep(cd, "u1", "u2", "u3", "u4")
		d := b.deps(func() time.Time { return gioThu })
		opt := *b.rdb.Options()
		opt.MaxRetries = -1
		d.Redis = goredis.NewClient(&opt)
		h := &matTraLoi{}
		d.Redis.AddHook(h)
		l := NewLich(d)
		h.bat.Store(true)
		if _, err := l.PhatVe(t.Context(), cd, 0); err == nil || b.phat.dem("user:") != 0 {
			t.Fatalf("mất trả lời phải là lỗi: %v, %q", err, b.phat.lay())
		}
		h.bat.Store(false)
		if _, err := l.PhatVe(t.Context(), cd, luotSau); err != nil {
			t.Fatal(err)
		}
		want := 3
		if luotSau == 1 {
			want = 4 // lô cũ, rồi lô của lượt 1
		}
		if n := b.phat.dem("user:"); n != want {
			t.Errorf("lượt sau %d: báo %d người, muốn %d: %q", luotSau, n, want, b.phat.lay())
		}
		if _, err := l.PhatVe(t.Context(), cd, luotSau); err != nil || b.phat.dem("user:") != want {
			t.Errorf("báo lại lần nữa: %v, %q", err, b.phat.lay())
		}
		_ = d.Redis.Close()
	}
}

// matTraLoi: Redis làm xong lệnh EVAL/EVALSHA mà client thấy lỗi mạng.
type matTraLoi struct{ bat atomic.Bool }

func (*matTraLoi) DialHook(next goredis.DialHook) goredis.DialHook { return next }
func (h *matTraLoi) ProcessHook(next goredis.ProcessHook) goredis.ProcessHook {
	return func(ctx context.Context, cmd goredis.Cmder) error {
		err := next(ctx, cmd)
		if h.bat.Load() && err == nil && strings.HasPrefix(cmd.Name(), "eval") {
			err = errChet
			cmd.SetErr(err)
		}
		return err
	}
}
func (*matTraLoi) ProcessPipelineHook(next goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return next
}

// congMuon cộng suất như flash_compensate ngay trước lệnh xoá cấu hình, tức sau lượt quét.
type congMuon struct{ cauHinh, suat string }

func (congMuon) DialHook(next goredis.DialHook) goredis.DialHook { return next }
func (h congMuon) ProcessHook(next goredis.ProcessHook) goredis.ProcessHook {
	return func(ctx context.Context, cmd goredis.Cmder) error {
		if cmd.Name() == "del" && slices.Contains(cmd.Args(), any(h.cauHinh)) {
			if err := next(ctx, goredis.NewIntCmd(ctx, "incrby", h.suat, 1)); err != nil {
				return err
			}
		}
		return next(ctx, cmd)
	}
}
func (congMuon) ProcessPipelineHook(next goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return next
}

// Lượt trả suất đọc cấu hình lúc còn ACTIVE rồi chậm: INCRBY tới sau khi khoá suất đã bị
// quét đi, tạo ra một khoá không hạn. Dọn xong không được để nó lại.
func TestDon_CongSuatMuon(t *testing.T) {
	b := moBo(t)
	s := b.sku(50)
	cd := b.chienDich("ENDED", gioThu.Add(-time.Hour), gioThu, 10, s)
	kSuat := appredis.Keys.FlashStock(cd.String(), s.String())
	b.redisDat(appredis.Keys.FlashCampaign(cd.String()), `{"status":"ACTIVE"}`)
	b.redisDat(kSuat, 3)
	d := b.deps(func() time.Time { return gioThu })
	opt := *b.rdb.Options()
	d.Redis = goredis.NewClient(&opt)
	defer func() { _ = d.Redis.Close() }()
	d.Redis.AddHook(congMuon{appredis.Keys.FlashCampaign(cd.String()), kSuat})
	if ok, err := NewLich(d).Don(t.Context(), cd); !ok || err != nil || len(b.khoaFlash()) != 0 {
		t.Errorf("%v, %v, khoá %q", ok, err, b.khoaFlash())
	}
}

// Hơn một lô DEL và hơn một trang SCAN.
func TestDon_NhieuKhoa(t *testing.T) {
	b := moBo(t)
	cd := b.chienDich("ENDED", gioThu.Add(-time.Hour), gioThu, 0)
	pipe := b.rdb.Pipeline()
	for i := range 1500 {
		pipe.Set(t.Context(), appredis.Keys.FlashUserLimit(cd.String(), fmt.Sprint("u", i), "s"), 1, 0)
	}
	pipe.Set(t.Context(), appredis.Keys.FlashCampaign(cd.String()), `{"status":"ACTIVE"}`, time.Hour)
	if _, err := pipe.Exec(t.Context()); err != nil {
		t.Fatal(err)
	}
	if ok, err := b.lich().Don(t.Context(), cd); !ok || err != nil || len(b.khoaFlash()) != 0 {
		t.Errorf("%v, %v, còn %d khoá", ok, err, len(b.khoaFlash()))
	}
}

// Hai phiên cùng gọi một việc: đúng một bên làm.
func TestViec_HaiBenCungLuc(t *testing.T) {
	b := moBo(t)
	for i := range 10 {
		s := b.sku(50)
		cd := b.chienDich("SCHEDULED", gioThu, gioThu.Add(time.Hour), 10, s)
		for _, viec := range []func(*Lich, context.Context, uuid.UUID) (bool, error){(*Lich).NapSan, (*Lich).MoBan, (*Lich).KetThuc} {
			var wg sync.WaitGroup
			kq := make([]bool, 4)
			for j := range kq {
				wg.Go(func() {
					ok, err := viec(b.lich(), t.Context(), cd)
					if err != nil {
						t.Error(err)
					}
					kq[j] = ok
				})
			}
			wg.Wait()
			if n := len(slices.DeleteFunc(kq, func(x bool) bool { return !x })); n != 1 {
				t.Fatalf("vòng %d: %d bên cùng làm", i, n)
			}
		}
		if b.kho(s) != "50/0/0" || b.demOutbox("flash_sale.campaign.activated", cd) != 1 || b.demOutbox("flash_sale.campaign.ended", cd) != 1 ||
			b.phat.dem("campaign:"+cd.String()+" campaign_ended") != 1 {
			t.Fatalf("vòng %d: kho %s, sự kiện %q", i, b.kho(s), b.phat.lay())
		}
	}
}

func TestCauHinh_DocDuocBangNest(t *testing.T) { // Lua và Nest đọc bằng JSON.parse
	b := moBo(t)
	cd := b.chienDich("SCHEDULED", gioThu, gioThu.Add(time.Hour), 0)
	if ok, err := b.lich().NapSan(t.Context(), cd); !ok || err != nil {
		t.Fatal(ok, err)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(b.redisLay(appredis.Keys.FlashCampaign(cd.String()))), &m); err != nil || fmt.Sprint(m["items"]) != "[]" {
		t.Errorf("%v, %v", m, err)
	}
}

// Redis không còn cấu hình lúc kết thúc (chưa kịp nạp, hay mất dữ liệu giữa lúc bán):
// người đang xem vẫn được báo, và khoá còn sót (hạn mức không có hạn) vẫn được dọn.
func TestKetThuc_KhongConCauHinh(t *testing.T) {
	for _, tt := range []string{"SCHEDULED", "PRE_WARMING", "ACTIVE"} {
		b := moBo(t)
		cd := b.chienDich(tt, gioThu.Add(-time.Hour), gioThu, 10, b.sku(50))
		b.redisDat(appredis.Keys.FlashUserLimit(cd.String(), "u1", "s1"), 1)
		if ok, err := b.lich().KetThuc(t.Context(), cd); !ok || err != nil {
			t.Fatal(ok, err)
		}
		if n := b.phat.dem("campaign:" + cd.String() + " campaign_ended"); n != 1 || len(b.khoaFlash()) != 0 {
			t.Errorf("%s: %d campaign_ended, khoá %q", tt, n, b.khoaFlash())
		}
	}
}
