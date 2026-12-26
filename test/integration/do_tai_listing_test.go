package integration

// scripts/do-tai-listing.sh (spec SP1 §12.B "Đo tải trước khi shadow"): lệnh
// `do` lấy mẫu mỗi giây SHOW POOLS/SHOW STATS của PgBouncer,
// pg_stat_database.temp_bytes, CPU của container Postgres và RSS của Go api
// trong lúc trafficgen chạy; lệnh `tom-tat` tính đỉnh, trung bình và so với
// ngưỡng bật `sample`. Lượt đo thật cần NestJS và container dev, chỉ chạy khi
// soạn plan và trước phiên shadow, nên phần tính toán và cách đọc nguồn số đo
// được khoá ở đây bằng máy:
//   - tom-tat: chỉ tính mẫu trong khoảng mốc của lệnh; đỉnh, trung bình, độ
//     tăng của cột luỹ kế, tốc độ file tạm, chuỗi "kéo dài"; từng ngưỡng ở hai
//     phía của biên; số mẫu NA của từng nguồn, ngưỡng chưa chạm mà nguồn có
//     mẫu NA là "không đo đủ" chứ không phải "không"; khoảng lệnh thiếu mẫu
//     (dưới 90 % số giây) cũng vậy; exit 0/3/2;
//   - do: đọc SHOW POOLS/SHOW STATS theo TÊN cột, cộng các dòng của database
//     PG_DB, bỏ dòng của console admin; mật khẩu chỉ đi qua biến môi trường;
//     SELECT chạy trong giao dịch READ ONLY có SET LOCAL statement_timeout;
//     không đọc được nguồn số đo thì không chạy lệnh; một lần đọc treo quá 5
//     giây thì mẫu đó NA, vòng lấy mẫu không treo theo.
//
// Chỉ cần bash, python3 và coreutils: `docker` là script giả đặt đầu PATH, nên
// test chạy cả ở -short và không chạm container thật.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const doTaiSh = "../../scripts/do-tai-listing.sh"

// dtCot: dòng đầu của file .tsv.
const dtCot = "t_ms\tcl_active\tcl_waiting\tsv_active\tsv_idle\tmaxwait_us\txact\twait_us\ttemp_bytes\ttemp_files\t" +
	"pg_cpu_pct\trss_kb"

// dtT0: t_ms của mẫu đầu trong dữ liệu tự dựng (2026-09-25T03:00:00Z).
const dtT0 = int64(1790305200000)

// dtBienCuaScript: biến script đọc. Test gỡ hết khỏi môi trường thừa hưởng
// (make test-int đã nạp .env thật, có DATABASE_URL), rồi mới thêm biến của
// từng ca — script không bao giờ thấy URL hay mật khẩu thật.
var dtBienCuaScript = []string{"DATABASE_URL", "PGPASSWORD", "PGBOUNCER_CONTAINER", "PGBOUNCER_PORT", "PG_CONTAINER",
	"PG_USER", "PG_DB", "DO_TAI_DEM", "DO_TAI_KEO_DAI"}

func dtEnv(them ...string) []string {
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if !slices.Contains(dtBienCuaScript, k) {
			env = append(env, kv)
		}
	}
	return append(env, them...)
}

// chayDoTai chạy script tới khi thoát (tối đa 60 s), trả output gộp và exit.
func chayDoTai(t *testing.T, env []string, args ...string) (string, int) {
	t.Helper()
	ctx, huy := context.WithTimeout(context.Background(), 60*time.Second)
	defer huy()
	cmd := exec.CommandContext(ctx, doTaiSh, args...)
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	var ee *exec.ExitError
	switch {
	case err == nil:
		return string(out), 0
	case errors.As(err, &ee):
		return string(out), ee.ExitCode()
	default:
		t.Fatalf("không chạy được %s: %v", doTaiSh, err)
		return "", -1
	}
}

func dtGhi(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// dtIso: mốc UTC dạng script ghi (làm tròn xuống giây).
func dtIso(ms int64) string {
	return time.UnixMilli(ms).UTC().Truncate(time.Second).Format("2006-01-02T15:04:05Z")
}

// dtGhiBuoc ghi <buoc>.tsv (dtCot + các dòng), <buoc>.moc (khoảng [bd, kt]
// ms, exit 0) và <buoc>.out.
func dtGhiBuoc(t *testing.T, dir, buoc string, dong [][]string, bd, kt int64, out string) {
	t.Helper()
	var b strings.Builder
	b.WriteString(dtCot + "\n")
	for _, d := range dong {
		b.WriteString(strings.Join(d, "\t") + "\n")
	}
	dtGhi(t, filepath.Join(dir, buoc+".tsv"), b.String())
	dtGhi(t, filepath.Join(dir, buoc+".moc"),
		fmt.Sprintf("bat_dau\t%s\t%d\nket_thuc\t%s\t%d\nexit\t0\n", dtIso(bd), bd, dtIso(kt), kt))
	dtGhi(t, filepath.Join(dir, buoc+".out"), out)
}

// dtOut: output kiểu trafficgen với p95 cho trước.
func dtOut(p95 string) string {
	return "trafficgen: đăng nhập 19 người dùng ảo, 19 tài khoản (user_049901@flashsale.com…)\n" +
		"trafficgen: kịch bản \"products-list\", 300 request, 0 lỗi transport\n" +
		"  200: 255\n  400: 15\n  401: 15\n  500: 15\n" +
		"trafficgen: có items 205, nối trang 62 (gửi nextCursor thật 62 lần)\n" +
		"trafficgen: độ trễ 2xx p50 12.5 ms, p95 " + p95 + " ms, p99 480.2 ms (255 response)\n" +
		"trafficgen: refresh 0 lần, logout 19/19\n"
}

// Đỉnh, trung bình, độ tăng và tốc độ chỉ tính trên mẫu trong khoảng mốc của
// lệnh (mẫu 1–5); mẫu 0 chỉ làm gốc cho cột luỹ kế; mẫu 6 (sau lệnh) vượt
// mọi ngưỡng mà không được tính.
func TestDoTaiListing_TomTat_SoVaNguong(t *testing.T) {
	dir := t.TempDir()
	dong := [][]string{
		{"2", "0", "1", "4", "0", "1000", "500", "5000000000", "100", "10.00", "90000"},
		{"6", "0", "3", "4", "0", "1010", "500", "5000000000", "100", "80.50", "100000"},
		{"9", "0", "5", "4", "0", "1030", "500", "5050000000", "101", "150.00", "120000"},
		{"12", "0", "7", "2", "0", "1060", "1500", "5250000000", "103", "120.25", "150000"},
		{"8", "0", "4", "5", "0", "1080", "1500", "5250000000", "103", "60.00", "140000"},
		{"5", "0", "2", "6", "0", "1090", "1500", "5250000000", "103", "40.00", "130000"},
		{"30", "5", "19", "0", "3000000", "2000", "99999", "9000000000", "200", "900.00", "900000"},
	}
	for i := range dong {
		dong[i] = append([]string{strconv.FormatInt(dtT0+int64(i)*1000, 10)}, dong[i]...)
	}
	dtGhiBuoc(t, dir, "shadow", dong, dtT0+1000, dtT0+5000, dtOut("115.0"))
	dtGhiBuoc(t, dir, "nen", dong[:1], dtT0, dtT0, dtOut("100.0"))

	out, code := chayDoTai(t, dtEnv(), "tom-tat", dir, "shadow", "nen")
	muon := "bước shadow: 5 mẫu trong lúc lệnh chạy 2026-09-25T03:00:01Z → 2026-09-25T03:00:05Z (4.0 s), lệnh exit 0\n" +
		"mẫu NA trong khoảng lệnh: SHOW POOLS/STATS 0, temp_bytes 0, CPU 0, RSS 0\n" +
		"trafficgen: 300 request, 0 lỗi transport; status 200: 255, 400: 15, 401: 15, 500: 15; " +
		"2xx p50 12.5 ms, p95 115.0 ms, p99 480.2 ms (255 response)\n" +
		"pgbouncer: cl_active đỉnh 12, TB 8.0; cl_waiting đỉnh 0, TB 0.00; maxwait đỉnh 0.000000 s; " +
		"sv_active đỉnh 7, TB 4.2; sv_idle đỉnh 6\n" +
		"pgbouncer (SHOW STATS): 90 transaction, client chờ server tổng 1.0 ms\n" +
		"postgres: CPU đỉnh 1.50 core, TB 0.90 core; file tạm +250.0 MB, đỉnh 200.0 MB/s\n" +
		"go api: RSS đỉnh 153.6 MB, TB 131.1 MB\n" +
		"ngưỡng bật sample (spec §12.B):\n" +
		"  cl_waiting > 0 hoặc maxwait ≥ 1 s: không (cl_waiting đỉnh 0, maxwait đỉnh 0.000000 s)\n" +
		"  đỉnh sv_active ≥ 10/20: không (đỉnh 7)\n" +
		"  p95 Nest ≥ 1,2× nền: không (p95 115.0 ms / 100.0 ms của bước nen = 1.150×)\n" +
		"  RSS Go ≥ 512 MB: không (đỉnh 153.600 MB)\n" +
		"  Postgres > 2 core hoặc file tạm > 200 MB/s kéo dài: không (dài nhất 0 mẫu liên tiếp > 2 core, " +
		"0 khoảng liên tiếp > 200 MB/s; kéo dài = ≥ 5)\n" +
		"kết luận: không chạm ngưỡng nào\n"
	if code != 0 || out != muon {
		t.Errorf("exit=%d (muốn 0); output:\n%s\nmuốn:\n%s", code, out, muon)
	}
}

// dtNen: 7 mẫu yên ả (t = dtT0 + 1000·i), khoảng lệnh là mẫu 1–5.
func dtNen() [][]string {
	var d [][]string
	for i := range 7 {
		d = append(d, []string{strconv.FormatInt(dtT0+int64(i)*1000, 10), "3", "0", "2", "5", "0",
			strconv.Itoa(100 + 10*i), "0", "1000000000", "10", "50.00", "100000"})
	}
	return d
}

// Cột của dtNen theo tên.
const (
	dtClWaiting = 2
	dtSvActive  = 3
	dtMaxwait   = 5
	dtTemp      = 8
	dtCPU       = 10
	dtRSS       = 11
)

// dtDat đặt cột c của các mẫu idx bằng v.
func dtDat(d [][]string, c int, v string, idx ...int) {
	for _, i := range idx {
		d[i][c] = v
	}
}

// Cột của từng nguồn số đo: một lần đọc hỏng thì mọi cột của nguồn đó ra NA
// (pools() của script in NA cho cả 7 cột SHOW POOLS/SHOW STATS, tam_bytes() cho
// cả 2 cột pg_stat_database).
var (
	dtCotPools = []int{1, 2, 3, 4, 5, 6, 7}
	dtCotTam   = []int{dtTemp, dtTemp + 1}
)

// dtNA đặt NA cho mọi cột trong cot ở các mẫu idx.
func dtNA(d [][]string, cot []int, idx ...int) {
	for _, c := range cot {
		dtDat(d, c, "NA", idx...)
	}
}

// Mỗi ngưỡng ở hai phía của biên; chỉ mẫu trong khoảng lệnh được tính; thiếu
// số đo thì không kết luận (exit 2) trừ khi đã chạm một ngưỡng khác (exit 3).
// Nguồn có mẫu NA trong khoảng lệnh: ngưỡng chưa chạm trên các mẫu đo được là
// "không đo đủ" (đỉnh có thể rơi đúng vào mẫu NA), không phải "không".
func TestDoTaiListing_TomTat_BienNguong(t *testing.T) {
	const (
		n1 = "  cl_waiting > 0 hoặc maxwait ≥ 1 s: "
		n2 = "  đỉnh sv_active ≥ 10/20: "
		n3 = "  p95 Nest ≥ 1,2× nền: "
		n4 = "  RSS Go ≥ 512 MB: "
		n5 = "  Postgres > 2 core hoặc file tạm > 200 MB/s kéo dài: "
		na = "mẫu NA trong khoảng lệnh: "
	)
	tam := func(buoc int64) func(d [][]string) {
		return func(d [][]string) {
			for i := 1; i <= 6; i++ {
				d[i][dtTemp] = strconv.FormatInt(1000000000+buoc*int64(min(i, 5)), 10)
			}
		}
	}
	// thieuGiay: nhãn "không đo đủ" của ngưỡng đo bằng mẫu khi khoảng lệnh
	// thiếu mẫu (n mẫu cho s giây).
	thieuGiay := func(n int, s string) string {
		return fmt.Sprintf("không đo đủ: thiếu giây (%d mẫu/%s s)", n, s)
	}
	for _, tc := range []struct {
		name   string
		sua    func(d [][]string)
		bo     []int // chỉ số mẫu bị bỏ khỏi .tsv (giây vòng lấy mẫu lỡ), sau sua
		kt     int64 // mốc kết thúc của lệnh; 0 là dtT0+5000
		p95    string
		khongN bool // không truyền bước nền
		env    []string
		exit   int
		dong   []string
	}{
		{name: "binh-thuong", exit: 0, dong: []string{na + "SHOW POOLS/STATS 0, temp_bytes 0, CPU 0, RSS 0",
			n1 + "không (cl_waiting đỉnh 0, maxwait đỉnh 0.000000 s)",
			n2 + "không (đỉnh 2)", n3 + "không (p95 100.0 ms / 100.0 ms của bước nen = 1.000×)",
			n4 + "không (đỉnh 102.400 MB)", "kết luận: không chạm ngưỡng nào"}},
		{name: "cl-waiting-1", sua: func(d [][]string) { dtDat(d, dtClWaiting, "1", 3) }, exit: 3,
			dong: []string{n1 + "CHẠM (cl_waiting đỉnh 1, maxwait đỉnh 0.000000 s)",
				"kết luận: CHẠM 1 ngưỡng — cl_waiting > 0 hoặc maxwait ≥ 1 s"}},
		{name: "cl-waiting-ngoai-khoang-lenh", sua: func(d [][]string) { dtDat(d, dtClWaiting, "4", 0, 6) }, exit: 0,
			dong: []string{n1 + "không (cl_waiting đỉnh 0, maxwait đỉnh 0.000000 s)"}},
		{name: "maxwait-999999us", sua: func(d [][]string) { dtDat(d, dtMaxwait, "999999", 2) }, exit: 0,
			dong: []string{n1 + "không (cl_waiting đỉnh 0, maxwait đỉnh 0.999999 s)"}},
		{name: "maxwait-1s", sua: func(d [][]string) { dtDat(d, dtMaxwait, "1000000", 2) }, exit: 3,
			dong: []string{n1 + "CHẠM (cl_waiting đỉnh 0, maxwait đỉnh 1.000000 s)"}},
		{name: "sv-active-9", sua: func(d [][]string) { dtDat(d, dtSvActive, "9", 4) }, exit: 0,
			dong: []string{n2 + "không (đỉnh 9)"}},
		{name: "sv-active-10", sua: func(d [][]string) { dtDat(d, dtSvActive, "10", 4) }, exit: 3,
			dong: []string{n2 + "CHẠM (đỉnh 10)"}},
		{name: "p95-1.199x", p95: "119.9", exit: 0,
			dong: []string{n3 + "không (p95 119.9 ms / 100.0 ms của bước nen = 1.199×)"}},
		{name: "p95-1.2x", p95: "120.0", exit: 3,
			dong: []string{n3 + "CHẠM (p95 120.0 ms / 100.0 ms của bước nen = 1.200×)"}},
		{name: "khong-co-buoc-nen", khongN: true, exit: 0,
			dong: []string{n3 + "không áp dụng (không có bước nền để so)", "kết luận: không chạm ngưỡng nào"}},
		{name: "rss-499999kB", sua: func(d [][]string) { dtDat(d, dtRSS, "499999", 3) }, exit: 0,
			dong: []string{n4 + "không (đỉnh 511.999 MB)"}},
		{name: "rss-500000kB-la-512MB", sua: func(d [][]string) { dtDat(d, dtRSS, "500000", 3) }, exit: 3,
			dong: []string{n4 + "CHẠM (đỉnh 512.000 MB)"}},
		{name: "khong-pid-go", sua: func(d [][]string) { dtDat(d, dtRSS, "-", 0, 1, 2, 3, 4, 5, 6) }, exit: 0,
			dong: []string{"go api: không đo RSS (bước không có pid Go)",
				na + "SHOW POOLS/STATS 0, temp_bytes 0, CPU 0, RSS không đo (bước không có pid Go)",
				n4 + "không áp dụng (bước không có Go api)", "kết luận: không chạm ngưỡng nào"}},
		{name: "cpu-5-mau-tren-2-core", sua: func(d [][]string) { dtDat(d, dtCPU, "200.01", 1, 2, 3, 4, 5) }, exit: 3,
			dong: []string{n5 + "CHẠM (dài nhất 5 mẫu liên tiếp > 2 core, 0 khoảng liên tiếp > 200 MB/s; " +
				"kéo dài = ≥ 5)"}},
		{name: "cpu-4-mau", sua: func(d [][]string) { dtDat(d, dtCPU, "250.00", 1, 2, 3, 4) }, exit: 0,
			dong: []string{n5 + "không (dài nhất 4 mẫu liên tiếp > 2 core, 0 khoảng liên tiếp > 200 MB/s; " +
				"kéo dài = ≥ 5)"}},
		{name: "cpu-dung-2-core", sua: func(d [][]string) { dtDat(d, dtCPU, "200.00", 1, 2, 3, 4, 5) }, exit: 0,
			dong: []string{n5 + "không (dài nhất 0 mẫu liên tiếp > 2 core, 0 khoảng liên tiếp > 200 MB/s; " +
				"kéo dài = ≥ 5)"}},
		{name: "cpu-NA-ngat-chuoi", sua: func(d [][]string) {
			dtDat(d, dtCPU, "300.00", 1, 2, 4, 5)
			dtDat(d, dtCPU, "NA", 3)
		}, exit: 2, dong: []string{na + "SHOW POOLS/STATS 0, temp_bytes 0, CPU 1, RSS 0",
			n5 + "không đo đủ: 1 mẫu NA (dài nhất 2 mẫu liên tiếp > 2 core, 0 khoảng liên tiếp > 200 MB/s; " +
				"kéo dài = ≥ 5)",
			"kết luận: chưa kết luận được — thiếu số đo cho: Postgres > 2 core hoặc file tạm > 200 MB/s kéo dài"}},
		{name: "cpu-3-mau-keo-dai-3", sua: func(d [][]string) { dtDat(d, dtCPU, "210.00", 2, 3, 4) },
			env: []string{"DO_TAI_KEO_DAI=3"}, exit: 3,
			dong: []string{n5 + "CHẠM (dài nhất 3 mẫu liên tiếp > 2 core, 0 khoảng liên tiếp > 200 MB/s; " +
				"kéo dài = ≥ 3)"}},
		{name: "file-tam-5-khoang-tren-200MB-s", sua: tam(200000001), exit: 3,
			dong: []string{"postgres: CPU đỉnh 0.50 core, TB 0.50 core; file tạm +1000.0 MB, đỉnh 200.0 MB/s",
				n5 + "CHẠM (dài nhất 0 mẫu liên tiếp > 2 core, 5 khoảng liên tiếp > 200 MB/s; kéo dài = ≥ 5)"}},
		{name: "file-tam-dung-200MB-s", sua: tam(200000000), exit: 0,
			dong: []string{n5 + "không (dài nhất 0 mẫu liên tiếp > 2 core, 0 khoảng liên tiếp > 200 MB/s; " +
				"kéo dài = ≥ 5)"}},
		{name: "khong-co-mau-cpu", sua: func(d [][]string) { dtDat(d, dtCPU, "NA", 0, 1, 2, 3, 4, 5, 6) }, exit: 2,
			dong: []string{na + "SHOW POOLS/STATS 0, temp_bytes 0, CPU 5, RSS 0",
				n5 + "KHÔNG ĐO ĐƯỢC (thiếu mẫu CPU hoặc temp_bytes)",
				"kết luận: chưa kết luận được — thiếu số đo cho: Postgres > 2 core hoặc file tạm > 200 MB/s kéo dài"}},
		{name: "cham-thang-thieu-so", sua: func(d [][]string) {
			dtDat(d, dtCPU, "NA", 0, 1, 2, 3, 4, 5, 6)
			dtDat(d, dtClWaiting, "3", 5)
		}, exit: 3, dong: []string{na + "SHOW POOLS/STATS 0, temp_bytes 0, CPU 5, RSS 0",
			"kết luận: CHẠM 1 ngưỡng — cl_waiting > 0 hoặc maxwait ≥ 1 s"}},
		// Dạng repro của review: SHOW POOLS hỏng đúng ở hai mẫu đỉnh, các mẫu
		// đọc được cao nhất là 9 — trước đây ra "không (đỉnh 9)", exit 0.
		{name: "pools-NA-dung-mau-dinh", sua: func(d [][]string) {
			dtNA(d, dtCotPools, 2, 4)
			dtDat(d, dtSvActive, "9", 3)
		}, exit: 2, dong: []string{na + "SHOW POOLS/STATS 2, temp_bytes 0, CPU 0, RSS 0",
			n1 + "không đo đủ: 2 mẫu NA (cl_waiting đỉnh 0, maxwait đỉnh 0.000000 s)",
			n2 + "không đo đủ: 2 mẫu NA (đỉnh 9)",
			"kết luận: chưa kết luận được — thiếu số đo cho: cl_waiting > 0 hoặc maxwait ≥ 1 s; đỉnh sv_active ≥ 10/20"}},
		// Đã chạm trên các mẫu đọc được thì vẫn CHẠM dù nguồn có mẫu NA.
		{name: "pools-NA-van-cham", sua: func(d [][]string) {
			dtNA(d, dtCotPools, 2)
			dtDat(d, dtSvActive, "10", 4)
		}, exit: 3, dong: []string{na + "SHOW POOLS/STATS 1, temp_bytes 0, CPU 0, RSS 0",
			n1 + "không đo đủ: 1 mẫu NA (cl_waiting đỉnh 0, maxwait đỉnh 0.000000 s)", n2 + "CHẠM (đỉnh 10)",
			"kết luận: CHẠM 1 ngưỡng — đỉnh sv_active ≥ 10/20"}},
		// Go api chết giữa bước (VmRSS NA ở các mẫu cuối), không ngưỡng nào chạm.
		{name: "rss-NA-mau-cuoi", sua: func(d [][]string) { dtDat(d, dtRSS, "NA", 4, 5) }, exit: 2,
			dong: []string{na + "SHOW POOLS/STATS 0, temp_bytes 0, CPU 0, RSS 2",
				n4 + "không đo đủ: 2 mẫu NA (đỉnh 102.400 MB)",
				"kết luận: chưa kết luận được — thiếu số đo cho: RSS Go ≥ 512 MB"}},
		// Nguồn có NA trong khi ngưỡng khác chạm: exit 3, số mẫu NA vẫn in.
		{name: "rss-NA-nguong-khac-cham", sua: func(d [][]string) {
			dtDat(d, dtRSS, "NA", 4, 5)
			dtDat(d, dtSvActive, "12", 3)
		}, exit: 3, dong: []string{na + "SHOW POOLS/STATS 0, temp_bytes 0, CPU 0, RSS 2",
			n4 + "không đo đủ: 2 mẫu NA (đỉnh 102.400 MB)", n2 + "CHẠM (đỉnh 12)",
			"kết luận: CHẠM 1 ngưỡng — đỉnh sv_active ≥ 10/20"}},
		{name: "temp-NA-mot-mau", sua: func(d [][]string) { dtNA(d, dtCotTam, 3) }, exit: 2,
			dong: []string{na + "SHOW POOLS/STATS 0, temp_bytes 1, CPU 0, RSS 0",
				n5 + "không đo đủ: 1 mẫu NA (dài nhất 0 mẫu liên tiếp > 2 core, 0 khoảng liên tiếp > 200 MB/s; " +
					"kéo dài = ≥ 5)"}},
		// Vòng lấy mẫu lỡ giây 2–3 (một lần đọc chậm mà không lỗi: không mẫu
		// NA nào): 3 mẫu cho 4,0 s, dưới 90 %. Mọi ngưỡng đo bằng mẫu chưa chạm
		// là "không đo đủ" — đỉnh có thể rơi đúng giây bị lỡ. p95 đo bởi
		// trafficgen, không bởi vòng lấy mẫu, nên vẫn kết luận được.
		{name: "thieu-giay-giua-khoang", bo: []int{2, 3}, exit: 2, dong: []string{
			"thiếu mẫu: 3 mẫu cho 4.0 s lệnh chạy, dưới 90 % số giây (3.6): vòng lấy mẫu bị treo hay chậm, " +
				"giây thiếu mẫu có thể là giây đỉnh",
			na + "SHOW POOLS/STATS 0, temp_bytes 0, CPU 0, RSS 0",
			n1 + thieuGiay(3, "4.0") + " (cl_waiting đỉnh 0, maxwait đỉnh 0.000000 s)",
			n2 + thieuGiay(3, "4.0") + " (đỉnh 2)",
			n3 + "không (p95 100.0 ms / 100.0 ms của bước nen = 1.000×)",
			n4 + thieuGiay(3, "4.0") + " (đỉnh 102.400 MB)",
			n5 + thieuGiay(3, "4.0") + " (dài nhất 0 mẫu liên tiếp > 2 core, 0 khoảng liên tiếp > 200 MB/s; " +
				"kéo dài = ≥ 5)",
			"kết luận: chưa kết luận được — thiếu số đo cho: cl_waiting > 0 hoặc maxwait ≥ 1 s; đỉnh sv_active ≥ " +
				"10/20; RSS Go ≥ 512 MB; Postgres > 2 core hoặc file tạm > 200 MB/s kéo dài"}},
		// Lỡ một giây trong 4,0 s: 4 mẫu, đủ 90 %.
		{name: "lo-mot-giay-van-du", bo: []int{3}, exit: 0, dong: []string{
			n2 + "không (đỉnh 2)", "kết luận: không chạm ngưỡng nào"}},
		// Biên 90 %: 5 mẫu (giây 1–5) cho 5,5 s là đủ (cần 4,95), cho 5,6 s
		// là thiếu (cần 5,04). Mẫu 6 bỏ để khoảng dài hơn không thêm mẫu.
		{name: "bien-90-phan-tram-du", bo: []int{6}, kt: dtT0 + 6500, exit: 0, dong: []string{
			n2 + "không (đỉnh 2)", "kết luận: không chạm ngưỡng nào"}},
		{name: "bien-90-phan-tram-thieu", bo: []int{6}, kt: dtT0 + 6600, exit: 2, dong: []string{
			n2 + thieuGiay(5, "5.6") + " (đỉnh 2)"}},
		// Thiếu giây mà ngưỡng khác đã chạm trên các mẫu có: vẫn CHẠM, exit 3.
		{name: "thieu-giay-nguong-khac-cham", sua: func(d [][]string) { dtDat(d, dtSvActive, "10", 4) },
			bo: []int{2, 3}, exit: 3, dong: []string{n2 + "CHẠM (đỉnh 10)",
				n1 + thieuGiay(3, "4.0") + " (cl_waiting đỉnh 0, maxwait đỉnh 0.000000 s)",
				"kết luận: CHẠM 1 ngưỡng — đỉnh sv_active ≥ 10/20"}},
		// Vừa mẫu NA vừa thiếu giây: nhãn nêu cả hai.
		{name: "thieu-giay-va-NA", sua: func(d [][]string) { dtDat(d, dtRSS, "NA", 5) }, bo: []int{2, 3}, exit: 2,
			dong: []string{na + "SHOW POOLS/STATS 0, temp_bytes 0, CPU 0, RSS 1",
				n4 + "không đo đủ: 1 mẫu NA, thiếu giây (3 mẫu/4.0 s) (đỉnh 102.400 MB)"}},
		// NA ngoài khoảng lệnh không tính.
		{name: "NA-ngoai-khoang-lenh", sua: func(d [][]string) {
			dtNA(d, dtCotPools, 0, 6)
			dtDat(d, dtCPU, "NA", 0, 6)
			dtDat(d, dtRSS, "NA", 0, 6)
		}, exit: 0, dong: []string{na + "SHOW POOLS/STATS 0, temp_bytes 0, CPU 0, RSS 0",
			n1 + "không (cl_waiting đỉnh 0, maxwait đỉnh 0.000000 s)", n2 + "không (đỉnh 2)",
			n4 + "không (đỉnh 102.400 MB)", "kết luận: không chạm ngưỡng nào"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			d := dtNen()
			if tc.sua != nil {
				tc.sua(d)
			}
			var giu [][]string
			for i, m := range d {
				if !slices.Contains(tc.bo, i) {
					giu = append(giu, m)
				}
			}
			kt := tc.kt
			if kt == 0 {
				kt = dtT0 + 5000
			}
			p95 := tc.p95
			if p95 == "" {
				p95 = "100.0"
			}
			dtGhiBuoc(t, dir, "buoc", giu, dtT0+1000, kt, dtOut(p95))
			dtGhiBuoc(t, dir, "nen", d[:1], dtT0, dtT0, dtOut("100.0"))
			args := []string{"tom-tat", dir, "buoc", "nen"}
			if tc.khongN {
				args = args[:3]
			}
			out, code := chayDoTai(t, dtEnv(tc.env...), args...)
			if code != tc.exit {
				t.Errorf("exit=%d, muốn %d; output:\n%s", code, tc.exit, out)
			}
			dongRa := strings.Split(out, "\n")
			for _, d := range tc.dong {
				if !slices.Contains(dongRa, d) {
					t.Errorf("output thiếu dòng %q:\n%s", d, out)
				}
			}
		})
	}
}

// Sai tham số, thiếu file hay file hỏng: exit 2 kèm lý do.
func TestDoTaiListing_TomTat_TuChoi(t *testing.T) {
	dir := t.TempDir()
	dtGhiBuoc(t, dir, "tot", dtNen(), dtT0+1000, dtT0+5000, dtOut("100.0"))
	dtGhiBuoc(t, dir, "ngoai-khoang", dtNen(), dtT0+60000, dtT0+70000, dtOut("100.0"))
	dtGhiBuoc(t, dir, "sai-cot", dtNen(), dtT0+1000, dtT0+5000, dtOut("100.0"))
	dtGhi(t, filepath.Join(dir, "sai-cot.tsv"), "t_ms\tcl_active\n1\t2\n")
	for _, tc := range []struct {
		name string
		env  []string
		args []string
		loi  string
	}{
		{"thieu-tham-so", nil, []string{"tom-tat", dir}, "cách dùng:"},
		{"lenh-la", nil, []string{"xoa", dir, "tot"}, "cách dùng:"},
		{"thieu-file", nil, []string{"tom-tat", dir, "khong-co"}, "do-tai: thiếu " + dir + "/khong-co.tsv"},
		{"thieu-buoc-nen", nil, []string{"tom-tat", dir, "tot", "khong-co"}, "do-tai: thiếu " + dir + "/khong-co.out"},
		{"sai-cot", nil, []string{"tom-tat", dir, "sai-cot"}, "do-tai: sai-cot.tsv: dòng đầu phải là tên cột"},
		{"khong-mau-trong-khoang", nil, []string{"tom-tat", dir, "ngoai-khoang"},
			"do-tai: ngoai-khoang.tsv: không có mẫu nào trong khoảng lệnh chạy"},
		{"keo-dai-0", []string{"DO_TAI_KEO_DAI=0"}, []string{"tom-tat", dir, "tot"},
			"do-tai: DO_TAI_KEO_DAI='0' phải là số nguyên dương"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, code := chayDoTai(t, dtEnv(tc.env...), tc.args...)
			if code != 2 || !strings.Contains(out, tc.loi) {
				t.Errorf("exit=%d (muốn 2), output thiếu %q:\n%s", code, tc.loi, out)
			}
		})
	}
}

// dtDockerGia: `docker` giả. Ghi argv từng lần gọi vào $FAKE_DIR/argv, ghi
// "co" vào $FAKE_DIR/pw khi PGPASSWORD trong môi trường đúng bằng $FAKE_PW,
// ghi SQL nhận qua stdin vào $FAKE_DIR/sql. SHOW POOLS/SHOW STATS trả
// $FAKE_DIR/pools; pg_stat_database trả temp_bytes = n·10⁶, temp_files = n
// (n tăng mỗi lần gọi); docker stats trả 150.25%. Lần đọc SHOW POOLS thứ
// $FAKE_TREO_POOLS và lần đọc pg_stat_database thứ $FAKE_TREO_PG (nếu đặt)
// treo 25 giây rồi mới trả như thường.
const dtDockerGia = `#!/usr/bin/env bash
printf '%s\n' "$*" >>"$FAKE_DIR/argv"
if [ "${PGPASSWORD:-}" = "$FAKE_PW" ]; then echo co >>"$FAKE_DIR/pw"; fi
case "$*" in
  stats*) echo '150.25%' ;;
  exec*fake_pgbouncer*)
    if [ -n "${FAKE_LOI_POOLS:-}" ]; then exit 1; fi
    np=$(( $(cat "$FAKE_DIR/np" 2>/dev/null || echo 0) + 1 ))
    echo "$np" >"$FAKE_DIR/np"
    if [ "$np" = "${FAKE_TREO_POOLS:-}" ]; then sleep 25; fi
    cat "$FAKE_DIR/pools" ;;
  exec*fake_postgres*)
    cat >>"$FAKE_DIR/sql"
    n=$(( $(cat "$FAKE_DIR/n" 2>/dev/null || echo 0) + 1 ))
    echo "$n" >"$FAKE_DIR/n"
    if [ "$n" = "${FAKE_TREO_PG:-}" ]; then sleep 25; fi
    echo "$((n * 1000000))|$n" ;;
  *) exit 1 ;;
esac
`

// dtPoolsGia: output psql -A -F '|' -P footer=off của SHOW POOLS rồi SHOW
// STATS. Cột của SHOW POOLS cố ý xếp khác thứ tự thật (cl_waiting trước
// cl_active, sv_idle trước sv_active, maxwait_us trước maxwait): đọc theo vị
// trí là sai số. Dòng của console admin (pgbouncer) có số lớn: cộng nhầm là
// lộ.
const dtPoolsGia = `database|user|cl_waiting|cl_active|cl_active_cancel_req|cl_waiting_cancel_req|sv_idle|sv_active_cancel|sv_being_canceled|sv_active|sv_used|sv_tested|sv_login|maxwait_us|maxwait|pool_mode
flashsale|root|2|7|0|0|3|0|0|5|0|0|0|250000|1|transaction
flashsale|khac|0|1|0|0|0|0|0|1|0|0|0|900000|0|transaction
pgbouncer|pgbouncer|9|1|0|0|0|0|0|9|0|0|0|0|9|statement
database|total_xact_count|total_query_count|total_received|total_sent|total_xact_time|total_query_time|total_wait_time|avg_xact_count|avg_query_count|avg_recv|avg_sent|avg_xact_time|avg_query_time|avg_wait_time
flashsale|100|300|0|0|0|0|5000|0|0|0|0|0|0|0
pgbouncer|3|3|0|0|0|0|999|0|0|0|0|0|0|0
`

type dtGia struct {
	fake, bin, out, mk string
	env                []string
}

// taoDtGia dựng docker giả và môi trường của lệnh `do`: DATABASE_URL có mật
// khẩu GIẢ mã hoá phần trăm (script phải giải mã trước khi dùng).
func taoDtGia(t *testing.T, them ...string) *dtGia {
	t.Helper()
	g := &dtGia{fake: t.TempDir(), bin: t.TempDir(), out: filepath.Join(t.TempDir(), "ra")}
	h := randSuffix(t)
	g.mk = "mk@gia-" + h
	dtGhi(t, filepath.Join(g.fake, "pools"), dtPoolsGia)
	if err := os.WriteFile(filepath.Join(g.bin, "docker"), []byte(dtDockerGia), 0o755); err != nil {
		t.Fatal(err)
	}
	g.env = dtEnv(append([]string{"PATH=" + g.bin + ":" + os.Getenv("PATH"), "FAKE_DIR=" + g.fake, "FAKE_PW=" + g.mk,
		"DATABASE_URL=postgresql://nguoi_gia:mk%40gia-" + h + "@127.0.0.1:6432/flashsale",
		"PGBOUNCER_CONTAINER=fake_pgbouncer", "PG_CONTAINER=fake_postgres", "DO_TAI_DEM=1"}, them...)...)
	return g
}

func (g *dtGia) doc(t *testing.T, ten string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(g.fake, ten))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return string(b)
}

// Luồng đủ: lấy mẫu trong lúc lệnh chạy, cộng đúng các dòng của PG_DB theo
// tên cột; stdout + stderr của lệnh vào .out; mốc và exit của lệnh vào .moc;
// exit của script là exit của lệnh; mật khẩu chỉ qua môi trường; tom-tat đọc
// được kết quả.
func TestDoTaiListing_Do_LayMauQuaDockerGia(t *testing.T) {
	g := taoDtGia(t)
	pid := strconv.Itoa(os.Getpid())
	out, code := chayDoTai(t, g.env, "do", g.out, "thu", pid, "--", "bash", "-c",
		`echo 'trafficgen: kịch bản "x", 1 request, 0 lỗi transport'; echo 'dòng stderr' >&2; sleep 2; exit 7`)
	if code != 7 {
		t.Fatalf("exit=%d, muốn 7 (exit của lệnh); output:\n%s", code, out)
	}
	if strings.Contains(out, g.mk) {
		t.Errorf("output RÒ mật khẩu:\n%s", out)
	}
	if !strings.Contains(out, "do-tai: bước thu: lệnh exit 7, ") {
		t.Errorf("output thiếu dòng tóm tắt của do:\n%s", out)
	}
	raOut, err := os.ReadFile(filepath.Join(g.out, "thu.out"))
	if err != nil || string(raOut) != "trafficgen: kịch bản \"x\", 1 request, 0 lỗi transport\ndòng stderr\n" {
		t.Errorf("thu.out = %q, %v", raOut, err)
	}
	moc, err := os.ReadFile(filepath.Join(g.out, "thu.moc"))
	if err != nil {
		t.Fatal(err)
	}
	dongMoc := strings.Split(strings.TrimSuffix(string(moc), "\n"), "\n")
	if len(dongMoc) != 3 || !strings.HasPrefix(dongMoc[0], "bat_dau\t") || !strings.HasPrefix(dongMoc[1], "ket_thuc\t") ||
		dongMoc[2] != "exit\t7" {
		t.Fatalf("thu.moc:\n%s", moc)
	}
	bdMs, _ := strconv.ParseInt(strings.Split(dongMoc[0], "\t")[2], 10, 64)
	ktMs, _ := strconv.ParseInt(strings.Split(dongMoc[1], "\t")[2], 10, 64)
	// Mốc đếm theo đồng hồ đơn điệu, bước 10 ms: hiệu hai mốc hụt nhiều nhất 10 ms.
	if ktMs-bdMs < 1990 || strings.Split(dongMoc[0], "\t")[1] != dtIso(bdMs) ||
		strings.Split(dongMoc[1], "\t")[1] != dtIso(ktMs) {
		t.Errorf("mốc sai: %v", dongMoc)
	}

	tsv, err := os.ReadFile(filepath.Join(g.out, "thu.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	dong := strings.Split(strings.TrimSuffix(string(tsv), "\n"), "\n")
	if dong[0] != dtCot || len(dong) < 4 {
		t.Fatalf("thu.tsv phải có dòng cột và ≥ 3 mẫu (1 s trước, 2 s lệnh, 1 s sau):\n%s", tsv)
	}
	var truoc int64
	trongKhoang := 0
	for _, d := range dong[1:] {
		f := strings.Split(d, "\t")
		if len(f) != 12 {
			t.Fatalf("mẫu %q: %d cột, muốn 12", d, len(f))
		}
		// SHOW POOLS: 7+1, 2+0, 5+1, 3+0, max(1·10⁶+250000, 900000); SHOW STATS:
		// 100, 5000 — chỉ dòng flashsale, đọc theo tên cột.
		if got := strings.Join(f[1:8], " "); got != "8 2 6 3 1250000 100 5000" {
			t.Errorf("mẫu %q: SHOW POOLS/STATS = %q, muốn %q", d, got, "8 2 6 3 1250000 100 5000")
		}
		tb, err1 := strconv.ParseInt(f[8], 10, 64)
		tf, err2 := strconv.ParseInt(f[9], 10, 64)
		if err1 != nil || err2 != nil || tb != tf*1000000 || tb <= truoc {
			t.Errorf("mẫu %q: temp_bytes/temp_files sai hoặc không tăng", d)
		}
		truoc = tb
		if f[10] != "150.25" {
			t.Errorf("mẫu %q: pg_cpu_pct = %q, muốn 150.25", d, f[10])
		}
		if rss, err := strconv.Atoi(f[11]); err != nil || rss <= 0 {
			t.Errorf("mẫu %q: rss_kb = %q, muốn VmRSS của tiến trình test", d, f[11])
		}
		if ms, _ := strconv.ParseInt(f[0], 10, 64); ms >= bdMs && ms <= ktMs {
			trongKhoang++
		}
	}
	if trongKhoang < 2 {
		t.Errorf("chỉ %d mẫu trong khoảng lệnh chạy 2 s:\n%s", trongKhoang, tsv)
	}

	argv := strings.Split(strings.TrimSuffix(g.doc(t, "argv"), "\n"), "\n")
	var pools, pg, stats int
	for _, a := range argv {
		switch {
		case strings.Contains(a, g.mk) || strings.Contains(a, "mk%40gia") || strings.Contains(a, "PGPASSWORD="):
			t.Errorf("mật khẩu lọt vào dòng lệnh docker: %q", a)
		case a == "exec -e PGPASSWORD fake_pgbouncer psql -X -q -A -F | -P footer=off -h 127.0.0.1 -p 6432 "+
			"-U nguoi_gia -d pgbouncer -c SHOW POOLS -c SHOW STATS":
			pools++
		case a == "exec -i -e PGOPTIONS=-c default_transaction_read_only=on fake_postgres psql -X -q -At -F | "+
			"-v ON_ERROR_STOP=1 -U root -d flashsale":
			pg++
		case a == "stats --no-stream --format {{.CPUPerc}} fake_postgres":
			stats++
		default:
			t.Errorf("lời gọi docker lạ: %q", a)
		}
	}
	if pools != len(dong) || pg != len(dong) || stats != len(dong)-1 {
		t.Errorf("số lời gọi: SHOW POOLS %d, pg_stat_database %d, docker stats %d; muốn %d, %d (thêm lượt thử "+
			"trước khi chạy lệnh), %d", pools, pg, stats, len(dong), len(dong), len(dong)-1)
	}
	if n := strings.Count(g.doc(t, "pw"), "co\n"); n != len(argv) {
		t.Errorf("PGPASSWORD đúng (đã giải mã %%40) ở %d/%d lời gọi docker", n, len(argv))
	}
	sql := g.doc(t, "sql")
	for _, s := range []string{"BEGIN READ ONLY;\nSET LOCAL statement_timeout = '2s';\n" +
		"SELECT temp_bytes, temp_files FROM pg_stat_database WHERE datname = current_database();\nCOMMIT;\n"} {
		if strings.Count(sql, s) != len(dong) {
			t.Errorf("SQL gửi tới Postgres phải là %d lần khối chỉ đọc:\n%s\ncó:\n%s", len(dong), s, sql)
		}
	}

	tt, code := chayDoTai(t, dtEnv(), "tom-tat", g.out, "thu")
	for _, s := range []string{"trafficgen: 1 request, 0 lỗi transport; status không có",
		"  cl_waiting > 0 hoặc maxwait ≥ 1 s: CHẠM (cl_waiting đỉnh 2, maxwait đỉnh 1.250000 s)",
		"postgres: CPU đỉnh 1.50 core, TB 1.50 core; "} {
		if !strings.Contains(tt, s) {
			t.Errorf("tom-tat thiếu %q:\n%s", s, tt)
		}
	}
	if code != 3 {
		t.Errorf("tom-tat exit=%d, muốn 3:\n%s", code, tt)
	}
}

// Đồng hồ hệ thống lùi 3 giây giữa lúc lệnh chạy (máy CI bị chỉnh giờ): vòng lấy
// mẫu vẫn mỗi giây một mẫu, và mốc vẫn đo đúng thời gian lệnh chạy.
func TestDoTaiListing_Do_DongHoHeThongLui_VanDuMau(t *testing.T) {
	g := taoDtGia(t)
	that, err := exec.LookPath("date")
	if err != nil {
		t.Fatal(err)
	}
	dateGia := `#!/usr/bin/env bash
if [ "$*" = "+%s%3N" ] && [ -e "$FAKE_DIR/lui" ]; then
  echo $(($(` + that + ` +%s%3N) - 3000))
  exit
fi
exec ` + that + ` "$@"
`
	if err := os.WriteFile(filepath.Join(g.bin, "date"), []byte(dateGia), 0o755); err != nil {
		t.Fatal(err)
	}
	out, code := chayDoTai(t, g.env, "do", g.out, "lui", "-", "--", "bash", "-c",
		`sleep 1; touch "$FAKE_DIR/lui"; sleep 2`)
	if code != 0 {
		t.Fatalf("exit=%d, muốn 0; output:\n%s", code, out)
	}
	moc, err := os.ReadFile(filepath.Join(g.out, "lui.moc"))
	if err != nil {
		t.Fatal(err)
	}
	dongMoc := strings.Split(strings.TrimSuffix(string(moc), "\n"), "\n")
	bdMs, _ := strconv.ParseInt(strings.Split(dongMoc[0], "\t")[2], 10, 64)
	ktMs, _ := strconv.ParseInt(strings.Split(dongMoc[1], "\t")[2], 10, 64)
	// Bước 10 ms của đồng hồ đơn điệu: hiệu hai mốc hụt nhiều nhất 10 ms.
	if ktMs-bdMs < 2990 {
		t.Errorf("mốc cách nhau %d ms, muốn ≥ 2990 (lệnh chạy 3 s)", ktMs-bdMs)
	}
	tsv, err := os.ReadFile(filepath.Join(g.out, "lui.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	var truoc int64
	trongKhoang := 0
	for _, d := range strings.Split(strings.TrimSuffix(string(tsv), "\n"), "\n")[1:] {
		ms, _ := strconv.ParseInt(strings.Split(d, "\t")[0], 10, 64)
		if truoc != 0 && ms-truoc < 990 {
			t.Errorf("hai mẫu liền nhau cách %d ms, muốn ≥ 990", ms-truoc)
		}
		truoc = ms
		if ms >= bdMs && ms <= ktMs {
			trongKhoang++
		}
	}
	if trongKhoang < 2 {
		t.Errorf("chỉ %d mẫu trong khoảng lệnh chạy 3 s:\n%s", trongKhoang, tsv)
	}
}

// Một lần đọc nguồn số đo bị treo (docker exec chậm lúc tải đỉnh) không được
// làm treo vòng lấy mẫu: pools() và tam_bytes() có hạn 5 giây, quá hạn thì mẫu
// đó ra NA ở mọi cột của nguồn — tom-tat thấy mẫu NA thay vì một lỗ im lặng
// (và lỗ còn lại, nếu có, bị bắt bởi kiểm "thiếu mẫu"). docker giả treo 25
// giây ở lần đọc thứ hai của mỗi nguồn (lần đầu là lượt thử trước khi chạy
// lệnh), tức ở mẫu đầu tiên.
func TestDoTaiListing_Do_NguonTreo_RaNA(t *testing.T) {
	t.Parallel()
	g := taoDtGia(t, "FAKE_TREO_POOLS=2", "FAKE_TREO_PG=2")
	batDau := time.Now()
	out, code := chayDoTai(t, g.env, "do", g.out, "thu", "-", "--", "true")
	troi := time.Since(batDau)
	if code != 0 {
		t.Fatalf("exit=%d, muốn 0 (exit của lệnh); output:\n%s", code, out)
	}
	if troi >= 20*time.Second {
		t.Errorf("script chạy %v: vòng lấy mẫu chờ hết lần đọc treo 25 s thay vì cắt ở 5 s", troi)
	}
	tsv, err := os.ReadFile(filepath.Join(g.out, "thu.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	dong := strings.Split(strings.TrimSuffix(string(tsv), "\n"), "\n")
	if dong[0] != dtCot || len(dong) < 2 {
		t.Fatalf("thu.tsv phải có dòng cột và ≥ 1 mẫu:\n%s", tsv)
	}
	for i, d := range dong[1:] {
		f := strings.Split(d, "\t")
		if len(f) != 12 {
			t.Fatalf("mẫu %q: %d cột, muốn 12", d, len(f))
		}
		// Mẫu đầu: cả hai lần đọc treo ⇒ 7 cột SHOW POOLS/STATS và 2 cột
		// pg_stat_database đều NA. Mẫu sau (nếu có) đọc lại bình thường.
		muonNA := i == 0
		if got := strings.Join(f[1:10], " "); (got == "NA NA NA NA NA NA NA NA NA") != muonNA ||
			(!muonNA && strings.Contains(got, "NA")) {
			t.Errorf("mẫu %d: SHOW POOLS/STATS + temp_bytes = %q, muốn NA ở cả 9 cột: %v", i+1, got, muonNA)
		}
		// CPU chạy nền, không bị lần đọc treo cuốn theo.
		if f[10] != "150.25" {
			t.Errorf("mẫu %d: pg_cpu_pct = %q, muốn 150.25", i+1, f[10])
		}
	}
}

// Không đọc được SHOW POOLS (console admin từ chối, container không chạy…):
// exit 1 và KHÔNG chạy lệnh — không bắn request nào khi không đo được.
func TestDoTaiListing_Do_NguonHong_KhongChayLenh(t *testing.T) {
	g := taoDtGia(t, "FAKE_LOI_POOLS=1")
	dau := filepath.Join(t.TempDir(), "da-chay")
	out, code := chayDoTai(t, g.env, "do", g.out, "thu", "-", "--", "touch", dau)
	if code != 1 || !strings.Contains(out,
		"do-tai: không đọc được SHOW POOLS/SHOW STATS qua console admin fake_pgbouncer:6432") {
		t.Errorf("exit=%d (muốn 1); output:\n%s", code, out)
	}
	if _, err := os.Stat(dau); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("lệnh đã chạy dù không đọc được nguồn số đo")
	}
}

// Sai tham số hay cấu hình: exit 2, không gọi docker, không chạy lệnh.
func TestDoTaiListing_Do_TuChoiCauHinhSai(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  []string
		args []string
		loi  string
	}{
		{"thieu-gach-gach", nil, []string{"do", "ra", "b", "-", "touch"}, "cách dùng:"},
		{"thieu-lenh", nil, []string{"do", "ra", "b", "-", "--"}, "cách dùng:"},
		{"ten-buoc-la", nil, []string{"do", "ra", "b/c", "-", "--", "touch"}, "do-tai: tên bước 'b/c' chỉ được gồm"},
		{"pid-khong-ton-tai", nil, []string{"do", "ra", "b", "999999999", "--", "touch"},
			"do-tai: pid Go api '999999999' không tồn tại"},
		{"dem-khong-phai-so", []string{"DO_TAI_DEM=x"}, []string{"do", "ra", "b", "-", "--", "touch"},
			"do-tai: DO_TAI_DEM='x' phải là số giây nguyên"},
		{"thieu-database-url", []string{"DATABASE_URL="}, []string{"do", "ra", "b", "-", "--", "touch"},
			"do-tai: thiếu DATABASE_URL"},
		{"url-khong-user", []string{"DATABASE_URL=postgresql://127.0.0.1:6432/flashsale"},
			[]string{"do", "ra", "b", "-", "--", "touch"}, "do-tai: DATABASE_URL không có user"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := taoDtGia(t, tc.env...)
			dau := filepath.Join(t.TempDir(), "da-chay")
			args := slices.Clone(tc.args)
			args[1] = g.out
			if args[len(args)-1] == "touch" {
				args = append(args, dau)
			}
			out, code := chayDoTai(t, g.env, args...)
			if code != 2 || !strings.Contains(out, tc.loi) {
				t.Errorf("exit=%d (muốn 2), output thiếu %q:\n%s", code, tc.loi, out)
			}
			if a := g.doc(t, "argv"); a != "" {
				t.Errorf("đã gọi docker:\n%s", a)
			}
			if _, err := os.Stat(dau); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("lệnh đã chạy")
			}
		})
	}
}
