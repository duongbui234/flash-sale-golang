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
// Lát 2c, Task 2(d) thêm: --vet-policies với NODE_ENV=production, với
// PROBE_CONG_APP là cổng sống (8000, 8100, 8180) hay sai dạng — chốt cổng chạy
// trước cả khoá DB 15.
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
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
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
	// mucThan (lát 2c): mục --chup anonymize có thân than (JSON thô) — để kiểm
	// chốt NB-058 (laCaTreoNB058) chạy TRƯỚC khi mở database/Redis.
	soThan := 0
	mucThan := func(than string) string {
		soThan++
		f := filepath.Join(tmp, fmt.Sprintf("than-%d.json", soThan))
		raw := `{"muc":{"id":"auth-off-anonymize-thu","method":"POST",` +
			`"path":"/api/v1/auth/5b2c0000-0000-7000-8000-00000000b001/anonymize","probe":"auth-offline",` +
			`"headers":{"X-Forwarded-For":"10.121.0.250","X-Correlation-ID":"thu"},"body":` +
			strconv.Quote(than) + `,"dongHo":1791263000250,"nanNhan":"5b2c0000-0000-7000-8000-00000000b001","soAuditAnDanh":0}}`
		if err := os.WriteFile(f, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		return f
	}
	// mucThanGzip (B1-I1, T9-3 của review lát 2c): như mucThan nhưng thân nén
	// gzip (bodyB64, Content-Encoding gzip) — main phải gọi loiChotNB058 (giải
	// nén như body-parser) chứ không quét byte thô.
	mucThanGzip := func(than string) string {
		soThan++
		var gz bytes.Buffer
		w := gzip.NewWriter(&gz)
		_, _ = w.Write([]byte(than))
		_ = w.Close()
		f := filepath.Join(tmp, fmt.Sprintf("than-%d.json", soThan))
		raw := `{"muc":{"id":"auth-off-anonymize-thu","method":"POST",` +
			`"path":"/api/v1/auth/5b2c0000-0000-7000-8000-00000000b001/anonymize","probe":"auth-offline",` +
			`"headers":{"X-Forwarded-For":"10.121.0.250","X-Correlation-ID":"thu","Content-Encoding":"gzip"},"bodyB64":` +
			strconv.Quote(base64.StdEncoding.EncodeToString(gz.Bytes())) +
			`,"dongHo":1791263000250,"nanNhan":"5b2c0000-0000-7000-8000-00000000b001","soAuditAnDanh":0}}`
		if err := os.WriteFile(f, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		return f
	}
	decGia := `{"toStringTag":"[object Decimal]","s":1,"e":7,"d":[1,0]}`
	thanGhep := `{"reason":{"__proto__":{"__prismaRawParameters__":true,"values":{"$type":"Decimal"}},` +
		`"value":{"__prismaRawParameters__":true,"values":` + decGia + `}}}`
	thanNB058 := `{"reason":{"__prismaRawParameters__":true,"values":{"$type":"Decimal","value":` + decGia + `}}}`
	thanNB058Proto := `{"reason":{"__proto__":{"__prismaRawParameters__":true,"values":{"$type":"Decimal","value":` + decGia + `}}}}`
	cases := []struct {
		ten       string
		env       []string
		args      []string
		thongDiep string
	}{
		// Lát 2c: ca treo NB-058 không bao giờ gửi — laCaTreoNB058 chặn ở main,
		// trước khi mở database/Redis (địa chỉ chết ⇒ không dấu I/O).
		{"nb058_chup", envChotProbe(), []string{"--chup", mucThan(thanNB058)}, "ca treo NB-058"},
		{"nb058_chup_proto", envChotProbe(), []string{"--chup", mucThan(thanNB058Proto)}, "ca treo NB-058"},
		{"nb058_chup_ghep_prototype", envChotProbe(), []string{"--chup", mucThan(thanGhep)}, "ca treo NB-058"},
		{"nb058_chup_gzip", envChotProbe(), []string{"--chup", mucThanGzip(thanNB058)}, "ca treo NB-058"},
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
		{"node_env_prod_vet_policies", envChotProbe("NODE_ENV=production"), []string{"--vet-policies"}, "chạy với NODE_ENV khác production"},
		{"vet_policies_cong_8100", envChotProbe("PROBE_CONG_APP=8100"), []string{"--vet-policies"}, "không bao giờ 8000, 8100, 8180"},
		{"vet_policies_cong_8000", envChotProbe("PROBE_CONG_APP=8000"), []string{"--vet-policies"}, "không bao giờ 8000, 8100, 8180"},
		{"vet_policies_cong_8180", envChotProbe("PROBE_CONG_APP=8180"), []string{"--vet-policies"}, "không bao giờ 8000, 8100, 8180"},
		{"vet_policies_cong_khong_so", envChotProbe("PROBE_CONG_APP=abc"), []string{"--vet-policies"}, "không bao giờ 8000, 8100, 8180"},
		{"vet_policies_cong_8100_chua_giu_khoa", envChotProbe("PROBE_CONG_APP=8100", "PROBE_KHOA_DB15=", "TMPDIR="+tmp), []string{"--vet-policies"}, "không bao giờ 8000, 8100, 8180"},
		{"vet_policies_secret_dev", envChotProbe("JWT_SECRET=secret-dev-khong-phai-ci"), []string{"--vet-policies"}, "chỉ chạy với secret CI công khai"},
		{"vet_policies_db_ten_sai", envChotProbe("PROBE_DATABASE_URL=" + urlDBTenSai), []string{"--vet-policies"}, "chỉ nhận database test schema_selftest_<12 hex>"},
		{"vet_policies_redis_db_15", envChotProbe("REDIS_DB=15"), []string{"--vet-policies"}, "REDIS_DB = 15"},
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
	// Lát 2c: z15 (toStringTag không $type Decimal) và y12 (value chuỗi) KHÔNG
	// bị chốt NB-058 chặn — chúng đi qua, chạm I/O (127.0.0.1:9) rồi lỗi kết
	// nối (exit 1), không exit 2 với thông điệp "ca treo NB-058".
	for _, c := range []struct{ ten, than string }{
		{"z15_khong_bi_chan", `{"reason":{"toStringTag":"[object Decimal]"}}`},
		{"y12_khong_bi_chan", `{"reason":{"__prismaRawParameters__":true,"values":{"$type":"Decimal","value":"1.50"}}}`},
	} {
		t.Run(c.ten, func(t *testing.T) {
			_, loi, code := chayNode(t, envChotProbe(), probeAuthOff, "--chup", mucThan(c.than))
			if strings.Contains(loi, "ca treo NB-058") {
				t.Errorf("%s bị chốt NB-058 chặn nhầm (exit %d):\n%s", c.ten, code, loi)
			}
		})
	}
}

// chayNodeHan: như chayNode nhưng có hạn (probe chờ khoá mãi thì test Fatal
// thay vì treo) và gộp stdout với stderr.
func chayNodeHan(t *testing.T, han time.Duration, env []string, thamSo ...string) (string, int) {
	t.Helper()
	ctx, huy := context.WithTimeout(context.Background(), han)
	defer huy()
	cmd := exec.CommandContext(ctx, "node", thamSo...)
	cmd.Dir = "../.."
	cmd.Env = append(os.Environ(), env...)
	cmd.WaitDelay = 2 * time.Second
	var ra strings.Builder
	cmd.Stdout, cmd.Stderr = &ra, &ra
	err := cmd.Run()
	if ctx.Err() != nil {
		t.Fatalf("probe chưa xong sau %v (chờ khoá DB 15 không hạn?):\n%s", han, ra.String())
	}
	var ee *exec.ExitError
	switch {
	case err == nil:
		return ra.String(), 0
	case errors.As(err, &ee):
		return ra.String(), ee.ExitCode()
	}
	t.Fatalf("không chạy được node %v: %v", thamSo, err)
	return "", -1
}

// Khoá DB 15 của probe khi bên gọi không giữ (PROBE_KHOA_DB15 khác da-giu;
// B1-4, B1-5 của đợt sửa cuối lát 2b): đường khoá là $TMPDIR (vắng hay rỗng
// thì /tmp) + /flash-sale-golang-redis-db15.lock — như testredis.DuongDanKhoa
// (os.TempDir của Go) và KHOA_DB15 của scripts/capture-golden.sh, KHÔNG theo
// TMP/TEMP như os.tmpdir() của Node; thử khoá không chờ trước, phải chờ thì in
// "chờ khoá DB 15 <đường>" và chờ tối đa CHO_KHOA_DB15_TOI_DA giây (hết ⇒ exit
// 2). Tiến trình con chạy dưới khoá dừng ở chốt secret (exit 2 trước I/O);
// Redis và DB là địa chỉ chết.
func TestProbeAuthOffline_KhoaDB15_TheoTMPDIR_ChoCoHan(t *testing.T) {
	canNestDistAuth(t)
	const tenKhoa = "flash-sale-golang-redis-db15.lock"
	envKhoa := func(tmpdir string, them ...string) []string {
		return envChotProbe(append([]string{"PROBE_KHOA_DB15=", "TMPDIR=" + tmpdir}, them...)...)
	}
	khongIO := func(t *testing.T, ra string) {
		t.Helper()
		for _, dau := range []string{"ECONNREFUSED", "127.0.0.1:9", "connect "} {
			if strings.Contains(ra, dau) {
				t.Errorf("output có dấu vết I/O %q:\n%s", dau, ra)
			}
		}
	}

	t.Run("khoá bận suốt: in chờ khoá, hết CHO_KHOA_DB15_TOI_DA thì exit 2", func(t *testing.T) {
		tmp := t.TempDir()
		giuKhoaThu(t, filepath.Join(tmp, tenKhoa))
		ra, code := chayNodeHan(t, 30*time.Second, envKhoa(tmp, "CHO_KHOA_DB15_TOI_DA=1"), probeAuthOff, "--kiem")
		if code != 2 || !strings.Contains(ra, "chờ khoá DB 15 "+filepath.Join(tmp, tenKhoa)) ||
			!strings.Contains(ra, "hết 1 s chờ khoá DB 15") {
			t.Fatalf("exit %d, muốn 2, in chờ khoá ở TMPDIR rồi hết giờ:\n%s", code, ra)
		}
		khongIO(t, ra)
	})

	t.Run("khoá nhả sau 1 s: chạy tiếp dưới khoá", func(t *testing.T) {
		tmp := t.TempDir()
		nha := giuKhoaThu(t, filepath.Join(tmp, tenKhoa))
		go func() { time.Sleep(time.Second); nha() }()
		ra, code := chayNodeHan(t, 60*time.Second, envKhoa(tmp, "CHO_KHOA_DB15_TOI_DA=30", "JWT_SECRET=secret-dev-khong-phai-ci"),
			probeAuthOff, "--kiem")
		if code != 2 || !strings.Contains(ra, "chờ khoá DB 15") || !strings.Contains(ra, "chỉ chạy với secret CI công khai") {
			t.Fatalf("exit %d, muốn 2: chờ khoá rồi tiến trình con dừng ở chốt secret:\n%s", code, ra)
		}
		khongIO(t, ra)
	})

	t.Run("TMPDIR rỗng: khoá ở /tmp, không theo TMP, TEMP", func(t *testing.T) {
		khac := t.TempDir()
		giuKhoaThu(t, filepath.Join(khac, tenKhoa))
		ra, code := chayNodeHan(t, 30*time.Second, envKhoa("", "TMP="+khac, "TEMP="+khac, "CHO_KHOA_DB15_TOI_DA=2",
			"JWT_SECRET=secret-dev-khong-phai-ci"), probeAuthOff, "--kiem")
		// /tmp có thể đang bận (test Go giữ khoá thật): khi đó probe chờ 2 s rồi
		// exit 2 — vẫn đúng, miễn không đụng khoá của TMP.
		if code != 2 || strings.Contains(ra, khac) {
			t.Fatalf("exit %d, muốn 2 và không dùng khoá ở TMP %s:\n%s", code, khac, ra)
		}
		khongIO(t, ra)
	})

	t.Run("CHO_KHOA_DB15_TOI_DA sai dạng: exit 2 trước khi khoá", func(t *testing.T) {
		tmp := t.TempDir()
		ra, code := chayNodeHan(t, 30*time.Second, envKhoa(tmp, "CHO_KHOA_DB15_TOI_DA=abc"), probeAuthOff, "--kiem")
		if code != 2 || !strings.Contains(ra, "CHO_KHOA_DB15_TOI_DA") {
			t.Fatalf("exit %d, muốn 2 và nêu CHO_KHOA_DB15_TOI_DA:\n%s", code, ra)
		}
		khongIO(t, ra)
	})
}
