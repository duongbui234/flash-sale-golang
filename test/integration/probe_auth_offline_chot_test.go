package integration

// Bốn chốt an toàn của scripts/probe/p-auth-offline.mjs phải exit 2 TRƯỚC mọi
// I/O (cổng "Tiền đề trước PR cắt" của route auth, docs/cutover-log.md):
//   - secret không phải secret CI công khai (secret dev);
//   - PROBE_DATABASE_URL không phải database schema_selftest_<12 hex>;
//   - REDIS_DB=15 (trùng DB thử, FLUSHDB sẽ xoá state dev);
//   - NODE_ENV lệch tiền tố id golden (auth-off-prod-* ⇔ production).
// Lát 2b, Task 2 thêm (cùng luật exit 2 trước I/O): cha --do-sau chạy dưới khoá
// DB 15 (PROBE_KHOA_DB15=da-giu — tiến trình con sẽ chờ khoá mãi); chế độ mới
// (--do-sau-mot, --dua-dangky, --han-tx) với NODE_ENV=production; đối số sai
// của --do-sau-mot, --han-tx.
// Lượt sửa 1 Task 10 (sau sự cố 2026-10-07: một bước redisLenh SWAPDB 15 0 đã
// tới Redis dùng chung): mọi bước redisLenh của mục --chup phải dùng lệnh của
// LENH_REDIS_DUOC — kiểm cả danh sách bước TRƯỚC khi mở database/Redis. Ca lệnh
// cấm chỉ chạy ở đây, với địa chỉ chết: chốt thiếu thì probe chết vì kết nối,
// không bao giờ tới Redis thật.
// "Không I/O" được chứng minh bằng địa chỉ chết: Redis ở 127.0.0.1:9 và
// database ở 127.0.0.1:9 — chạm vào thì probe chết ECONNREFUSED với exit 1,
// không phải exit 2 kèm thông điệp của chốt. Test không dùng testdb/testredis
// (không dựng DB, không giữ khoá DB 15) vì không có I/O nào để bảo vệ.

import (
	"fmt"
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
	// mucLenh: mục --chup có bước đầu hợp lệ, rồi bước redisLenh lenh (JSON) —
	// chốt phải xét cả danh sách bước, không chỉ bước đầu.
	soMuc := 0
	mucLenh := func(lenh string) string {
		soMuc++
		f := filepath.Join(tmp, fmt.Sprintf("lenh-%d.json", soMuc))
		raw := `{"muc":{"id":"auth-off-login-thu","method":"POST","path":"/api/v1/auth/login","probe":"auth-offline",` +
			`"headers":{"X-Forwarded-For":"10.121.0.250","X-Correlation-ID":"thu"},"body":"{}","dongHo":1791263000250,` +
			`"truoc":[{"redisLenh":["SET","k","1"]},{"redisLenh":` + lenh + `}]}}`
		if err := os.WriteFile(f, []byte(raw), 0o600); err != nil {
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
		{"do_sau_cha_duoi_khoa", envChotProbe(), []string{"--do-sau"}, "--do-sau không chạy dưới khoá DB 15"},
		{"node_env_prod_do_sau_mot", envChotProbe("NODE_ENV=production"), []string{"--do-sau-mot", "login", "mang", "10", "1"}, "chạy với NODE_ENV khác production"},
		{"node_env_prod_dua_dangky", envChotProbe("NODE_ENV=production"), []string{"--dua-dangky"}, "chạy với NODE_ENV khác production"},
		{"node_env_prod_han_tx", envChotProbe("NODE_ENV=production"), []string{"--han-tx"}, "chạy với NODE_ENV khác production"},
		{"do_sau_mot_hinh_la", envChotProbe(), []string{"--do-sau-mot", "login", "tron", "10", "1"}, "dùng: p-auth-offline.mjs"},
		{"do_sau_mot_qua_sau", envChotProbe(), []string{"--do-sau-mot", "register", "mang", "50001", "1"}, "dùng: p-auth-offline.mjs"},
		{"han_tx_ca_la", envChotProbe(), []string{"--han-tx", "--ca", "khong-co"}, "dùng: p-auth-offline.mjs"},
		// Bước redisLenh ngoài LENH_REDIS_DUOC (dạng nguy hiểm thật — chỉ an toàn
		// vì mọi địa chỉ ở đây đều chết).
		{"redis_lenh_swapdb", envChotProbe(), []string{"--chup", mucLenh(`["SWAPDB","15","0"]`)}, "truoc[1].redisLenh: lệnh SWAPDB không thuộc"},
		{"redis_lenh_select", envChotProbe(), []string{"--chup", mucLenh(`["SELECT","0"]`)}, "truoc[1].redisLenh: lệnh SELECT không thuộc"},
		{"redis_lenh_move", envChotProbe(), []string{"--chup", mucLenh(`["MOVE","k","0"]`)}, "truoc[1].redisLenh: lệnh MOVE không thuộc"},
		{"redis_lenh_flushall", envChotProbe(), []string{"--chup", mucLenh(`["FLUSHALL"]`)}, "truoc[1].redisLenh: lệnh FLUSHALL không thuộc"},
		{"redis_lenh_flushdb", envChotProbe(), []string{"--chup", mucLenh(`["FLUSHDB"]`)}, "truoc[1].redisLenh: lệnh FLUSHDB không thuộc"},
		{"redis_lenh_config_set", envChotProbe(), []string{"--chup", mucLenh(`["CONFIG","SET","dir","/tmp"]`)}, "truoc[1].redisLenh: lệnh CONFIG không thuộc"},
		{"redis_lenh_eval", envChotProbe(), []string{"--chup", mucLenh(`["EVAL","return 1","0"]`)}, "truoc[1].redisLenh: lệnh EVAL không thuộc"},
		{"redis_lenh_chu_thuong", envChotProbe(), []string{"--chup", mucLenh(`["swapdb","15","0"]`)}, "truoc[1].redisLenh: lệnh swapdb không thuộc"},
		{"redis_lenh_rong", envChotProbe(), []string{"--chup", mucLenh(`[]`)}, "truoc[1].redisLenh: cần [tên lệnh, đối số…]"},
		{"redis_lenh_khong_phai_mang", envChotProbe(), []string{"--chup", mucLenh(`"FLUSHALL"`)}, "truoc[1].redisLenh: cần [tên lệnh, đối số…]"},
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
