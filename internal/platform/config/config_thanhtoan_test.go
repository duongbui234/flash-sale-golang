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
	if c.VNPayHashSecret != nil || c.MoMoAccessKey != nil || c.MoMoSecretKey != nil || c.MockHashSecret != "mock-dev-secret-not-for-production" {
		t.Errorf("mặc định: %v %v %v %q", c.VNPayHashSecret, c.MoMoAccessKey, c.MoMoSecretKey, c.MockHashSecret)
	}

	env := envDayDu()
	env["VNPAY_HASH_SECRET"], env["MOMO_ACCESS_KEY"], env["MOMO_SECRET_KEY"], env["MOCK_HASH_SECRET"] = "v", "", "s", "0123456789"
	if c, err = loadFrom(env); err != nil {
		t.Fatal(err)
	}
	// MOMO_* không qua Joi: có mặt mà rỗng vẫn là có mặt (getOrThrow chỉ ném khi undefined).
	if c.VNPayHashSecret == nil || *c.VNPayHashSecret != "v" || c.MoMoAccessKey == nil || *c.MoMoAccessKey != "" || *c.MoMoSecretKey != "s" || c.MockHashSecret != "0123456789" {
		t.Errorf("từ env: %v %v %v %q", c.VNPayHashSecret, c.MoMoAccessKey, c.MoMoSecretKey, c.MockHashSecret)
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

// Mặc định và luật Joi của env.validation.ts:47-64, 81-82.
func TestLoad_TaoThanhToan(t *testing.T) {
	c, err := loadFrom(envDayDu())
	if err != nil {
		t.Fatal(err)
	}
	if c.PaymentTimeoutMinutes != 15 || c.PaymentExpiryBatchSize != 100 || c.PaymentExpiryLockTTLSeconds != 50 || c.VNPayTmnCode != nil || c.VNPayIPNURL != "" ||
		c.VNPayBaseURL != "https://sandbox.vnpayment.vn/paymentv2/vpcpay.html" || c.VNPayLocale != "vn" || c.MoMoPartnerCode != nil || c.MoMoEndpoint != nil ||
		c.MoMoIPNURL != nil || c.MoMoRedirectURL != nil || c.MockPaymentDelayMS != 3000 || c.MockPaymentFailRate != 0 ||
		c.ResilienceMoMoChargeTimeoutMS != 5000 || c.ResilienceMoMoChargeErrorThrPct != 50 {
		t.Errorf("mặc định: %+v", c)
	}

	env := envDayDu()
	for k, v := range map[string]string{"PAYMENT_TIMEOUT_MINUTES": "60", "PAYMENT_EXPIRY_BATCH_SIZE": "1", "PAYMENT_EXPIRY_LOCK_TTL_SECONDS": " 10 ", "VNPAY_TMN_CODE": "",
		"VNPAY_BASE_URL": "http://a", "VNPAY_LOCALE": "en", "VNPAY_IPN_URL": "https://b/c", "MOMO_PARTNER_CODE": "p", "MOMO_ENDPOINT": "e", "MOMO_IPN_URL": "i",
		"MOMO_REDIRECT_URL": "", "MOCK_PAYMENT_DELAY_MS": "0", "MOCK_PAYMENT_FAIL_RATE": "0.25", "RESILIENCE_MOMO_CHARGE_TIMEOUT_MS": "100.5", "RESILIENCE_MOMO_CHARGE_ERROR_THR_PCT": "1"} {
		env[k] = v
	}
	if c, err = loadFrom(env); err != nil {
		t.Fatal(err)
	}
	if c.PaymentTimeoutMinutes != 60 || c.PaymentExpiryBatchSize != 1 || c.PaymentExpiryLockTTLSeconds != 10 || c.VNPayTmnCode == nil || *c.VNPayTmnCode != "" ||
		c.VNPayBaseURL != "http://a" || c.VNPayLocale != "en" || c.VNPayIPNURL != "https://b/c" || *c.MoMoPartnerCode != "p" || *c.MoMoEndpoint != "e" ||
		*c.MoMoIPNURL != "i" || *c.MoMoRedirectURL != "" || c.MockPaymentDelayMS != 0 || c.MockPaymentFailRate != 0.25 ||
		c.ResilienceMoMoChargeTimeoutMS != 100.5 || c.ResilienceMoMoChargeErrorThrPct != 1 {
		t.Errorf("từ env: %+v", c)
	}

	for k, vs := range map[string][]string{
		"PAYMENT_TIMEOUT_MINUTES": {"0", "61", "1.5", "", "x"}, "PAYMENT_EXPIRY_BATCH_SIZE": {"0", "1001"}, "PAYMENT_EXPIRY_LOCK_TTL_SECONDS": {"9", "301"},
		"VNPAY_BASE_URL": {"", "khong-phai-uri", "/a"}, "VNPAY_IPN_URL": {"a b"}, "VNPAY_LOCALE": {"", "vi"}, "MOCK_PAYMENT_DELAY_MS": {"-1", "60001"},
		"MOCK_PAYMENT_FAIL_RATE": {"1.1", "-0.1"}, "RESILIENCE_MOMO_CHARGE_TIMEOUT_MS": {"99"}, "RESILIENCE_MOMO_CHARGE_ERROR_THR_PCT": {"0", "101"},
	} {
		for _, v := range vs {
			env := envDayDu()
			env[k] = v
			if _, err := loadFrom(env); err == nil || !strings.Contains(err.Error(), k) {
				t.Errorf("%s=%q: lỗi = %v, muốn nêu tên biến", k, v, err)
			}
		}
	}
}

// env.validation.ts:55, 58, 83-84; MOMO_REFUND_ENDPOINT không qua Joi.
func TestConfig_HoanTien_NhuJoi(t *testing.T) {
	c, err := loadFrom(envDayDu())
	if err != nil {
		t.Fatal(err)
	}
	if c.VNPayAPIURL != "https://sandbox.vnpayment.vn/merchant_webapi/api/transaction" || c.VNPayAPITimeoutMS != 30000 || c.MoMoRefundEndpoint != nil ||
		c.ResilienceVNPayChargeTimeoutMS != 5000 || c.ResilienceVNPayChargeErrorThrPct != 50 {
		t.Errorf("mặc định: %+v", c)
	}

	env := envDayDu()
	for k, v := range map[string]string{"VNPAY_API_URL": "http://a/b", "VNPAY_API_TIMEOUT_MS": "5000", "MOMO_REFUND_ENDPOINT": "",
		"RESILIENCE_VNPAY_CHARGE_TIMEOUT_MS": "100", "RESILIENCE_VNPAY_CHARGE_ERROR_THR_PCT": "99.5"} {
		env[k] = v
	}
	if c, err = loadFrom(env); err != nil {
		t.Fatal(err)
	}
	if c.VNPayAPIURL != "http://a/b" || c.VNPayAPITimeoutMS != 5000 || c.MoMoRefundEndpoint == nil || *c.MoMoRefundEndpoint != "" ||
		c.ResilienceVNPayChargeTimeoutMS != 100 || c.ResilienceVNPayChargeErrorThrPct != 99.5 {
		t.Errorf("từ env: %+v", c)
	}

	for k, vs := range map[string][]string{"VNPAY_API_URL": {"", "/a"}, "VNPAY_API_TIMEOUT_MS": {"4999", "60001", "5000.5", ""},
		"RESILIENCE_VNPAY_CHARGE_TIMEOUT_MS": {"99", "x"}, "RESILIENCE_VNPAY_CHARGE_ERROR_THR_PCT": {"0.5", "100.5"}} {
		for _, v := range vs {
			env := envDayDu()
			env[k] = v
			if _, err := loadFrom(env); err == nil || !strings.Contains(err.Error(), k) {
				t.Errorf("%s=%q: lỗi = %v, muốn nêu tên biến", k, v, err)
			}
		}
	}
}
