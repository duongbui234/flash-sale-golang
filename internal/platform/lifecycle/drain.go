package lifecycle

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// DrainTracker đếm công việc đang bay theo từng nguồn (http, mq-handler,
// outbox-publish, bullmq-job bên NestJS). Pha 2 chờ chúng về 0.
type DrainTracker struct {
	mu sync.Mutex
	n  map[string]int
}

func NewDrainTracker() *DrainTracker { return &DrainTracker{n: map[string]int{}} }

func (d *DrainTracker) Add(source string) {
	d.mu.Lock()
	d.n[source]++
	d.mu.Unlock()
}

func (d *DrainTracker) Done(source string) {
	d.mu.Lock()
	if d.n[source] > 0 {
		d.n[source]--
	}
	d.mu.Unlock()
}

func (d *DrainTracker) inflight(source string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.n[source]
}

// AwaitDrain chờ nguồn `source` về 0 việc đang bay, tôn trọng CẢ HAI: timeout
// riêng của lệnh gọi này, VÀ việc hủy ctx cha (vd toàn bộ tiến trình shutdown
// bị hủy sớm hơn). Bên nào tới trước thắng.
func (d *DrainTracker) AwaitDrain(ctx context.Context, source string, timeout time.Duration) error {
	deadline := time.After(timeout)
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		if d.inflight(source) == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline:
			return fmt.Errorf("drain %q quá hạn %v, còn %d việc đang bay",
				source, timeout, d.inflight(source))
		case <-tick.C:
		}
	}
}
