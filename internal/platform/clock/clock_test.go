package clock

import (
	"strings"
	"testing"
	"time"
)

// NowMono giữ số đọc đồng hồ đơn điệu (Time.String in thêm "m=±<giây>" khi có
// số đọc đó); NowUTC thì không (.UTC() bỏ số đọc đơn điệu) và ở múi UTC.
func TestNowMono_GiuSoDocDonDieu(t *testing.T) {
	truoc := time.Now()
	got := NowMono()
	if !strings.Contains(got.String(), " m=") {
		t.Errorf("NowMono() = %v, muốn có số đọc đồng hồ đơn điệu (m=…)", got)
	}
	if got.Before(truoc) || got.Sub(truoc) > time.Second {
		t.Errorf("NowMono() = %v, muốn giờ hiện tại (trước đó %v)", got, truoc)
	}
	if u := NowUTC(); strings.Contains(u.String(), " m=") || u.Location() != time.UTC {
		t.Errorf("NowUTC() = %v, muốn UTC không có số đọc đơn điệu", u)
	}
}
