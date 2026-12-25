package config

import (
	"strings"
	"testing"
)

// BCRYPT_ROUNDS như Joi.number().min(10).max(14).default(12) của Nest
// (config/env.validation.ts:43; spec SP2 §12.1 M1): vắng ⇒ 12; không phải số,
// nhỏ hơn 10 hay lớn hơn 14 ⇒ không boot; số lẻ lưu nguyên ("10.9" ⇒ 10.9).
// Cost băm là phần nguyên: iam/auth lấy int(math.Trunc(BcryptRounds)), như
// node-bcrypt ép rounds về số nguyên (Node offline của spec §12 mục 4: 10.9 ⇒
// cost 10, 14.9 ⇒ cost 14 — nhưng 14.9 không qua được Joi).
func TestConfig_BcryptRounds_NhuJoi(t *testing.T) {
	cfg, err := loadFrom(envDayDu())
	if err != nil {
		t.Fatalf("không mong đợi lỗi: %v", err)
	}
	if cfg.BcryptRounds != 12 {
		t.Errorf("BcryptRounds khi vắng = %v, muốn 12", cfg.BcryptRounds)
	}
	for _, tc := range []struct {
		v    string
		want float64 // chỉ xét khi loi rỗng
		loi  string  // mục phải có trong lỗi; rỗng ⇒ boot được
	}{
		{"10", 10, ""},
		{"10.9", 10.9, ""},
		{"12", 12, ""},
		{" 13 ", 13, ""},
		{"1e1", 10, ""},
		{"14", 14, ""},
		{"", 0, "BCRYPT_ROUNDS (không phải số)"},
		{"abc", 0, "BCRYPT_ROUNDS (không phải số)"},
		{"9", 0, "BCRYPT_ROUNDS (nhỏ hơn 10)"},
		{"9.99", 0, "BCRYPT_ROUNDS (nhỏ hơn 10)"},
		{"14.5", 0, "BCRYPT_ROUNDS (lớn hơn 14)"},
		{"15", 0, "BCRYPT_ROUNDS (lớn hơn 14)"},
	} {
		env := envDayDu()
		env["BCRYPT_ROUNDS"] = tc.v
		cfg, err := loadFrom(env)
		if tc.loi != "" {
			if err == nil || !strings.Contains(err.Error(), tc.loi) {
				t.Errorf("BCRYPT_ROUNDS=%q phải lỗi %q; nhận: %v", tc.v, tc.loi, err)
			} else if n := strings.Count(err.Error(), "BCRYPT_ROUNDS ("); n != 1 {
				t.Errorf("BCRYPT_ROUNDS=%q: lỗi nêu biến %d lần, muốn 1: %v", tc.v, n, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("BCRYPT_ROUNDS=%q: không mong đợi lỗi: %v", tc.v, err)
			continue
		}
		if cfg.BcryptRounds != tc.want {
			t.Errorf("BCRYPT_ROUNDS=%q ⇒ %v, muốn %v", tc.v, cfg.BcryptRounds, tc.want)
		}
	}
}

// THROTTLER_LOGIN_RATE và THROTTLER_LOGIN_CAP như Joi của Nest
// (env.validation.ts:103-104: CAP min(1) default(5), RATE min(0.001)
// default(0.083)) rồi num() của throttler.config.ts:39-41 (spec SP2 §6.3;
// sửa mô tả 1 của §12: RATE là min(0.001), không phải min(0.01) như ba bucket
// search, suggest, popular).
func TestConfig_ThrottlerLogin_NhuJoi(t *testing.T) {
	cfg, err := loadFrom(envDayDu())
	if err != nil {
		t.Fatalf("không mong đợi lỗi: %v", err)
	}
	if cfg.ThrottlerLoginRate != 0.083 || cfg.ThrottlerLoginCap != 5 {
		t.Errorf("ThrottlerLoginRate/Cap khi vắng = %v/%v, muốn 0.083/5", cfg.ThrottlerLoginRate, cfg.ThrottlerLoginCap)
	}
	for _, tc := range []struct {
		key, v string
		want   float64 // chỉ xét khi loi rỗng
		loi    string  // mục phải có trong lỗi; rỗng ⇒ boot được
	}{
		{"THROTTLER_LOGIN_RATE", "0.001", 0.001, ""},
		{"THROTTLER_LOGIN_RATE", "0.005", 0.005, ""}, // dưới min(0.01) của search vẫn qua
		{"THROTTLER_LOGIN_RATE", "0.5", 0.5, ""},
		{"THROTTLER_LOGIN_RATE", "0.0009", 0, "THROTTLER_LOGIN_RATE (nhỏ hơn 0.001)"},
		{"THROTTLER_LOGIN_RATE", "0", 0, "THROTTLER_LOGIN_RATE (nhỏ hơn 0.001)"},
		{"THROTTLER_LOGIN_RATE", "", 0, "THROTTLER_LOGIN_RATE (không phải số)"},
		{"THROTTLER_LOGIN_CAP", "1", 1, ""},
		{"THROTTLER_LOGIN_CAP", "1.5", 1.5, ""},
		{"THROTTLER_LOGIN_CAP", "10", 10, ""},
		{"THROTTLER_LOGIN_CAP", "0.5", 0, "THROTTLER_LOGIN_CAP (nhỏ hơn 1)"},
		{"THROTTLER_LOGIN_CAP", "abc", 0, "THROTTLER_LOGIN_CAP (không phải số)"},
	} {
		env := envDayDu()
		env[tc.key] = tc.v
		cfg, err := loadFrom(env)
		if tc.loi != "" {
			if err == nil || !strings.Contains(err.Error(), tc.loi) {
				t.Errorf("%s=%q phải lỗi %q; nhận: %v", tc.key, tc.v, tc.loi, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s=%q: không mong đợi lỗi: %v", tc.key, tc.v, err)
			continue
		}
		got := cfg.ThrottlerLoginRate
		if tc.key == "THROTTLER_LOGIN_CAP" {
			got = cfg.ThrottlerLoginCap
		}
		if got != tc.want {
			t.Errorf("%s=%q ⇒ %v, muốn %v", tc.key, tc.v, got, tc.want)
		}
	}
}

// Bucket checkout (env.validation.ts:103-104).
func TestConfig_ThrottlerCheckout_NhuJoi(t *testing.T) {
	c, err := loadFrom(envDayDu())
	if err != nil || c.ThrottlerCheckoutRate != 0.166 || c.ThrottlerCheckoutCap != 10 {
		t.Fatalf("mặc định %+v, %v", c, err)
	}
	env := envDayDu()
	env["THROTTLER_CHECKOUT_RATE"], env["THROTTLER_CHECKOUT_CAP"] = "0.001", "1"
	if c, err = loadFrom(env); err != nil || c.ThrottlerCheckoutRate != 0.001 || c.ThrottlerCheckoutCap != 1 {
		t.Fatalf("từ env %+v, %v", c, err)
	}
	for k, v := range map[string]string{"THROTTLER_CHECKOUT_RATE": "0.0009", "THROTTLER_CHECKOUT_CAP": "0"} {
		env := envDayDu()
		env[k] = v
		if _, err := loadFrom(env); err == nil || !strings.Contains(err.Error(), k) {
			t.Errorf("%s=%s: %v", k, v, err)
		}
	}
}
