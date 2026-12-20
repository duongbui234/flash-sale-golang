// Package breaker port máy trạng thái của opossum 8.5.0, thư viện mà
// CircuitBreakerService của NestJS dùng (resilience/circuit-breaker.service.ts),
// cho lời gọi Elasticsearch của GET /api/v1/search (spec SP1 §13.B "Breaker",
// S41; KS1d Nn §1.1–1.2, BR-1, BR-2).
//
// Tự viết, không dùng sony/gobreaker hay hystrix-go: hai thư viện đó reset số
// đếm khi đổi trạng thái hoặc đếm theo generation, nên không tái tạo được R1,
// R7, R8 (KS1d Nn §1.5).
//
// Luật (bảng R1–R9 của spec; circuit.js và status.js của opossum 8.5.0):
//   - R1: fires++ ngay lúc gọi, kể cả khi OPEN.
//   - R2: khác CLOSED và không còn lượt thử ⇒ ErrOpen ngay, rejects++, không
//     chạy fn, không tính failure.
//   - R3: hết Timeout ⇒ lỗi hết giờ (errors.Is ErrTimeout), timeouts++ và
//     failures++; kết quả về muộn bị bỏ. Khác Nest có đăng ký: ctx của fn bị
//     huỷ ngay lúc đó (ID-017), nên client ES không gửi thêm lượt thử nào.
//   - R4: lỗi bất kỳ ⇒ failures++ rồi mới xét mở, và chỉ xét lúc có failure:
//     HALF_OPEN ⇒ mở; tổng fires trong cửa sổ < NguongLuot ⇒ không mở;
//     failures/fires·100 > NguongLoiPhanTram (so nghiêm) ⇒ mở. Lời gọi làm
//     breaker mở vẫn nhận lỗi gốc của nó.
//   - R5: mở ⇒ OPEN, hết lượt thử, hẹn ThoiGianMo; hết hẹn thì tự sang
//     HALF_OPEN, không cần request (hẹn giờ như setTimeout của opossum).
//   - R6: HALF_OPEN cho đúng một lượt thử. Thành công ⇒ CLOSED; lỗi hay hết
//     giờ ⇒ OPEN lại với hẹn mới, bỏ qua NguongLuot.
//   - R7: cửa sổ lăn SoBucket bucket, mỗi bucket dài CuaSo/SoBucket (lấy phần
//     nguyên mili giây), neo vào lúc tạo; mỗi fire và failure rơi vào bucket
//     tại thời điểm của chính nó.
//   - R8: số đếm không reset khi mở hay đóng.
//   - R9: thành công ⇒ successes++; nếu là lượt thử của HALF_OPEN thì đóng.
//
// Breaker được tạo lười như Nest (circuit-breaker.service.ts:57-86): New
// không đọc đồng hồ, lần Do đầu tiên mới neo pha của bucket.
//
// Thời gian:
//   - Timeout và hẹn HALF_OPEN dùng hẹn giờ của runtime (time.NewTimer,
//     time.AfterFunc): đồng hồ đơn điệu, như setTimeout của Node. Test chạy
//     trong bong bóng testing/synctest, nơi các hẹn giờ này chạy trên đồng hồ
//     giả, không ngủ thật.
//   - Bucket tính từ clock.NowMono (field now, test thay được): giá trị giữ số
//     đọc đồng hồ đơn điệu, nên hiệu giữa hai lần đọc là thời gian đã trôi
//     thật; NTP hay chỉnh giờ tường nhảy tới không xoá cửa sổ, nhảy lùi không
//     giữ số đếm cũ trong cửa sổ. opossum quay bucket bằng setInterval nên cũng
//     không thấy đồng hồ tường. Bước lùi (chỉ còn gặp với now do test thay, hay
//     giá trị không có số đọc đơn điệu) vẫn bị bỏ qua: thời gian đã trôi không
//     bao giờ giảm.
//
// Log: `cb_state {name, from, to}`, warn khi sang OPEN, info khi sang
// HALF_OPEN hay CLOSED, như mức log của Nest. Khác Nest: from luôn là trạng
// thái thật trước đó (NB-030: Nest ghi from CLOSED cả khi mở lại từ
// HALF_OPEN, và không ghi from khi đóng).
//
// Metric (metric.go, khi New nhận *Metric khác nil): cb_calls_total,
// cb_state, cb_state_transitions_total cùng tên, help và nhãn với
// ResilienceMetrics của Nest. cb_state và cb_state_transitions_total cập nhật
// dưới khoá, đúng lúc đổi trạng thái (kể cả HALF_OPEN do hẹn giờ), nên giá trị
// gauge luôn là trạng thái sau lần đổi cuối; from theo trạng thái thật như log
// (NB-030). Breaker không biết request nào là mirror (chỉ module được import
// platform/mirror mới đọc cờ đó), nên đếm mọi lời gọi.
package breaker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"strconv"
	"sync"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
)

// Config là các tuỳ chọn opossum mà Nest dùng (resilience.config.ts).
type Config struct {
	Ten               string        // name
	Timeout           time.Duration // timeout
	NguongLoiPhanTram float64       // errorThresholdPercentage, so nghiêm >; số lẻ được như opossum
	NguongLuot        int           // volumeThreshold
	CuaSo             time.Duration // rollingCountTimeout
	SoBucket          int           // rollingCountBuckets
	ThoiGianMo        time.Duration // resetTimeout
}

// CauHinhESSearch là cfg.targets['es-search'] của resilience.config.ts:19-25,
// 49-52 (timeout hằng 1500 ms, không có env), cộng số bucket mặc định của
// opossum (circuit.js:184). Dòng S0 của oracle khoá từng giá trị.
func CauHinhESSearch() Config {
	return Config{
		Ten:               "es-search",
		Timeout:           1500 * time.Millisecond,
		NguongLoiPhanTram: 50,
		NguongLuot:        5,
		CuaSo:             10 * time.Second,
		SoBucket:          10,
		ThoiGianMo:        30 * time.Second,
	}
}

// ErrOpen: breaker từ chối lời gọi mà không chạy fn (EOPENBREAKER của
// opossum). Chữ trùng message của Nest, vì chữ này đi vào log
// search.fallback_triggered.
var ErrOpen = errors.New("Breaker is open")

// ErrTimeout: lời gọi quá Config.Timeout (ETIMEDOUT của opossum). So bằng
// errors.Is. Lỗi mà Do trả mang chữ theo Timeout của cấu hình,
// "Timed out after <ms>ms"; với es-search nó trùng chữ của ErrTimeout.
var ErrTimeout error = loiHetGio{sau: 1500 * time.Millisecond}

// loiHetGio là lỗi hết giờ; mọi giá trị của kiểu này khớp ErrTimeout.
type loiHetGio struct{ sau time.Duration }

func (e loiHetGio) Error() string {
	return "Timed out after " + strconv.FormatInt(e.sau.Milliseconds(), 10) + "ms"
}

func (loiHetGio) Is(target error) bool {
	_, ok := target.(loiHetGio)
	return ok
}

// loiPanic: fn panic. Như TypeError ném trong action của opossum (ca S11 của
// oracle), đây là một failure bình thường: lời gọi nhận lỗi này, và ở route
// search thì chạy FTS. Panic ở goroutine riêng mà không bắt thì sập cả tiến
// trình. Stack được log lúc bắt.
type loiPanic struct{ giaTri any }

func (e *loiPanic) Error() string { return fmt.Sprintf("panic: %v", e.giaTri) }

func (e *loiPanic) Unwrap() error {
	err, _ := e.giaTri.(error)
	return err
}

// trangThai theo tên của Nest (CircuitBreakerService.getState).
type trangThai uint8

const (
	dong  trangThai = iota // CLOSED
	mo                     // OPEN
	nuaMo                  // HALF_OPEN
)

func (s trangThai) String() string {
	switch s {
	case mo:
		return "OPEN"
	case nuaMo:
		return "HALF_OPEN"
	default:
		return "CLOSED"
	}
}

// dem là số đếm của một bucket (status.js bucket()), chỉ các số dùng để quyết
// định hay để đối chiếu với oracle.
type dem struct {
	fires, failures, successes, rejects, timeouts int
}

// chuyen là một lần đổi trạng thái, để log sau khi nhả khoá.
type chuyen struct{ tu, den trangThai }

// Breaker là một breaker có tên, dùng chung cho mọi lời gọi của process (như
// breaker "dính" theo tên của Nest). An toàn khi gọi đồng thời.
type Breaker struct {
	cfg    Config
	khoang time.Duration // độ dài một bucket: Math.floor(rollingCountTimeout / rollingCountBuckets) ms
	loiHG  error         // lỗi hết giờ theo cfg.Timeout
	log    *slog.Logger
	m      *Metric          // nil: không phát metric
	now    func() time.Time // mặc định clock.NowMono (đồng hồ đơn điệu); test thay để giả đồng hồ tường nhảy

	mu        sync.Mutex
	daTao     bool          // lần Do đầu tiên đã neo cửa sổ
	lanDoc    time.Time     // lần đọc now gần nhất
	daTroi    time.Duration // thời gian đã trôi kể từ lúc tạo; không bao giờ giảm
	chiSo     int64         // chỉ số bucket hiện tại = daTroi / khoang
	bucket    []dem         // vòng SoBucket bucket; bucket[chiSo % SoBucket] là bucket hiện tại
	trangThai trangThai
	choDong   bool // pendingClose của opossum: HALF_OPEN còn lượt thử
}

// New dựng breaker với cấu hình cfg. Không đọc đồng hồ: pha của bucket neo ở
// lần Do đầu tiên. Cấu hình không dựng được cửa sổ hay hẹn giờ là lỗi lập
// trình, nên New panic. logger nil thì dùng slog.Default(). m nil thì không
// phát metric; khác nil thì cb_state{name} = 0 (CLOSED) ngay lúc dựng.
func New(cfg Config, logger *slog.Logger, m *Metric) *Breaker {
	if cfg.SoBucket <= 0 || cfg.Timeout <= 0 || cfg.ThoiGianMo <= 0 ||
		cfg.CuaSo.Milliseconds()/int64(cfg.SoBucket) <= 0 {
		panic(fmt.Sprintf("breaker %q: cấu hình sai: Timeout %v, CuaSo %v, SoBucket %d, ThoiGianMo %v",
			cfg.Ten, cfg.Timeout, cfg.CuaSo, cfg.SoBucket, cfg.ThoiGianMo))
	}
	if logger == nil {
		logger = slog.Default()
	}
	m.datTrangThai(cfg.Ten, dong)
	return &Breaker{
		cfg:    cfg,
		khoang: time.Duration(cfg.CuaSo.Milliseconds()/int64(cfg.SoBucket)) * time.Millisecond,
		loiHG:  loiHetGio{sau: cfg.Timeout},
		log:    logger,
		m:      m,
		now:    clock.NowMono,
		bucket: make([]dem, cfg.SoBucket),
	}
}

// Do chạy fn dưới breaker, như breaker.fire(action) của opossum:
//   - breaker từ chối (R2): trả ErrOpen, không gọi fn;
//   - fn xong trong Timeout: trả đúng lỗi của fn (nil khi thành công);
//   - quá Timeout: huỷ ctx đã truyền cho fn (ID-017) và trả lỗi hết giờ ngay,
//     không chờ fn. fn vẫn chạy nốt trên goroutine của nó; kết quả bị bỏ.
//
// fn chạy trên goroutine riêng với ctx con của ctx. Vì fn có thể còn chạy sau
// khi Do trả lỗi hết giờ, bên gọi chỉ được đọc kết quả mà fn ghi ra khi Do trả
// nil. ctx của bên gọi nên là context.WithoutCancel (S53): client ngắt không
// được làm thành failure.
func (b *Breaker) Do(ctx context.Context, fn func(ctx context.Context) error) error {
	b.mu.Lock()
	b.troi()
	b.hienTai().fires++
	if b.trangThai != dong && !b.choDong {
		b.hienTai().rejects++
		b.mu.Unlock()
		b.m.ghiGoi(b.cfg.Ten, ErrOpen)
		return ErrOpen
	}
	b.choDong = false
	b.mu.Unlock()

	// Khi Do trả, ctx của fn bị huỷ, kể cả lúc hết giờ: lời gọi ES dừng ngay
	// khi đó và client ES không thử lại (ID-017; Nest để action chạy tới cùng).
	ctxFn, huy := context.WithCancel(ctx)
	defer huy()
	kq := make(chan error, 1) // có đệm: kết quả về muộn không chặn goroutine của fn
	go b.chay(ctx, ctxFn, fn, kq)

	hen := time.NewTimer(b.cfg.Timeout)
	defer hen.Stop()
	select {
	case err := <-kq:
		b.ketThuc(ctx, err, false)
		b.m.ghiGoi(b.cfg.Ten, err)
		return err
	case <-hen.C:
		b.ketThuc(ctx, b.loiHG, true)
		b.m.ghiGoi(b.cfg.Ten, b.loiHG)
		return b.loiHG
	}
}

// chay gọi fn và gửi kết quả vào kq. Panic của fn thành *loiPanic.
func (b *Breaker) chay(ctx, ctxFn context.Context, fn func(ctx context.Context) error, kq chan<- error) {
	defer func() {
		if r := recover(); r != nil {
			b.log.ErrorContext(ctx, "breaker: hàm được bọc panic",
				slog.String("name", b.cfg.Ten),
				slog.String("panic", fmt.Sprint(r)),
				slog.String("stack", string(debug.Stack())))
			kq <- &loiPanic{giaTri: r}
		}
	}()
	kq <- fn(ctxFn)
}

// ketThuc ghi sổ một lời gọi đã chạy: thành công (R9) hay failure (R3, R4).
func (b *Breaker) ketThuc(ctx context.Context, err error, hetGio bool) {
	b.mu.Lock()
	b.troi()
	c := b.hienTai()
	var ch chuyen
	var doi bool
	if err == nil {
		c.successes++
		if b.trangThai == nuaMo {
			ch, doi = b.dongLai()
		}
	} else {
		if hetGio {
			c.timeouts++
		}
		c.failures++
		ch, doi = b.xetMo()
	}
	if doi {
		b.m.ghiChuyen(b.cfg.Ten, ch)
	}
	b.mu.Unlock()
	if doi {
		b.ghiLog(ctx, ch)
	}
}

// xetMo là fail() của circuit.js, chạy sau khi đã cộng failure.
func (b *Breaker) xetMo() (chuyen, bool) {
	if b.trangThai == nuaMo {
		return b.moRa()
	}
	t := b.tong()
	if t.fires < b.cfg.NguongLuot {
		return chuyen{}, false
	}
	// Cùng phép tính số thực như JS: failures / fires * 100 > errorThresholdPercentage.
	if float64(t.failures)/float64(t.fires)*100 > b.cfg.NguongLoiPhanTram {
		return b.moRa()
	}
	return chuyen{}, false
}

// moRa là open() của circuit.js: đang OPEN thì không làm gì (không hẹn lại).
func (b *Breaker) moRa() (chuyen, bool) {
	if b.trangThai == mo {
		return chuyen{}, false
	}
	tu := b.trangThai
	b.trangThai = mo
	b.choDong = false
	time.AfterFunc(b.cfg.ThoiGianMo, b.hetHenMo)
	return chuyen{tu: tu, den: mo}, true
}

// hetHenMo là _halfOpen của circuit.js: hết hẹn thì HALF_OPEN với một lượt thử.
// Từ OPEN chỉ có đường ra là hẹn này (moRa khi đang OPEN không hẹn lại, dongLai
// chỉ chạy từ HALF_OPEN), nên hẹn chạy lúc breaker luôn đang OPEN và không cần
// dừng hẹn như clearTimeout trong close() của opossum; vẫn kiểm cho chắc.
func (b *Breaker) hetHenMo() {
	b.mu.Lock()
	if b.trangThai != mo {
		b.mu.Unlock()
		return
	}
	b.trangThai = nuaMo
	b.choDong = true
	ch := chuyen{tu: mo, den: nuaMo}
	b.m.ghiChuyen(b.cfg.Ten, ch)
	b.mu.Unlock()
	b.ghiLog(context.Background(), ch)
}

// dongLai là close() của circuit.js, gọi khi lượt thử của HALF_OPEN thành công.
func (b *Breaker) dongLai() (chuyen, bool) {
	tu := b.trangThai
	b.trangThai = dong
	b.choDong = false
	return chuyen{tu: tu, den: dong}, true
}

func (b *Breaker) ghiLog(ctx context.Context, ch chuyen) {
	muc := slog.LevelInfo
	if ch.den == mo {
		muc = slog.LevelWarn
	}
	b.log.LogAttrs(ctx, muc, "cb_state",
		slog.String("name", b.cfg.Ten),
		slog.String("from", ch.tu.String()),
		slog.String("to", ch.den.String()))
}

// troi đưa cửa sổ tới thời điểm hiện tại (rotateBucket của status.js). Lần gọi
// đầu tiên neo cửa sổ. Phải giữ b.mu.
func (b *Breaker) troi() {
	now := b.now()
	if !b.daTao {
		b.daTao = true
		b.lanDoc = now
		return
	}
	if d := now.Sub(b.lanDoc); d > 0 {
		b.daTroi += d
	}
	b.lanDoc = now
	moi := int64(b.daTroi / b.khoang)
	n := int64(len(b.bucket))
	if moi-b.chiSo >= n {
		clear(b.bucket)
	} else {
		for i := b.chiSo + 1; i <= moi; i++ {
			b.bucket[i%n] = dem{}
		}
	}
	b.chiSo = moi
}

// hienTai là bucket hiện tại (window[0] của status.js). Phải giữ b.mu.
func (b *Breaker) hienTai() *dem { return &b.bucket[b.chiSo%int64(len(b.bucket))] }

// tong là stats của status.js: tổng mọi bucket trong cửa sổ. Phải giữ b.mu.
func (b *Breaker) tong() dem {
	var t dem
	for _, c := range b.bucket {
		t.fires += c.fires
		t.failures += c.failures
		t.successes += c.successes
		t.rejects += c.rejects
		t.timeouts += c.timeouts
	}
	return t
}

// anh chụp số đếm của cửa sổ và trạng thái tại lúc gọi. Chỉ test dùng. Chưa
// có lần Do nào thì không neo cửa sổ.
func (b *Breaker) anh() (dem, trangThai) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.daTao {
		b.troi()
	}
	return b.tong(), b.trangThai
}
