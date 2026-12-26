// cmd/api/replaydiff_sp5_test.go
//
// Parallel replay của SP5 (spec SP5 §8): app Nest offline (p-offline.mjs trên dist
// b3212fc) và router Go trên cùng seed. Bật bằng RUN_REPLAYDIFF=1.
package main

import (
	"testing"

	"github.com/ddevtk/flash-sale-golang/test/shadow/replaydiff"
)

// bangFlashSale chứng minh ba route đọc không ghi gì.
var bangFlashSale = []replaydiff.Bang{
	{Ten: "marketing.flash_sale_campaigns", SapTheo: []string{"id"}},
	{Ten: "marketing.flash_sale_items", SapTheo: []string{"id"}},
}

// TestReplaydiff_5l1: hai route đọc chiến dịch và tìm SKU, controller và service thật
// của Nest so với internal/flashsale và catalog/product trên seed flash-doc.sql
// (+ flash-doc.redis.json).
func TestReplaydiff_5l1(t *testing.T) {
	replaydiff4b(t, "flash-doc", "flash-doc.sql", bangFlashSale, replaydiff.KichBan5l1)
}
