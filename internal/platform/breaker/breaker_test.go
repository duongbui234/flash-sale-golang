package breaker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// ghiLog giữ mọi record của logger breaker để test đọc lại.
type ghiLog struct {
	mu  sync.Mutex
	rec []slog.Record
}

func (g *ghiLog) Enabled(context.Context, slog.Level) bool { return true }

func (g *ghiLog) Handle(_ context.Context, r slog.Record) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.rec = append(g.rec, r.Clone())
	return nil
}

func (g *ghiLog) WithAttrs([]slog.Attr) slog.Handler { return g }
func (g *ghiLog) WithGroup(string) slog.Handler      { return g }

// thuocTinh trả các attr của record theo thứ tự, dạng "khoá=giá trị".
func thuocTinh(r slog.Record) []string {
	var kq []string
	r.Attrs(func(a slog.Attr) bool {
		kq = append(kq, a.Key+"="+a.Value.String())
		return true
	})
	return kq
}

var loiGia = errors.New("es: 500")

func thatBai(context.Context) error   { return loiGia }
func thanhCong(context.Context) error { return nil }

// TestErrTimeout_ChuTheoCauHinh: chữ lỗi hết giờ là "Timed out after <ms>ms"
// theo Timeout của cấu hình (circuit.js:737), luôn khớp ErrTimeout bằng
// errors.Is; ErrOpen là "Breaker is open" (:717). Hai lỗi không khớp nhau.
func TestErrTimeout_ChuTheoCauHinh(t *testing.T) {
	if got := ErrTimeout.Error(); got != "Timed out after 1500ms" {
		t.Errorf("ErrTimeout = %q", got)
	}
	if got := ErrOpen.Error(); got != "Breaker is open" {
		t.Errorf("ErrOpen = %q", got)
	}
	synctest.Test(t, func(t *testing.T) {
		cfg := CauHinhESSearch()
		cfg.Timeout = 250 * time.Millisecond
		b := New(cfg, slog.New(&ghiLog{}), nil)
		xong := make(chan struct{})
		defer func() { <-xong }() // fn còn chạy thì bong bóng chờ nó
		err := b.Do(context.Background(), func(ctx context.Context) error {
			defer close(xong)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(10 * time.Second):
				return nil
			}
		})
		if err == nil || err.Error() != "Timed out after 250ms" {
			t.Fatalf("err = %v, muốn Timed out after 250ms", err)
		}
		if !errors.Is(err, ErrTimeout) || errors.Is(err, ErrOpen) {
			t.Errorf("errors.Is: ErrTimeout %v, ErrOpen %v", errors.Is(err, ErrTimeout), errors.Is(err, ErrOpen))
		}
		if errors.Is(ErrOpen, ErrTimeout) || errors.Is(loiGia, ErrTimeout) {
			t.Error("ErrOpen hay lỗi thường không được khớp ErrTimeout")
		}
	})
}

// TestBreaker_TraLoiGocVaCtxCon: lỗi của fn tới tay bên gọi nguyên vẹn (cả
// lời gọi làm breaker mở, R4); fn nhận ctx con mang giá trị của ctx gọi.
func TestBreaker_TraLoiGocVaCtxCon(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := New(CauHinhESSearch(), slog.New(&ghiLog{}), nil)
		type khoa struct{}
		ctx := context.WithValue(context.Background(), khoa{}, "corr-1")
		for i := 1; i <= 5; i++ {
			var thay any
			err := b.Do(ctx, func(c context.Context) error {
				thay = c.Value(khoa{})
				return loiGia
			})
			if err != loiGia {
				t.Fatalf("lời gọi %d: err = %v, muốn đúng lỗi gốc", i, err)
			}
			if thay != "corr-1" {
				t.Fatalf("lời gọi %d: fn thấy giá trị ctx %v", i, thay)
			}
		}
		if _, s := b.anh(); s != mo {
			t.Fatalf("sau 5 lỗi trạng thái %v, muốn OPEN", s)
		}
		daChay := false
		err := b.Do(ctx, func(context.Context) error { daChay = true; return nil })
		if err != ErrOpen || daChay {
			t.Fatalf("khi OPEN: err = %v, fn chạy = %v; muốn ErrOpen và không chạy", err, daChay)
		}
	})
}

// TestBreaker_HetGio_HuyNgayVaBoKetQuaMuon (R3, ID-017): hết Timeout thì Do
// trả ngay, ctx của fn bị huỷ đúng lúc đó; fn không theo ctx và thành công
// muộn thì kết quả bị bỏ: vẫn chỉ là một timeout + failure.
func TestBreaker_HetGio_HuyNgayVaBoKetQuaMuon(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := New(CauHinhESSearch(), slog.New(&ghiLog{}), nil)
		t0 := time.Now()
		huyLuc := time.Duration(-1) // -1: ctx của fn không bị huỷ trong 10 s
		xong := make(chan struct{})
		err := b.Do(context.Background(), func(ctx context.Context) error {
			go func() {
				select {
				case <-ctx.Done():
					huyLuc = time.Since(t0)
				case <-time.After(10 * time.Second):
				}
				close(xong)
			}()
			time.Sleep(2500 * time.Millisecond) // không theo ctx
			return nil
		})
		traLuc := time.Since(t0)
		if !errors.Is(err, ErrTimeout) || traLuc != 1500*time.Millisecond {
			t.Fatalf("Do trả %v lúc %v, muốn ErrTimeout lúc 1.5s", err, traLuc)
		}
		time.Sleep(1500 * time.Millisecond) // tới 3s: fn thành công lúc 2.5s, phải bị bỏ
		synctest.Wait()
		d, s := b.anh()
		if d != (dem{fires: 1, failures: 1, timeouts: 1}) || s != dong {
			t.Errorf("sổ %+v trạng thái %v, muốn fires=1 failures=1 timeouts=1 CLOSED", d, s)
		}
		<-xong
		if huyLuc != 1500*time.Millisecond {
			t.Errorf("ctx của fn bị huỷ lúc %v, muốn 1.5s", huyLuc)
		}
	})
}

// TestBreaker_TaoLuoi_PhaBucketNeoLanDoDau (R7): New không neo cửa sổ; lần Do
// đầu tiên (700 ms sau New) mới neo. 4 lỗi lúc 700 ms và lỗi thứ 5 lúc
// 10 650 ms nằm cùng cửa sổ (9 950 ms sau lúc neo) nên breaker mở. Neo lúc New
// thì lỗi thứ 5 rơi vào bucket 10 và 4 lỗi đầu đã ra khỏi cửa sổ.
func TestBreaker_TaoLuoi_PhaBucketNeoLanDoDau(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := New(CauHinhESSearch(), slog.New(&ghiLog{}), nil)
		time.Sleep(700 * time.Millisecond)
		for range 4 {
			_ = b.Do(context.Background(), thatBai)
		}
		time.Sleep(9950 * time.Millisecond)
		_ = b.Do(context.Background(), thatBai)
		d, s := b.anh()
		if s != mo || d.fires != 5 || d.failures != 5 {
			t.Fatalf("sổ %+v trạng thái %v, muốn fires=5 failures=5 OPEN", d, s)
		}
	})
}

// TestBreaker_DongHoTuongLui: đồng hồ tường chỉnh lùi 1 giờ không giữ số đếm
// cũ trong cửa sổ (phần lùi bị bỏ, thời gian đã trôi không giảm), và không kéo
// dài OPEN (hẹn HALF_OPEN chạy trên đồng hồ đơn điệu). Tính thẳng
// (now − lúc tạo) / 1000 thì mọi sự kiện dồn vào bucket cũ suốt 1 giờ.
func TestBreaker_DongHoTuongLui(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := New(CauHinhESSearch(), slog.New(&ghiLog{}), nil)
		var lech time.Duration
		b.now = func() time.Time { return time.Now().Add(lech) }
		for range 4 {
			_ = b.Do(context.Background(), thatBai)
		}
		time.Sleep(500 * time.Millisecond)
		lech = -time.Hour
		time.Sleep(500 * time.Millisecond)
		_ = b.Do(context.Background(), thanhCong) // 1 s: lần đọc đầu sau khi lùi
		time.Sleep(11 * time.Second)
		_ = b.Do(context.Background(), thatBai) // 12 s: 4 lỗi đầu đã ra khỏi cửa sổ
		if d, s := b.anh(); s != dong || d != (dem{fires: 1, failures: 1}) {
			t.Fatalf("sau khi lùi đồng hồ: sổ %+v trạng thái %v, muốn fires=1 failures=1 CLOSED", d, s)
		}

		for range 5 {
			_ = b.Do(context.Background(), thatBai)
		}
		if _, s := b.anh(); s != mo {
			t.Fatalf("trạng thái %v, muốn OPEN", s)
		}
		lech = -2 * time.Hour
		time.Sleep(30 * time.Second)
		synctest.Wait()
		if _, s := b.anh(); s != nuaMo {
			t.Fatalf("30 s sau khi mở (đồng hồ tường lùi thêm 1 giờ): %v, muốn HALF_OPEN", s)
		}
	})
}

// TestBreaker_Panic_LaFailure: fn panic thì Do trả *loiPanic (Unwrap ra lỗi
// gốc nếu panic bằng error), tính một failure như TypeError trong action của
// opossum (S11), và log error kèm stack. Process không sập.
func TestBreaker_Panic_LaFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := &ghiLog{}
		b := New(CauHinhESSearch(), slog.New(g), nil)
		err := b.Do(context.Background(), func(context.Context) error { panic(io.ErrUnexpectedEOF) })
		var p *loiPanic
		if !errors.As(err, &p) || err.Error() != "panic: unexpected EOF" || !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("err = %v, muốn *loiPanic \"panic: unexpected EOF\" bọc io.ErrUnexpectedEOF", err)
		}
		for range 4 {
			_ = b.Do(context.Background(), func(context.Context) error {
				var m map[string]int
				m["x"] = 1 // panic của runtime
				return nil
			})
		}
		d, s := b.anh()
		if d.failures != 5 || s != mo {
			t.Fatalf("sổ %+v trạng thái %v, muốn failures=5 OPEN", d, s)
		}
		var soPanic int
		for _, r := range g.rec {
			if r.Message != "breaker: hàm được bọc panic" {
				continue
			}
			soPanic++
			tt := strings.Join(thuocTinh(r), "\n")
			if r.Level != slog.LevelError || !strings.Contains(tt, "name=es-search") ||
				!strings.Contains(tt, "stack=goroutine ") || !strings.Contains(tt, "breaker_test.go") {
				t.Errorf("log panic thiếu mức/tên/stack: %v %s", r.Level, tt)
			}
		}
		if soPanic != 5 {
			t.Errorf("%d log panic, muốn 5", soPanic)
		}
	})
}

// TestBreaker_LogCbState_FromDung (NB-030): mỗi lần đổi trạng thái log đúng
// một record "cb_state" với name, from, to theo thứ tự đó; from là trạng thái
// thật trước đó (Nest ghi from CLOSED cả khi mở lại từ HALF_OPEN). Mức: warn
// khi sang OPEN, info khi sang HALF_OPEN hay CLOSED, như Nest.
func TestBreaker_LogCbState_FromDung(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := &ghiLog{}
		b := New(CauHinhESSearch(), slog.New(g), nil)
		for range 5 {
			_ = b.Do(context.Background(), thatBai)
		}
		time.Sleep(30 * time.Second)
		synctest.Wait()
		_ = b.Do(context.Background(), thatBai) // lượt thử lỗi
		time.Sleep(30 * time.Second)
		synctest.Wait()
		_ = b.Do(context.Background(), thanhCong) // lượt thử ổn

		muon := []string{
			"WARN name=es-search from=CLOSED to=OPEN",
			"INFO name=es-search from=OPEN to=HALF_OPEN",
			"WARN name=es-search from=HALF_OPEN to=OPEN",
			"INFO name=es-search from=OPEN to=HALF_OPEN",
			"INFO name=es-search from=HALF_OPEN to=CLOSED",
		}
		var co []string
		for _, r := range g.rec {
			if r.Message == "cb_state" {
				co = append(co, r.Level.String()+" "+strings.Join(thuocTinh(r), " "))
			}
		}
		if strings.Join(co, "\n") != strings.Join(muon, "\n") {
			t.Errorf("log cb_state:\n%s\nmuốn:\n%s", strings.Join(co, "\n"), strings.Join(muon, "\n"))
		}
	})
}

// TestBreaker_DongThoi_SoKhop: 200 lời gọi đồng thời, kết quả và thời gian
// ngẫu nhiên (seed cố định, có ca quá Timeout), cùng rơi trong một cửa sổ. Mỗi
// lời gọi đúng một fire và đúng một kết cục, nên fires = successes + failures
// + rejects; timeouts ≤ failures. Chạy với -race để bắt đua dữ liệu.
func TestBreaker_DongThoi_SoKhop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Bong bóng chỉ đóng khi mọi goroutine đã xong: chờ cả fn bị bỏ vì hết giờ.
		defer time.Sleep(3 * time.Second)
		b := New(CauHinhESSearch(), slog.New(&ghiLog{}), nil)
		r := rand.New(rand.NewPCG(1, 2))
		var wg sync.WaitGroup
		var mu sync.Mutex
		ketCuc := map[string]int{}
		for range 200 {
			tre := time.Duration(r.IntN(2000)) * time.Millisecond
			loi := r.IntN(3) != 0
			bat := time.Duration(r.IntN(3000)) * time.Millisecond
			wg.Go(func() {
				time.Sleep(bat)
				err := b.Do(context.Background(), func(ctx context.Context) error {
					select {
					case <-time.After(tre):
					case <-ctx.Done():
						return ctx.Err()
					}
					if loi {
						return loiGia
					}
					return nil
				})
				k := "ok"
				switch {
				case errors.Is(err, ErrOpen):
					k = "open"
				case errors.Is(err, ErrTimeout):
					k = "timeout"
				case err != nil:
					k = "loi"
				}
				mu.Lock()
				ketCuc[k]++
				mu.Unlock()
			})
		}
		wg.Wait()
		d, _ := b.anh()
		if d.fires != 200 || d.fires != d.successes+d.failures+d.rejects || d.timeouts > d.failures {
			t.Fatalf("sổ %+v không cân", d)
		}
		if d.successes != ketCuc["ok"] || d.rejects != ketCuc["open"] || d.timeouts != ketCuc["timeout"] ||
			d.failures != ketCuc["loi"]+ketCuc["timeout"] {
			t.Fatalf("sổ %+v khác kết cục bên gọi %v", d, ketCuc)
		}
		if d.rejects == 0 || d.timeouts == 0 {
			t.Fatalf("kịch bản không phủ reject và timeout: %+v", d)
		}
	})
}

// TestNew_CauHinhSai_Panic: cấu hình không dựng được cửa sổ hay hẹn giờ là lỗi
// lập trình, New panic ngay lúc wiring thay vì chia cho 0 lúc chạy.
func TestNew_CauHinhSai_Panic(t *testing.T) {
	sai := []struct {
		ten string
		sua func(*Config)
	}{
		{"SoBucket 0", func(c *Config) { c.SoBucket = 0 }},
		{"SoBucket âm", func(c *Config) { c.SoBucket = -1 }},
		{"CuaSo 0", func(c *Config) { c.CuaSo = 0 }},
		{"bucket dưới 1 ms (9 ms / 10)", func(c *Config) { c.CuaSo = 9 * time.Millisecond }},
		{"Timeout 0", func(c *Config) { c.Timeout = 0 }},
		{"Timeout âm", func(c *Config) { c.Timeout = -time.Second }},
		{"ThoiGianMo 0", func(c *Config) { c.ThoiGianMo = 0 }},
		{"ThoiGianMo âm", func(c *Config) { c.ThoiGianMo = -time.Second }},
	}
	for _, ca := range sai {
		t.Run(ca.ten, func(t *testing.T) {
			cfg := CauHinhESSearch()
			ca.sua(&cfg)
			defer func() {
				if r := recover(); r == nil || !strings.Contains(fmt.Sprint(r), "cấu hình sai") {
					t.Errorf("recover = %v, muốn panic cấu hình sai", r)
				}
			}()
			New(cfg, nil, nil)
		})
	}
	if b := New(CauHinhESSearch(), nil, nil); b.khoang != time.Second || len(b.bucket) != 10 || b.daTao {
		t.Errorf("es-search: khoang %v, %d bucket, daTao %v; muốn 1s, 10, chưa neo", b.khoang, len(b.bucket), b.daTao)
	}
}

// TestNew_DongHoMacDinhDonDieu: bucket tính từ đồng hồ có số đọc đơn điệu
// (clock.NowMono): now.Sub(lanDoc) dùng số đọc đó, nên NTP hay chỉnh giờ tường
// (tới hay lùi) không làm cửa sổ nhảy. clock.NowUTC bỏ số đọc đơn điệu.
func TestNew_DongHoMacDinhDonDieu(t *testing.T) {
	b := New(CauHinhESSearch(), slog.New(&ghiLog{}), nil)
	if got := b.now(); !strings.Contains(got.String(), " m=") {
		t.Errorf("now() mặc định = %v, muốn có số đọc đồng hồ đơn điệu (m=…)", got)
	}
}
