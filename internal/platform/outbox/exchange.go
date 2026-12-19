package outbox

// bangExchange là AGGREGATE_EXCHANGE_MAP của Nest 475ac71
// (outbox-publisher.service.ts:44-71), aggregateType theo
// OUTBOX_AGGREGATE_TYPES (outbox/constants/outbox-aggregate-types.ts), tên
// exchange theo hằng *_EXCHANGE của từng module Nest. Có SearchSync (thêm sau
// e250ac0): event category.moved của route move category (R1) đi
// search.events.
var bangExchange = map[string]string{
	"ProductReview":     "review.events",
	"Product":           "review.events", // review → rating.aggregated
	"Order":             "orders.events",
	"Payment":           "orders.events",
	"Shop":              "orders.events",
	"RefundRequest":     "orders.events",
	"ProductWrite":      "product.events",
	"Inventory":         "inventory.events",
	"FlashSaleItem":     "flash_sale.events",
	"FlashSaleCampaign": "flash_sale.events",
	"FlashSaleOrder":    "orders.events",
	"SearchSync":        "search.events",
	"ProductView":       "product-view.events",
}

// exchangeMacDinh: aggregateType không có trong bảng rơi về
// ORDERS_EVENTS_EXCHANGE (resolveExchange, service.ts:73-75).
const exchangeMacDinh = "orders.events"

// ExchangeCua là resolveExchange của Nest: exchange đích của event theo
// aggregateType, loại lạ ⇒ "orders.events".
func ExchangeCua(aggregateType string) string {
	if e, ok := bangExchange[aggregateType]; ok {
		return e
	}
	return exchangeMacDinh
}
