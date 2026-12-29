package lifecycle

import (
	"context"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
)

// Budget khớp ShutdownService của NestJS. K8s manifest đặt
// terminationGracePeriodSeconds=45 = 15s preStop + 2+20+5 + 3s đệm.
// ĐỔI CÁC HẰNG SỐ NÀY THÌ PHẢI ĐỔI CẢ MANIFEST.
const (
	Phase1Budget = 2 * time.Second  // ngừng nhận việc mới
	Phase2Budget = 20 * time.Second // drain việc đang bay
	Phase3Budget = 5 * time.Second  // đóng tài nguyên
)

type hook struct {
	name string
	fn   func(context.Context) error
}

type Shutdown struct {
	logger     *slog.Logger
	p1, p2, p3 []hook
	doPha      *prometheus.HistogramVec // nil: không đo
}

func NewShutdown(logger *slog.Logger) *Shutdown { return &Shutdown{logger: logger} }

func (s *Shutdown) RegisterPhase1(name string, fn func(context.Context) error) {
	s.p1 = append(s.p1, hook{name, fn})
}
func (s *Shutdown) RegisterPhase2(name string, fn func(context.Context) error) {
	s.p2 = append(s.p2, hook{name, fn})
}
func (s *Shutdown) RegisterPhase3(name string, fn func(context.Context) error) {
	s.p3 = append(s.p3, hook{name, fn})
}

func (s *Shutdown) Run(ctx context.Context, signal string) error {
	s.logger.Info("shutdown bắt đầu", slog.String("signal", signal))
	s.runPhase(ctx, 1, s.p1, Phase1Budget)
	s.runPhase(ctx, 2, s.p2, Phase2Budget)
	s.runPhase(ctx, 3, s.p3, Phase3Budget)
	s.logger.Info("shutdown hoàn tất")
	return nil
}

// runPhase chạy song song các hook trong cùng pha và LUÔN trả về trong budget.
// Hook treo không được kéo dài pha — đó là điều kiện để K8s không SIGKILL giữa
// chừng. Nếu một hook phớt lờ ctx và không bao giờ tự trả về, goroutine của
// nó (và của "chờ wg" bên dưới) sẽ rò rỉ cho tới khi hook đó tự kết thúc (có
// thể là không bao giờ) — chấp nhận được vì runPhase chỉ được gọi một lần khi
// tiến trình đang thoát, không phải một vòng lặp tái sử dụng.
func (s *Shutdown) runPhase(parent context.Context, num int, hooks []hook, budget time.Duration) {
	if s.doPha != nil {
		dau := clock.NowMono()
		defer func() {
			s.doPha.WithLabelValues(strconv.Itoa(num)).Observe(clock.NowMono().Sub(dau).Seconds())
		}()
	}
	if len(hooks) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(parent, budget)
	defer cancel()

	var wg sync.WaitGroup
	for _, h := range hooks {
		wg.Add(1)
		go func(h hook) {
			defer wg.Done()
			if err := h.fn(ctx); err != nil {
				s.logger.Warn("hook shutdown lỗi",
					slog.Int("phase", num), slog.String("hook", h.name),
					slog.String("error", err.Error()))
			}
		}(h)
	}

	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
		s.logger.Info("pha xong", slog.Int("phase", num))
	case <-ctx.Done():
		s.logger.Warn("pha vượt budget, đi tiếp", slog.Int("phase", num),
			slog.Duration("budget", budget))
	}
}
