// Package cron chạy các cron của SP4a (spec SP4 §3.3) trên robfig/cron/v3 với
// biểu thức 6 trường có giây (cron.WithSeconds), mỗi job một *time.Location
// riêng, và gói mỗi job thành một worker.Worker tắt hai pha.
//
// Biểu thức @Cron của Nest đổi sang 6 trường: EVERY_SECOND = "* * * * * *",
// EVERY_HOUR = "0 0 * * * *", '0 1 1 * *' = "0 0 1 1 * *", '0 2 * * *' =
// "0 0 2 * * *".
//
// Chồng nhịp: nhịp tới khi nhịp trước của CÙNG job chưa xong thì bỏ
// (cron.SkipIfStillRunning, phán quyết R-1 của controller, không đo trên Nest).
// @nestjs/schedule không await tick async (gọi hàm rồi bỏ promise), nên bên
// Nest hai nhịp CÓ THỂ chạy chồng. Mọi job SP4a đều đã an toàn khi chồng —
// khoá advisory / Redis NX, SKIP LOCKED hay idempotent — nên bỏ nhịp chỉ làm
// giảm độ song song, không đổi kết quả ghi.
//
// Panic trong job bị bắt và log Error (kiểu giá trị panic và stack), tiến
// trình sống tiếp, nhịp sau vẫn chạy. Recover phải nằm TRONG SkipIfStillRunning:
// bản v3.0.1 trả token bằng câu lệnh thường sau j.Run(), không defer, nên một
// panic lọt ra sẽ khoá job vĩnh viễn.
package cron

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	robfig "github.com/robfig/cron/v3"

	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
	"github.com/ddevtk/flash-sale-golang/internal/platform/worker"
)

// Job là một cron chạy ngầm.
type Job struct {
	Ten      string         // tên worker (worker.TatCa)
	BieuThuc string         // 6 trường có giây, vd "* * * * * *", "0 0 * * * *", "0 0 1 1 * *"
	Loc      *time.Location // nil ⇒ UTC
	Chay     func(ctx context.Context)
}

// boPhanTich: đúng 6 trường, trường đầu là giây (cron.WithSeconds).
var boPhanTich = robfig.NewParser(robfig.Second | robfig.Minute | robfig.Hour |
	robfig.Dom | robfig.Month | robfig.Dow | robfig.Descriptor)

// lich phân tích BieuThuc và gắn Loc (nil ⇒ UTC) vào lịch, để Next cho cùng
// một thời điểm dù đầu vào ở múi giờ nào.
func lich(j Job) (robfig.Schedule, *time.Location, error) {
	loc := j.Loc
	if loc == nil {
		loc = time.UTC
	}
	s, err := boPhanTich.Parse(j.BieuThuc)
	if err != nil {
		return nil, nil, fmt.Errorf("cron %s: biểu thức %q: %w", j.Ten, j.BieuThuc, err)
	}
	if spec, ok := s.(*robfig.SpecSchedule); ok {
		spec.Location = loc
	}
	return s, loc, nil
}

// NewWorker gói j thành worker.Worker. Chay khởi động lịch (biểu thức hỏng ⇒
// Chay trả lỗi, app không khởi động); Dung (pha 1) ngừng nhịp mới; Cho (pha 2)
// chờ nhịp đang chạy xong, tính ở drain nguồn "cron:"+Ten. Job chạy dưới ctx
// của Chay đã bỏ huỷ: tắt máy đi qua Dung/Cho, không huỷ nhịp giữa chừng.
func NewWorker(j Job, drain *lifecycle.DrainTracker, log *slog.Logger) worker.Worker {
	c := &cronNgam{job: j, nguon: "cron:" + j.Ten, drain: drain, log: log.With(slog.String("cron", j.Ten))}
	return worker.Worker{Ten: j.Ten, Chay: c.chay, Dung: c.dung, Cho: c.cho}
}

type cronNgam struct {
	job   Job
	nguon string
	drain *lifecycle.DrainTracker
	log   *slog.Logger

	mu     sync.Mutex
	c      *robfig.Cron
	daDung bool
	xong   context.Context // ctx của c.Stop(): Done khi mọi nhịp đang chạy đã về
}

func (w *cronNgam) chay(ctx context.Context) error {
	s, loc, err := lich(w.job)
	if err != nil {
		return err
	}
	ctxNen := context.WithoutCancel(ctx)
	lg := loggerCron{w.log}
	c := robfig.New(robfig.WithLocation(loc), robfig.WithLogger(lg))
	c.Schedule(s, robfig.NewChain(robfig.SkipIfStillRunning(lg)).Then(robfig.FuncJob(func() { w.nhip(ctxNen) })))

	w.mu.Lock()
	defer w.mu.Unlock()
	if w.daDung || w.c != nil {
		return nil
	}
	w.c = c
	c.Start()
	return nil
}

// nhip chạy một lần job. drain.Done chạy SAU khi recover đã log.
func (w *cronNgam) nhip(ctx context.Context) {
	w.drain.Add(w.nguon)
	defer w.drain.Done(w.nguon)
	defer func() {
		if r := recover(); r != nil {
			w.log.ErrorContext(ctx, "cron: nhịp panic",
				slog.String("panic", fmt.Sprintf("%T", r)),
				slog.String("stack", string(debug.Stack())))
		}
	}()
	w.job.Chay(ctx)
}

// dung (pha 1): ngừng lên lịch nhịp mới. Gọi nhiều lần được.
func (w *cronNgam) dung(context.Context) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.daDung {
		return nil
	}
	w.daDung = true
	if w.c != nil {
		w.xong = w.c.Stop()
	}
	return nil
}

// cho (pha 2): chờ mọi nhịp robfig đã phát đi về, rồi chờ drain về 0. Chưa
// Dung thì Dung trước.
func (w *cronNgam) cho(ctx context.Context) error {
	_ = w.dung(ctx)
	w.mu.Lock()
	xong := w.xong
	w.mu.Unlock()
	if xong != nil {
		select {
		case <-xong.Done():
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return w.drain.AwaitDrain(ctx, w.nguon, lifecycle.Phase2Budget)
}

// loggerCron nối cron.Logger của robfig vào slog: Info của robfig (lên lịch,
// thức, chạy, bỏ nhịp) là chi tiết vận hành ⇒ Debug; Error ⇒ Error.
type loggerCron struct{ log *slog.Logger }

func (l loggerCron) Info(msg string, kv ...any) { l.log.Debug("cron: "+msg, kv...) }

func (l loggerCron) Error(err error, msg string, kv ...any) {
	l.log.Error("cron: "+msg, append(kv, slog.String("err", err.Error()))...)
}
