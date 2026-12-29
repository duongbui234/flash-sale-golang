package notification

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/notification/internal/notificationdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
	"github.com/ddevtk/flash-sale-golang/internal/platform/worker"
)

const (
	thuCungLuc  = 8                // concurrency của BullMQ bên Nest
	thuLanToiDa = 5                // attempts
	thuLui      = 5 * time.Second  // gấp đôi sau mỗi lần hỏng: 5, 10, 20, 40 giây
	thuGiuCho   = 2 * time.Minute  // dài hơn hạn gửi: hết giờ là chắc chắn người giữ đã chết
	thuHan      = 30 * time.Second // hạn gửi một thư
	thuNhip     = time.Second
	hanGhiThu   = 5 * time.Second
)

// DepsThu là hạ tầng của worker notification-email. Han, NhipHoi bằng 0 ⇒ 30 giây, 1 giây.
type DepsThu struct {
	DB           *pgxpool.Pool
	SMTP         SMTP
	Now          func() time.Time
	Logger       *slog.Logger
	Han, NhipHoi time.Duration
}

// GuiThu là worker notification-email: gửi các dòng QUEUED của email_delivery_logs. Bảng là
// hàng đợi (Nest dùng BullMQ), nên thư cùng COMMIT với thông báo và không mất khi Redis mất.
// Nhiều process cùng chạy được: mỗi dòng một người giữ (SKIP LOCKED và giờ giữ chỗ).
//
// Địa chỉ, tiêu đề và nội dung không vào log.
type GuiThu struct {
	d     DepsThu
	may   *mayGui
	q     *notificationdb.Queries
	drain *lifecycle.DrainTracker

	dang     atomic.Int32 // số thư đang gửi
	goi      chan struct{}
	dung     chan struct{}
	motDung  sync.Once
	vongXong chan struct{} // nil khi chưa Chay
}

func NewGuiThu(d DepsThu) (*GuiThu, error) {
	may, err := newMayGui(d.SMTP)
	if err != nil {
		return nil, fmt.Errorf("notification-email: %w", err)
	}
	d.Now, d.Logger = macDinh(d.Now, d.Logger)
	if d.Han == 0 {
		d.Han = thuHan
	}
	if d.NhipHoi == 0 {
		d.NhipHoi = thuNhip
	}
	return &GuiThu{d: d, may: may, q: notificationdb.New(d.DB), drain: lifecycle.NewDrainTracker(), goi: make(chan struct{}, 1), dung: make(chan struct{})}, nil
}

// Worker nối vòng gửi vào vòng đời của process. Tắt máy thì chờ thư đang gửi; thư nào chưa
// kịp xong sẽ được gửi lại khi hết giờ giữ chỗ.
func (g *GuiThu) Worker(drain *lifecycle.DrainTracker) worker.Worker {
	g.drain = drain
	dungLai := func(context.Context) error { g.motDung.Do(func() { close(g.dung) }); return nil }
	return worker.Worker{
		Ten: worker.NotificationEmail,
		Chay: func(ctx context.Context) error {
			g.vongXong = make(chan struct{})
			go g.vong(context.WithoutCancel(ctx))
			return nil
		},
		Dung: dungLai,
		Cho: func(ctx context.Context) error {
			_ = dungLai(ctx)
			if g.vongXong != nil {
				select {
				case <-g.vongXong:
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			return g.drain.AwaitDrain(ctx, worker.NotificationEmail, lifecycle.Phase2Budget)
		},
	}
}

func (g *GuiThu) vong(ctx context.Context) {
	defer close(g.vongXong)
	hen := time.NewTimer(0)
	defer hen.Stop()
	for {
		select {
		case <-g.dung:
			return
		case <-hen.C:
		case <-g.goi:
		}
		if _, err := g.motLuot(ctx); err != nil {
			g.d.Logger.ErrorContext(ctx, "notification-email: không lấy được thư chờ gửi", "error", err)
		}
		hen.Reset(g.d.NhipHoi)
	}
}

// motLuot giao mỗi thư tới hạn cho một goroutine, tối đa thuCungLuc thư cùng lúc; trả số
// thư đã giao.
func (g *GuiThu) motLuot(ctx context.Context) (int, error) {
	con := thuCungLuc - g.dang.Load()
	if con <= 0 {
		return 0, nil
	}
	ds, err := g.nhan(ctx, con)
	for _, t := range ds {
		g.dang.Add(1)
		g.drain.Add(worker.NotificationEmail)
		go func() {
			defer func() {
				g.dang.Add(-1)
				g.drain.Done(worker.NotificationEmail)
				select {
				case g.goi <- struct{}{}:
				default:
				}
			}()
			g.guiMot(ctx, t)
		}()
	}
	return len(ds), err
}

type thuCho struct {
	id                uuid.UUID
	to, tieuDe, noiDu string
	lan               int32
}

// nhan giữ chỗ tối đa n thư tới hạn.
func (g *GuiThu) nhan(ctx context.Context, n int32) ([]thuCho, error) {
	ctx, huy := context.WithTimeout(ctx, hanGhiThu)
	defer huy()
	luc := lucGhi(g.d.Now)
	rows, err := g.q.NhanThu(ctx, notificationdb.NhanThuParams{Luc: luc, SoDong: n, ToiDa: thuLanToiDa, GiuDen: luc.Add(thuGiuCho)})
	if err != nil {
		return nil, err
	}
	var ds []thuCho
	for _, r := range rows {
		if r.Status == "FAILED" {
			g.d.Logger.ErrorContext(ctx, "notification-email: thư đã thử đủ số lần, thôi gửi", "id", r.ID)
			continue
		}
		ds = append(ds, thuCho{id: r.ID, to: r.ToEmail, tieuDe: r.Subject, noiDu: *r.Html, lan: r.Attempts})
	}
	return ds, nil
}

func (g *GuiThu) guiMot(ctx context.Context, t thuCho) {
	defer func() {
		if r := recover(); r != nil { // dòng còn giữ chỗ, hết giờ thì được gửi lại
			g.d.Logger.ErrorContext(ctx, "notification-email: panic", "id", t.id, "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
		}
	}()
	if err := g.gui(ctx, t); err != nil {
		g.ghiHong(ctx, t, err)
		return
	}
	g.ghiXong(ctx, t, maThu(g.may.tu, t.id))
}

func (g *GuiThu) gui(ctx context.Context, t thuCho) error {
	thu, err := dungThu(g.may.tu, t.to, t.tieuDe, t.noiDu, t.id, g.d.Now())
	if err != nil {
		return err
	}
	to, err := docDiaChi(t.to)
	if err != nil {
		return err
	}
	ctx, huy := context.WithTimeout(ctx, g.d.Han)
	defer huy()
	return g.may.gui(ctx, to, thu)
}

func (g *GuiThu) ghiXong(ctx context.Context, t thuCho, ma string) {
	g.ghi(ctx, t, func(ctx context.Context) error {
		return g.q.ThuXong(ctx, notificationdb.ThuXongParams{ID: t.id, ProviderID: ma, Luc: lucGhi(g.d.Now)})
	})
}

func (g *GuiThu) ghiHong(ctx context.Context, t thuCho, loi error) {
	luc := lucGhi(g.d.Now)
	p := notificationdb.ThuHongParams{ID: t.id, Attempts: t.lan, Luc: luc}
	chu := chuLoi(loi)
	p.Loi = &chu
	if t.lan < thuLanToiDa {
		tiep := luc.Add(thuLui << (t.lan - 1))
		p.Tiep = &tiep
		g.d.Logger.WarnContext(ctx, "notification-email: gửi hỏng, sẽ thử lại", "id", t.id, "lan", t.lan, "loi", loaiLoiThu(loi))
	} else {
		g.d.Logger.ErrorContext(ctx, "notification-email: gửi hỏng lần cuối", "id", t.id, "lan", t.lan, "loi", loaiLoiThu(loi))
	}
	g.ghi(ctx, t, func(ctx context.Context) error { return g.q.ThuHong(ctx, p) })
}

// ghi thử ba lần: thư đã đi mà không ghi được thì hết giờ giữ chỗ người nhận có thư thứ hai.
func (g *GuiThu) ghi(ctx context.Context, t thuCho, f func(context.Context) error) {
	ctx, huy := context.WithTimeout(ctx, 3*hanGhiThu)
	defer huy()
	var err error
	for range 3 {
		lan, huy := context.WithTimeout(ctx, hanGhiThu)
		err = f(lan)
		huy()
		if err == nil {
			return
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
	g.d.Logger.ErrorContext(ctx, "notification-email: không ghi được kết quả gửi", "id", t.id, "error", err)
}

// chuLoi: chữ máy chủ trả có thể không phải UTF-8 hay có NUL, Postgres đều từ chối. Cắt
// 5000 ký tự như Nest.
func chuLoi(err error) string {
	s := strings.ReplaceAll(strings.ToValidUTF8(err.Error(), "?"), "\x00", "")
	if utf8.RuneCountInString(s) > 5000 {
		s = string([]rune(s)[:5000])
	}
	return s
}
