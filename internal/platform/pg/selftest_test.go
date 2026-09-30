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
		// Chỉ tách tại dấu chấm ĐẦU TIÊN; nháy kép bên trong được nhân đôi
		// (bản SP0 tự nối chuỗi nên không nhân đôi — đúng chỉ vì input là hằng).
		{"a.b.c", `"a"."b.c"`},
		{`catalog.Review"Status`, `"catalog"."Review""Status"`},
	}
	for _, tt := range tests {
		if got := quoteQualified(tt.name); got != tt.want {
			t.Errorf("quoteQualified(%q) = %q, muốn %q", tt.name, got, tt.want)
		}
	}
}

// laTimeZoneUTC (spec SP1 §13.2, NB-019): chỉ hai tên mà initdb đặt cho một
// server chạy ở UTC — "UTC" (Postgres dev, image Alpine) và "Etc/UTC" (image
// Debian postgres:16.15 của CI: /etc/localtime trỏ tới zoneinfo/Etc/UTC).
// current_setting('TimeZone') trả tên đã chuẩn hoá hoa thường ('utc' ra
// "UTC"). Tên khác đều trượt, kể cả múi giờ đang có offset 0 (Europe/London
// mùa đông) hay đồng nghĩa ít gặp (GMT, UCT): trượt nhầm chỉ làm boot dừng với
// thông điệp rõ, còn nhận nhầm thì cửa sổ 7 ngày của popular lệch không báo.
func TestLaTimeZoneUTC(t *testing.T) {
	for tz, muon := range map[string]bool{
		"UTC":              true,
		"Etc/UTC":          true,
		"utc":              false,
		"":                 false,
		"GMT":              false,
		"UCT":              false,
		"UTC+0":            false,
		"Europe/London":    false,
		"Asia/Ho_Chi_Minh": false,
	} {
		if got := laTimeZoneUTC(tz); got != muon {
			t.Errorf("laTimeZoneUTC(%q) = %v, muốn %v", tz, got, muon)
		}
	}
}
