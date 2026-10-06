package integration

// Bốn chốt an toàn của scripts/probe/p-auth-offline.mjs phải exit 2 TRƯỚC mọi
// I/O (cổng "Tiền đề trước PR cắt" của route auth, docs/cutover-log.md):
//   - secret không phải secret CI công khai (secret dev);
//   - PROBE_DATABASE_URL không phải database schema_selftest_<12 hex>;
//   - REDIS_DB=15 (trùng DB thử, FLUSHDB sẽ xoá state dev);
//   - NODE_ENV lệch tiền tố id golden (auth-off-prod-* ⇔ production).
// "Không I/O" được chứng minh bằng địa chỉ chết: Redis ở 127.0.0.1:9 và
// database ở 127.0.0.1:9 — chạm vào thì probe chết ECONNREFUSED với exit 1,
// không phải exit 2 kèm thông điệp của chốt. Test không dùng testdb/testredis
// (không dựng DB, không giữ khoá DB 15) vì không có I/O nào để bảo vệ.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	urlDBChetHopLe = "postgres://probe:probe@127.0.0.1:9/schema_selftest_0123456789ab"
	urlDBTenSai    = "postgres://probe:probe@127.0.0.1:9/flash_sale"
)

// envChotProbe: env hợp lệ của probe, mọi địa chỉ chết; ca ghi đè từng biến.
func envChotProbe(ghiDe ...string) []string {
	return append([]string{
		"JWT_SECRET=ci-secret", "JWT_REFRESH_SECRET=ci-refresh-secret",
		"NODE_ENV=development", "PROBE_KHOA_DB15=da-giu",
		"REDIS_HOST=127.0.0.1", "REDIS_PORT=9", "REDIS_PASSWORD=", "REDIS_DB=0",
		"PROBE_DATABASE_URL=" + urlDBChetHopLe,
	}, ghiDe...)
}

func TestProbeAuthOffline_ChotAnToanExit2TruocIO(t *testing.T) {
	canNestDistAuth(t)
	tmp := t.TempDir()
	mucFile := func(id string) string {
		f := filepath.Join(tmp, strings.ReplaceAll(id, "/", "_")+".json")
		if err := os.WriteFile(f, []byte(`{"muc":{"id":"`+id+`"}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		return f
	}
	cases := []struct {
		ten       string
		env       []string
		args      []string
		thongDiep string
	}{
		{"secret_dev_access", envChotProbe("JWT_SECRET=secret-dev-khong-phai-ci"), []string{"--kiem"}, "chỉ chạy với secret CI công khai"},
		{"secret_dev_refresh", envChotProbe("JWT_REFRESH_SECRET=refresh-dev-khong-phai-ci"), []string{"--kiem"}, "chỉ chạy với secret CI công khai"},
		{"secret_thieu", envChotProbe("JWT_SECRET="), []string{"--kiem"}, "chỉ chạy với secret CI công khai"},
		{"db_ten_sai", envChotProbe("PROBE_DATABASE_URL=" + urlDBTenSai), []string{"--kiem"}, "chỉ nhận database test schema_selftest_<12 hex>"},
		{"db_ten_hex_ngan", envChotProbe("PROBE_DATABASE_URL=postgres://probe:probe@127.0.0.1:9/schema_selftest_0123"), []string{"--kiem"}, "chỉ nhận database test schema_selftest_<12 hex>"},
		{"redis_db_15", envChotProbe("REDIS_DB=15"), []string{"--kiem"}, "REDIS_DB = 15"},
		{"node_env_dev_voi_muc_prod", envChotProbe("NODE_ENV=development"), []string{"--chup", mucFile("auth-off-prod-x")}, "chỉ mục auth-off-prod-* chạy với NODE_ENV=production"},
		{"node_env_prod_voi_muc_dev", envChotProbe("NODE_ENV=production"), []string{"--chup", mucFile("auth-off-dev-x")}, "chỉ mục auth-off-prod-* chạy với NODE_ENV=production"},
	}
	for _, c := range cases {
		t.Run(c.ten, func(t *testing.T) {
			_, loi, code := chayNode(t, c.env, append([]string{probeAuthOff}, c.args...)...)
			if code != 2 {
				t.Errorf("exit %d, muốn 2:\n%s", code, loi)
			}
			if !strings.Contains(loi, c.thongDiep) {
				t.Errorf("stderr thiếu %q:\n%s", c.thongDiep, loi)
			}
			// Dấu vết I/O: kết nối tới 127.0.0.1:9 (Redis hay Postgres).
			for _, dau := range []string{"ECONNREFUSED", "127.0.0.1:9", "connect "} {
				if strings.Contains(loi, dau) {
					t.Errorf("stderr có dấu vết I/O %q:\n%s", dau, loi)
				}
			}
		})
	}
}
