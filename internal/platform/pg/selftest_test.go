package pg

import "testing"

// quoteQualified không cần DB — test thuần cho cả nhánh có dấu chấm (mọi
// enum trong EnumTypes) và nhánh không có dấu chấm (input tổng quát, không
// được EnumTypes dùng tới nhưng hàm vẫn phải xử lý đúng thay vì panic/sai).
func TestQuoteQualified(t *testing.T) {
	tests := []struct {
		name string
		want string
	}{
		{"catalog.LedgerChangeType", `"catalog"."LedgerChangeType"`},
		{"iam.Role", `"iam"."Role"`},
		{"NoSchema", `"NoSchema"`},
	}
	for _, tt := range tests {
		if got := quoteQualified(tt.name); got != tt.want {
			t.Errorf("quoteQualified(%q) = %q, muốn %q", tt.name, got, tt.want)
		}
	}
}
