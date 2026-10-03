package breaker

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// Oracle của gói này là output của scripts/probe/p-breaker.mjs: opossum 8.5.0
// THẬT trong CircuitBreakerService của NestJS (dist), cấu hình es-search thật,
// đồng hồ giả. File trùng từng byte breaker-probe.out.txt của KS1d. Test không
// chép tay giá trị kỳ vọng nào: nó chạy lại từng kịch bản S0–S11 trên breaker
// Go, trong bong bóng testing/synctest (đồng hồ giả của Go), rồi so vết.
// Sinh lại (từ gốc repo, cần backend Nest đã build):
//
//	node scripts/probe/p-breaker.mjs > internal/platform/breaker/testdata/opossum-8.5.0.out.txt
const fileOracle = "testdata/opossum-8.5.0.out.txt"

// Dòng vết đem so. Mỗi dòng in như probe: "[t=%6dms] " rồi nội dung.
//   - "fire <tag>: RESOLVE|REJECT …": kết quả mỗi lời gọi, đúng thời điểm;
//   - "EVENT open|halfOpen|close -> state=…": đổi trạng thái (Go: log cb_state);
//   - "  stats…": số đếm của cửa sổ và trạng thái.
//
// Không so: dòng "action … settled" (Go huỷ action khi hết giờ, ID-017: khoá
// riêng bằng thời điểm huỷ), "EVENT reject" và "EVENT timeout" (dòng REJECT
// cùng thời điểm đã mang message và code), dòng tuỳ chọn của S0 (khoá ở
// TestCauHinhESSearch_KhopOracle), dòng chú thích "---".
var (
	reDongSo   = regexp.MustCompile(`^\[t=\s*\d+ms\] (fire |EVENT (open|halfOpen|close) |  stats)`)
	reTieuDe   = regexp.MustCompile(`^===== (S\w+): .* =====$`)
	reHetGio   = regexp.MustCompile(`^\[t=\s*(\d+)ms\] fire (\S+): REJECT .* code=ETIMEDOUT `)
	suKienSang = map[string]string{"OPEN": "open", "HALF_OPEN": "halfOpen", "CLOSED": "close"}
)

// docOracle đọc file oracle thành các dòng.
func docOracle(t *testing.T) []string {
	t.Helper()
	f, err := os.Open(fileOracle)
	if err != nil {
		t.Fatalf("mở oracle: %v", err)
	}
	defer f.Close()
	var dong []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		dong = append(dong, sc.Text())
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("đọc oracle: %v", err)
	}
	return dong
}

// locVet giữ các dòng đem so, gom theo kịch bản. Tiêu đề "===== S1: … ====="
// mở kịch bản S1. Trả thứ tự kịch bản và các dòng của từng kịch bản.
func locVet(dong []string) ([]string, map[string][]string) {
	var thuTu []string
	theo := map[string][]string{}
	hienTai := ""
	for _, d := range dong {
		if m := reTieuDe.FindStringSubmatch(d); m != nil {
			hienTai = m[1]
			thuTu = append(thuTu, hienTai)
			theo[hienTai] = []string{}
			continue
		}
		if hienTai != "" && reDongSo.MatchString(d) {
			theo[hienTai] = append(theo[hienTai], d)
		}
	}
	return thuTu, theo
}

// hetGioTheoOracle: tag → thời điểm (ms) caller nhận ETIMEDOUT trong kịch bản.
func hetGioTheoOracle(dong []string) map[string]int64 {
	kq := map[string]int64{}
	for _, d := range dong {
		if m := reHetGio.FindStringSubmatch(d); m != nil {
			var ms int64
			fmt.Sscan(m[1], &ms)
			kq[m[2]] = ms
		}
	}
	return kq
}

// vet ghi vết của một kịch bản Go theo đúng định dạng của probe.
type vet struct {
	mu   sync.Mutex
	t0   time.Time
	dong []string
	huy  map[string]int64 // tag → thời điểm (ms) action thấy ctx bị huỷ
}

func (v *vet) ms() int64 { return time.Since(v.t0).Milliseconds() }

func (v *vet) ghi(format string, a ...any) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.dong = append(v.dong, fmt.Sprintf("[t=%6dms] ", v.ms())+fmt.Sprintf(format, a...))
}

// batLog chuyển log cb_state của breaker thành dòng EVENT, như listener
// b.on('open'|'halfOpen'|'close') của probe.
type batLog struct{ v *vet }

func (h batLog) Enabled(context.Context, slog.Level) bool { return true }

func (h batLog) Handle(_ context.Context, r slog.Record) error {
	if r.Message != "cb_state" {
		return nil
	}
	var den string
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "to" {
			den = a.Value.String()
		}
		return true
	})
	h.v.ghi("EVENT %s -> state=%s", suKienSang[den], den)
	return nil
}

func (h batLog) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h batLog) WithGroup(string) slog.Handler      { return h }

// loiJS giả lỗi JS mà action của probe ném: name + message.
type loiJS struct{ ten, thongDiep string }

func (e *loiJS) Error() string { return e.thongDiep }

// kichBan là c của probe: một breaker mới với cấu hình es-search.
type kichBan struct {
	b *Breaker
	v *vet
}

func moiKichBan() *kichBan {
	v := &vet{t0: time.Now(), huy: map[string]int64{}}
	return &kichBan{b: New(CauHinhESSearch(), slog.New(batLog{v: v}), nil), v: v}
}

// fire là fire(c, ok, ms, tag) của probe: action xong sau ms (đồng hồ giả),
// ok=false thì lỗi như ES ResponseError. Do chạy trên goroutine riêng;
// synctest.Wait chờ tới khi phần đồng bộ của lời gọi xong (fires, xét trạng
// thái, khởi động action), như lời gọi fire đồng bộ của JS.
func (k *kichBan) fire(ok bool, ms int, tag string) {
	go func() {
		err := k.b.Do(context.Background(), func(ctx context.Context) error {
			hen := time.NewTimer(time.Duration(ms) * time.Millisecond)
			defer hen.Stop()
			select {
			case <-hen.C:
				if ok {
					return nil
				}
				return &loiJS{ten: "ResponseError", thongDiep: "search_phase_execution_exception"}
			case <-ctx.Done():
				k.v.mu.Lock()
				k.v.huy[tag] = k.v.ms()
				k.v.mu.Unlock()
				return ctx.Err()
			}
		})
		k.inKetQua(tag, err)
	}()
	synctest.Wait()
}

// inKetQua in dòng "fire <tag>: …" như .then/.catch của probe.
func (k *kichBan) inKetQua(tag string, err error) {
	if err == nil {
		k.v.ghi("fire %s: RESOLVE %s", tag, tag)
		return
	}
	msg, _ := json.Marshal(err.Error())
	ma, ten := "-", "Error"
	var j *loiJS
	switch {
	case errors.Is(err, ErrOpen):
		ma = "EOPENBREAKER"
	case errors.Is(err, ErrTimeout):
		ma = "ETIMEDOUT"
	case errors.As(err, &j):
		ten = j.ten
	}
	k.v.ghi("fire %s: REJECT message=%s code=%s name=%s", tag, msg, ma, ten)
}

// tick là await clock.tickAsync(ms): đồng hồ giả tiến ms, mọi việc tới hạn
// trong khoảng đó (kể cả đúng mốc cuối) chạy xong rồi mới đi tiếp.
func (k *kichBan) tick(ms int64) {
	time.Sleep(time.Duration(ms) * time.Millisecond)
	synctest.Wait()
}

// toi là await clock.tickAsync(X - t()).
func (k *kichBan) toi(x int64) { k.tick(x - k.v.ms()) }

func (k *kichBan) stats(ghiChu string) {
	d, s := k.b.anh()
	k.v.ghi("  stats%s: fires=%d failures=%d successes=%d rejects=%d timeouts=%d state=%s isOpen=%t",
		ghiChu, d.fires, d.failures, d.successes, d.rejects, d.timeouts, s, s == mo)
}

// cacKichBan chép từng kịch bản của scripts/probe/p-breaker.mjs, cùng tag, cùng
// nhịp đồng hồ.
var cacKichBan = []struct {
	ma   string
	chay func(k *kichBan)
}{
	{"S0", func(k *kichBan) {
		k.fire(true, 10, "x")
		k.tick(20)
	}},
	{"S1", func(k *kichBan) {
		for i := 1; i <= 5; i++ {
			k.fire(false, 10, fmt.Sprint("F", i))
			k.tick(20)
			k.stats("")
		}
	}},
	{"S2", func(k *kichBan) {
		seq := []bool{true, false, true, false, true, false, false}
		for i, ok := range seq {
			tag := fmt.Sprint("F", i+1)
			if ok {
				tag = fmt.Sprint("S", i+1)
			}
			k.fire(ok, 10, tag)
			k.tick(20)
			k.stats("")
		}
	}},
	{"S3", func(k *kichBan) {
		for i := 1; i <= 5; i++ {
			k.fire(false, 10, fmt.Sprint("F", i))
			k.tick(20)
		}
		k.fire(true, 10, "R1")
		k.tick(20)
		k.stats(" sau R1")
		k.toi(29_880)
		k.stats(" @29.88s")
		k.toi(30_200)
		k.stats(" @30.2s")
		k.fire(true, 300, "TRIAL")
		k.tick(1)
		k.fire(true, 10, "CONCURRENT")
		k.tick(400)
		k.stats(" sau trial ok")
	}},
	{"S4", func(k *kichBan) {
		for i := 1; i <= 5; i++ {
			k.fire(false, 10, fmt.Sprint("F", i))
			k.tick(20)
		}
		k.toi(30_100)
		k.fire(false, 10, "TRIAL-ERR")
		k.tick(50)
		k.stats("")
		k.toi(60_200)
		k.stats(" @60.2s")
	}},
	{"S5", func(k *kichBan) {
		k.fire(true, 2500, "SLOW")
		k.tick(3000)
		k.stats("")
	}},
	{"S6", func(k *kichBan) {
		for i := 1; i <= 5; i++ {
			k.fire(false, 10, fmt.Sprint("F", i))
			k.tick(20)
		}
		k.toi(30_100)
		k.fire(true, 2000, "TRIAL-SLOW")
		k.tick(2100)
		k.stats("")
	}},
	{"S7a", func(k *kichBan) { cuaSoS7(k, 9_990) }},
	{"S7b", func(k *kichBan) { cuaSoS7(k, 10_001) }},
	{"S9", func(k *kichBan) {
		for i := 1; i <= 5; i++ {
			k.fire(false, 10, fmt.Sprint("F", i))
			k.tick(20)
		}
		k.toi(25_000)
		for i := 1; i <= 10; i++ {
			k.fire(true, 5, fmt.Sprint("R", i))
			k.tick(100)
		}
		k.toi(30_100)
		k.fire(true, 10, "TRIAL")
		k.tick(20)
		for i := 1; i <= 3; i++ {
			k.fire(false, 10, fmt.Sprint("F-after", i))
			k.tick(20)
			k.stats("")
		}
	}},
	{"S10", func(k *kichBan) {
		for i := 1; i <= 5; i++ {
			k.fire(false, 100+i, fmt.Sprint("P", i))
		}
		k.stats(" lúc cả 5 đang bay")
		k.tick(200)
		k.stats("")
	}},
	{"S11", func(k *kichBan) {
		// Action ném ngay (async throw ⇒ reject); probe chờ từng lời gọi.
		for i := 1; i <= 5; i++ {
			err := k.b.Do(context.Background(), func(context.Context) error {
				return &loiJS{ten: "TypeError", thongDiep: "Cannot read properties of undefined (reading 'productId')"}
			})
			var j *loiJS
			if errors.As(err, &j) {
				k.v.ghi("fire T%d: REJECT %s: %s", i, j.ten, j.thongDiep)
			} else {
				k.v.ghi("fire T%d: lỗi không mong đợi %v", i, err)
			}
			k.stats("")
		}
	}},
}

// cuaSoS7: 1 ok @0, 3 lỗi @0.9s, lỗi thứ 4 @at (S7a, S7b của probe).
func cuaSoS7(k *kichBan, at int64) {
	k.fire(true, 5, "CREATE@0")
	k.toi(900)
	for i := 1; i <= 3; i++ {
		k.fire(false, 5, fmt.Sprint("F", i, "@0.9s"))
		k.tick(5)
	}
	k.stats(" @~0.92s")
	k.toi(at - 5)
	k.stats(fmt.Sprintf(" @%dms", at-5))
	k.fire(false, 5, fmt.Sprint("F4@", at))
	k.tick(10)
	k.stats(" sau F4")
}

// TestBreaker_KhopOracleOpossum chạy lại S0–S11 của probe trên breaker Go và
// đòi vết trùng từng dòng với vết của opossum 8.5.0 thật: R1 (S3, S9), R2
// (S3), R3 (S5, S6), R4 (S1, S2, S10, S11), R5 (S3, S4), R6 (S3, S4, S6), R7
// (S7a, S7b), R8 (S9), R9 (S3). Thêm ID-017: action bị huỷ đúng lúc caller
// nhận ETIMEDOUT, và chỉ action đó.
func TestBreaker_KhopOracleOpossum(t *testing.T) {
	dong := docOracle(t)
	thuTu, theo := locVet(dong)
	var maGo []string
	for _, kb := range cacKichBan {
		maGo = append(maGo, kb.ma)
	}
	if !slices.Equal(thuTu, maGo) {
		t.Fatalf("kịch bản của oracle %v, của test %v", thuTu, maGo)
	}
	for _, kb := range cacKichBan {
		t.Run(kb.ma, func(t *testing.T) {
			var v *vet
			synctest.Test(t, func(t *testing.T) {
				k := moiKichBan()
				kb.chay(k)
				v = k.v
			})
			_, goLoc := locVet(append([]string{"===== " + kb.ma + ": go ====="}, v.dong...))
			muon, co := theo[kb.ma], goLoc[kb.ma]
			if !slices.Equal(co, muon) {
				t.Errorf("vết lệch oracle\n--- opossum 8.5.0\n%s\n--- Go\n%s",
					strings.Join(muon, "\n"), strings.Join(co, "\n"))
			}
			muonHuy := hetGioTheoOracle(muon)
			if !mapsBang(v.huy, muonHuy) {
				t.Errorf("action bị huỷ lúc %v, muốn %v (ID-017: huỷ đúng lúc hết giờ)", v.huy, muonHuy)
			}
		})
	}
}

func mapsBang(a, b map[string]int64) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}

// TestCauHinhESSearch_KhopOracle: dòng đầu và dòng tuỳ chọn của S0 là tuỳ
// chọn thực tế đọc từ instance opossum của Nest. Các giá trị Config phải trùng;
// các tuỳ chọn mà gói này không cài (capacity, abortController, warm-up,
// errorFilter, cache, coalesce) phải đúng là "tắt" ở Nest.
func TestCauHinhESSearch_KhopOracle(t *testing.T) {
	dong := docOracle(t)
	const dau = "opossum 8.5.0 cfg es-search = "
	if !strings.HasPrefix(dong[0], dau) {
		t.Fatalf("dòng đầu của oracle %q, muốn tiền tố %q", dong[0], dau)
	}
	var goc struct {
		Timeout, ErrorThresholdPercentage, VolumeThreshold, RollingCountTimeout, ResetTimeout int64
	}
	if err := json.Unmarshal([]byte(strings.TrimPrefix(dong[0], dau)), &goc); err != nil {
		t.Fatalf("giải cfg es-search: %v", err)
	}
	var tuyChon map[string]any
	for _, d := range dong {
		if i := strings.Index(d, "] {\"timeout\""); strings.HasPrefix(d, "[t=") && i > 0 {
			if err := json.Unmarshal([]byte(d[i+2:]), &tuyChon); err != nil {
				t.Fatalf("giải tuỳ chọn S0: %v", err)
			}
		}
	}
	if tuyChon == nil {
		t.Fatal("oracle thiếu dòng tuỳ chọn của S0")
	}
	c := CauHinhESSearch()
	so := func(ten string, got, want int64) {
		t.Helper()
		if got != want {
			t.Errorf("%s: Go %d, opossum %d", ten, got, want)
		}
	}
	so("timeout (cfg)", c.Timeout.Milliseconds(), goc.Timeout)
	so("errorThresholdPercentage (cfg)", int64(c.NguongLoiPhanTram), goc.ErrorThresholdPercentage)
	so("volumeThreshold (cfg)", int64(c.NguongLuot), goc.VolumeThreshold)
	so("rollingCountTimeout (cfg)", c.CuaSo.Milliseconds(), goc.RollingCountTimeout)
	so("resetTimeout (cfg)", c.ThoiGianMo.Milliseconds(), goc.ResetTimeout)
	muon := map[string]any{
		"timeout":                  float64(c.Timeout.Milliseconds()),
		"errorThresholdPercentage": float64(c.NguongLoiPhanTram),
		"volumeThreshold":          float64(c.NguongLuot),
		"rollingCountTimeout":      float64(c.CuaSo.Milliseconds()),
		"rollingCountBuckets":      float64(c.SoBucket),
		"resetTimeout":             float64(c.ThoiGianMo.Milliseconds()),
		"name":                     c.Ten,
		// Không cài trong gói này vì Nest không bật.
		"capacity":        float64(9007199254740991), // Number.MAX_SAFE_INTEGER: không giới hạn đồng thời
		"abortController": nil,
		"allowWarmUp":     false,
		"errorFilter":     "_ => false", // mọi lỗi đều là failure
		"cache":           false,
		"coalesce":        false,
		"enabled":         true,
	}
	if len(tuyChon) != len(muon) {
		t.Errorf("tuỳ chọn S0 có %d khoá, muốn %d: %v", len(tuyChon), len(muon), tuyChon)
	}
	for k, w := range muon {
		if g, ok := tuyChon[k]; !ok || g != w {
			t.Errorf("tuỳ chọn %s: opossum %v, Go %v", k, tuyChon[k], w)
		}
	}
}
