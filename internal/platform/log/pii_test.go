package log

import "testing"

// Khớp maskValue của NestJS (src/common/pii/pii.masker.ts).
func TestMaskValue(t *testing.T) {
	tests := []struct{ field, in, want string }{
		{"email", "foo@bar.com", "fo***@bar.com"},
		{"phone", "0912345678", "09****5678"},
		{"password", "supersecret", "********"},
		{"refreshToken", "eyJhbGci...", "********"},
		{"name", "Nguyễn Văn A", "Nguyễn Văn A"}, // không phải PII field → giữ nguyên
	}
	for _, tc := range tests {
		if got := MaskValue(tc.field, tc.in); got != tc.want {
			t.Errorf("MaskValue(%q, %q) = %q, want %q", tc.field, tc.in, got, tc.want)
		}
	}
}

func TestMaskDeep_KhongSuaInput(t *testing.T) {
	in := map[string]any{"email": "foo@bar.com", "nested": map[string]any{"phone": "0912345678"}}
	out := MaskDeep(in).(map[string]any)

	if in["email"] != "foo@bar.com" {
		t.Error("MaskDeep không được sửa input gốc")
	}
	if out["email"] != "fo***@bar.com" {
		t.Errorf("email = %v", out["email"])
	}
	if out["nested"].(map[string]any)["phone"] != "09****5678" {
		t.Errorf("nested.phone = %v", out["nested"].(map[string]any)["phone"])
	}
}

// ipAddress giữ raw cho forensic — khớp quyết định của NestJS (audit.service.ts).
func TestMaskDeep_GiuIPRaw(t *testing.T) {
	out := MaskDeep(map[string]any{"ipAddress": "10.0.0.5"}).(map[string]any)
	if out["ipAddress"] != "10.0.0.5" {
		t.Errorf("ipAddress phải giữ raw, nhận %v", out["ipAddress"])
	}
}
