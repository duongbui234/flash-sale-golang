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

// THROTTLER_* vắng ⇒ đúng mặc định của throttler.config.ts:25-38 (Nest dev
// không đặt biến nào; KS1d Nn §2.2).
func TestLoad_ThrottlerMacDinhNhuNest(t *testing.T) {
	cfg, err := loadFrom(envDayDu())
	if err != nil {
		t.Fatalf("không mong đợi lỗi: %v", err)
	}
	if !cfg.ThrottlerFailOpen {
		t.Error("ThrottlerFailOpen mặc định phải là true")
	}
	for _, tc := range []struct {
		ten       string
		got, want float64
	}{
		{"SearchAnonRate", cfg.ThrottlerSearchAnonRate, 1},
		{"SearchAnonCap", cfg.ThrottlerSearchAnonCap, 60},
		{"SearchAuthRate", cfg.ThrottlerSearchAuthRate, 2},
		{"SearchAuthCap", cfg.ThrottlerSearchAuthCap, 120},
		{"SuggestRate", cfg.ThrottlerSuggestRate, 5},
		{"SuggestCap", cfg.ThrottlerSuggestCap, 300},
		{"PopularRate", cfg.ThrottlerPopularRate, 0.5},
		{"PopularCap", cfg.ThrottlerPopularCap, 30},
	} {
		if tc.got != tc.want {
			t.Errorf("Throttler%s = %v, muốn %v", tc.ten, tc.got, tc.want)
		}
	}
}

// Số THROTTLER_* đi qua Joi.number().min(…) rồi num() như Nest. Bảng lấy từ
// probe offline trên Joi 18.2.1 và env.validation.js của dist Nest (plan
// 1d.1 Task 4): ok ⇒ giá trị Number(v); lỗi ⇒ Nest không boot, Go cũng
// không.
func TestLoad_ThrottlerSo_NhuJoiVaNum(t *testing.T) {
	for _, tc := range []struct {
		key, v string
		want   float64 // chỉ xét khi !loi
		loi    bool
	}{
		{"THROTTLER_POPULAR_RATE", "5", 5, false},
		{"THROTTLER_POPULAR_RATE", " 5 ", 5, false},
		{"THROTTLER_POPULAR_RATE", "5\t", 5, false},
		{"THROTTLER_POPULAR_RATE", "5.", 5, false},
		{"THROTTLER_POPULAR_RATE", ".5", 0.5, false},
		{"THROTTLER_POPULAR_RATE", "00.5", 0.5, false},
		{"THROTTLER_POPULAR_RATE", "+5", 5, false},
		{"THROTTLER_POPULAR_RATE", "1e2", 100, false},
		{"THROTTLER_POPULAR_RATE", "1E2", 100, false},
		{"THROTTLER_POPULAR_RATE", "5e-1", 0.5, false},
		{"THROTTLER_POPULAR_RATE", "1.0", 1, false},
		{"THROTTLER_POPULAR_RATE", "0.01", 0.01, false},
		{"THROTTLER_POPULAR_RATE", "0.005", 0, true},
		{"THROTTLER_POPULAR_RATE", "0", 0, true},
		{"THROTTLER_POPULAR_RATE", "-1", 0, true},
		{"THROTTLER_POPULAR_RATE", "", 0, true},
		{"THROTTLER_POPULAR_RATE", "abc", 0, true},
		{"THROTTLER_POPULAR_RATE", "0x10", 0, true},
		{"THROTTLER_POPULAR_RATE", "0b11", 0, true},
		{"THROTTLER_POPULAR_RATE", "1_0", 0, true},
		{"THROTTLER_POPULAR_RATE", "Infinity", 0, true},
		{"THROTTLER_POPULAR_RATE", "NaN", 0, true},
		{"THROTTLER_POPULAR_RATE", "0x1p4", 0, true},
		{"THROTTLER_POPULAR_RATE", "-0", 0, true},
		{"THROTTLER_POPULAR_RATE", "1e-400", 0, true},
		{"THROTTLER_POPULAR_RATE", "1e400", 0, true},
		{"THROTTLER_POPULAR_RATE", "12345678901234567890", 0, true},
		{"THROTTLER_POPULAR_CAP", "1", 1, false},
		{"THROTTLER_POPULAR_CAP", "1.5", 1.5, false},
		{"THROTTLER_POPULAR_CAP", "0.5", 0, true},
		{"THROTTLER_POPULAR_CAP", "0", 0, true},
		{"THROTTLER_POPULAR_CAP", "1e21", 0, true},
	} {
		env := envDayDu()
		env[tc.key] = tc.v
		cfg, err := loadFrom(env)
		if tc.loi {
			if err == nil || !strings.Contains(err.Error(), tc.key+" (") {
				t.Errorf("%s=%q phải lỗi nêu %s; nhận: %v", tc.key, tc.v, tc.key, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s=%q: không mong đợi lỗi: %v", tc.key, tc.v, err)
			continue
		}
		got := cfg.ThrottlerPopularRate
		if tc.key == "THROTTLER_POPULAR_CAP" {
			got = cfg.ThrottlerPopularCap
		}
		if got != tc.want {
			t.Errorf("%s=%q ⇒ %v, muốn %v", tc.key, tc.v, got, tc.want)
		}
	}
}

// THROTTLER_FAIL_OPEN qua Joi.boolean() rồi bool() như Nest: Joi nhận
// true/false không phân biệt hoa thường và cắt khoảng trắng, nhưng bool()
// chỉ bật khi đúng chuỗi "true"; "1", "0", "" thì Nest không boot (bác câu
// "true hoặc 1" của spec §13.2 — "1" không qua được Joi).
func TestLoad_ThrottlerFailOpen_NhuJoiVaBool(t *testing.T) {
	for _, tc := range []struct {
		v    string
		want bool
		loi  bool
	}{
		{"true", true, false},
		{"false", false, false},
		{"TRUE", false, false},
		{"True", false, false},
		{"FALSE", false, false},
		{" true", false, false},
		{"true ", false, false},
		{"1", false, true},
		{"0", false, true},
		{"", false, true},
		{"yes", false, true},
	} {
		env := envDayDu()
		env["THROTTLER_FAIL_OPEN"] = tc.v
		cfg, err := loadFrom(env)
		if tc.loi {
			if err == nil || !strings.Contains(err.Error(), "THROTTLER_FAIL_OPEN (không phải true/false)") {
				t.Errorf("THROTTLER_FAIL_OPEN=%q phải lỗi; nhận: %v", tc.v, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("THROTTLER_FAIL_OPEN=%q: không mong đợi lỗi: %v", tc.v, err)
			continue
		}
		if cfg.ThrottlerFailOpen != tc.want {
			t.Errorf("THROTTLER_FAIL_OPEN=%q ⇒ %v, muốn %v", tc.v, cfg.ThrottlerFailOpen, tc.want)
		}
	}
}

// Spec SP2 A31 (§11.2 N1): NODE_ENV=production thì JWT_SECRET và
// JWT_REFRESH_SECRET phải dài ít nhất MinJWTSecretLenProduction byte. Thông
// báo nêu tên biến và độ dài tối thiểu, KHÔNG in giá trị (như
// SHADOW_MIRROR_SECRET).
func TestLoad_JWTSecretNganKhiProduction_TraLoi(t *testing.T) {
	ngan := strings.Repeat("a", MinJWTSecretLenProduction-1)
	nganR := strings.Repeat("r", MinJWTSecretLenProduction-1)
	du := strings.Repeat("x", MinJWTSecretLenProduction)
	for _, tc := range []struct {
		ten, jwt, refresh string
		muon              []string // các mục phải có trong lỗi
	}{
		{"cả hai ngắn", ngan, nganR, []string{
			"JWT_SECRET (ngắn hơn 32 byte khi NODE_ENV=production)",
			"JWT_REFRESH_SECRET (ngắn hơn 32 byte khi NODE_ENV=production)"}},
		{"chỉ access ngắn", ngan, du, []string{"JWT_SECRET (ngắn hơn 32 byte khi NODE_ENV=production)"}},
		{"chỉ refresh ngắn", du, nganR, []string{"JWT_REFRESH_SECRET (ngắn hơn 32 byte khi NODE_ENV=production)"}},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			env := envDayDu()
			env["NODE_ENV"] = "production"
			env["JWT_SECRET"], env["JWT_REFRESH_SECRET"] = tc.jwt, tc.refresh
			_, err := loadFrom(env)
			if err == nil {
				t.Fatal("secret ngắn khi production phải trả lỗi, nhận nil")
			}
			for _, m := range tc.muon {
				if !strings.Contains(err.Error(), m) {
					t.Errorf("lỗi phải chứa %q; nhận: %v", m, err)
				}
			}
			if n := strings.Count(err.Error(), "ngắn hơn 32 byte khi NODE_ENV=production"); n != len(tc.muon) {
				t.Errorf("lỗi nêu %d secret ngắn, muốn %d: %v", n, len(tc.muon), err)
			}
			for _, bm := range []string{ngan, nganR} {
				if strings.Contains(err.Error(), bm) {
					t.Errorf("lỗi KHÔNG được chứa giá trị bí mật; nhận: %v", err)
				}
			}
		})
	}
}

// Biên: đúng MinJWTSecretLenProduction BYTE là hợp lệ (đếm byte, không đếm
// ký tự: 16 chữ "é" là 32 byte).
func TestLoad_JWTSecretDu32ByteKhiProduction_ThanhCong(t *testing.T) {
	if MinJWTSecretLenProduction != 32 {
		t.Fatalf("MinJWTSecretLenProduction = %d, spec SP2 A31 chốt 32", MinJWTSecretLenProduction)
	}
	for _, s := range []string{strings.Repeat("x", 32), strings.Repeat("é", 16)} {
		env := envDayDu()
		env["NODE_ENV"] = "production"
		env["JWT_SECRET"], env["JWT_REFRESH_SECRET"] = s, s
		if _, err := loadFrom(env); err != nil {
			t.Errorf("secret %d byte khi production phải hợp lệ, nhận lỗi: %v", len(s), err)
		}
	}
}

// Ngoài production không kiểm độ dài: CI dùng "ci-secret", dev dùng secret
// chép từ Nest. So đúng chữ "production" như Nest (NODE_ENV === 'production').
func TestLoad_JWTSecretNganNgoaiProduction_ThanhCong(t *testing.T) {
	for _, nodeEnv := range []string{"", "development", "test", "Production", "production "} {
		env := envDayDu() // JWT_SECRET "s", JWT_REFRESH_SECRET "r"
		if nodeEnv == "" {
			delete(env, "NODE_ENV")
		} else {
			env["NODE_ENV"] = nodeEnv
		}
		if _, err := loadFrom(env); err != nil {
			t.Errorf("NODE_ENV=%q: secret ngắn không được làm lỗi, nhận: %v", nodeEnv, err)
		}
	}
}

// Thiếu hẳn secret khi production: chỉ báo thiếu như mọi môi trường, không
// thêm dòng "ngắn hơn".
func TestLoad_JWTSecretVangKhiProduction_ChiBaoThieu(t *testing.T) {
	env := envDayDu()
	env["NODE_ENV"] = "production"
	delete(env, "JWT_SECRET")
	env["JWT_REFRESH_SECRET"] = strings.Repeat("x", 32)
	_, err := loadFrom(env)
	if err == nil || !strings.Contains(err.Error(), "JWT_SECRET") {
		t.Fatalf("thiếu JWT_SECRET phải trả lỗi nêu tên biến; nhận: %v", err)
	}
	if strings.Contains(err.Error(), "ngắn hơn") {
		t.Errorf("secret vắng chỉ báo thiếu, không báo ngắn; nhận: %v", err)
	}
}

// Spec SP4 §3.4: GO_WORKERS_ON có tên lạ ⇒ không khởi động; vắng ⇒ không
// worker nào chạy.
func TestLoad_GoWorkersOnTenLa_Loi(t *testing.T) {
	env := envDayDu()
	env["GO_WORKERS_ON"] = "abc"
	_, err := loadFrom(env)
	if err == nil {
		t.Fatal("GO_WORKERS_ON=abc phải trả lỗi, nhận nil")
	}
	for _, want := range []string{"GO_WORKERS_ON", "abc"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("lỗi phải nêu %q; nhận: %v", want, err)
		}
	}
}

func TestLoad_GoWorkersOn_DocDanhSach(t *testing.T) {
	cfg, err := loadFrom(envDayDu())
	if err != nil {
		t.Fatalf("không mong đợi lỗi: %v", err)
	}
	if len(cfg.WorkersOn) != 0 {
		t.Errorf("WorkersOn mặc định = %#v, muốn rỗng", cfg.WorkersOn)
	}
	env := envDayDu()
	env["GO_WORKERS_ON"] = "search-popular, file-gc"
	cfg, err = loadFrom(env)
	if err != nil {
		t.Fatalf("không mong đợi lỗi: %v", err)
	}
	if strings.Join(cfg.WorkersOn, ",") != "search-popular,file-gc" {
		t.Errorf("WorkersOn = %#v, muốn [search-popular file-gc]", cfg.WorkersOn)
	}
}

func TestLoad_Email(t *testing.T) {
	env := envDayDu()
	c, err := loadFrom(env)
	if err != nil || c.MailFrom != "no-reply@flash-sale.local" || c.SMTPHost != "" || c.SMTPPort != 1025 || c.SMTPUser != "" || c.SMTPPass != "" {
		t.Errorf("mặc định: %q %q %d, %v", c.MailFrom, c.SMTPHost, c.SMTPPort, err)
	}
	env["MAIL_FROM"], env["SMTP_HOST"], env["SMTP_PORT"], env["SMTP_USER"], env["SMTP_PASS"] = "a@b.test", "smtp.test", "587", "u", "p"
	if c, err = loadFrom(env); err != nil || c.MailFrom != "a@b.test" || c.SMTPHost != "smtp.test" || c.SMTPPort != 587 || c.SMTPUser != "u" || c.SMTPPass != "p" {
		t.Errorf("đọc env: %q %q %d, %v", c.MailFrom, c.SMTPHost, c.SMTPPort, err)
	}
	env["SMTP_PORT"] = "abc"
	if _, err = loadFrom(env); err == nil || !strings.Contains(err.Error(), "SMTP_PORT") {
		t.Errorf("cổng hỏng: %v", err)
	}
}
