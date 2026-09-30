package search

// Unit test của bộ ghi search_log (spec SP1 §13.B "search_log"; S46, S53;
// KS1d Sr §6, C5): dòng ghi, context tách khỏi request, lỗi bị nuốt kèm warn,
// và việc chờ goroutine ghi ở pha drain của lifecycle. Store giả không chạm
// Postgres; search_log_integration_test.go chạy INSERT thật.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
)

// khoLogGia ghi lại mỗi lần themSearchLog: dòng, ctx và ctx.Err() lúc gọi.
// mo khác nil thì mỗi lần gọi chờ một token trên mo trước khi trả loi; xong
// nhận tên dòng (query) khi lần gọi đó trả về.
type khoLogGia struct {
	mu     sync.Mutex
	dong   []dongSearchLog
	ctx    []context.Context
	errLuc []error
	loi    error
	batDau chan string
	mo     chan struct{}
	xong   chan string
}

func (k *khoLogGia) themSearchLog(ctx context.Context, d dongSearchLog) error {
	k.mu.Lock()
	k.dong = append(k.dong, d)
	k.ctx = append(k.ctx, ctx)
	k.errLuc = append(k.errLuc, ctx.Err())
	k.mu.Unlock()
	if k.batDau != nil {
		k.batDau <- d.query
	}
	if k.mo != nil {
		<-k.mo
	}
	if k.xong != nil {
		defer func() { k.xong <- d.query }()
	}
	return k.loi
}

// moiGhiThu: bộ ghi trên kho giả, log JSON vào bộ đệm, đồng hồ giả gio.
func moiGhiThu(kho khoSearchLog, gio time.Time) (*ghiSearchLog, *bytes.Buffer) {
	var buf bytes.Buffer
	g := moiGhiSearchLog(kho, slog.New(slog.NewJSONHandler(&buf, nil)))
	g.gio = func() time.Time { return gio }
	return g, &buf
}

// choXong: cho với trần 3 s (test đỏ nhanh thay vì treo).
func choXong(t *testing.T, g *ghiSearchLog) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := g.cho(ctx); err != nil {
		t.Fatalf("cho: %v", err)
	}
}

// Dòng ghi: q nguyên văn, filters_hash của DTO, result_count = số item,
// source 'search-bar', created_at = giờ UTC của đồng hồ app cắt về mili giây
// (đồng hồ giả ở +07 với phần nano 987654321 ⇒ .987 UTC).
func TestGhiSearchLog_DongGhi(t *testing.T) {
	gio := time.Date(2026, 10, 1, 7, 30, 15, 987654321, time.FixedZone("ICT", 7*3600))
	kho := &khoLogGia{}
	g, buf := moiGhiThu(kho, gio)
	d := timKiemDTO{Q: "  soap  ", Category: conTro(""), ShopID: conTro("abc"), IsFlashSale: conTro(true),
		Sort: "price_asc", Cursor: conTro("WzFd"), Limit: 7}
	g.ghi(context.Background(), d, 7)
	choXong(t, g)

	muon := dongSearchLog{
		query:       "  soap  ",
		filtersHash: filtersHash(d),
		resultCount: 7,
		source:      "search-bar",
		createdAt:   time.Date(2026, 10, 1, 0, 30, 15, 987000000, time.UTC),
	}
	if len(kho.dong) != 1 || kho.dong[0] != muon {
		t.Fatalf("dòng ghi = %+v, muốn [%+v]", kho.dong, muon)
	}
	if kho.dong[0].createdAt.Location() != time.UTC {
		t.Errorf("created_at ở múi %v, muốn UTC (pgx gửi giờ treo tường)", kho.dong[0].createdAt.Location())
	}
	if buf.Len() != 0 {
		t.Errorf("ghi thành công mà có log: %s", buf.String())
	}
}

type khoaCtxThu struct{}

// Goroutine chạy dưới WithTimeout(WithoutCancel(ctx), 5 s): request đã huỷ
// (client ngắt, handler trả về) vẫn ghi; giữ giá trị của request; hạn 5 s
// đếm từ lúc ghi; ctx bị huỷ sau khi ghi xong (không rò timer).
func TestGhiSearchLog_CtxTachKhoiRequest(t *testing.T) {
	kho := &khoLogGia{}
	g, _ := moiGhiThu(kho, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC))
	if g.han != 5*time.Second {
		t.Fatalf("han = %v, muốn 5s (spec §13.B)", g.han)
	}
	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), khoaCtxThu{}, "req-1"))
	cancel()
	truoc := time.Now()
	g.ghi(ctx, timKiemDTO{Q: "soap", Sort: "relevance", Limit: 24}, 0)
	choXong(t, g)

	if len(kho.ctx) != 1 {
		t.Fatalf("themSearchLog gọi %d lần, muốn 1", len(kho.ctx))
	}
	c := kho.ctx[0]
	if kho.errLuc[0] != nil {
		t.Errorf("ctx lúc ghi đã xong (%v): request huỷ không được làm mất dòng search_log", kho.errLuc[0])
	}
	if v, _ := c.Value(khoaCtxThu{}).(string); v != "req-1" {
		t.Errorf("ctx mất giá trị của request: %q", v)
	}
	han, co := c.Deadline()
	if !co || han.Before(truoc.Add(5*time.Second)) || han.After(time.Now().Add(5*time.Second)) {
		t.Errorf("hạn = %v (có: %v), muốn 5 s kể từ lúc ghi", han, co)
	}
	if c.Err() == nil {
		t.Error("ctx của lần ghi chưa bị huỷ sau khi ghi xong")
	}
}

// Lỗi ghi (chưa có partition, DB sập, hết hạn) bị nuốt: đúng một warn
// `Failed to write search_log: <msg>` như Nest (search-log.service.ts:48-50).
func TestGhiSearchLog_LoiBiNuotVaCanhBao(t *testing.T) {
	const msg = `ERROR: no partition of relation "search_log" found for row (SQLSTATE 23514)`
	kho := &khoLogGia{loi: errors.New(msg)}
	g, buf := moiGhiThu(kho, time.Date(2026, 9, 30, 12, 0, 0, 0, time.UTC))
	g.ghi(context.Background(), timKiemDTO{Q: "soap", Sort: "relevance", Limit: 24}, 3)
	g.ghi(context.Background(), timKiemDTO{Q: "bronze", Sort: "relevance", Limit: 3}, 0)
	choXong(t, g)

	muon := []string{"Failed to write search_log: " + msg, "Failed to write search_log: " + msg}
	if got := canhBao(t, buf); !slices.Equal(got, muon) {
		t.Errorf("warn = %q, muốn %q", got, muon)
	}
	if got := strings.Count(buf.String(), "\n"); got != 2 {
		t.Errorf("có %d dòng log, muốn 2 (chỉ hai warn):\n%s", got, buf.String())
	}
}

// Fire-and-forget: ghi trả về ngay khi INSERT còn treo; cho chờ đúng những lần
// ghi đang chạy, ctx xong trước thì trả lỗi bọc ctx.Err() kèm số lần còn lại.
func TestGhiSearchLog_ChoGoroutineGhi(t *testing.T) {
	kho := &khoLogGia{batDau: make(chan string, 4), mo: make(chan struct{})}
	g, _ := moiGhiThu(kho, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC))

	daHuy, huy := context.WithCancel(context.Background())
	huy()
	if err := g.cho(daHuy); err != nil {
		t.Fatalf("chưa có lần ghi nào: cho = %v, muốn nil ngay cả khi ctx đã huỷ", err)
	}

	// ghi trả về ngay dù INSERT còn treo: Nest không await searchLog.log.
	trongTran(t, time.Second, func() struct{} {
		g.ghi(context.Background(), timKiemDTO{Q: "a", Sort: "relevance", Limit: 24}, 1)
		g.ghi(context.Background(), timKiemDTO{Q: "b", Sort: "relevance", Limit: 24}, 1)
		return struct{}{}
	})
	<-kho.batDau
	<-kho.batDau

	err, _ := trongTran(t, time.Second, func() error { return g.cho(daHuy) })
	if !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "còn 2 lần ghi chưa xong") {
		t.Errorf("hai lần ghi đang treo, ctx đã huỷ: cho = %v, muốn lỗi context.Canceled `còn 2 lần ghi chưa xong`", err)
	}
	quaHan, huy2 := context.WithDeadline(context.Background(), time.Unix(0, 0))
	defer huy2()
	if err, _ := trongTran(t, time.Second, func() error { return g.cho(quaHan) }); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("ctx quá hạn: cho = %v, muốn context.DeadlineExceeded", err)
	}

	kho.mo <- struct{}{}
	kho.mo <- struct{}{}
	choXong(t, g)
	if err := g.cho(daHuy); err != nil {
		t.Errorf("mọi lần ghi đã xong: cho = %v, muốn nil", err)
	}
}

// Lần ghi bắt đầu trong lúc cho đang chờ cũng được chờ (request còn bay ở pha
// 2 vẫn gọi ghi); dùng lại bộ ghi sau khi cho đã trả về.
func TestGhiSearchLog_GhiTrongLucDangCho(t *testing.T) {
	kho := &khoLogGia{batDau: make(chan string, 4), mo: make(chan struct{}), xong: make(chan string, 4)}
	g, _ := moiGhiThu(kho, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC))

	g.ghi(context.Background(), timKiemDTO{Q: "a", Sort: "relevance", Limit: 24}, 1)
	<-kho.batDau
	kq := make(chan error, 1)
	go func() { kq <- g.cho(context.Background()) }()
	g.ghi(context.Background(), timKiemDTO{Q: "b", Sort: "relevance", Limit: 24}, 1)
	<-kho.batDau

	kho.mo <- struct{}{}
	<-kho.xong
	select {
	case err := <-kq:
		t.Fatalf("cho trả về (%v) khi lần ghi thứ hai còn chạy", err)
	case <-time.After(50 * time.Millisecond):
	}
	kho.mo <- struct{}{}
	select {
	case err := <-kq:
		if err != nil {
			t.Fatalf("cho = %v, muốn nil", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cho treo sau khi mọi lần ghi đã xong")
	}

	g.ghi(context.Background(), timKiemDTO{Q: "c", Sort: "relevance", Limit: 24}, 1)
	<-kho.batDau
	kho.mo <- struct{}{}
	choXong(t, g)
	if got := len(kho.dong); got != 3 {
		t.Errorf("ghi %d dòng, muốn 3", got)
	}
}

// Bộ đếm về 0 rồi rời 0 ngay (một lần ghi xong đúng lúc lần khác bắt đầu)
// trong khi cho đang chờ trên kênh của lượt cũ: kênh cũ đóng nhưng cho phải
// chờ tiếp lần ghi mới. Đây là chỗ sync.WaitGroup panic ("WaitGroup is reused
// before previous Wait has returned"). Test dựng đúng thứ tự đó bằng cách giữ
// khoá của bộ đếm qua cả hai thao tác xong() và them().
func TestBoDemViec_VeKhongRoiRoiLaiChoTiep(t *testing.T) {
	var b boDemViec
	b.them()
	kq := make(chan error, 1)
	go func() { kq <- b.cho(context.Background()) }()
	time.Sleep(20 * time.Millisecond) // để cho kịp chờ trên kênh của lượt đầu

	b.mu.Lock()
	b.n--
	close(b.het) // như xong(): về 0
	b.het = make(chan struct{})
	b.n++ // như them(): rời 0
	b.mu.Unlock()
	select {
	case err := <-kq:
		t.Fatalf("cho trả về (%v) khi còn một việc đang chạy", err)
	case <-time.After(50 * time.Millisecond):
	}

	b.xong()
	select {
	case err := <-kq:
		if err != nil {
			t.Fatalf("cho = %v, muốn nil", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cho treo sau khi việc cuối đã xong")
	}
}

// ctxDoneGoiHam: ctx đã huỷ, lần đầu Done() được gọi thì chạy khi (trước khi
// trả kênh đã đóng). boDemViec.cho gọi Done() lúc dựng select, SAU khi đã chụp
// n > 0 và kênh het: khi = xong() làm n về 0 và đóng het ngay lúc đó, nên cả
// hai nhánh của select cùng sẵn sàng và Go chọn ngẫu nhiên.
type ctxDoneGoiHam struct {
	context.Context
	khi  func()
	once sync.Once
	done chan struct{}
}

func moiCtxDoneGoiHam(khi func()) *ctxDoneGoiHam {
	c := &ctxDoneGoiHam{Context: context.Background(), khi: khi, done: make(chan struct{})}
	close(c.done)
	return c
}

func (c *ctxDoneGoiHam) Done() <-chan struct{} {
	c.once.Do(c.khi)
	return c.done
}

func (c *ctxDoneGoiHam) Err() error { return context.Canceled }

// ctx xong ĐÚNG lúc việc cuối xong (het đã đóng và ctx.Done() cùng sẵn sàng):
// select có thể chọn nhánh ctx, nhưng n đã về 0 nên cho vẫn trả nil, không
// báo lỗi giả "còn 0 lần ghi". Mỗi lượt select chọn nhánh ctx với xác suất
// 1/2; 200 lượt thì bản lỗi gần như chắc chắn đỏ.
func TestBoDemViec_CtxXongCungLucVeKhong(t *testing.T) {
	for i := range 200 {
		var b boDemViec
		b.them()
		if err := b.cho(moiCtxDoneGoiHam(b.xong)); err != nil {
			t.Fatalf("lượt %d: cho = %v, muốn nil (việc cuối đã xong khi ctx xong)", i, err)
		}
		if b.n != 0 {
			t.Fatalf("lượt %d: n = %d sau khi xong, muốn 0", i, b.n)
		}
	}
}

// khoPanic: themSearchLog panic (lỗi lập trình trong store hay driver).
type khoPanic struct{ soLan atomic.Int32 }

func (k *khoPanic) themSearchLog(context.Context, dongSearchLog) error {
	k.soLan.Add(1)
	panic("pg nổ")
}

// Goroutine ghi panic: không sập tiến trình (panic không bắt ở goroutine riêng
// làm sập cả api), log Error kèm stack cho từng lần, bộ đếm vẫn giảm nên cho
// trả nil; bộ ghi dùng tiếp được.
func TestGhiSearchLog_PanicKhongSapTienTrinh(t *testing.T) {
	kho := &khoPanic{}
	g, buf := moiGhiThu(kho, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC))
	g.ghi(context.Background(), timKiemDTO{Q: "soap", Sort: "relevance", Limit: 24}, 1)
	g.ghi(context.Background(), timKiemDTO{Q: "bronze", Sort: "relevance", Limit: 24}, 0)
	choXong(t, g)
	if got := kho.soLan.Load(); got != 2 {
		t.Fatalf("themSearchLog gọi %d lần, muốn 2", got)
	}
	var soLoi int
	for _, d := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		var r struct {
			Level, Msg, Panic, Stack string
		}
		if err := json.Unmarshal([]byte(d), &r); err != nil {
			t.Fatalf("dòng log không phải JSON: %s", d)
		}
		if r.Level != "ERROR" || r.Msg != "search_log: lần ghi panic" || r.Panic != "pg nổ" ||
			!strings.Contains(r.Stack, "themSearchLog") {
			t.Errorf("log = %s, muốn ERROR `search_log: lần ghi panic` kèm panic và stack", d)
			continue
		}
		soLoi++
	}
	if soLoi != 2 {
		t.Errorf("có %d dòng log Error hợp lệ, muốn 2:\n%s", soLoi, buf.String())
	}
	if g.dem.n != 0 {
		t.Errorf("bộ đếm = %d sau khi mọi lần ghi panic, muốn 0", g.dem.n)
	}
}

// khoThuTu ghi "insert-xong:<query>" vào nhật ký dùng chung TRƯỚC khi
// themSearchLog trả về, tức trước khi goroutine ghi báo xong.
type khoThuTu struct {
	*khoLogGia
	ghiLai func(string)
}

func (k khoThuTu) themSearchLog(ctx context.Context, d dongSearchLog) error {
	err := k.khoLogGia.themSearchLog(ctx, d)
	k.ghiLai("insert-xong:" + d.query)
	return err
}

// Shutdown thật của lifecycle: cho đăng ký ở pha 2 (drain) giữ pha 3 (đóng
// pool) lại tới khi INSERT đang chạy xong — dòng search_log không bị cắt khi
// tắt tiến trình.
func TestGhiSearchLog_ShutdownPha2ChoGhi(t *testing.T) {
	var mu sync.Mutex
	var thuTu []string
	ghiLai := func(s string) {
		mu.Lock()
		thuTu = append(thuTu, s)
		mu.Unlock()
	}
	kho := &khoLogGia{batDau: make(chan string, 1), mo: make(chan struct{})}
	g, _ := moiGhiThu(khoThuTu{kho, ghiLai}, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC))

	sd := lifecycle.NewShutdown(slog.New(slog.NewJSONHandler(io.Discard, nil)))
	sd.RegisterPhase2("drain-search-log", g.cho)
	sd.RegisterPhase3("pg-close", func(context.Context) error { ghiLai("pg-close"); return nil })

	g.ghi(context.Background(), timKiemDTO{Q: "soap", Sort: "relevance", Limit: 24}, 2)
	<-kho.batDau
	xong := make(chan struct{})
	go func() { _ = sd.Run(context.Background(), "SIGTERM"); close(xong) }()

	select {
	case <-xong:
		t.Fatal("shutdown xong khi INSERT còn chạy")
	case <-time.After(50 * time.Millisecond):
	}
	kho.mo <- struct{}{}
	select {
	case <-xong:
	case <-time.After(3 * time.Second):
		t.Fatal("shutdown treo sau khi INSERT xong")
	}
	mu.Lock()
	defer mu.Unlock()
	if muon := []string{"insert-xong:soap", "pg-close"}; !slices.Equal(thuTu, muon) {
		t.Errorf("thứ tự = %v, muốn %v", thuTu, muon)
	}
}

// Giá trị production: đồng hồ platform/clock (UTC), hạn 5 s, logger mặc định
// khi nil.
func TestMoiGhiSearchLog_MacDinh(t *testing.T) {
	g := moiGhiSearchLog(&khoLogGia{}, nil)
	if g.han != hanGhiSearchLog || hanGhiSearchLog != 5*time.Second {
		t.Errorf("han = %v, muốn 5s", g.han)
	}
	if g.log == nil {
		t.Error("log nil")
	}
	truoc := time.Now()
	gio := g.gio()
	if gio.Location() != time.UTC || gio.Before(truoc.Add(-time.Second)) || gio.After(time.Now().Add(time.Second)) {
		t.Errorf("gio() = %v, muốn giờ hiện tại UTC", gio)
	}
}
