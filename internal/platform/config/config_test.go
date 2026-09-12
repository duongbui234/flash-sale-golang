package config

import (
	"strings"
	"testing"
)

func TestLoad_ThieuBienBatBuoc_TraLoi(t *testing.T) {
	env := map[string]string{"PORT": "8200"} // thiếu DATABASE_URL, JWT_SECRET...
	_, err := loadFrom(env)
	if err == nil {
		t.Fatal("mong đợi lỗi khi thiếu biến bắt buộc, nhận nil")
	}
	for _, want := range []string{"DATABASE_URL", "JWT_SECRET"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("thông báo lỗi phải nêu tên biến thiếu %q; nhận: %v", want, err)
		}
	}
}

func TestLoad_DayDu_ThanhCong(t *testing.T) {
	env := map[string]string{
		"NODE_ENV": "development", "PORT": "8200",
		"FRONTEND_URL": "http://localhost:3000",
		"DATABASE_URL": "postgresql://root:password@localhost:6432/flashsale",
		"DIRECT_URL":   "postgresql://root:password@localhost:5432/flashsale",
		"JWT_SECRET":   "s", "JWT_REFRESH_SECRET": "r",
		"REDIS_HOST": "localhost", "REDIS_PORT": "6379",
		"RABBITMQ_HOST": "localhost", "RABBITMQ_PORT": "5672",
		"RABBITMQ_USER": "admin", "RABBITMQ_PASS": "password",
		"ELASTICSEARCH_NODE": "http://localhost:9200",
	}
	cfg, err := loadFrom(env)
	if err != nil {
		t.Fatalf("không mong đợi lỗi: %v", err)
	}
	if cfg.Port != 8200 {
		t.Errorf("Port = %d, muốn 8200", cfg.Port)
	}
	if cfg.RedisDB != 0 {
		t.Errorf("RedisDB mặc định = %d, muốn 0 (dùng chung DB với NestJS)", cfg.RedisDB)
	}
}
