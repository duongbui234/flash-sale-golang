package flashsale

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

// quanTri dựng lớp ghi trên db (nil ⇒ pool của fixture) và đồng hồ now (nil ⇒ giờ thật).
func (b *bo) quanTri(db *pgxpool.Pool, now func() time.Time) *quanTri {
	b.t.Helper()
	d := b.deps(now)
	if db == nil {
		db = b.pool
	}
	au := audit.New(b.pool, d.Now, d.Logger)
	b.t.Cleanup(func() {
		if err := au.Cho(context.Background()); err != nil {
			b.t.Error(err)
		}
	})
	return &quanTri{db: db, kho: newKhoFlash(d), audit: au, han: pg.HanTxTheoEnv("test"), log: d.Logger}
}

func them(sku uuid.UUID, suat int64) themItem {
	return themItem{skuID: sku.String(), gia: decimal.NewFromInt(900), suat: suat}
}

// ma là mã lỗi của Nest trong err; "" khi thành công, "500" khi là lỗi nội bộ.
func ma(err error) string {
	var l loi
	switch {
	case err == nil:
		return ""
	case errors.As(err, &l):
		return l.ma
	}
	return "500: " + err.Error()
}

// anhGhi chụp mọi thứ quản trị ghi.
func (b *bo) anhGhi() string {
	b.t.Helper()
	var s string
	b.quet(`SELECT coalesce((SELECT string_agg(t::text, ';' ORDER BY id) FROM marketing.flash_sale_campaigns t), '') ||
		coalesce((SELECT string_agg(t::text, ';' ORDER BY id) FROM marketing.flash_sale_items t), '') ||
		coalesce((SELECT string_agg(t::text, ';' ORDER BY id) FROM catalog.inventories t), '') ||
		coalesce((SELECT string_agg(t::text, ';' ORDER BY id) FROM platform.outbox_events t), '')`, nil, &s)
	return s
}

// batBien: tổng ba ngăn kho bằng ngân sách ban đầu, không số nào âm, và giữ chỗ bằng tổng
// suất chưa bán của chiến dịch chưa ENDED, chưa CANCELLED.
func (b *bo) batBien(nganSach int, skus ...uuid.UUID) {
	b.t.Helper()
	for _, s := range skus {
		var x, y, z, giu int
		b.quet(`SELECT flash_sale_stock, flash_sale_reserved, flash_sale_sold FROM catalog.inventories WHERE sku_id = $1`, []any{s}, &x, &y, &z)
		b.quet(`SELECT coalesce(sum(i.allocated_stock - i.sold_count), 0)::int FROM marketing.flash_sale_items i
			JOIN marketing.flash_sale_campaigns c ON c.id = i.campaign_id WHERE i.sku_id = $1 AND c.status NOT IN ('ENDED', 'CANCELLED')`, []any{s}, &giu)
		if x < 0 || y < 0 || z < 0 || x+y+z != nganSach || y != giu {
			b.t.Fatalf("SKU %s: %d/%d/%d, ngân sách %d, item giữ %d\n%s", s, x, y, z, nganSach, giu, b.nhat)
		}
	}
}

// Review Focus 2: lỗi ở item bất kỳ thì cả lượt ROLLBACK, kể cả kho và outbox.
func TestThemItem_LoiOItemThuHai(t *testing.T) {
	b := moBo(t)
	s1, s2 := b.sku(50), b.sku(50)
	cd := b.chienDich("DRAFT", gio(time.Hour), gio(2*time.Hour), 0)
	q := b.quanTri(nil, nil)
	truoc := b.anhGhi()
	for _, c := range []struct {
		ten, ma string
		ds      []themItem
	}{
		{"SKU lặp trong một thân", "FLASH_SALE_ITEM_DUPLICATE", []themItem{them(s1, 1), them(s1, 1)}},
		{"ngân sách thiếu", "FLASH_SALE_STOCK_INSUFFICIENT", []themItem{them(s1, 1), them(s2, 51)}},
		{"SKU không có", "FLASH_SALE_SKU_NOT_FOUND", []themItem{them(s1, 1), them(uuid.New(), 1)}},
		{"mảng lồng", "500", []themItem{them(s1, 1), {hong: true}}},
		{"số vượt int32", "500", []themItem{them(s1, 1), them(s2, 1<<31)}},
	} {
		_, err := q.ThemItem(t.Context(), cd, cd.String(), c.ds)
		if !strings.HasPrefix(ma(err), c.ma) {
			t.Errorf("%s: %q, muốn %s", c.ten, ma(err), c.ma)
		}
		if sau := b.anhGhi(); sau != truoc {
			t.Fatalf("%s: lỗi mà vẫn ghi", c.ten)
		}
	}
}

// Review Focus 2: hai chiến dịch giành một ngân sách, và bấm đúp một thân.
func TestThemItem_TranhNhau(t *testing.T) {
	b := moBo(t)
	q := b.quanTri(nil, nil)
	for vong := range 20 {
		s := b.sku(10)
		cd1 := b.chienDich("DRAFT", gio(time.Hour), gio(2*time.Hour), 0)
		cd2 := b.chienDich("DRAFT", gio(time.Hour), gio(2*time.Hour), 0)
		for _, c := range []struct {
			ten, thua string
			hai       [2]uuid.UUID
			suat      int64
		}{
			{"hai chiến dịch", "FLASH_SALE_STOCK_INSUFFICIENT", [2]uuid.UUID{cd1, cd2}, 7},
			{"bấm đúp", "FLASH_SALE_ITEM_DUPLICATE", [2]uuid.UUID{cd1, cd1}, 1},
		} {
			if c.ten == "bấm đúp" {
				s = b.sku(10)
			}
			var kq [2]string
			var wg sync.WaitGroup
			for i, cd := range c.hai {
				wg.Go(func() {
					_, err := q.ThemItem(context.Background(), cd, cd.String(), []themItem{them(s, c.suat)})
					kq[i] = ma(err)
				})
			}
			wg.Wait()
			slices.Sort(kq[:])
			if kq != [2]string{"", c.thua} {
				t.Fatalf("vòng %d, %s: %q", vong, c.ten, kq)
			}
			b.batBien(10, s)
		}
	}
}

func TestTao_SlugTrungCungLuc(t *testing.T) {
	b := moBo(t)
	q := b.quanTri(nil, nil)
	in := taoCD{ten: "Sale", slug: "trung", batDau: gio(time.Hour), ketThuc: gio(2 * time.Hour), toiDa: 1, lo: 50, nhipMs: 5000}
	admin := b.nguoi()
	var kq [20]string
	var wg sync.WaitGroup
	for i := range kq {
		wg.Go(func() { _, err := q.Tao(context.Background(), admin, in, audit.Nguon{}); kq[i] = ma(err) })
	}
	wg.Wait()
	dem := map[string]int{}
	for _, m := range kq {
		dem[m]++
	}
	if dem[""] != 1 || dem["FLASH_SALE_SLUG_DUPLICATE"] != 19 {
		t.Errorf("%v", dem)
	}
}

func TestLenLich_Bien5Phut(t *testing.T) {
	b := moBo(t)
	q := b.quanTri(nil, func() time.Time { return gioThu })
	for lech, want := range map[time.Duration]string{-time.Millisecond: "FLASH_SALE_SCHEDULE_TOO_SOON", 0: "", time.Millisecond: ""} {
		cd := b.chienDich("DRAFT", gioThu.Add(5*time.Minute+lech), gioThu.Add(time.Hour), 1, b.sku(5))
		if _, err := q.LenLich(t.Context(), cd, cd.String(), audit.Nguon{}); ma(err) != want {
			t.Errorf("5 phút %+v: %q, muốn %q", lech, ma(err), want)
		}
	}
}

// Giờ mở hay giờ đóng từ năm 10000: Prisma đọc ra Invalid Date, BullMQ không nhận delay
// NaN, nên Nest ra 500 và chiến dịch còn DRAFT (đã gọi Nest b3212fc thật, 2026-12-26).
func TestLenLich_Nam10000_500(t *testing.T) {
	b := moBo(t)
	q := b.quanTri(nil, func() time.Time { return gioThu })
	xa := time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
	for ten, g := range map[string][2]time.Time{"giờ đóng": {gioThu.Add(time.Hour), xa}, "cả hai": {xa, xa.Add(time.Hour)}} {
		cd := b.chienDich("DRAFT", g[0], g[1], 1, b.sku(5))
		truoc := b.anhGhi()
		if _, err := q.LenLich(t.Context(), cd, cd.String(), audit.Nguon{}); !strings.HasPrefix(ma(err), "500") {
			t.Errorf("%s: %q, muốn 500", ten, ma(err))
		}
		if b.anhGhi() != truoc {
			t.Errorf("%s: lượt hỏng vẫn ghi", ten)
		}
	}
}

// Sửa chờ lượt đang giữ khoá rồi thấy trạng thái mới; chiến dịch đang bán thì trả lời ngay,
// không xếp hàng sau lượt mua đang giữ FOR SHARE.
func TestSua_KhoaChienDich(t *testing.T) {
	b := moBo(t)
	q := b.quanTri(nil, nil)
	ten := "Tên mới"
	for _, c := range []struct {
		trangThai, khoa, want string
		cho                   bool
	}{{"DRAFT", "UPDATE", "FLASH_SALE_UPDATE_NOT_DRAFT", true}, {"ACTIVE", "SHARE", "FLASH_SALE_UPDATE_NOT_DRAFT", false}} {
		cd := b.chienDich(c.trangThai, gio(time.Hour), gio(2*time.Hour), 0)
		tx, err := b.pool.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(t.Context(), `SELECT 1 FROM marketing.flash_sale_campaigns WHERE id = $1 FOR `+c.khoa, cd); err != nil {
			t.Fatal(err)
		}
		ra := make(chan string, 1)
		go func() {
			_, err := q.Sua(context.Background(), cd, cd.String(), suaCD{ten: &ten})
			ra <- ma(err)
		}()
		var kq string
		select {
		case kq = <-ra:
			if c.cho {
				t.Errorf("%s: không chờ khoá, trả %q", c.trangThai, kq)
			}
		case <-time.After(500 * time.Millisecond):
			if !c.cho {
				t.Errorf("%s: chờ khoá của lượt mua", c.trangThai)
			}
			if _, err := tx.Exec(t.Context(), `UPDATE marketing.flash_sale_campaigns SET status = 'SCHEDULED' WHERE id = $1`, cd); err != nil {
				t.Fatal(err)
			}
		}
		if err := tx.Commit(t.Context()); err != nil {
			t.Fatal(err)
		}
		if kq == "" {
			kq = <-ra
		}
		if kq != c.want {
			t.Errorf("%s: %q, muốn %q", c.trangThai, kq, c.want)
		}
	}
}

// Review Focus 3 và spec §8: admin bấm ngẫu nhiên chồng nhau trên 3 chiến dịch chung 4 SKU.
func TestQuanTri_ChongNhau(t *testing.T) {
	b := moBo(t)
	q := b.quanTri(nil, nil)
	hat := rand.Uint64()
	t.Logf("hạt giống %d", hat)
	rng := rand.New(rand.NewPCG(hat, 1))
	skus := []uuid.UUID{b.sku(100), b.sku(100), b.sku(100), b.sku(100)}
	moi := func() uuid.UUID { return b.chienDich("DRAFT", gio(time.Hour), gio(2*time.Hour), 0) }
	cds := []uuid.UUID{moi(), moi(), moi()}
	ten := "Đổi"
	thanhCong := map[string]int{}
	var khoa sync.Mutex
	for vong := range 200 {
		var wg sync.WaitGroup
		for range 8 {
			cd, lam, sku := cds[rng.IntN(len(cds))], rng.IntN(10), rng.Perm(len(skus))
			suat := int64(1 + rng.IntN(20))
			wg.Go(func() {
				ctx, chu := context.Background(), cd.String()
				var err error
				var viec string
				switch {
				case lam == 0:
					viec, err = "sửa", func() error { _, e := q.Sua(ctx, cd, chu, suaCD{ten: &ten}); return e }()
				case lam <= 4:
					viec, err = "thêm", func() error {
						_, e := q.ThemItem(ctx, cd, chu, []themItem{them(skus[sku[0]], suat), them(skus[sku[1]], suat)})
						return e
					}()
				case lam <= 6:
					var item uuid.UUID
					e := b.pool.QueryRow(ctx, `SELECT id FROM marketing.flash_sale_items WHERE campaign_id = $1 LIMIT 1`, cd).Scan(&item)
					if errors.Is(e, pgx.ErrNoRows) {
						return
					}
					viec, err = "xoá", q.XoaItem(ctx, cd, chu, item.String())
				case lam == 7:
					viec, err = "lên lịch", func() error { _, e := q.LenLich(ctx, cd, chu, audit.Nguon{}); return e }()
				default:
					viec, err = "huỷ", func() error { _, e := q.Huy(ctx, cd, chu, audit.Nguon{}); return e }()
				}
				if m := ma(err); strings.HasPrefix(m, "500") {
					t.Errorf("vòng %d, %s: %s", vong, viec, m)
				} else if m == "" {
					khoa.Lock()
					thanhCong[viec]++
					khoa.Unlock()
				}
			})
		}
		wg.Wait()
		b.batBien(100, skus...)
		for i, cd := range cds {
			if tt := b.trangThai(cd); tt == "CANCELLED" || tt == "SCHEDULED" && rng.IntN(3) == 0 {
				cds[i] = moi()
			}
		}
	}
	t.Logf("lượt thành công: %v", thanhCong)
	for _, viec := range []string{"sửa", "thêm", "xoá", "lên lịch", "huỷ"} {
		if thanhCong[viec] < 5 {
			t.Errorf("%s chỉ thành công %d lần: test không đi qua đường đó", viec, thanhCong[viec])
		}
	}
}

// chanCommit làm COMMIT hỏng: lượt nạp sẵn đã ghi Redis mà DB vẫn SCHEDULED.
type chanCommit struct{}

func (chanCommit) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	if !strings.EqualFold(d.SQL, "commit") {
		return ctx
	}
	ctx, huy := context.WithCancel(ctx)
	huy()
	return ctx
}
func (chanCommit) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// Review Focus 1: huỷ đúng lúc bộ chạy lịch nạp sẵn.
func TestHuy_DungLucNapSan(t *testing.T) {
	b := moBo(t)
	now := func() time.Time { return gioThu }
	q, l := b.quanTri(nil, now), NewLich(b.deps(now))
	moi := func() (uuid.UUID, uuid.UUID) {
		s := b.sku(50)
		return b.chienDich("SCHEDULED", gioThu.Add(4*time.Minute), gioThu.Add(time.Hour), 10, s), s
	}
	dem := map[string]int{}
	for vong := range 50 {
		cd, s := moi()
		var errHuy error
		var wg sync.WaitGroup
		nap := func() {
			if _, err := l.lamViecToiHan(context.Background(), cd); err != nil {
				t.Errorf("vòng %d: nạp sẵn: %v", vong, err)
			}
		}
		huy := func() { _, errHuy = q.Huy(context.Background(), cd, cd.String(), audit.Nguon{}) }
		hai := []func(){nap, huy}
		if vong%2 == 1 {
			hai = []func(){huy, nap}
		}
		wg.Go(hai[0])
		time.Sleep(time.Duration(vong%5) * 300 * time.Microsecond)
		wg.Go(hai[1])
		wg.Wait()
		tt, m := b.trangThai(cd), ma(errHuy)
		dem[tt]++
		switch {
		case tt == "CANCELLED" && m == "" && b.kho(s) == "50/0/0" && b.redisLay(appredis.Keys.FlashCampaign(cd.String())) == "<không có>":
		case tt == "PRE_WARMING" && m == "INVALID_FLASH_SALE_CAMPAIGN_TRANSITION" && b.kho(s) == "40/10/0":
		default:
			t.Fatalf("vòng %d: %s, huỷ %q, kho %s", vong, tt, m, b.kho(s))
		}
	}
	t.Logf("kết cục: %v", dem)
	if dem["CANCELLED"] == 0 || dem["PRE_WARMING"] == 0 {
		t.Errorf("chỉ gặp một thứ tự: %v", dem)
	}

	// Nạp sẵn hỏng ở COMMIT rồi admin huỷ: khoá còn lại đều có hạn và không cho mua.
	cd, s := moi()
	cfg := b.pool.Config().Copy()
	cfg.ConnConfig.Tracer, cfg.MinConns = chanCommit{}, 0
	p, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	d := b.deps(now)
	d.DB = p
	if _, err := NewLich(d).lamViecToiHan(t.Context(), cd); err == nil || b.trangThai(cd) != "SCHEDULED" {
		t.Fatalf("COMMIT phải hỏng: %v, %s", err, b.trangThai(cd))
	}
	if _, err := q.Huy(t.Context(), cd, cd.String(), audit.Nguon{}); err != nil || b.kho(s) != "50/0/0" {
		t.Fatal(err, b.kho(s))
	}
	var sot int
	for _, k := range b.khoaFlash() {
		if !strings.Contains(k, cd.String()) {
			continue
		}
		sot++
		if b.ttl(k) <= 0 {
			t.Errorf("khoá %s không có hạn", k)
		}
	}
	if sot == 0 {
		t.Error("ca này không để lại khoá nào: không kiểm được gì")
	}
	var ch struct{ Status string }
	if v := b.redisLay(appredis.Keys.FlashCampaign(cd.String())); v != "<không có>" {
		if err := json.Unmarshal([]byte(v), &ch); err != nil || ch.Status == "ACTIVE" {
			t.Errorf("cấu hình còn lại cho mua: %s", v)
		}
	}
}

// Review Focus 3: thêm và huỷ với SKU gửi giảm dần, chen với giữ kho của checkout (giỏ một
// shop: SKU tăng dần), và hai chiến dịch chung SKU huỷ cùng lúc. Không lượt nào deadlock.
func TestKhoaCheo(t *testing.T) {
	b := moBo(t)
	q := b.quanTri(nil, nil)
	var skus []uuid.UUID
	for range 10 {
		skus = append(skus, b.sku(100))
	}
	slices.SortFunc(skus, func(a, c uuid.UUID) int { return strings.Compare(a.String(), c.String()) })
	giam := func() (ds []themItem) {
		for i := len(skus) - 1; i >= 0; i-- {
			ds = append(ds, them(skus[i], 1))
		}
		return ds
	}
	datHang := func(ctx context.Context) error {
		return pgx.BeginFunc(ctx, b.pool, func(tx pgx.Tx) error {
			for _, s := range skus {
				for _, so := range []int{1, -1} { // giữ rồi nhả: kho thường không đổi qua các vòng
					if _, err := tx.Exec(ctx, `UPDATE catalog.inventories SET reserved_stock = reserved_stock + $2 WHERE sku_id = $1`, s, so); err != nil {
						return err
					}
				}
			}
			return nil
		})
	}
	chay := func(vong int, viec ...func(context.Context) error) {
		var wg sync.WaitGroup
		for i, f := range viec {
			wg.Go(func() {
				if err := f(context.Background()); err != nil {
					t.Errorf("vòng %d, việc %d: %v", vong, i, err)
				}
			})
		}
		wg.Wait()
	}
	themVao := func(cd uuid.UUID, ds []themItem) func(context.Context) error {
		return func(ctx context.Context) error { _, err := q.ThemItem(ctx, cd, cd.String(), ds); return err }
	}
	huy := func(cd uuid.UUID) func(context.Context) error {
		return func(ctx context.Context) error { _, err := q.Huy(ctx, cd, cd.String(), audit.Nguon{}); return err }
	}
	for vong := range 100 {
		moi := func() uuid.UUID { return b.chienDich("DRAFT", gio(time.Hour), gio(2*time.Hour), 0) }
		cd1, cd2 := moi(), moi()
		chay(vong, themVao(cd1, giam()), datHang, datHang)
		tang := giam()
		slices.Reverse(tang)
		chay(vong, themVao(cd2, tang))
		chay(vong, huy(cd1), huy(cd2), datHang)
		if t.Failed() {
			t.FailNow()
		}
		b.batBien(100, skus...)
	}
}

// Review Focus 4: lên lịch từ Go rồi bộ chạy lịch thật đưa chiến dịch tới ENDED, không có
// job BullMQ nào; ba delay trong nhật ký bằng đúng ba mốc của viecCua.
func TestLenLich_TuChay(t *testing.T) {
	b := moBo(t)
	luc := time.Now().UTC().Add(-6 * time.Minute).Truncate(time.Millisecond) // đồng hồ admin chậm: đủ 5 phút báo trước
	q := b.quanTri(nil, func() time.Time { return luc })
	s := b.sku(50)
	mo, ket := gio(time.Second), gio(3*time.Second)
	cd := b.chienDich("DRAFT", mo, ket, 10, s)
	chu := strings.ToUpper(cd.String())
	kq, err := q.LenLich(t.Context(), cd, chu, audit.Nguon{})
	if err != nil || *kq != (ketQuaCD{CampaignID: chu, Status: "SCHEDULED"}) {
		t.Fatal(kq, err)
	}
	if err := q.audit.Cho(t.Context()); err != nil {
		t.Fatal(err)
	}
	var tre string
	b.quet(`SELECT new_value::text FROM platform.audit_logs WHERE action = 'flash_sale.campaign.scheduled' AND entity_id = $1`, []any{chu}, &tre)
	var got map[string]int64
	if err := json.Unmarshal([]byte(tre), &got); err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprint(mo.Add(-napTruoc).Sub(luc).Milliseconds(), mo.Sub(luc).Milliseconds(), ket.Sub(luc).Milliseconds())
	if fmt.Sprint(got["preWarmDelay"], got["activateDelay"], got["endDelay"]) != want {
		t.Errorf("delay %s, muốn %s", tre, want)
	}
	b.chayLich(1, nil)
	b.cho("kết thúc", 10*time.Second, func() bool { return b.trangThai(cd) == "ENDED" })
	if b.demOutbox("flash_sale.campaign.activated", cd) != 1 || b.kho(s) != "50/0/0" {
		t.Errorf("outbox %q, kho %s", b.outbox(), b.kho(s))
	}
	if ds, err := b.rdb.Keys(t.Context(), "bull:*").Result(); err != nil || len(ds) != 0 {
		t.Errorf("khoá BullMQ %v, %v", ds, err)
	}
}
