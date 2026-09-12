package log

import "testing"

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
