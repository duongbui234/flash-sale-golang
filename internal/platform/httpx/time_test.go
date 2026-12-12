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

func TestTime_UnmarshalNull_ValueType(t *testing.T) {
	type DTO struct {
		T Time `json:"t"`
	}
	src := `{"t":null}`
	var v DTO
	if err := json.Unmarshal([]byte(src), &v); err != nil {
		t.Fatalf("unmarshal null vào value-type Time phải thành công, nhưng lỗi: %v", err)
	}
	if !v.T.IsZero() {
		t.Errorf("unmarshal null vào Time phải để field ở zero value, nhưng nhận %v", v.T)
	}
}

func TestTime_UnmarshalNull_PointerType(t *testing.T) {
	type DTO struct {
		T *Time `json:"t"`
	}
	src := `{"t":null}`
	var v DTO
	if err := json.Unmarshal([]byte(src), &v); err != nil {
		t.Fatalf("unmarshal null vào *Time phải thành công, nhưng lỗi: %v", err)
	}
	if v.T != nil {
		t.Errorf("unmarshal null vào *Time phải để pointer ở nil, nhưng nhận non-nil")
	}
}

func TestNilPointerMarshalDefaultBehavior(t *testing.T) {
	// Kiểm tra rằng encoding/json marshals nil pointers as "null" bất kể type.
	// Đây không phải là test của Time.MarshalJSON — chỉ xác nhận default behavior.
	var p *Time
	out, _ := json.Marshal(p)
	if string(out) != "null" {
		t.Errorf("nil pointer JSON marshal phải ra null, nhận %s", out)
	}
}

func TestChuoiISO_NamMoRong(t *testing.T) {
	for _, c := range []struct {
		t    time.Time
		muon string
	}{
		{time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC), "+010000-01-01T00:00:00.000Z"},
		{time.Date(275760, 9, 13, 0, 0, 0, 0, time.UTC), "+275760-09-13T00:00:00.000Z"},
		{time.Date(-1, 1, 1, 0, 0, 0, 5e6, time.UTC), "-000001-01-01T00:00:00.005Z"},
		{time.Date(0, 3, 1, 0, 0, 0, 0, time.UTC), "0000-03-01T00:00:00.000Z"},
		{time.Date(2026, 12, 12, 1, 2, 3, 4e6, time.UTC), "2026-12-12T01:02:03.004Z"},
	} {
		if got := ChuoiISO(c.t); got != c.muon {
			t.Errorf("ChuoiISO(%v) = %s, muốn %s", c.t, got, c.muon)
		}
	}
}
