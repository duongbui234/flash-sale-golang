package config

import "testing"

// FEATURE_FLAGS_PUBSUB_CHANNEL: cùng tên env và mặc định với Nest
// (core/feature-flags/feature-flags.pubsub.ts:21) — spec SP3 §9.2.
func TestConfig_KenhMacDinh(t *testing.T) {
	cfg, err := loadFrom(envDayDu())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.FeatureFlagsPubSubChannel != "feature-flags:invalidate" {
		t.Errorf("kênh mặc định = %q", cfg.FeatureFlagsPubSubChannel)
	}
	env := envDayDu()
	env["FEATURE_FLAGS_PUBSUB_CHANNEL"] = "ks3b-thu"
	if cfg, err = loadFrom(env); err != nil || cfg.FeatureFlagsPubSubChannel != "ks3b-thu" {
		t.Errorf("kênh từ env = %q, %v", cfg.FeatureFlagsPubSubChannel, err)
	}
}
