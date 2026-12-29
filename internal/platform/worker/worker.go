// Package worker giữ tên các worker chạy ngầm (10 của SP4a, cron của SP4b, 3 của SP5, SP6) và
// bật tắt chúng qua biến env GO_WORKERS_ON (spec SP4 §3.4). Tên dùng chung với cờ
// NEST_WORKERS_OFF bên Nest (§7.1) để một tên chỉ một worker ở cả hai bên.
package worker

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// Tên worker, dùng chung hai bên (Global Constraints của plan SP4a, SP4b lát 3).
const (
	OutboxPublisher     = "outbox-publisher"
	OutboxCleanup       = "outbox-cleanup"
	IdempotencyCleanup  = "idempotency-cleanup"
	ReviewAggregation   = "review-aggregation"
	ProductView         = "product-view"
	SearchSync          = "search-sync"
	SearchCategoryMoved = "search-category-moved"
	SearchLogPartition  = "search-log-partition"
	SearchPopular       = "search-popular"
	FileGC              = "file-gc"
	PaymentExpiry       = "payment-expiry"
	OrderExpiry         = "order-expiry"
	OrderAutoComplete   = "order-auto-complete"
	StockReservation    = "stock-reservation"
	FlashSale           = "flash-sale"
	FlashSaleMetrics    = "flash-sale-metrics"

	NotificationEmail    = "notification-email"
	NotificationDispatch = "notification-dispatch"
)

// TatCa là mọi tên trên theo thứ tự cắt trên dev: SP4a (spec SP4 §7.2, ít rủi ro
// trước), SP4b, SP5 rồi SP6. Không sửa slice này lúc chạy.
var TatCa = []string{
	SearchPopular, IdempotencyCleanup, OutboxCleanup, SearchLogPartition,
	ReviewAggregation, ProductView, SearchSync, SearchCategoryMoved,
	OutboxPublisher, FileGC, PaymentExpiry, OrderExpiry,
	OrderAutoComplete, StockReservation, FlashSale, FlashSaleMetrics,
	NotificationEmail, NotificationDispatch,
}

// PhanTich đọc giá trị GO_WORKERS_ON: tách theo dấu phẩy, cắt khoảng trắng
// hai đầu, bỏ phần tử rỗng, tên trùng giữ lần đầu, giữ thứ tự gặp. Chuỗi rỗng
// ⇒ slice rỗng (không worker nào chạy). Tên không thuộc TatCa ⇒ lỗi nêu tên,
// để app không khởi động (fail-fast, §3.4).
func PhanTich(s string) ([]string, error) {
	out := []string{}
	var la []string
	for _, p := range strings.Split(s, ",") {
		ten := strings.TrimSpace(p)
		switch {
		case ten == "", slices.Contains(out, ten):
		case !slices.Contains(TatCa, ten):
			la = append(la, ten)
		default:
			out = append(out, ten)
		}
	}
	if len(la) > 0 {
		return nil, fmt.Errorf("tên worker lạ: %s (hợp lệ: %s)", strings.Join(la, ", "), strings.Join(TatCa, ", "))
	}
	return out, nil
}

// Worker là một worker chạy ngầm mà cmd/api bật khi tên nằm trong
// GO_WORKERS_ON. Tắt hai pha: Dung cho mọi worker trước, rồi mới Cho.
type Worker struct {
	Ten  string
	Chay func(ctx context.Context) error // khởi động, không chặn
	Dung func(ctx context.Context) error // pha 1: ngừng nhận việc mới
	Cho  func(ctx context.Context) error // pha 2: chờ việc đang chạy
}
