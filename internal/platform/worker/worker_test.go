package worker

import (
	"reflect"
	"strings"
	"testing"
)

func TestPhanTich(t *testing.T) {
	for _, tc := range []struct {
		ten  string
		vao  string
		muon []string
	}{
		{"rong", "", []string{}},
		{"chi khoang trang va dau phay", " , ,", []string{}},
		{"bo khoang trang va phan tu rong", " outbox-publisher , file-gc,", []string{"outbox-publisher", "file-gc"}},
		{"trung ten giu mot", "file-gc,outbox-publisher, file-gc", []string{"file-gc", "outbox-publisher"}},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			got, err := PhanTich(tc.vao)
			if err != nil {
				t.Fatalf("PhanTich(%q) lỗi: %v", tc.vao, err)
			}
			if !reflect.DeepEqual(got, tc.muon) {
				t.Errorf("PhanTich(%q) = %#v, muốn %#v", tc.vao, got, tc.muon)
			}
		})
	}

	t.Run("ten la", func(t *testing.T) {
		got, err := PhanTich("file-gc,outbox-publish")
		if err == nil {
			t.Fatalf("tên lạ phải lỗi, nhận %#v", got)
		}
		if !strings.Contains(err.Error(), "outbox-publish") {
			t.Errorf("lỗi phải nêu tên lạ outbox-publish; nhận: %v", err)
		}
	})
}

// TatCa: 10 tên của SP4a theo thứ tự cắt spec §7.2, các cron của SP4b, rồi SP5;
// PhanTich nhận từng tên.
func TestTatCa(t *testing.T) {
	muon := []string{
		"search-popular", "idempotency-cleanup", "outbox-cleanup", "search-log-partition",
		"review-aggregation", "product-view", "search-sync", "search-category-moved",
		"outbox-publisher", "file-gc", "payment-expiry", "order-expiry",
		"order-auto-complete", "stock-reservation", "flash-sale", "flash-sale-metrics",
		"notification-email", "notification-dispatch",
	}
	if !reflect.DeepEqual(TatCa, muon) {
		t.Fatalf("TatCa = %#v, muốn %#v", TatCa, muon)
	}
	got, err := PhanTich(strings.Join(TatCa, ","))
	if err != nil || !reflect.DeepEqual(got, muon) {
		t.Errorf("PhanTich(TatCa) = %#v, %v", got, err)
	}
}
