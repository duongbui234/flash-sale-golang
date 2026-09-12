// internal/platform/httpx/time_test.go
package httpx

import (
	"encoding/json"
	"testing"
	"time"
)

// NestJS dùng Date.toISOString() — LUÔN đúng 3 chữ số thập phân, luôn Z.
// time.Time của Go mặc định cắt số 0 cuối → lệch. Đây là test chống chính điều đó.
func TestTime_MarshalJSON_LuonDung3ChuSoMs(t *testing.T) {
	tests := []struct {
		name string
		in   time.Time
		want string
	}{
		{"mili bang 0", time.Date(2026, 1, 1, 10, 20, 30, 0, time.UTC), `"2026-01-01T10:20:30.000Z"`},
		{"mili .100", time.Date(2026, 1, 1, 10, 20, 30, 100e6, time.UTC), `"2026-01-01T10:20:30.100Z"`},
		{"mili .123", time.Date(2026, 1, 1, 10, 20, 30, 123e6, time.UTC), `"2026-01-01T10:20:30.123Z"`},
		{"micro bi cat xuong mili", time.Date(2026, 1, 1, 10, 20, 30, 123456e3, time.UTC), `"2026-01-01T10:20:30.123Z"`},
		{"input +07 phai doi ve UTC", time.Date(2026, 1, 1, 17, 20, 30, 0, time.FixedZone("ICT", 7*3600)), `"2026-01-01T10:20:30.000Z"`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := json.Marshal(NewTime(tc.in))
			if err != nil {
				t.Fatalf("marshal lỗi: %v", err)
			}
			if string(got) != tc.want {
				t.Errorf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestTime_RoundTrip(t *testing.T) {
	src := `"2026-01-01T10:20:30.123Z"`
	var v Time
	if err := json.Unmarshal([]byte(src), &v); err != nil {
		t.Fatalf("unmarshal lỗi: %v", err)
	}
	out, _ := json.Marshal(v)
	if string(out) != src {
		t.Errorf("round-trip lệch: %s != %s", out, src)
	}
}

func TestTime_Null(t *testing.T) {
	var p *Time
	out, _ := json.Marshal(p)
	if string(out) != "null" {
		t.Errorf("con trỏ nil phải ra null, nhận %s", out)
	}
}
