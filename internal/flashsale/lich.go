package flashsale

import (
	"context"
	"fmt"
	"runtime/debug"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/flashsale/internal/flashsaledb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
	"github.com/ddevtk/flash-sale-golang/internal/platform/worker"
)

// Lich là worker flash-sale: đưa chiến dịch qua vòng đời của nó đúng giờ. Nest hẹn mỗi
// bước bằng một job BullMQ; Go đọc lịch từ DB (ID-047), nên không có job nào để mất: bước
// hỏng hay lỡ thì nhịp sau thấy lại và làm tiếp.
//
// Nhiều process cùng chạy được: mỗi bước khoá dòng chiến dịch (SKIP LOCKED) rồi kiểm lại
// trạng thái, mỗi lượt phát vé giữ một khoá Redis.
//
// Mọi lời gọi ra ngoài đều có hạn vài giây: mỗi chiến dịch chỉ có một việc chạy một lúc,
// nên một lời gọi treo là chiến dịch đó đứng yên.
type Lich struct {
	d   DepsNgam
	kho *khoFlash
	q   *flashsaledb.Queries

	mu       sync.Mutex
	dangLam  map[uuid.UUID]bool  // chiến dịch có việc đang chạy trong process này
	luotXong map[uuid.UUID]int64 // lượt phát vé cuối đã làm hay đã nhường
	luotNo   map[uuid.UUID]int64 // lượt phát vé không rõ Redis đã làm chưa
	ma       string              // phân biệt process này trong khoá lượt
	goi      chan struct{}       // vừa xong một bước, xem lại ngay
	dung     chan struct{}
	motDung  sync.Once
	vongXong chan struct{} // nil khi chưa Chay
}

func NewLich(d DepsNgam) *Lich {
	d = d.macDinh()
	return &Lich{d: d, kho: newKhoFlash(d), q: flashsaledb.New(d.DB), dangLam: map[uuid.UUID]bool{}, luotXong: map[uuid.UUID]int64{},
		luotNo: map[uuid.UUID]int64{}, ma: uuid.NewString(), goi: make(chan struct{}, 1), dung: make(chan struct{})}
}

// iso là new Date().toISOString().
func (l *Lich) iso() string { return httpx.ChuoiISO(l.d.Now()) }

// ── Khi nào làm gì ──────────────────────────────────────────────────────────

type viec int

const (
	khongGi viec = iota
	vNapSan
	vMoBan
	vPhatVe
	vKetThuc
	vDon
)

func (v viec) String() string {
	return [...]string{"không gì", "nạp sẵn", "mở bán", "phát vé", "kết thúc", "dọn"}[v]
}

// viecCua cho biết lúc now chiến dịch tới hạn việc gì; luot là số thứ tự lượt phát vé, đếm
// từ giờ mở; tiep là mốc phải xem lại (zero: không có, chờ trạng thái đổi).
func viecCua(c flashsaledb.ChienDichTheoDoiRow, now time.Time) (v viec, luot int64, tiep time.Time) {
	switch c.Status {
	case ttHen, ttNap, ttBan:
		if !now.Before(c.EndTime) { // kể cả chiến dịch chưa kịp mở
			return vKetThuc, 0, time.Time{}
		}
	case ttHet:
		if now.Before(c.EndTime.Add(hanDuGiay * time.Second)) {
			return vDon, 0, time.Time{}
		}
		return khongGi, 0, time.Time{}
	default:
		return khongGi, 0, time.Time{}
	}
	toi, moc := vMoBan, c.StartTime
	switch c.Status {
	case ttHen:
		toi, moc = vNapSan, c.StartTime.Add(-napTruoc)
	case ttBan:
		toi = vPhatVe
	}
	if now.Before(moc) {
		return khongGi, 0, moc
	}
	if toi != vPhatVe {
		return toi, 0, time.Time{}
	}
	nhip := time.Duration(c.QueueIntervalMs) * time.Millisecond
	luot = int64(now.Sub(c.StartTime) / nhip)
	if tiep = c.StartTime.Add(time.Duration(luot+1) * nhip); tiep.After(c.EndTime) {
		tiep = c.EndTime
	}
	return vPhatVe, luot, tiep
}

// lam chạy một việc; xemLai: bước sau có thể đã tới hạn.
func (l *Lich) lam(ctx context.Context, id uuid.UUID, v viec, luot int64) (xemLai bool, err error) {
	switch v {
	case vNapSan:
		return l.NapSan(ctx, id)
	case vMoBan:
		return l.MoBan(ctx, id)
	case vPhatVe:
		l.mu.Lock()
		cuoi, co := l.luotXong[id]
		l.mu.Unlock()
		if co && cuoi >= luot {
			return false, nil
		}
		if _, err := l.PhatVe(ctx, id, luot); err != nil {
			return false, err
		}
		l.mu.Lock()
		l.luotXong[id] = luot
		l.mu.Unlock()
	case vKetThuc:
		_, err := l.KetThuc(ctx, id)
		return false, err
	case vDon:
		l.mu.Lock()
		delete(l.luotXong, id)
		delete(l.luotNo, id)
		l.mu.Unlock()
		_, err := l.Don(ctx, id)
		return false, err
	}
	return false, nil
}

func (l *Lich) theoDoi(ctx context.Context) ([]flashsaledb.ChienDichTheoDoiRow, error) {
	ctx, huy := context.WithTimeout(ctx, hanDoc)
	defer huy()
	return l.q.ChienDichTheoDoi(ctx, l.d.Now().UTC().Add(-hanDuGiay*time.Second))
}

// ── Vòng lặp ────────────────────────────────────────────────────────────────

// nhipToiDa: lâu nhất bao lâu thì đọc lại DB. Chiến dịch vừa lên lịch hay bước vừa hỏng
// trễ nhiều nhất chừng này.
const nhipToiDa = time.Second

// Worker gói l thành worker.Worker: Dung ngừng nhận việc mới, Cho chờ việc đang chạy.
func (l *Lich) Worker(drain *lifecycle.DrainTracker) worker.Worker {
	dungLai := func(context.Context) error { l.motDung.Do(func() { close(l.dung) }); return nil }
	return worker.Worker{
		Ten: worker.FlashSale,
		Chay: func(ctx context.Context) error {
			l.vongXong = make(chan struct{})
			go l.vong(context.WithoutCancel(ctx), drain)
			return nil
		},
		Dung: dungLai,
		Cho: func(ctx context.Context) error {
			_ = dungLai(ctx)
			if l.vongXong != nil {
				select {
				case <-l.vongXong:
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			return drain.AwaitDrain(ctx, worker.FlashSale, lifecycle.Phase2Budget)
		},
	}
}

func (l *Lich) vong(ctx context.Context, drain *lifecycle.DrainTracker) {
	defer close(l.vongXong)
	hen := time.NewTimer(0)
	defer hen.Stop()
	for {
		select {
		case <-l.dung:
			return
		case <-hen.C:
		case <-l.goi:
		}
		hen.Reset(l.motNhip(ctx, drain))
	}
}

// motNhip giao mỗi chiến dịch tới hạn cho một goroutine riêng, để một cái chậm hay hỏng
// không làm trễ cái khác; trả về thời gian ngủ tới mốc gần nhất.
func (l *Lich) motNhip(ctx context.Context, drain *lifecycle.DrainTracker) time.Duration {
	ds, err := l.theoDoi(ctx)
	if err != nil {
		l.d.Logger.ErrorContext(ctx, "flash sale: không đọc được lịch chiến dịch", "error", err)
		return nhipToiDa
	}
	ngu := nhipToiDa
	for _, c := range ds {
		now := l.d.Now()
		v, luot, tiep := viecCua(c, now)
		if !tiep.IsZero() {
			ngu = min(ngu, max(0, tiep.Sub(now)))
		}
		if v == khongGi || !l.nhan(c.ID) {
			continue
		}
		drain.Add(worker.FlashSale)
		go func() {
			defer drain.Done(worker.FlashSale)
			xemLai := l.lamMot(ctx, c.ID, v, luot)
			l.tra(c.ID)
			if xemLai { // sau khi trả: nhịp gọi thêm phải nhận được chiến dịch này
				select {
				case l.goi <- struct{}{}:
				default:
				}
			}
		}()
	}
	return ngu
}

func (l *Lich) lamMot(ctx context.Context, id uuid.UUID, v viec, luot int64) (xemLai bool) {
	defer func() {
		if r := recover(); r != nil {
			l.d.Logger.ErrorContext(ctx, "flash sale: việc của chiến dịch panic", "campaignId", id, "viec", v.String(), "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
		}
	}()
	xemLai, err := l.lam(ctx, id, v, luot)
	if err != nil {
		l.d.Logger.ErrorContext(ctx, "flash sale: việc của chiến dịch hỏng, nhịp sau làm lại", "campaignId", id, "viec", v.String(), "error", err)
	}
	return xemLai
}

func (l *Lich) nhan(id uuid.UUID) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.dangLam[id] {
		return false
	}
	l.dangLam[id] = true
	return true
}

func (l *Lich) tra(id uuid.UUID) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.dangLam, id)
}
