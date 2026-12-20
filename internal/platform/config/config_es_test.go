package config

import (
	"strings"
	"testing"
)

// ELASTICSEARCH_REQUEST_TIMEOUT_MS và ELASTICSEARCH_MAX_RETRIES: cùng tên env,
// mặc định và mức tối thiểu với NestJS (config/env.validation.ts:67-68):
//
//	ELASTICSEARCH_REQUEST_TIMEOUT_MS: Joi.number().integer().min(500).default(3000)
//	ELASTICSEARCH_MAX_RETRIES:        Joi.number().integer().min(0).default(2)
//
// .env của Nest dev đặt đúng 3000 và 2 (backend/.env:55-56).
func TestLoad_ElasticsearchMacDinhNhuNest(t *testing.T) {
	cfg, err := loadFrom(envDayDu())
	if err != nil {
		t.Fatalf("không mong đợi lỗi: %v", err)
	}
	if cfg.ElasticsearchRequestTimeoutMS != 3000 {
		t.Errorf("ElasticsearchRequestTimeoutMS mặc định = %d, muốn 3000", cfg.ElasticsearchRequestTimeoutMS)
	}
	if cfg.ElasticsearchMaxRetries != 2 {
		t.Errorf("ElasticsearchMaxRetries mặc định = %d, muốn 2", cfg.ElasticsearchMaxRetries)
	}
}

func TestLoad_ElasticsearchTuEnv(t *testing.T) {
	for _, tc := range []struct {
		ten              string
		timeout, retries string
		muonTimeout      int
		muonRetries      int
	}{
		{ten: "giá trị thường", timeout: "4000", retries: "5", muonTimeout: 4000, muonRetries: 5},
		// Biên dưới đúng bằng mức tối thiểu của Joi vẫn hợp lệ. MaxRetries = 0
		// là "không thử lại" — es.New phải map nó sang DisableRetry.
		{ten: "biên dưới", timeout: "500", retries: "0", muonTimeout: 500, muonRetries: 0},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			env := envDayDu()
			env["ELASTICSEARCH_REQUEST_TIMEOUT_MS"] = tc.timeout
			env["ELASTICSEARCH_MAX_RETRIES"] = tc.retries
			cfg, err := loadFrom(env)
			if err != nil {
				t.Fatalf("không mong đợi lỗi: %v", err)
			}
			if cfg.ElasticsearchRequestTimeoutMS != tc.muonTimeout || cfg.ElasticsearchMaxRetries != tc.muonRetries {
				t.Errorf("timeout/retries = %d/%d, muốn %d/%d", cfg.ElasticsearchRequestTimeoutMS,
					cfg.ElasticsearchMaxRetries, tc.muonTimeout, tc.muonRetries)
			}
		})
	}
}

// Dưới mức tối thiểu hay không phải số thì không boot, như Joi của Nest.
func TestLoad_ElasticsearchSai_TraLoi(t *testing.T) {
	for _, tc := range []struct {
		key, val, muonChua string
	}{
		{"ELASTICSEARCH_REQUEST_TIMEOUT_MS", "499", "ELASTICSEARCH_REQUEST_TIMEOUT_MS (nhỏ hơn 500)"},
		{"ELASTICSEARCH_REQUEST_TIMEOUT_MS", "0", "ELASTICSEARCH_REQUEST_TIMEOUT_MS (nhỏ hơn 500)"},
		{"ELASTICSEARCH_REQUEST_TIMEOUT_MS", "abc", "ELASTICSEARCH_REQUEST_TIMEOUT_MS (không phải số)"},
		{"ELASTICSEARCH_MAX_RETRIES", "-1", "ELASTICSEARCH_MAX_RETRIES (nhỏ hơn 0)"},
		{"ELASTICSEARCH_MAX_RETRIES", "hai", "ELASTICSEARCH_MAX_RETRIES (không phải số)"},
	} {
		env := envDayDu()
		env[tc.key] = tc.val
		_, err := loadFrom(env)
		if err == nil || !strings.Contains(err.Error(), tc.muonChua) {
			t.Errorf("%s=%s: muốn lỗi chứa %q; nhận: %v", tc.key, tc.val, tc.muonChua, err)
		}
	}
}

// RESILIENCE_ES_BULK_INDEX_TIMEOUT_MS: timeout của breaker es-bulk-index
// (resilience.config.ts: num('RESILIENCE_ES_BULK_INDEX_TIMEOUT_MS', 3000)),
// qua Joi.number().min(100).default(3000) của env.validation.ts:86 — số lẻ
// được, dưới 100 hay không phải số thì không boot.
func TestLoad_ResilienceESBulkIndexTimeout(t *testing.T) {
	cfg, err := loadFrom(envDayDu())
	if err != nil {
		t.Fatalf("không mong đợi lỗi: %v", err)
	}
	if cfg.ResilienceESBulkIndexTimeoutMS != 3000 {
		t.Errorf("mặc định = %v, muốn 3000", cfg.ResilienceESBulkIndexTimeoutMS)
	}
	for _, tc := range []struct {
		v    string
		muon float64
		loi  string
	}{
		{"100", 100, ""},
		{"2500.5", 2500.5, ""},
		{"99", 0, "RESILIENCE_ES_BULK_INDEX_TIMEOUT_MS (nhỏ hơn 100)"},
		{"abc", 0, "RESILIENCE_ES_BULK_INDEX_TIMEOUT_MS (không phải số)"},
	} {
		env := envDayDu()
		env["RESILIENCE_ES_BULK_INDEX_TIMEOUT_MS"] = tc.v
		cfg, err := loadFrom(env)
		if tc.loi != "" {
			if err == nil || !strings.Contains(err.Error(), tc.loi) {
				t.Errorf("%q: lỗi = %v, muốn %q", tc.v, err, tc.loi)
			}
			continue
		}
		if err != nil || cfg.ResilienceESBulkIndexTimeoutMS != tc.muon {
			t.Errorf("%q: = %v (lỗi %v), muốn %v", tc.v, cfg, err, tc.muon)
		}
	}
}
