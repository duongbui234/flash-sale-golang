package config

import (
	"strings"
	"testing"
)

// Biến cổng thanh toán mà webhook cần (env.validation.ts:47-64, Nest 3ed244e).
func TestLoad_ThanhToan(t *testing.T) {
	c, err := loadFrom(envDayDu())
	if err != nil {
		t.Fatal(err)
	}
	if c.VNPayHashSecret != "" || c.MoMoAccessKey != nil || c.MoMoSecretKey != nil || c.MockHashSecret != "mock-dev-secret-not-for-production" {
		t.Errorf("mặc định: %q %v %v %q", c.VNPayHashSecret, c.MoMoAccessKey, c.MoMoSecretKey, c.MockHashSecret)
	}

	env := envDayDu()
	env["VNPAY_HASH_SECRET"], env["MOMO_ACCESS_KEY"], env["MOMO_SECRET_KEY"], env["MOCK_HASH_SECRET"] = "v", "", "s", "0123456789"
	if c, err = loadFrom(env); err != nil {
		t.Fatal(err)
	}
	// MOMO_* không qua Joi: có mặt mà rỗng vẫn là có mặt (getOrThrow chỉ ném khi undefined).
	if c.VNPayHashSecret != "v" || c.MoMoAccessKey == nil || *c.MoMoAccessKey != "" || *c.MoMoSecretKey != "s" || c.MockHashSecret != "0123456789" {
		t.Errorf("từ env: %q %v %v %q", c.VNPayHashSecret, c.MoMoAccessKey, c.MoMoSecretKey, c.MockHashSecret)
	}

	for _, ngan := range []string{"012345678", ""} {
		env := envDayDu()
		env["MOCK_HASH_SECRET"] = ngan
		_, err := loadFrom(env)
		if err == nil || !strings.Contains(err.Error(), "MOCK_HASH_SECRET") {
			t.Errorf("MOCK_HASH_SECRET %d ký tự: lỗi = %v, muốn nêu tên biến", len(ngan), err)
		}
		if ngan != "" && err != nil && strings.Contains(err.Error(), ngan) {
			t.Errorf("lỗi in ra bí mật: %v", err)
		}
	}
}
