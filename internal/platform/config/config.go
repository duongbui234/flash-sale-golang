package config

import (
	"fmt"
	"math"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ddevtk/flash-sale-golang/internal/platform/worker"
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
	// ElasticsearchRequestTimeoutMS / ElasticsearchMaxRetries: cùng tên env,
	// mặc định và mức tối thiểu với NestJS (config/env.validation.ts:67-68):
	// timeout mỗi lượt thử 3000 ms (≥ 500), số lần thử lại 2 (≥ 0). Client ES
	// dùng chúng như elasticsearch-client.provider.ts:14-20 (spec SP1 §13.2).
	ElasticsearchRequestTimeoutMS int
	ElasticsearchMaxRetries       int
	// ResilienceESBulkIndexTimeoutMS: timeout (ms) của breaker es-bulk-index
	// mà worker search-sync / search-category-moved bọc lệnh ghi ES
	// (resilience.config.ts; Joi.number().min(100).default(3000) của
	// env.validation.ts:86). Số lẻ được như Joi.
	ResilienceESBulkIndexTimeoutMS float64
	// ResilienceRabbitMQPublishTimeoutMS / ResilienceRabbitMQPublishErrorThrPct:
	// timeout (ms) và ngưỡng lỗi (%) của breaker rabbitmq-publish mà worker
	// outbox-publisher bọc lệnh publish (resilience.config.ts:38-44;
	// Joi.number().min(100).default(2000) và .min(1).max(100).default(30) của
	// env.validation.ts:84-85). Số lẻ được như Joi.
	ResilienceRabbitMQPublishTimeoutMS   float64
	ResilienceRabbitMQPublishErrorThrPct float64

	// ShadowMirrorSecret là giá trị header X-Shadow-Mirror mà shadowproxy gắn
	// lên bản mirror (spec SP1 §4.2). BẮT BUỘC, dài >= MinShadowMirrorSecretLen
	// byte: thiếu thì Go không nhận ra request mirror và âm thầm ZADD gấp đôi.
	// Không bao giờ log giá trị này.
	ShadowMirrorSecret string

	// FeatureFlagsPubSubChannel là kênh Pub/Sub invalidate L1 của feature
	// flags: cùng tên env và mặc định với Nest (feature-flags.pubsub.ts:21).
	// Go publish lên đây sau mỗi lần ghi flag (spec SP3 §9.4, nguy cơ #5).
	FeatureFlagsPubSubChannel string

	// MINIO_*: MinioService (core/storage/minio.service.ts:21-31), SP3 lát
	// 3d.2. Nest bắt buộc cả sáu (env.validation.ts:26-31); Go KHÔNG bắt buộc
	// để không hỏng boot của bản đang chạy khi env chưa có — thiếu
	// MINIO_ENDPOINT hay MINIO_BUCKET thì route upload/logo trả 500.
	// MINIO_USE_SSL qua Joi.boolean() rồi ConfigService đọc giá trị ĐÃ chuyển:
	// "TRUE" là bật (khác THROTTLER_FAIL_OPEN, Nest đọc chuỗi thô).
	MinioEndpoint  string
	MinioPort      int
	MinioUseSSL    bool
	MinioAccessKey string
	MinioSecretKey string
	MinioBucket    string
	// MinioHostReview: `${MINIO_ENDPOINT ?? 'localhost'}:${MINIO_PORT ?? '9000'}`
	// của review.service.ts:37 — chuỗi env THÔ (MINIO_PORT "09000" giữ nguyên),
	// dùng so với URL.host của ảnh/video review (SP3 lát 3g).
	MinioHostReview string

	// RateLimitMax / RateLimitWindowMS: cùng tên env và cùng mặc định với
	// NestJS (config/env.validation.ts:39-40).
	RateLimitMax      int
	RateLimitWindowMS int

	// BcryptRounds là BCRYPT_ROUNDS của Nest (config/env.validation.ts:43:
	// Joi.number().min(10).max(14).default(12)), cost băm mật khẩu khi
	// register (auth.service.ts:54). Lưu nguyên số Joi trả ("10.9" ⇒ 10.9);
	// iam/auth lấy cost = int(math.Trunc(BcryptRounds)) như node-bcrypt ép
	// rounds về số nguyên (spec SP2 §12.1 M1).
	BcryptRounds float64

	// Throttler* là cấu hình TokenBucket (spec SP1 §13.2, SP2 §6.3): cùng tên
	// env và cùng mặc định với NestJS (throttler/throttler.config.ts:25-41).
	// Số là float64 vì Joi của Nest nhận số lẻ cho cả CAP (chỉ có min(1)).
	// Tier auth của search chưa route nào dùng (route search là @Public,
	// §13.6); bucket login chỉ có tier anon; bucket checkout có hai tier cùng một
	// cặp env.
	ThrottlerFailOpen       bool
	ThrottlerSearchAnonRate float64
	ThrottlerSearchAnonCap  float64
	ThrottlerSearchAuthRate float64
	ThrottlerSearchAuthCap  float64
	ThrottlerSuggestRate    float64
	ThrottlerSuggestCap     float64
	ThrottlerPopularRate    float64
	ThrottlerPopularCap     float64
	ThrottlerLoginRate      float64
	ThrottlerLoginCap       float64
	ThrottlerCheckoutRate   float64
	ThrottlerCheckoutCap    float64

	// Thanh toán (env.validation.ts:47-64, 81-82, SP4b lát 3).
	// VNPAY_HASH_SECRET vắng hay ngắn thì lỗi lúc gọi. Con trỏ: nil là vắng
	// (getOrThrow của Nest ném lúc gọi), chuỗi rỗng là có mặt; MOMO_* Nest không
	// khai trong Joi.
	PaymentTimeoutMinutes           int
	PaymentExpiryBatchSize          int
	PaymentExpiryLockTTLSeconds     int
	VNPayTmnCode                    *string
	VNPayHashSecret                 *string
	VNPayBaseURL                    string
	VNPayIPNURL                     string
	VNPayLocale                     string
	MoMoPartnerCode                 *string
	MoMoAccessKey                   *string
	MoMoSecretKey                   *string
	MoMoEndpoint                    *string
	MoMoIPNURL                      *string
	MoMoRedirectURL                 *string
	MockPaymentDelayMS              int
	MockPaymentFailRate             float64
	MockHashSecret                  string
	ResilienceMoMoChargeTimeoutMS   float64
	ResilienceMoMoChargeErrorThrPct float64

	// Hoàn tiền (env.validation.ts:55, 58, 83-84, SP4b lát 5). MOMO_REFUND_ENDPOINT
	// Nest không khai trong Joi.
	VNPayAPIURL                      string
	VNPayAPITimeoutMS                int
	MoMoRefundEndpoint               *string
	ResilienceVNPayChargeTimeoutMS   float64
	ResilienceVNPayChargeErrorThrPct float64

	// WorkersOn là GO_WORKERS_ON đã qua worker.PhanTich (spec SP4 §3.4): tên
	// worker chạy ngầm Go bật, mặc định rỗng. Tên lạ ⇒ không boot.
	WorkersOn []string

	// Email của worker notification-email, cùng tên env và mặc định với Nest, trừ SMTP_HOST:
	// không có mặc định, bật worker mà thiếu nó thì không boot.
	MailFrom string
	SMTPHost string
	SMTPPort int
	SMTPUser string
	SMTPPass string
}

// MinShadowMirrorSecretLen là độ dài tối thiểu (byte) của SHADOW_MIRROR_SECRET,
// spec SP1 §4.2 ý 4. Giá trị dev sinh bằng `openssl rand -hex 32` (64 byte).
const MinShadowMirrorSecretLen = 32

// MinJWTSecretLenProduction là độ dài tối thiểu (byte) của JWT_SECRET và
// JWT_REFRESH_SECRET khi NODE_ENV=production (spec SP2 A1, A31). Môi trường
// khác không kiểm: CI dùng "ci-secret", dev dùng secret chép từ Nest (phải
// khớp từng byte, QĐ1) cho tới lần xoay trước deploy thật (spec SP2 §15).
const MinJWTSecretLenProduction = 32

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
	// soJoiKhoang và soJoi đọc số THROTTLER_*, BCRYPT_ROUNDS, RESILIENCE_* như Nest: Joi.number().min(min)
	// của env.validation.ts:43, :95-104 kiểm lúc boot, rồi num() của
	// throttler.config.ts:15 (hay ConfigService của auth.service.ts:54) đọc.
	// Khác num ở trên: chuỗi RỖNG là có mặt (Joi báo "must be a number"),
	// không phải vắng.
	// soJoiKhoang thêm .max(max) của Joi (RESILIENCE_*_ERROR_THR_PCT:
	// .min(1).max(100)); soJoi là soJoiKhoang không có trần.
	soJoiKhoang := func(key string, def, min, max float64) float64 {
		v, co := env[key]
		if !co {
			return def
		}
		f, ok := docSoJoi(v)
		if !ok {
			missing = append(missing, key+" (không phải số)")
			return def
		}
		if f < min {
			missing = append(missing, fmt.Sprintf("%s (nhỏ hơn %s)", key, strconv.FormatFloat(min, 'f', -1, 64)))
			return def
		}
		if f > max {
			missing = append(missing, fmt.Sprintf("%s (lớn hơn %s)", key, strconv.FormatFloat(max, 'f', -1, 64)))
			return def
		}
		return f
	}
	soJoi := func(key string, def, min float64) float64 {
		return soJoiKhoang(key, def, min, math.Inf(1))
	}
	// nguyenJoi thêm .integer().
	nguyenJoi := func(key string, def, min, max int) int {
		f := soJoiKhoang(key, float64(def), float64(min), float64(max))
		if f != math.Trunc(f) {
			missing = append(missing, key+" (không phải số nguyên)")
			return def
		}
		return int(f)
	}
	// uriJoi là Joi.string().uri(): có scheme. rong: .allow('').
	uriJoi := func(key, def string, rong bool) string {
		v, co := env[key]
		if !co {
			return def
		}
		if v == "" && rong {
			return v
		}
		if u, err := url.Parse(v); err != nil || u.Scheme == "" {
			missing = append(missing, key+" (không phải URI)")
			return def
		}
		return v
	}
	// boolJoi đọc THROTTLER_FAIL_OPEN như Nest: Joi.boolean() chỉ nhận
	// "true"/"false" (cắt khoảng trắng hai đầu, không phân biệt hoa thường),
	// mọi giá trị khác — kể cả "1", "0", "" — làm Nest không boot. Qua Joi
	// rồi, bool() của throttler.config.ts:16-20 chỉ coi ĐÚNG chuỗi "true" là
	// bật ('1' không bao giờ tới được đó), nên "TRUE" hay " true" là TẮT.
	//
	// Luật "chỉ đúng chữ true" đó chỉ đúng khi biến nằm trong env của TIẾN
	// TRÌNH Nest. Key chỉ có trong file .env (hay .env.<NODE_ENV>) của Nest thì
	// @nestjs/config 4.0.4 ghi giá trị Joi ĐÃ chuyển vào process.env
	// (config.module.js:99 và :198-212, assignVariablesToProcess — chỉ cho key
	// chưa có trong process.env): "TRUE" thành true rồi "true", tức BẬT. Go chỉ
	// đọc env của tiến trình (Load: os.Environ; Go không tự đọc file .env),
	// không phân biệt nguồn: "TRUE" luôn là TẮT. Ghi đúng chữ thường
	// "true"/"false" thì hai bên như nhau.
	boolJoi := func(key string, def bool) bool {
		v, co := env[key]
		if !co {
			return def
		}
		switch haChuASCII(strings.Trim(v, khoangTrangASCII)) {
		case "true", "false":
			return v == "true"
		}
		missing = append(missing, key+" (không phải true/false)")
		return def
	}

	c := &Config{
		Env:         or(str("NODE_ENV", false), "development"),
		Port:        num("PORT", 8180, false),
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

		ElasticsearchNode:             str("ELASTICSEARCH_NODE", true),
		ElasticsearchRequestTimeoutMS: num("ELASTICSEARCH_REQUEST_TIMEOUT_MS", 3000, false),
		ElasticsearchMaxRetries:       num("ELASTICSEARCH_MAX_RETRIES", 2, false),

		ResilienceESBulkIndexTimeoutMS:       soJoi("RESILIENCE_ES_BULK_INDEX_TIMEOUT_MS", 3000, 100),
		ResilienceRabbitMQPublishTimeoutMS:   soJoi("RESILIENCE_RABBITMQ_PUBLISH_TIMEOUT_MS", 2000, 100),
		ResilienceRabbitMQPublishErrorThrPct: soJoiKhoang("RESILIENCE_RABBITMQ_PUBLISH_ERROR_THR_PCT", 30, 1, 100),

		ShadowMirrorSecret: str("SHADOW_MIRROR_SECRET", true),

		FeatureFlagsPubSubChannel: or(str("FEATURE_FLAGS_PUBSUB_CHANNEL", false), "feature-flags:invalidate"),

		MinioEndpoint:   str("MINIO_ENDPOINT", false),
		MinioPort:       num("MINIO_PORT", 9000, false),
		MinioUseSSL:     boolJoi("MINIO_USE_SSL", false) || haChuASCII(strings.Trim(env["MINIO_USE_SSL"], khoangTrangASCII)) == "true",
		MinioAccessKey:  str("MINIO_ACCESS_KEY", false),
		MinioSecretKey:  str("MINIO_SECRET_KEY", false),
		MinioBucket:     str("MINIO_BUCKET", false),
		MinioHostReview: hostReview(env),

		RateLimitMax:      num("RATE_LIMIT_MAX", 100, false),
		RateLimitWindowMS: num("RATE_LIMIT_WINDOW_MS", 60000, false),
		BcryptRounds:      soJoi("BCRYPT_ROUNDS", 12, 10),

		ThrottlerFailOpen:       boolJoi("THROTTLER_FAIL_OPEN", true),
		ThrottlerSearchAnonRate: soJoi("THROTTLER_SEARCH_ANON_RATE", 1, 0.01),
		ThrottlerSearchAnonCap:  soJoi("THROTTLER_SEARCH_ANON_CAP", 60, 1),
		ThrottlerSearchAuthRate: soJoi("THROTTLER_SEARCH_AUTH_RATE", 2, 0.01),
		ThrottlerSearchAuthCap:  soJoi("THROTTLER_SEARCH_AUTH_CAP", 120, 1),
		ThrottlerSuggestRate:    soJoi("THROTTLER_SUGGEST_RATE", 5, 0.01),
		ThrottlerSuggestCap:     soJoi("THROTTLER_SUGGEST_CAP", 300, 1),
		ThrottlerPopularRate:    soJoi("THROTTLER_POPULAR_RATE", 0.5, 0.01),
		ThrottlerPopularCap:     soJoi("THROTTLER_POPULAR_CAP", 30, 1),
		ThrottlerLoginRate:      soJoi("THROTTLER_LOGIN_RATE", 0.083, 0.001),
		ThrottlerLoginCap:       soJoi("THROTTLER_LOGIN_CAP", 5, 1),
		ThrottlerCheckoutRate:   soJoi("THROTTLER_CHECKOUT_RATE", 0.166, 0.001),
		ThrottlerCheckoutCap:    soJoi("THROTTLER_CHECKOUT_CAP", 10, 1),

		PaymentTimeoutMinutes:           nguyenJoi("PAYMENT_TIMEOUT_MINUTES", 15, 1, 60),
		PaymentExpiryBatchSize:          nguyenJoi("PAYMENT_EXPIRY_BATCH_SIZE", 100, 1, 1000),
		PaymentExpiryLockTTLSeconds:     nguyenJoi("PAYMENT_EXPIRY_LOCK_TTL_SECONDS", 50, 10, 300),
		VNPayTmnCode:                    coMat(env, "VNPAY_TMN_CODE"),
		VNPayHashSecret:                 coMat(env, "VNPAY_HASH_SECRET"),
		VNPayBaseURL:                    uriJoi("VNPAY_BASE_URL", "https://sandbox.vnpayment.vn/paymentv2/vpcpay.html", false),
		VNPayIPNURL:                     uriJoi("VNPAY_IPN_URL", "", true),
		VNPayLocale:                     "vn",
		MoMoPartnerCode:                 coMat(env, "MOMO_PARTNER_CODE"),
		MoMoAccessKey:                   coMat(env, "MOMO_ACCESS_KEY"),
		MoMoSecretKey:                   coMat(env, "MOMO_SECRET_KEY"),
		MoMoEndpoint:                    coMat(env, "MOMO_ENDPOINT"),
		MoMoIPNURL:                      coMat(env, "MOMO_IPN_URL"),
		MoMoRedirectURL:                 coMat(env, "MOMO_REDIRECT_URL"),
		MockPaymentDelayMS:              nguyenJoi("MOCK_PAYMENT_DELAY_MS", 3000, 0, 60000),
		MockPaymentFailRate:             soJoiKhoang("MOCK_PAYMENT_FAIL_RATE", 0, 0, 1),
		MockHashSecret:                  "mock-dev-secret-not-for-production",
		ResilienceMoMoChargeTimeoutMS:   soJoi("RESILIENCE_MOMO_CHARGE_TIMEOUT_MS", 5000, 100),
		ResilienceMoMoChargeErrorThrPct: soJoiKhoang("RESILIENCE_MOMO_CHARGE_ERROR_THR_PCT", 50, 1, 100),

		VNPayAPIURL:                      uriJoi("VNPAY_API_URL", "https://sandbox.vnpayment.vn/merchant_webapi/api/transaction", false),
		VNPayAPITimeoutMS:                nguyenJoi("VNPAY_API_TIMEOUT_MS", 30000, 5000, 60000),
		MoMoRefundEndpoint:               coMat(env, "MOMO_REFUND_ENDPOINT"),
		ResilienceVNPayChargeTimeoutMS:   soJoi("RESILIENCE_VNPAY_CHARGE_TIMEOUT_MS", 5000, 100),
		ResilienceVNPayChargeErrorThrPct: soJoiKhoang("RESILIENCE_VNPAY_CHARGE_ERROR_THR_PCT", 50, 1, 100),
	}

	if v, co := env["VNPAY_LOCALE"]; co {
		if c.VNPayLocale = v; v != "vn" && v != "en" {
			missing = append(missing, "VNPAY_LOCALE (không phải vn hay en)")
		}
	}

	// Joi.string().min(10): có mà ngắn hơn (kể cả rỗng) thì Nest không boot.
	if v, co := env["MOCK_HASH_SECRET"]; co {
		if c.MockHashSecret = v; utf8.RuneCountInString(v) < minMockHashSecret {
			missing = append(missing, fmt.Sprintf("MOCK_HASH_SECRET (ngắn hơn %d ký tự)", minMockHashSecret))
		}
	}

	workersOn, err := worker.PhanTich(env["GO_WORKERS_ON"])
	if err != nil {
		missing = append(missing, fmt.Sprintf("GO_WORKERS_ON (%v)", err))
	}
	c.WorkersOn = workersOn

	if c.MailFrom = str("MAIL_FROM", false); c.MailFrom == "" {
		c.MailFrom = "no-reply@flash-sale.local"
	}
	c.SMTPHost, c.SMTPPort = str("SMTP_HOST", false), num("SMTP_PORT", 1025, false)
	c.SMTPUser, c.SMTPPass = str("SMTP_USER", false), str("SMTP_PASS", false)

	// BCRYPT_ROUNDS còn có max(14) (env.validation.ts:43): lớn hơn thì Nest
	// không boot, Go cũng vậy. Giá trị lỗi ở soJoi đã về mặc định 12 nên
	// không báo hai lần.
	if c.BcryptRounds > 14 {
		missing = append(missing, "BCRYPT_ROUNDS (lớn hơn 14)")
	}

	// Có mà ngắn quá cũng không boot. Chỉ nêu độ dài tối thiểu, KHÔNG in giá
	// trị hay độ dài thật của bí mật (spec §4.2 ý 6).
	if c.ShadowMirrorSecret != "" && len(c.ShadowMirrorSecret) < MinShadowMirrorSecretLen {
		missing = append(missing, fmt.Sprintf("SHADOW_MIRROR_SECRET (ngắn hơn %d byte)", MinShadowMirrorSecretLen))
	}
	// Spec SP2 A31: production không boot với secret JWT ngắn. So đúng chữ
	// "production" như Nest (NODE_ENV === 'production'). Secret vắng đã nằm
	// trong missing ở trên.
	if c.Env == "production" {
		for _, s := range []struct{ ten, gt string }{
			{"JWT_SECRET", c.JWTSecret}, {"JWT_REFRESH_SECRET", c.JWTRefreshSecret},
		} {
			if s.gt != "" && len(s.gt) < MinJWTSecretLenProduction {
				missing = append(missing, fmt.Sprintf("%s (ngắn hơn %d byte khi NODE_ENV=production)", s.ten, MinJWTSecretLenProduction))
			}
		}
	}
	// Mức tối thiểu như Joi của NestJS (.min(500), .min(0)): nhỏ hơn thì Nest
	// không boot, Go cũng vậy.
	if c.ElasticsearchRequestTimeoutMS < 500 {
		missing = append(missing, "ELASTICSEARCH_REQUEST_TIMEOUT_MS (nhỏ hơn 500)")
	}
	if c.ElasticsearchMaxRetries < 0 {
		missing = append(missing, "ELASTICSEARCH_MAX_RETRIES (nhỏ hơn 0)")
	}

	if len(missing) > 0 {
		return nil, fmt.Errorf("thiếu biến môi trường bắt buộc: %s", strings.Join(missing, ", "))
	}
	return c, nil
}

const minMockHashSecret = 10

// coMat: nil khi biến vắng; có mặt mà rỗng vẫn trả con trỏ tới "".
func coMat(env map[string]string, key string) *string {
	if v, co := env[key]; co {
		return &v
	}
	return nil
}

func or(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// khoangTrangASCII: khoảng trắng mà soJoi/boolJoi cắt ở hai đầu. Joi cắt
// bằng String.prototype.trim (cả khoảng trắng Unicode); env có NBSP hay
// U+3000 ở đầu số thì Nest boot còn Go không — không đáng port.
const khoangTrangASCII = " \t\n\v\f\r"

// soJoiRx là internals.numberRx của Joi 18.2.1 (lib/types/number.js:10),
// áp lên chuỗi đã cắt khoảng trắng: thập phân có dấu, phần mũ tuỳ chọn;
// không nhận hex, "Infinity", dấu "_".
var soJoiRx = regexp.MustCompile(`^[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][+-]?\d+)?$`)

// maxSafeInteger = Number.MAX_SAFE_INTEGER: Joi báo "must be a safe number"
// khi vượt.
const maxSafeInteger = 1<<53 - 1

// docSoJoi trả giá trị Number(v) của Nest khi v qua được Joi.number(), ok =
// false khi Joi từ chối. Trong khoảng này Number(v) = parseFloat(v.trim()) =
// strconv.ParseFloat. Không port phép kiểm "unsafe" theo số chữ số có nghĩa
// của Joi (vd "0.1234567890123456789": Nest không boot, Go nhận 0.12345…):
// không giá trị cấu hình hợp lý nào chạm tới.
func docSoJoi(v string) (float64, bool) {
	s := strings.Trim(v, khoangTrangASCII)
	if !soJoiRx.MatchString(s) {
		return 0, false
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsInf(f, 0) || math.Abs(f) > maxSafeInteger {
		return 0, false
	}
	return f, true
}

// haChuASCII hạ A–Z thành a–z. Đủ để so với "true"/"false" như Joi (JS
// toLowerCase): không ký tự ngoài ASCII nào hạ chữ thành một trong các chữ
// cái của hai từ đó.
func haChuASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// hostReview dựng MINIO_HOST của review.service.ts:37 từ env thô: vắng ⇒ mặc
// định ('localhost', '9000'); có mặt (kể cả rỗng) ⇒ giữ nguyên chuỗi.
func hostReview(env map[string]string) string {
	h, ok := env["MINIO_ENDPOINT"]
	if !ok {
		h = "localhost"
	}
	p, ok := env["MINIO_PORT"]
	if !ok {
		p = "9000"
	}
	return h + ":" + p
}
