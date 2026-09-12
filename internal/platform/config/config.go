package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Env         string
	Port        int
	FrontendURL string

	DatabaseURL string // PgBouncer :6432 — transaction mode
	DirectURL   string // Postgres :5432 — session mode, chỉ dùng cho công cụ

	JWTSecret        string
	JWTRefreshSecret string

	RedisHost     string
	RedisPort     int
	RedisPassword string
	RedisDB       int // PHẢI trùng DB index của NestJS (mặc định 0) — xem Global Constraints

	RabbitMQHost string
	RabbitMQPort int
	RabbitMQUser string
	RabbitMQPass string

	ElasticsearchNode string
}

// Load đọc từ môi trường thật. Fail-fast: gọi lúc boot, lỗi thì không khởi động.
func Load() (*Config, error) {
	env := map[string]string{}
	for _, kv := range os.Environ() {
		if i := strings.IndexByte(kv, '='); i > 0 {
			env[kv[:i]] = kv[i+1:]
		}
	}
	return loadFrom(env)
}

func loadFrom(env map[string]string) (*Config, error) {
	var missing []string
	str := func(key string, required bool) string {
		v := env[key]
		if v == "" && required {
			missing = append(missing, key)
		}
		return v
	}
	num := func(key string, def int, required bool) int {
		v := env[key]
		if v == "" {
			if required {
				missing = append(missing, key)
			}
			return def
		}
		n, err := strconv.Atoi(v)
		if err != nil {
			missing = append(missing, key+" (không phải số)")
			return def
		}
		return n
	}

	c := &Config{
		Env:         or(str("NODE_ENV", false), "development"),
		Port:        num("PORT", 8200, false),
		FrontendURL: str("FRONTEND_URL", true),

		DatabaseURL: str("DATABASE_URL", true),
		DirectURL:   str("DIRECT_URL", true),

		JWTSecret:        str("JWT_SECRET", true),
		JWTRefreshSecret: str("JWT_REFRESH_SECRET", true),

		RedisHost:     str("REDIS_HOST", true),
		RedisPort:     num("REDIS_PORT", 6379, false),
		RedisPassword: str("REDIS_PASSWORD", false),
		RedisDB:       num("REDIS_DB", 0, false),

		RabbitMQHost: str("RABBITMQ_HOST", true),
		RabbitMQPort: num("RABBITMQ_PORT", 5672, false),
		RabbitMQUser: str("RABBITMQ_USER", true),
		RabbitMQPass: str("RABBITMQ_PASS", true),

		ElasticsearchNode: str("ELASTICSEARCH_NODE", true),
	}

	if len(missing) > 0 {
		return nil, fmt.Errorf("thiếu biến môi trường bắt buộc: %s", strings.Join(missing, ", "))
	}
	return c, nil
}

func or(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
