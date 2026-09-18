package lifecycle

import "sync/atomic"

// Readiness cho phép /health/ready trả 503 NGAY khi pha 1 bắt đầu, để K8s/LB
// gỡ pod khỏi rotation trước khi pha 2 drain chạy.
type Readiness struct{ notReady atomic.Bool }

func NewReadiness() *Readiness     { return &Readiness{} }
func (r *Readiness) IsReady() bool { return !r.notReady.Load() }
func (r *Readiness) MarkNotReady() { r.notReady.Store(true) }
