package auth

// Race NB-035 — logout chạy song song refresh trên cùng phiên (spec SP2 §9.1
// NB-035; KS2 Mảng 2 §5.2 "Logout cùng lúc với refresh", PROBE E trên Nest
// sống; hợp đồng 2a Task 13). --dua của app Nest offline (Task 12) chỉ đua
// hai refresh, nên ca này không có oracle Node: kỳ vọng dựng từ hai trình tự
// lệnh của spec §4.3 ("REFRESH (thành công)", "LOGOUT (thành công)") — đúng
// hai trình tự mà TestDua_NB031_KhopOracle, golden auth-off-refresh-ok,
// auth-off-logout-ok và authdiff đã so với Nest — xen nhau ở hai điểm KS2 nêu:
//   - "mo-coi" (A:5, B:*, A:*): DEL của logout rơi giữa ZADD và SET
//     refresh_token của refresh. Cả hai thành công; phiên mất, zset rỗng,
//     blocklist còn, refresh_token:<sid> MỒ CÔI 7 ngày — đúng trạng thái
//     PROBE E đo trên Nest sống. Refresh tiếp bằng token mới ⇒ 401 Phiên… và
//     thu hồi dọn key mồ côi (KS2 don-E.out).
//   - "hoan-tac" (A:2, B:*, A:*): DEL rơi sau GETDEL, trước GET session của
//     generateTokens. Refresh ghi lại phiên (createdAt mới): logout bị hoàn
//     tác, chỉ còn blocklist chặn tới khi hết hạn — access mới nhận 401
//     Token / Phiên… (phiên ma) [KS2 CODE].
// Luồng A = service.LamMoi (refresh), B = service.DangXuat (logout, sau guard)
// trên Redis giả có lập lịch của dua_test.go. Go "sửa" race (Lua, MULTI, đổi
// thứ tự) thì test này đỏ.

import (
	"context"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/iam/rbac"
	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/test/shadow/authdiff"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
)

func TestDua_NB035_LogoutXenRefresh(t *testing.T) {
	const (
		uid           = "5b2c0000-0000-7000-8000-000000049969"
		sid           = "5b2c51d0-0000-4000-8000-0000000d0350"
		msLogin int64 = 1791170430250
		msDua   int64 = 1791170431750
	)
	login, moc := time.UnixMilli(msLogin).UTC(), time.UnixMilli(msDua).UTC()
	r0, err := testauth.MintRefresh(secretRefreshThu, uid, sid, login, 7*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	// Token bên refresh phát, ký bằng oracle độc lập (A33): cùng sid, iat của moc.
	r1, err := testauth.MintRefresh(secretRefreshThu, uid, sid, moc, 7*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	a1, err := testauth.MintAccess(secretAccessThu, uid, "USER", sid, moc, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	expA0 := float64(login.Unix() + 900) // exp của access mà logout dùng
	ttlLogout := strconv.FormatInt(int64(expA0)-moc.Unix(), 10)
	phien := func(tao, xacThuc, thay int64) string {
		return fmt.Sprintf(`{"userId":%q,"role":"USER","createdAt":%d,"lastAuthAt":%d,"lastSeenAt":%d}`, uid, tao, xacThuc, thay)
	}
	quyen := []string{"product:read", "cart:read", "order:create"}
	kPhien, kRefresh, kZset, kBlock := "session:"+sid, "refresh_token:"+sid, "user_sessions:"+uid, "blocklist:sid:"+sid
	truoc := []authdiff.KhoaRedis{
		{Key: "perms:USER", Kieu: "set", GiaTri: quyen, TTLMs: 3600000},
		{Key: kRefresh, Kieu: "string", GiaTri: bamHexDua(r0), TTLMs: 604800000},
		{Key: kPhien, Kieu: "string", GiaTri: phien(msLogin, msLogin, msLogin), TTLMs: 604800000},
		{Key: kZset, Kieu: "zset", GiaTri: [][]any{{sid, float64(msLogin)}}, TTLMs: -1},
	}
	// lenhA: REFRESH thành công (§4.3) sau pipeline RateLimit; phienGhi là JSON
	// generateTokens ghi (tuỳ GET session thứ hai thấy phiên cũ hay nil).
	lenhA := func(phienGhi string) [][]string {
		return [][]string{{"GET", kPhien}, {"GETDEL", kRefresh}, {"GET", kPhien},
			{"SET", kPhien, phienGhi, "EX", "604800"}, {"ZADD", kZset, strconv.FormatInt(msDua, 10), sid},
			{"SET", kRefresh, bamHexDua(r1), "EX", "604800"}, {"ZCARD", kZset}, {"SMEMBERS", "perms:USER"}}
	}
	// lenhB: LOGOUT thành công (§4.3) sau hai lượt Verifier và RateLimit.
	lenhB := [][]string{{"DEL", kPhien, kRefresh}, {"ZREM", kZset, sid}, {"SET", kBlock, "1", "EX", ttlLogout}}

	for _, ca := range []struct {
		ten      string
		xenKe    []string
		vet      func(a, b [][]string) [][]string // thứ tự lệnh của hai luồng
		phienGhi string
		sau      []authdiff.KhoaRedis
		verifier string // Verifier THẬT trên access mới của refresh
	}{
		{
			ten: "mo-coi", xenKe: []string{"A:5", "B:*", "A:*"},
			vet:      func(a, b [][]string) [][]string { return slices.Concat(a[:5], b, a[5:]) },
			phienGhi: phien(msLogin, msLogin, msDua),
			sau: []authdiff.KhoaRedis{
				{Key: kBlock, Kieu: "string", GiaTri: "1", TTLMs: 899000},
				{Key: "perms:USER", Kieu: "set", GiaTri: quyen, TTLMs: 3600000},
				{Key: kRefresh, Kieu: "string", GiaTri: bamHexDua(r1), TTLMs: 604800000},
			},
			verifier: "401 " + msgPhienThuHoi,
		},
		{
			ten: "hoan-tac", xenKe: []string{"A:2", "B:*", "A:*"},
			vet:      func(a, b [][]string) [][]string { return slices.Concat(a[:2], b, a[2:]) },
			phienGhi: phien(msDua, msDua, msDua),
			sau: []authdiff.KhoaRedis{
				{Key: kBlock, Kieu: "string", GiaTri: "1", TTLMs: 899000},
				{Key: "perms:USER", Kieu: "set", GiaTri: quyen, TTLMs: 3600000},
				{Key: kRefresh, Kieu: "string", GiaTri: bamHexDua(r1), TTLMs: 604800000},
				{Key: kPhien, Kieu: "string", GiaTri: phien(msDua, msDua, msDua), TTLMs: 604800000},
				{Key: kZset, Kieu: "zset", GiaTri: [][]any{{sid, float64(msDua)}}, TTLMs: -1},
			},
			verifier: "401 Token / Phiên đăng nhập đã bị thu hồi",
		},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			r, rdb := moiRedisDua(t, truoc)
			now := func() time.Time { return moc }
			cfg := &config.Config{Env: "test", JWTSecret: secretAccessThu, JWTRefreshSecret: secretRefreshThu}
			lg := slog.New(slog.DiscardHandler)
			ad := &auditDua{}
			svc := &service{phien: authn.NewBoPhien(rdb, cfg, now, nil),
				kho: &khoGia{u: authn.NguoiDung{ID: uid, Role: "USER"}, co: true}, audit: ad,
				quyen: rbac.New(rbac.Deps{Redis: rdb, Logger: lg}), secretRefresh: secretRefreshThu, now: now, log: lg}

			ketThuc := make(chan string, 2)
			var mu sync.Mutex
			var kqA ketQuaPhat
			var errA, errB error
			go func() {
				ctx := context.WithValue(context.Background(), khoaLuong{}, "A")
				kq, err := svc.LamMoi(ctx, r0, audit.Nguon{IP: "10.121.200.1", UserAgent: "ua-A", CorrelationID: "dua-nb035-A"})
				mu.Lock()
				kqA, errA = kq, err
				mu.Unlock()
				ketThuc <- "A"
			}()
			go func() {
				ctx := context.WithValue(context.Background(), khoaLuong{}, "B")
				u := &authn.User{ID: uid, Role: "USER", SID: sid, Exp: &expA0}
				err := svc.DangXuat(ctx, u, audit.Nguon{IP: "10.121.200.1", UserAgent: "ua-B", CorrelationID: "dua-nb035-B"})
				mu.Lock()
				errB = err
				mu.Unlock()
				ketThuc <- "B"
			}()
			vet := r.lapLich(t, ca.xenKe, ketThuc)

			mu.Lock()
			defer mu.Unlock()
			if errA != nil || errB != nil {
				t.Fatalf("refresh %v, logout %v: muốn cả hai thành công (201) như PROBE E", errA, errB)
			}
			if kqA.Access != a1 || kqA.Refresh != r1 || !slices.Equal(kqA.Permissions, quyen) {
				t.Errorf("refresh phát access %s, refresh %s, quyền %q; muốn trùng byte oracle testauth (%s, %s) và %q",
					bamHexDua(kqA.Access)[:12], bamHexDua(kqA.Refresh)[:12], kqA.Permissions,
					bamHexDua(a1)[:12], bamHexDua(r1)[:12], quyen)
			}
			var luongVet, lenhVet [][]string
			for _, l := range vet {
				luongVet = append(luongVet, []string{l.Luong})
				lenhVet = append(lenhVet, l.Lenh)
			}
			a, b := lenhA(ca.phienGhi), lenhB
			muonLuong := ca.vet(slices.Repeat([][]string{{"A"}}, len(a)), slices.Repeat([][]string{{"B"}}, len(b)))
			if got, muon := authdiff.ChuanVet(lenhVet), ca.vet(a, b); !slices.EqualFunc(got, muon, slices.Equal[[]string]) ||
				!slices.EqualFunc(luongVet, muonLuong, slices.Equal[[]string]) {
				t.Errorf("vết hai luồng:\n  Go:   %q\n  luồng %q\n  muốn: %q\n  luồng %q", got, luongVet, muon, muonLuong)
			}
			hanh := [][2]any{}
			for _, d := range ad.dong {
				hanh = append(hanh, [2]any{d["luong"], d["action"]})
			}
			if muon := [][2]any{{"A", "user.token.refreshed"}, {"B", "user.logout"}}; !reflect.DeepEqual(hanh, muon) {
				t.Errorf("audit theo thứ tự gọi %v, muốn %v", hanh, muon)
			}
			for _, l := range authdiff.SoDump(ca.sau, r.dump(), 3*time.Second) {
				t.Errorf("Redis sau đua: %s", l)
			}
			if g := verifierSau(cfg, rdb, now, a1); g != ca.verifier {
				t.Errorf("Verifier trên access mới: %q, muốn %q", g, ca.verifier)
			}
			if ca.ten != "mo-coi" {
				return
			}
			// KS2 don-E: refresh bằng token mồ côi ⇒ phiên mất ⇒ thu hồi
			// (missing_session) dọn refresh_token, blocklist về 900.
			if _, err := svc.LamMoi(context.Background(), r1, audit.Nguon{}); err == nil || err.Error() != msgPhienThuHoi {
				t.Errorf("refresh bằng token mồ côi: %v, muốn 401 %s", err, msgPhienThuHoi)
			}
			muon := []authdiff.KhoaRedis{
				{Key: kBlock, Kieu: "string", GiaTri: "1", TTLMs: 900000},
				{Key: "perms:USER", Kieu: "set", GiaTri: quyen, TTLMs: 3600000},
			}
			for _, l := range authdiff.SoDump(muon, r.dump(), 0) {
				t.Errorf("Redis sau khi dọn token mồ côi: %s", l)
			}
		})
	}
}
