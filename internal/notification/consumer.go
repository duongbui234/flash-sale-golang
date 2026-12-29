package notification

import (
	"slices"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/ddevtk/flash-sale-golang/internal/platform/inbox"
)

// Khoá của hai hàng đợi, đúng thứ tự NOTIFICATION_ROUTING_KEYS và
// REVIEW_NOTIFICATION_ROUTING_KEYS của Nest; "flash-sale.order.placed" là binding Go thêm
// (ID-056): đơn flash sale không phát order.placed.
var (
	khoaOrders = []string{"order.placed", "order.paid", "order.shipped", "order.delivered", "order.cancelled", "payment.failed",
		"refund.requested", "refund.approved", "seller.application.approved", "seller.application.rejected",
		"flash_sale.checkout_ready", "flash_sale.reminder", "flash-sale.order.placed"}
	khoaReview = []string{"review.created", khoaTraLoi, khoaCoDanhGia}
)

const (
	khoaTraLoi    = "review.replied"
	khoaCoDanhGia = "review.flagged"
)

func laKhoaBiet(khoa string) bool {
	return slices.Contains(khoaOrders, khoa) || slices.Contains(khoaReview, khoa)
}

// Consumers là worker notification-dispatch, port notification-dispatch.consumer.ts: hai
// hàng đợi, một handler, chung tên khử trùng với Nest nên hai bên chạy chồng được.
func Consumers(d DepsPhanPhat) []inbox.Consumer {
	d.Now, d.Logger = macDinh(d.Now, d.Logger)
	p := &phanPhat{db: d.DB, phat: d.Phat, frontend: d.FrontendURL, now: d.Now, log: d.Logger}
	tao := func(hang, exchange, dlx string, khoa []string) inbox.Consumer {
		return inbox.Consumer{TenNest: "notification-dispatch", Queue: hang, Exchange: exchange, RoutingKeys: khoa, Durable: true,
			QueueArgs: amqp.Table{"x-dead-letter-exchange": dlx}, HandlerTin: p.xuLy}
	}
	return []inbox.Consumer{
		tao("notifications.dispatch.q", "orders.events", "orders.dlx", khoaOrders),
		tao("notifications.dispatch.review.q", "review.events", "review.events.dlx", khoaReview),
	}
}
