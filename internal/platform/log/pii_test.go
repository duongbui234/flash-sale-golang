package log

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
)

// Khớp maskValue của NestJS (src/common/pii/pii.masker.ts).
// Format is selected by FIELD NAME, not value content, to prevent information leakage.
func TestMaskValue(t *testing.T) {
	tests := []struct{ field, in, want string }{
		// Email format (field name matching "email" + contains @)
		{"email", "foo@bar.com", "fo***@bar.com"},
		{"email", "a@example.com", "a***@example.com"}, // Short local part preserved (<=2 chars)

		// Phone format (field name matching phone|cmnd|cccd|idnumber + length >= 4)
		{"phone", "0912345678", "09****5678"},
		{"phoneNumber", "0987654321", "09****4321"},
		{"cmnd", "001122334455", "00****4455"},
		{"cccd", "12345678", "12****5678"},
		{"idNumber", "123456", "12****3456"},

		// Too short for phone format: fall through to generic mask
		{"phone", "123", "********"},

		// Critical leak cases: format is selected by field name, not value
		// Password with @ should be fully masked (not email format)
		{"password", "p@ssW0rd123", "********"},
		// Secret with only digits should be fully masked (not phone format)
		{"secret", "1234567890", "********"},
		// apiKey with @ should be fully masked (not email format)
		{"apiKey", "sk_abcd@1234567890", "********"},
		// Token should always be fully masked
		{"token", "eyJhbGci...", "********"},
		{"jwt", "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9", "********"},
		{"refreshToken", "supersecret", "********"},

		// Non-PII field → kept raw
		{"name", "Nguyễn Văn A", "Nguyễn Văn A"},
		{"age", "25", "25"},
	}
	for _, tc := range tests {
		if got := MaskValue(tc.field, tc.in); got != tc.want {
			t.Errorf("MaskValue(%q, %q) = %q, want %q", tc.field, tc.in, got, tc.want)
		}
	}
}

// ipAddress giữ raw cho forensic — khớp quyết định của NestJS (audit.service.ts).
func TestMaskDeep_GiuIPRaw(t *testing.T) {
	out := MaskDeep(map[string]any{"ipAddress": "10.0.0.5"}).(map[string]any)
	if out["ipAddress"] != "10.0.0.5" {
		t.Errorf("ipAddress phải giữ raw, nhận %v", out["ipAddress"])
	}
}

func TestMaskDeep_KhongSuaInput(t *testing.T) {
	// Input with nested structures to verify deep copy
	originalNested := map[string]any{"phone": "0912345678"}
	in := map[string]any{
		"email":  "foo@bar.com",
		"nested": originalNested,
	}
	out := MaskDeep(in).(map[string]any)

	// Verify top-level input not mutated
	if in["email"] != "foo@bar.com" {
		t.Error("MaskDeep không được sửa input gốc (email)")
	}

	// Verify nested input not mutated — THIS IS THE CRITICAL TEST
	if in["nested"].(map[string]any)["phone"] != "0912345678" {
		t.Errorf("MaskDeep không được sửa nested input: phone = %v", in["nested"].(map[string]any)["phone"])
	}

	// Verify output is masked correctly
	if out["email"] != "fo***@bar.com" {
		t.Errorf("output email = %v", out["email"])
	}
	if out["nested"].(map[string]any)["phone"] != "09****5678" {
		t.Errorf("output nested.phone = %v", out["nested"].(map[string]any)["phone"])
	}
}

// matKhau có kiểu nền string và String(): fmt.Stringer hay bị log thẳng.
type matKhau string

func (m matKhau) String() string { return string(m) }

// TestMaskDeep_GiaTriKhongPhaiChuoiDuoiKhoaPII (P6, S43): giá trị dưới khoá
// PII bị che theo maskValue của NestJS, không chỉ khi là chuỗi:
//   - số, bool: String(value) của JS rồi che theo định dạng của tên trường;
//   - null: "" (maskValue trả chuỗi rỗng cho null);
//   - object, mảng, giá trị không marshal được: "********" cả khối.
//
// Cột want lấy từ maskPiiDeep THẬT của Nest (dist/common/pii/pii.masker.js,
// Node v24.15.0) chạy trên giá trị JS tương ứng: kiểu Go không có trong JS
// thì lấy giá trị JSON của nó ([]string là mảng, Stringer là chuỗi), chan
// ứng với một function. Số của Go được coi là double như JS: int64 2^53+1
// ra như 2^53, json.Number "1e400" ra như Infinity.
func TestMaskDeep_GiaTriKhongPhaiChuoiDuoiKhoaPII(t *testing.T) {
	tests := []struct {
		ten, khoa string
		giaTri    any
		want      any
	}{
		{"int", "phone", 912345678, "91****5678"},
		{"int64", "phone", int64(84912345678), "84****5678"},
		{"int64 2^53+1", "phone", int64(1<<53 + 1), "90****0992"},
		{"số âm", "phone", -12345678, "-1****5678"},
		{"float lẻ", "phone", 912345678.5, "91****78.5"},
		{"float 1e21", "phone", 1e21, "1e****e+21"},
		{"float 1.5e-7", "phone", 1.5e-7, "1.****5e-7"},
		{"float 1e-6", "phone", 1e-6, "0.****0001"},
		{"float 1e-7 dưới idNumber", "idNumber", 1e-7, "1e****1e-7"},
		{"float 0.1+0.2", "phone", 0.30000000000000004, "0.****0004"},
		{"float 1.2345678901234568e20", "phone", 123456789012345680000.0, "12****0000"},
		{"float nhỏ nhất", "phone", 5e-324, "5e****-324"},
		{"float lớn nhất", "phone", math.MaxFloat64, "1.****+308"},
		{"NaN", "phone", math.NaN(), "********"},
		{"+Inf", "phone", math.Inf(1), "In****nity"},
		{"-Inf", "phone", math.Inf(-1), "-I****nity"},
		{"json.Number", "phone", json.Number("912345678"), "91****5678"},
		{"json.Number tràn", "phone", json.Number("1e400"), "In****nity"},
		{"uint64 dưới cmnd", "cmnd", uint64(1234567890123), "12****0123"},
		{"bool true", "phone", true, "tr****true"},
		{"bool false", "phone", false, "fa****alse"},
		{"số dưới secret", "secret", 12345, "********"},
		{"số dưới email", "email", 12345, "********"},
		{"nil", "phone", nil, ""},
		{"[]any", "token", []any{"abc"}, "********"},
		{"[]string", "token", []string{"abc"}, "********"},
		{"map", "address", map[string]any{"street": "12 LTK"}, "********"},
		{"map rỗng", "password", map[string]any{}, "********"},
		{"Stringer", "password", matKhau("hunter2"), "********"},
		{"không marshal được", "token", make(chan int), "********"},
	}
	for _, tc := range tests {
		t.Run(tc.ten, func(t *testing.T) {
			out := MaskDeep(map[string]any{tc.khoa: tc.giaTri}).(map[string]any)
			if got := out[tc.khoa]; got != tc.want {
				t.Errorf("MaskDeep({%q: %#v})[%q] = %#v, muốn %#v", tc.khoa, tc.giaTri, tc.khoa, got, tc.want)
			}
		})
	}
}

type nguoiDung struct {
	ID    string
	Email string `json:"email"`
	Phone string `json:"phone"`
}

// TestMaskDeep_ChuanHoaJSON (P6, S43): giá trị không phải kiểu mà
// JSON.parse sinh ra (struct, *struct, map hay slice có kiểu) được chuẩn hoá
// bằng JSON round-trip, nên khoá PII bên trong không lọt. Khoá là tên JSON
// (theo tag), phân biệt hoa thường như PII_FIELD_NAMES.has của Nest. Số giữ
// nguyên chữ số (json.Number), kể cả int64 vượt 2^53. Giá trị không marshal
// được thì thay bằng một chuỗi nêu kiểu.
func TestMaskDeep_ChuanHoaJSON(t *testing.T) {
	tests := []struct {
		ten    string
		giaTri any
		want   any
	}{
		{"struct", nguoiDung{ID: "u1", Email: "foo@bar.com", Phone: "0912345678"},
			map[string]any{"ID": "u1", "email": "fo***@bar.com", "phone": "09****5678"}},
		{"*struct", &nguoiDung{ID: "u1", Email: "foo@bar.com", Phone: "0912345678"},
			map[string]any{"ID": "u1", "email": "fo***@bar.com", "phone": "09****5678"}},
		{"map[string]string", map[string]string{"email": "foo@bar.com", "password": "p@ss"},
			map[string]any{"email": "fo***@bar.com", "password": "********"}},
		{"map[string]any lồng map[string]string", map[string]any{"inner": map[string]string{"token": "abc"}},
			map[string]any{"inner": map[string]any{"token": "********"}}},
		{"[]any lồng struct", []any{nguoiDung{ID: "u2", Email: "ab@c.d", Phone: "0987654321"}},
			[]any{map[string]any{"ID": "u2", "email": "ab***@c.d", "phone": "09****4321"}}},
		{"số giữ chữ số", map[string]int64{"n": 1<<60 + 1},
			map[string]any{"n": json.Number("1152921504606846977")}},
		{"không marshal được", map[string]any{"c": make(chan int)},
			map[string]any{"c": "[không serialize được chan int]"}},
		{"struct không marshal được", struct{ C chan int }{},
			"[không serialize được struct { C chan int }]"},
		{"nil", nil, nil},
		{"chuỗi thường", "nguyen van a 0912345678", "nguyen van a 0912345678"},
	}
	for _, tc := range tests {
		t.Run(tc.ten, func(t *testing.T) {
			if got := MaskDeep(tc.giaTri); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("MaskDeep(%#v) = %#v, muốn %#v", tc.giaTri, got, tc.want)
			}
		})
	}
}

// doTheoKhoa đi từ v xuống theo khoá k (map) hay phần tử 0 (mảng), trả số tầng
// map/mảng đã đi qua và giá trị đầu tiên không phải map/mảng.
func doTheoKhoa(v any, k string) (int, any) {
	tang := 0
	for {
		switch t := v.(type) {
		case map[string]any:
			v = t[k]
		case []any:
			if len(t) == 0 {
				return tang, nil
			}
			v = t[0]
		default:
			return tang, v
		}
		tang++
	}
}

// MaskDeep chặn độ sâu (M-1 review cuối 1d.1): map[string]any hay []any thô
// đi thẳng, không qua json.Marshal, nên map tự tham chiếu hay lồng rất sâu
// làm đệ quy tràn stack — fatal error, recover không bắt được, sập cả tiến
// trình vì một dòng log. Gốc là tầng 0; giá trị ở tầng 1000 thay bằng
// "[quá sâu]", các tầng trên vẫn được che như thường.
func TestMaskDeep_ChanDoSau(t *testing.T) {
	longMap := func(n int) any {
		var v any = "lá"
		for range n {
			v = map[string]any{"x": v}
		}
		return v
	}
	longMang := func(n int) any {
		var v any = "lá"
		for range n {
			v = []any{v}
		}
		return v
	}
	tuThamChieuMap := func() any {
		m := map[string]any{"x": nil, "email": "foo@bar.com"}
		m["x"] = m
		return m
	}
	tuThamChieuMang := func() any {
		s := []any{nil, "b"}
		s[0] = s
		return s
	}
	for _, tc := range []struct {
		ten    string
		giaTri func() any
	}{
		{"map tự tham chiếu", tuThamChieuMap},
		{"mảng tự tham chiếu", tuThamChieuMang},
		{"map lồng 2000 tầng", func() any { return longMap(2000) }},
		{"mảng lồng 2000 tầng", func() any { return longMang(2000) }},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			tang, la := doTheoKhoa(MaskDeep(tc.giaTri()), "x")
			if tang != 1000 || la != "[quá sâu]" {
				t.Errorf("đi xuống %d tầng rồi gặp %#v, muốn 1000 tầng rồi \"[quá sâu]\"", tang, la)
			}
		})
	}

	t.Run("dưới giới hạn: giữ nguyên lá, vẫn che PII ở tầng sâu", func(t *testing.T) {
		if tang, la := doTheoKhoa(MaskDeep(longMap(999)), "x"); tang != 999 || la != "lá" {
			t.Errorf("999 tầng: đi xuống %d tầng rồi gặp %#v, muốn 999 tầng rồi \"lá\"", tang, la)
		}
		out := MaskDeep(tuThamChieuMap())
		for range 999 {
			out = out.(map[string]any)["x"]
		}
		if m := out.(map[string]any); m["email"] != "fo***@bar.com" || m["x"] != "[quá sâu]" {
			t.Errorf("tầng 999 = %#v, muốn email đã che và x = \"[quá sâu]\"", m)
		}
	})
}
