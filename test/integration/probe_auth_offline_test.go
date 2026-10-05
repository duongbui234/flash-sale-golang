package integration

// App Nest offline của golden offline auth (SP2 lát 2a Task 11, spec SP2
// §10.2(b)): scripts/probe/p-auth-offline.mjs trên dist THẬT của NestJS,
// database test do Go dựng (test/testdb + NapSeed rbac.sql, auth-seed.sql —
// PROBE_DATABASE_URL) và Redis DB 15 (test này giữ khoá file chung qua
// testredis.DB15; probe nhận PROBE_KHOA_DB15=da-giu). Máy không có repo NestJS
// đã build (CI) thì Skip báo to (canNestDistAuth). Khoá:
//   - --kiem xanh trên golden SỐNG auth-* của repo (độ trung thực);
//   - --chup TÁI TẠO mọi golden auth-off-* đã commit: status, header không
//     volatile, thân (và sha256 thân thô), Set-Cookie chuẩn hoá, vết lệnh Redis
//     sau ChuanVet, redisTruoc/redisSau (SoDump, TTL ±3 s), dbTruoc, audit,
//     token.sha256 — so có dung sai ở ttlMs và hậu tố Math.random của member
//     rate_limit (hai chỗ không lặp lại giữa hai lượt chụp); dist đổi hành vi
//     thì đỏ, nhắc chụp lại;
//   - --kiem bắt được golden sống bị sửa (không phải luôn xanh);
//   - --phuc-vu (Task 12, app của authdiff): cổng điều khiển đặt đồng hồ, hàng
//     đợi, xoá, trả vết; hàng đợi dùng thiếu hay thừa thì báo;
//   - --dua (Task 12) TÁI TẠO oracle race NB-031 đã commit
//     (internal/iam/auth/testdata/dua-nb031.jsonl): kết quả hai luồng, vết lệnh
//     Redis, audit, Verifier sau đua trùng; redisTruoc/redisSau SoDump ±3 s.

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/shadow/authdiff"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

const probeAuthOff = "scripts/probe/p-auth-offline.mjs" // chạy với cmd.Dir = gốc repo

// envProbeAuthOff: database test do Go dựng, secret CI, khoá DB 15 đã giữ.
func envProbeAuthOff(t *testing.T, nodeEnv string) []string {
	t.Helper()
	testredis.DB15(t)
	db := testdb.TaoDatabaseCoSchema(t)
	testdb.NapSeed(t, db, "rbac.sql")
	testdb.NapSeed(t, db, "auth-seed.sql")
	return []string{"PROBE_DATABASE_URL=" + db.URL, "JWT_SECRET=ci-secret", "JWT_REFRESH_SECRET=ci-refresh-secret",
		"NODE_ENV=" + nodeEnv, "PROBE_KHOA_DB15=da-giu"}
}

func TestProbeAuthOffline_KiemXanh(t *testing.T) {
	canNestDistAuth(t)
	out, loi, code := chayNode(t, envProbeAuthOff(t, "development"), probeAuthOff, "--kiem")
	if code != 0 || !strings.Contains(out, "KHỚP: app offline cho đúng response của mọi golden sống auth") {
		t.Fatalf("--kiem exit %d:\n%s\n%s", code, out, loi)
	}
}

// kqChupAuthOff: dòng JSON cuối của --chup.
type kqChupAuthOff struct {
	Status        int                    `json:"status"`
	Headers       [][2]string            `json:"headers"`
	Body          string                 `json:"body"`
	ThanSha256    string                 `json:"thanSha256"`
	SetCookie     []authdiff.CookieChuan `json:"setCookie"`
	VetRedis      [][]string             `json:"vetRedis"`
	RedisTruoc    []authdiff.KhoaRedis   `json:"redisTruoc"`
	DbTruoc       []string               `json:"dbTruoc"`
	RedisSau      []authdiff.KhoaRedis   `json:"redisSau"`
	Audit         []authdiff.DongAudit   `json:"audit"`
	TokenSha256   *string                `json:"tokenSha256"`
	TokenKhopBuoc *int                   `json:"tokenKhopBuoc"`
	BuocTruoc     []string               `json:"buocTruoc"`
}

func TestProbeAuthOffline_ChupTaiTaoGolden(t *testing.T) {
	canNestDistAuth(t)
	ids, err := golden.IDs()
	if err != nil {
		t.Fatal(err)
	}
	var off []string
	for _, id := range ids {
		if strings.HasPrefix(id, golden.TienToAuthOffline) {
			off = append(off, id)
		}
	}
	if len(off) == 0 {
		t.Fatal("không có golden auth-off-* nào")
	}
	for _, nodeEnv := range []string{"development", "production"} {
		t.Run(nodeEnv, func(t *testing.T) {
			env := envProbeAuthOff(t, nodeEnv)
			for _, id := range off {
				rec, err := golden.LoadAuthOffline(id)
				if err != nil {
					t.Fatal(err)
				}
				if rec.Request.MoiTruongProduction() != (nodeEnv == "production") {
					continue
				}
				t.Run(id, func(t *testing.T) { chupLaiAuthOff(t, env, rec) })
			}
		})
	}
}

func chupLaiAuthOff(t *testing.T, env []string, rec golden.Record) {
	f := filepath.Join(t.TempDir(), "chup.json")
	raw, _ := json.Marshal(map[string]any{"muc": rec.Request})
	if err := os.WriteFile(f, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	out, loi, code := chayNode(t, env, probeAuthOff, "--chup", f)
	if code != 0 {
		t.Fatalf("--chup exit %d: %s", code, loi)
	}
	var kq kqChupAuthOff
	dong := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if err := json.Unmarshal([]byte(dong[len(dong)-1]), &kq); err != nil {
		t.Fatalf("dòng JSON cuối hỏng: %v", err)
	}
	vol := rec.VolatileSet()
	h := map[string]string{}
	for _, kv := range kq.Headers {
		if k := strings.ToLower(kv[0]); !vol[k] {
			h[k] = kv[1]
		}
	}
	var than any
	_ = json.Unmarshal([]byte(kq.Body), &than)
	var lech []string
	if kq.Status != rec.Status || kq.ThanSha256 != rec.ThanSha256 || !reflect.DeepEqual(than, rec.Body) {
		lech = append(lech, "status/thân khác golden")
	}
	if !reflect.DeepEqual(h, rec.Headers) {
		lech = append(lech, "header khác golden")
	}
	lech = append(lech, authdiff.SoSetCookie(rec.SetCookie, kq.SetCookie, false, time.Time{})...)
	if !reflect.DeepEqual(authdiff.ChuanVet(rec.VetRedis), authdiff.ChuanVet(kq.VetRedis)) {
		lech = append(lech, "vết lệnh Redis khác golden")
	}
	for _, l := range authdiff.SoDump(rec.RedisTruoc, kq.RedisTruoc, 3*time.Second) {
		lech = append(lech, "redisTruoc: "+l)
	}
	for _, l := range authdiff.SoDump(rec.RedisSau, kq.RedisSau, 3*time.Second) {
		lech = append(lech, "redisSau: "+l)
	}
	lech = append(lech, authdiff.SoAudit(rec.Audit, kq.Audit)...)
	if !slices.Equal(rec.DbTruoc, kq.DbTruoc) {
		lech = append(lech, "dbTruoc khác golden")
	}
	if tk := rec.Request.Token; tk != nil && (kq.TokenSha256 == nil || *kq.TokenSha256 != tk.Sha256) {
		lech = append(lech, "tokenSha256 khác token.sha256 của golden")
	}
	if len(lech) > 0 {
		t.Errorf("probe không tái tạo golden %s (dist đổi? chụp lại bằng CHI_MUC=auth-off- ./scripts/capture-golden.sh):\n  %s",
			rec.Request.ID, strings.Join(lech, "\n  "))
	}
}

// --kiem phải đỏ khi một golden sống bị sửa: chép thư mục golden sang chỗ tạm,
// đổi msg của một golden refresh, chạy --kiem với GOLDEN_DIR đó.
func TestProbeAuthOffline_KiemBatDuocGoldenSai(t *testing.T) {
	canNestDistAuth(t)
	tam := t.TempDir()
	if err := os.MkdirAll(filepath.Join(tam, "responses"), 0o755); err != nil {
		t.Fatal(err)
	}
	goc, err := filepath.Glob(filepath.Join(golden.ResponsesDir(), "auth-*.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range goc {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if filepath.Base(p) == "auth-refresh-khong-cookie.json" {
			raw = []byte(strings.Replace(string(raw), "Không có refresh token", "Không có refresh token (sửa)", 1))
		}
		if err := os.WriteFile(filepath.Join(tam, "responses", filepath.Base(p)), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	out, _, code := chayNode(t, append(envProbeAuthOff(t, "development"), "GOLDEN_DIR="+tam), probeAuthOff, "--kiem", "--route", "refresh")
	if code == 0 || !strings.Contains(out, "LỆCH  refresh  auth-refresh-khong-cookie") {
		t.Fatalf("--kiem exit %d với golden bị sửa, muốn đỏ ở auth-refresh-khong-cookie:\n%s", code, out)
	}
}

// fileOracleDua: oracle race NB-031 của internal/iam/auth (chạy với cmd.Dir =
// gốc repo thì đường dẫn tính từ gốc; test này chạy ở test/integration).
const fileOracleDua = "../../internal/iam/auth/testdata/dua-nb031.jsonl"

// TestProbeAuthOffline_DuaTaiTaoOracle: chạy lại --dua cho từng ca của oracle
// (ten, nhanh, xenKe) trên database test do Go dựng; mọi trường tất định phải
// trùng dòng đã commit, dump Redis so bằng SoDump (TTL đếm theo đồng hồ thật).
// Lệch ⇒ dist Nest đổi hành vi hay probe đổi: sinh lại oracle (lệnh ở plan 2a
// Task 12) rồi chạy internal/iam/auth TestDua_NB031_KhopOracle.
func TestProbeAuthOffline_DuaTaiTaoOracle(t *testing.T) {
	canNestDistAuth(t)
	f, err := os.Open(fileOracleDua)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 1<<24)
	var dong []string
	for sc.Scan() {
		dong = append(dong, sc.Text())
	}
	if err := sc.Err(); err != nil || len(dong) < 2 {
		t.Fatalf("đọc oracle: %v (%d dòng)", err, len(dong))
	}
	env := envProbeAuthOff(t, "development")
	for _, d := range dong[1:] {
		var ca map[string]any
		if err := json.Unmarshal([]byte(d), &ca); err != nil {
			t.Fatal(err)
		}
		ten, _ := ca["ten"].(string)
		t.Run(ten, func(t *testing.T) { duaLai(t, env, ca) })
	}
}

func duaLai(t *testing.T, env []string, ca map[string]any) {
	file := filepath.Join(t.TempDir(), "ca.json")
	raw, _ := json.Marshal(map[string]any{"ten": ca["ten"], "nhanh": ca["nhanh"], "xenKe": ca["xenKe"]})
	if err := os.WriteFile(file, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	out, loi, code := chayNode(t, env, probeAuthOff, "--dua", file)
	if code != 0 {
		t.Fatalf("--dua exit %d: %s", code, loi)
	}
	dong := strings.Split(strings.TrimRight(out, "\n"), "\n")
	var moi map[string]any
	if err := json.Unmarshal([]byte(dong[len(dong)-1]), &moi); err != nil {
		t.Fatalf("dòng JSON cuối hỏng: %v", err)
	}
	var lech []string
	for _, k := range []string{"ten", "nhanh", "xenKe", "dongHoLogin", "dongHo", "cookie", "nguon", "ketQua", "vet", "audit", "sau"} {
		if !reflect.DeepEqual(moi[k], ca[k]) {
			a, _ := json.Marshal(moi[k])
			b, _ := json.Marshal(ca[k])
			lech = append(lech, fmt.Sprintf("%s:\n    chạy lại: %.400s\n    oracle:   %.400s", k, a, b))
		}
	}
	for _, k := range []string{"redisTruoc", "redisSau"} {
		var a, b []authdiff.KhoaRedis
		ra, _ := json.Marshal(moi[k])
		rb, _ := json.Marshal(ca[k])
		if json.Unmarshal(ra, &a) != nil || json.Unmarshal(rb, &b) != nil {
			lech = append(lech, k+": không đọc được")
			continue
		}
		for _, l := range authdiff.SoDump(b, a, 3*time.Second) {
			lech = append(lech, k+": "+l)
		}
	}
	if len(lech) > 0 {
		t.Errorf("--dua không tái tạo oracle %v:\n  %s", ca["ten"], strings.Join(lech, "\n  "))
	}
}

// --dua hỏng to khi xenKe hết mà còn luồng chưa xong (lệnh còn bị giữ): exit
// khác 0, không in dòng kết quả.
func TestProbeAuthOffline_DuaXenKeThieu(t *testing.T) {
	canNestDistAuth(t)
	file := filepath.Join(t.TempDir(), "ca.json")
	if err := os.WriteFile(file, []byte(`{"ten":"thieu","nhanh":"a","xenKe":["A:2"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out, loi, code := chayNode(t, envProbeAuthOff(t, "development"), probeAuthOff, "--dua", file)
	if code == 0 || out != "" || !strings.Contains(loi, `xenKe ["A:2"] hết mà luồng A, B chưa xong`) {
		t.Fatalf("--dua xenKe thiếu: exit %d, stdout %q, stderr:\n%s", code, out, loi)
	}
}

// --phuc-vu (app của authdiff): Xoa dọn Redis DB 15 và nạp lại seed (user bị
// xoá quay lại); login qua BenNest — mật khẩu của lượt thay vào thân — phát
// phiên đúng sid và XSRF của hàng đợi, vết có SET session, audit created_at
// theo đồng hồ ảo; request cần hex32 khi hàng rỗng ⇒ lỗi hàng đợi (không lặng
// lẽ sinh ngẫu nhiên); hàng thừa ⇒ "thừa"; điều khiển sai ⇒ 400.
func TestProbeAuthOffline_PhucVu(t *testing.T) {
	canNestDistAuth(t)
	ctx := context.Background()
	rdb := testredis.DB15(t)
	db := testdb.TaoDatabaseCoSchema(t)
	testdb.NapSeed(t, db, "rbac.sql")
	testdb.NapSeed(t, db, "auth-seed.sql")
	pool, err := pg.New(ctx, &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	matKhau, err := authdiff.MatKhauNgauNhien()
	if err != nil {
		t.Fatal(err)
	}
	url, dk := authdiff.MoAppNest(t, "phuc-vu", "../..", db.URL, matKhau)
	b := &authdiff.BenNest{URL: url, URLDieuKhien: dk, Redis: rdb, Pool: pool, MatKhau: matKhau}

	if err := rdb.Set(ctx, "rac", "1", 0).Err(); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "DELETE FROM iam.users WHERE email = 'user_049941@flashsale.com'"); err != nil {
		t.Fatal(err)
	}
	if err := b.Xoa(ctx); err != nil {
		t.Fatal(err)
	}
	if n := rdb.DBSize(ctx).Val(); n != 0 {
		t.Fatalf("sau Xoa DB 15 còn %d key", n)
	}

	const ms = int64(1791180000250)
	sid, xsrf := "ad1f00fa-0000-4000-8000-000000000001", strings.Repeat("ab", 32)
	hdr := func(corr string) map[string][]string {
		return map[string][]string{"Content-Type": {"application/json"}, "X-Correlation-ID": {corr}, "X-Forwarded-For": {"10.121.250.1"}}
	}
	b.DatDongHo(ms)
	b.DatHangDoi([]string{sid}, []string{xsrf})
	ph, err := b.Gui(ctx, authdiff.YeuCau{Method: http.MethodPost, Path: "/api/v1/auth/login", Header: hdr("phuc-vu-login"),
		Than: []byte(`{"email":"user_049941@flashsale.com","password":"` + authdiff.DauMatKhau + `"}`)})
	if err != nil || ph.Status != http.StatusCreated {
		t.Fatalf("login = %d %s, %v", ph.Status, ph.Than, err)
	}
	var refresh string
	for _, d := range ph.Header.Values("Set-Cookie") {
		if v, ok := strings.CutPrefix(strings.SplitN(d, ";", 2)[0], "refreshToken="); ok {
			refresh = v
		}
	}
	if sc := ph.Header.Values("Set-Cookie"); len(sc) != 2 || !strings.HasPrefix(sc[1], "XSRF-TOKEN="+xsrf+";") || refresh == "" {
		t.Errorf("Set-Cookie của login = %d dòng, XSRF phải lấy từ hàng đợi", len(sc))
	}
	tt, err := b.TrangThai(ctx, "phuc-vu-login")
	if err != nil {
		t.Fatal(err)
	}
	coPhien := slices.ContainsFunc(tt.Redis, func(k authdiff.KhoaRedis) bool { return k.Key == "session:"+sid })
	if len(tt.LoiHang) != 0 || !coPhien || len(tt.Audit) != 1 || tt.Audit[0].Action != "user.login.success" ||
		!tt.Audit[0].CreatedAt.Equal(time.UnixMilli(ms)) {
		t.Errorf("sau login: lỗi hàng đợi %q, có session:%s %v, audit %+v", tt.LoiHang, sid, coPhien, tt.Audit)
	}
	if v := b.Vet(); !slices.ContainsFunc(v, func(l []string) bool { return len(l) > 1 && l[0] == "SET" && l[1] == "session:"+sid }) {
		t.Errorf("vết của login không có SET session:%s (%d lệnh)", sid, len(v))
	}

	b.DatDongHo(ms + 1000)
	b.DatHangDoi(nil, nil)
	h := hdr("phuc-vu-refresh")
	h["Cookie"] = []string{"refreshToken=" + refresh}
	if ph, err = b.Gui(ctx, authdiff.YeuCau{Method: http.MethodPost, Path: "/api/v1/auth/refresh", Header: h}); err != nil ||
		ph.Status != http.StatusCreated {
		t.Fatalf("refresh = %d, %v", ph.Status, err)
	}
	if tt, err = b.TrangThai(ctx, "phuc-vu-refresh"); err != nil ||
		!slices.Equal(tt.LoiHang, []string{"randomBytes(32) gọi khi hàng đợi hex32 đã hết"}) {
		t.Errorf("refresh khi hàng hex32 rỗng: lỗi hàng đợi %q, %v", tt.LoiHang, err)
	}

	b.DatHangDoi([]string{"thua"}, nil)
	if ph, err = b.Gui(ctx, authdiff.YeuCau{Method: http.MethodPost, Path: "/api/v1/auth/refresh", Header: hdr("phuc-vu-thua")}); err != nil ||
		ph.Status != http.StatusUnauthorized {
		t.Fatalf("refresh không cookie = %d, %v", ph.Status, err)
	}
	if tt, err = b.TrangThai(ctx, "phuc-vu-thua"); err != nil || !slices.Equal(tt.LoiHang, []string{"thừa 1 uuid"}) {
		t.Errorf("hàng thừa: lỗi hàng đợi %q, %v", tt.LoiHang, err)
	}

	resp, err := http.Post(dk+"/__dieu-khien/dong-ho", "application/json", strings.NewReader(`{"ms":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("dong-ho với ms không phải số = %d, muốn 400", resp.StatusCode)
	}
}
