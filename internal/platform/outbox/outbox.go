// Package outbox là module platform/outbox (ADR-004 §4; chủ
// platform.outbox_events trong db/ownership.yaml):
//   - phần GHI của OutboxWriterService (outbox-writer.service.ts, file này):
//     module domain gọi Ghi TRONG tx của chính nó để ghi nghiệp vụ và sự kiện
//     cùng commit hay cùng rollback;
//   - worker outbox-publisher (publisher.go, exchange.go) và outbox-cleanup
//     (cleanup.go) của SP4a (spec SP4 §4.1–§4.2), bật bằng GO_WORKERS_ON.
package outbox

import (
	"context"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/platformdb"
)

// SuKien là OutboxEventPayload (outbox-writer.service.ts:20-31).
type SuKien struct {
	AggregateType string // "ProductWrite", …
	AggregateID   string
	EventType     string // routing key, vd "product.created"
	// Payload là JSON.stringify của payload (object JSON hợp lệ).
	Payload []byte
	// MaxRetries: 0 ⇒ 5 (`event.maxRetries ?? 5`).
	MaxRetries int32
}

// Ghi = writeEvent(tx, e): một INSERT trên tx (platformdb.DBTX của tx đang
// mở). luc là đồng hồ app đã cắt mili giây (created_at). trace_context luôn
// jsonb null: Go không có OpenTelemetry (ID-040 trong
// docs/intentional-diffs.md, lát 3e).
func Ghi(ctx context.Context, tx platformdb.DBTX, e SuKien, luc time.Time) error {
	mr := e.MaxRetries
	if mr == 0 {
		mr = 5
	}
	return platformdb.New(tx).GhiSuKienOutbox(ctx, platformdb.GhiSuKienOutboxParams{
		AggregateType: e.AggregateType,
		AggregateID:   e.AggregateID,
		EventType:     e.EventType,
		Payload:       e.Payload,
		MaxRetries:    mr,
		CreatedAt:     luc,
	})
}
