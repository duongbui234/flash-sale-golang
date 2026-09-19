package config

import (
	"strings"
	"testing"
)

// secretHopLe dài đúng 64 byte (như `openssl rand -hex 32`), không phải bí mật thật.
const secretHopLe = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// envDayDu trả bộ env tối thiểu để loadFrom thành công. Mỗi lần gọi trả một
// map MỚI, test tự sửa map của mình mà không ảnh hưởng test khác.
func envDayDu() map[string]string {
	return map[string]string{
		"NODE_ENV": "development", "PORT": "8180",
		"FRONTEND_URL": "http://localhost:3000",
		"DATABASE_URL": "postgresql://root:password@localhost:6432/flashsale",
		"DIRECT_URL":   "postgresql://root:password@localhost:5432/flashsale",
		"JWT_SECRET":   "s", "JWT_REFRESH_SECRET": "r",
		"REDIS_HOST": "localhost", "REDIS_PORT": "6379",
		"RABBITMQ_HOST": "localhost", "RABBITMQ_PORT": "5672",
		"RABBITMQ_USER": "admin", "RABBITMQ_PASS": "password",
		"ELASTICSEARCH_NODE":   "http://localhost:9200",
		"SHADOW_MIRROR_SECRET": secretHopLe,
	}
}

func TestLoad_ThieuBienBatBuoc_TraLoi(t *testing.T) {
	env := map[string]string{"PORT": "8180"} // thiếu DATABASE_URL, JWT_SECRET...
	_, err := loadFrom(env)
	if err == nil {
		t.Fatal("mong đợi lỗi khi thiếu biến bắt buộc, nhận nil")
	}
	for _, want := range []string{"DATABASE_URL", "JWT_SECRET", "SHADOW_MIRROR_SECRET"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("thông báo lỗi phải nêu tên biến thiếu %q; nhận: %v", want, err)
		}
	}
}

func TestLoad_DayDu_ThanhCong(t *testing.T) {
	cfg, err := loadFrom(envDayDu())
	if err != nil {
		t.Fatalf("không mong đợi lỗi: %v", err)
	}
	if cfg.Port != 8180 {
		t.Errorf("Port = %d, muốn 8180", cfg.Port)
	}
	if cfg.RedisDB != 0 {
		t.Errorf("RedisDB mặc định = %d, muốn 0 (dùng chung DB với NestJS)", cfg.RedisDB)
	}
	if cfg.ShadowMirrorSecret != secretHopLe {
		t.Errorf("ShadowMirrorSecret = %q, muốn giá trị trong env", cfg.ShadowMirrorSecret)
	}
	// Mặc định khớp NestJS: config/env.validation.ts:39-40.
	if cfg.RateLimitMax != 100 {
		t.Errorf("RateLimitMax mặc định = %d, muốn 100", cfg.RateLimitMax)
	}
	if cfg.RateLimitWindowMS != 60000 {
		t.Errorf("RateLimitWindowMS mặc định = %d, muốn 60000", cfg.RateLimitWindowMS)
	}
}

// Spec SP1 §4.2 ý 4: thiếu SHADOW_MIRROR_SECRET thì KHÔNG boot, giống JWT_SECRET.
// Không có chế độ "env rỗng thì tắt mirror": Go thiếu bí mật mà proxy vẫn
// mirror thì Go âm thầm ZADD gấp đôi.
func TestLoad_ThieuShadowMirrorSecret_TraLoi(t *testing.T) {
	env := envDayDu()
	delete(env, "SHADOW_MIRROR_SECRET")
	_, err := loadFrom(env)
	if err == nil {
		t.Fatal("thiếu SHADOW_MIRROR_SECRET phải trả lỗi, nhận nil")
	}
	if !strings.Contains(err.Error(), "SHADOW_MIRROR_SECRET") {
		t.Errorf("lỗi phải nêu SHADOW_MIRROR_SECRET; nhận: %v", err)
	}
}

// Ngắn hơn MinShadowMirrorSecretLen byte cũng không boot. Thông báo lỗi nêu
// tên biến và độ dài tối thiểu, KHÔNG in giá trị (spec §4.2 ý 6: không tầng
// nào được log giá trị này).
func TestLoad_ShadowMirrorSecretNgan_TraLoi(t *testing.T) {
	ngan := strings.Repeat("x", MinShadowMirrorSecretLen-1)
	env := envDayDu()
	env["SHADOW_MIRROR_SECRET"] = ngan
	_, err := loadFrom(env)
	if err == nil {
		t.Fatalf("SHADOW_MIRROR_SECRET dài %d byte phải trả lỗi, nhận nil", len(ngan))
	}
	for _, want := range []string{"SHADOW_MIRROR_SECRET", "32 byte"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("lỗi phải chứa %q; nhận: %v", want, err)
		}
	}
	if strings.Contains(err.Error(), ngan) {
		t.Errorf("lỗi KHÔNG được chứa giá trị bí mật; nhận: %v", err)
	}
}

// Biên: đúng MinShadowMirrorSecretLen byte là hợp lệ.
func TestLoad_ShadowMirrorSecretDung32Byte_ThanhCong(t *testing.T) {
	env := envDayDu()
	env["SHADOW_MIRROR_SECRET"] = strings.Repeat("x", MinShadowMirrorSecretLen)
	if _, err := loadFrom(env); err != nil {
		t.Fatalf("bí mật đúng %d byte phải hợp lệ, nhận lỗi: %v", MinShadowMirrorSecretLen, err)
	}
	if MinShadowMirrorSecretLen != 32 {
		t.Errorf("MinShadowMirrorSecretLen = %d, spec §4.2 ý 4 chốt 32", MinShadowMirrorSecretLen)
	}
}

// RATE_LIMIT_MAX và RATE_LIMIT_WINDOW_MS cùng tên env với NestJS
// (config/env.validation.ts:39-40), có thì đọc, không phải số thì lỗi.
func TestLoad_RateLimitTuEnv(t *testing.T) {
	env := envDayDu()
	env["RATE_LIMIT_MAX"] = "5"
	env["RATE_LIMIT_WINDOW_MS"] = "1500"
	cfg, err := loadFrom(env)
	if err != nil {
		t.Fatalf("không mong đợi lỗi: %v", err)
	}
	if cfg.RateLimitMax != 5 || cfg.RateLimitWindowMS != 1500 {
		t.Errorf("RateLimitMax/WindowMS = %d/%d, muốn 5/1500", cfg.RateLimitMax, cfg.RateLimitWindowMS)
	}

	env["RATE_LIMIT_MAX"] = "abc"
	if _, err := loadFrom(env); err == nil || !strings.Contains(err.Error(), "RATE_LIMIT_MAX (không phải số)") {
		t.Errorf("RATE_LIMIT_MAX=abc phải lỗi \"RATE_LIMIT_MAX (không phải số)\"; nhận: %v", err)
	}
}
