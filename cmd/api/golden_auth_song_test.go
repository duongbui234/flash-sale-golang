// cmd/api/golden_auth_song_test.go
//
// Golden sống của route auth (spec SP2 §10.2(a), §11.5 bảng "Golden sống"; hợp
// đồng 2a Task 10): id auth-refresh-*, auth-logout-*, auth-chung-*, chụp từ
// Nest :8100 bằng scripts/capture-golden.sh, chỉ ca không đổi trạng thái
// nghiệp vụ. Lát 2b (spec SP2 §12.5.2; hợp đồng 2b §2 Task 9) thêm
// auth-login-*, auth-register-* và chụp lại validation-* của SP0 (golden sống
// auth theo luật path /api/v1/auth/*). Hai nơi replay trên router Go:
//   - ở đây, -short: golden KHÔNG cần hạ tầng (refresh không cookie hay cookie
//     rác hỏng ở handler/DocRefresh trước mọi lệnh Redis; logout không token
//     hay Bearer rác bị Verifier từ chối trước Redis; lỗi body-parser và 404
//     đứng trước mọi guard; Limiter với rdb nil cho qua; DTO register 400/500
//     trước mọi câu SQL). Bỏ qua: golden có `auth` (phiên tạm), golden có
//     header X-RateLimit-Limit (TokenBucket login cần Redis), auth-register-409
//     (database test có user_049900) và golden của lechCoChuY (Go cố ý khác,
//     so với golden `giong`);
//   - TestGoldenFixture_ReplayRouterThat (golden_fixture_test.go): MỌI golden
//     sống auth (golden.Request.ReplayOCmdAPI), trên Redis DB 15 và database
//     test nạp rbac.sql + auth-seed.sql — gồm golden `auth: golden` (logout 403
//     CSRF: phiên tạm của taoPhienGolden).
//
// Lát 2c (spec SP2 §13.4.2; hợp đồng 2c §2 Task 8): golden sống anonymize
// (auth-anonymize-*) — 401 không cần phiên; 403 CSRF và 403 Policies có `auth:
// golden` replay ở đây trên phiên GIẢ (depsLuatCSRF: redisPhienGia, token ký
// bằng secretLuatCSRF) với Checker là checkerGia của testDeps (USER thiếu
// user:anonymize); TestGoldenFixture_ReplayRouterThat replay lại cả bảy với
// rbac.Module thật.
package main

import (
	"bytes"
	"encoding/json"
	"maps"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/test/golden"
)

// tienToAnonGolden: tiền tố id golden sống của POST
// /api/v1/auth/:userId/anonymize (nhomGoldenSong của internal/iam/auth).
const tienToAnonGolden = "auth-anonymize-"

// laGoldenAnonSong: golden sống r thuộc route anonymize — theo tiền tố id
// (T8-m2 của review lát 2c): lớp 1 TestYeuCauGoldenSong_Anonymize khoá mục sống
// tới route anonymize (Express: không phân biệt hoa thường, nhận "/" cuối) ⇔ id
// auth-anonymize-*, nên tiền tố đếm đủ mọi dạng path.
func laGoldenAnonSong(r golden.Request) bool {
	return strings.HasPrefix(r.ID, tienToAnonGolden)
}

// routeAnonGolden: khoá đếm golden của route anonymize (path mang userId).
const routeAnonGolden = "POST /api/v1/auth/{userId}/anonymize"

// TestRouter_KhopGoldenAuthSong_KhongCanHaTang: cạnh
// TestRouter_KhopGoldenNestJS_KhongCanHaTang (router_test.go), cùng cách so —
// buildRouter(testDeps()) qua một server HTTP thật (Content-Length, gzip, thân
// 110 kB đi đúng như lúc chụp): status; thân so BYTE với envelope dựng lại theo
// thứ tự key của Nest (byteNestJS), trừ khi msg có ký tự mà ID-009 escape thì
// so có cấu trúc; header hai chiều trừ volatile. Chốt: mỗi route refresh,
// logout, login, register có ≥ 3 golden sống (--kiem của app offline cần: Task
// 11 lát 2a, Task 10 lát 2b), golden có `auth` chỉ là `golden` (phiên thật lúc
// chụp), và ít nhất một golden được replay ở đây. Lát 2c: route anonymize có ≥
// 3 golden sống (--kiem --route anonymize của Task 9), và golden `auth: golden`
// của nó replay trên srvAnon (phiên giả, checkerGia).
func TestRouter_KhopGoldenAuthSong_KhongCanHaTang(t *testing.T) {
	ids, err := golden.IDs()
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(buildRouter(testDeps()))
	defer srv.Close()
	srvAnon := httptest.NewServer(buildRouter(depsLuatCSRF(t)))
	defer srvAnon.Close()

	theoRoute := map[string]int{}
	daReplay, daReplayAnon := 0, 0
	for _, id := range ids {
		rec, err := golden.Load(id)
		if err != nil {
			t.Fatal(err)
		}
		r := rec.Request
		if !r.LaGoldenAuthSong() {
			continue
		}
		path := strings.SplitN(r.Path, "?", 2)[0]
		laAnon := laGoldenAnonSong(r)
		if laAnon {
			theoRoute[routeAnonGolden]++
		} else {
			theoRoute[r.Method+" "+path]++
		}
		dich := srv
		if r.Auth != "" {
			if r.Auth != golden.AuthGolden {
				t.Errorf("golden %q: auth %q — golden sống auth chỉ dùng %q (phiên login thật lúc chụp)", id, r.Auth, golden.AuthGolden)
			}
			if !laAnon {
				continue // cần Redis: TestGoldenFixture_ReplayRouterThat
			}
			// anonymize (lát 2c): 403 CSRF và 403 Policies dừng trước mọi lệnh Redis ngoài phiên và RateLimit —
			// phiên giả của depsLuatCSRF, token USER ký bằng secretLuatCSRF.
			r.Headers = maps.Clone(r.Headers)
			if r.Headers == nil {
				r.Headers = map[string]string{}
			}
			r.Headers["Authorization"] = "Bearer " + tokenLuatCSRF(t)
			dich = srvAnon
		}
		// Hợp đồng 2b §2 Task 9: TokenBucket login (X-RateLimit-*) cần Redis; 409
		// cần database test có user_049900; lechCoChuY so với golden khác.
		if _, coTB := rec.Headers["x-ratelimit-limit"]; coTB || id == "auth-register-409" {
			continue // cần hạ tầng: TestGoldenFixture_ReplayRouterThat
		}
		if _, lech := lechCoChuY[id]; lech {
			continue // Go cố ý khác Nest: TestGoldenFixture_ReplayRouterThat so với golden `giong`
		}
		daReplay++
		if laAnon {
			daReplayAnon++
		}
		t.Run(id, func(t *testing.T) {
			resp, body := replayQuaServer(t, dich, r)
			if resp.StatusCode != rec.Status {
				t.Errorf("status = %d, golden NestJS = %d; body Go: %s", resp.StatusCode, rec.Status, body)
			}
			muon := byteNestJS(t, rec)
			body = golden.ChuanHoaCorrelationID(muon, body)
			if bytes.ContainsAny(muon, "<>&\xe2\x80\xa8\xe2\x80\xa9") {
				// ID-009: json.Marshal của Go escape các ký tự này; chỉ so có cấu trúc.
				var got any
				if err := json.Unmarshal(body, &got); err != nil || !reflect.DeepEqual(got, rec.Body) {
					t.Errorf("body khác golden (so có cấu trúc, ID-009):\n  Go     = %s\n  golden = %#v", body, rec.Body)
				}
			} else if !bytes.Equal(body, muon) {
				t.Errorf("body khác byte NestJS:\n  Go     = %q\n  NestJS = %q", body, muon)
			}
			soSanhHeaderGolden(t, rec, resp.Header)
		})
	}
	for _, route := range []string{"POST /api/v1/auth/refresh", "POST /api/v1/auth/logout",
		"POST /api/v1/auth/login", "POST /api/v1/auth/register", routeAnonGolden} {
		if theoRoute[route] < 3 {
			t.Errorf("%s có %d golden sống, muốn ≥ 3 (spec SP2 §10.2(b), §12.5.2, §13.4.2: --kiem của app offline cần ≥ 3 mỗi route)", route, theoRoute[route])
		}
	}
	if daReplayAnon != theoRoute[routeAnonGolden] {
		t.Errorf("golden sống anonymize: replay %d/%d mục — mọi mục (401, 403 CSRF, 403 Policies) phải replay được "+
			"không hạ tầng (spec SP2 §13.4.2)", daReplayAnon, theoRoute[routeAnonGolden])
	}
	if daReplay == 0 {
		t.Fatal("không golden sống auth nào được replay — chụp bằng CHI_MUC=auth-refresh- NEST_UPSTREAM=http://localhost:8100 ./scripts/capture-golden.sh")
	}
}

// T8-m2 của review lát 2c: golden sống anonymize đếm theo tiền tố id
// auth-anonymize- (nhóm mà lớp 1 TestYeuCauGoldenSong_Anonymize khoá route ⇔
// tiền tố), không theo regex path phân biệt hoa thường, không "/" cuối — Express
// của Nest khớp cả path hoa và "/" cuối, nên mục như vậy vẫn là golden
// anonymize và phải được đếm, replay trên srvAnon.
func TestLaGoldenAnonSong_TheoTienToID(t *testing.T) {
	for _, c := range []struct {
		r    golden.Request
		muon bool
	}{
		{golden.Request{ID: "auth-anonymize-401", Method: "POST", Path: "/api/v1/auth/x/anonymize"}, true},
		{golden.Request{ID: "auth-anonymize-hoa", Method: "POST", Path: "/API/v1/auth/x/Anonymize"}, true},
		{golden.Request{ID: "auth-anonymize-cuoi", Method: "POST", Path: "/api/v1/auth/x/anonymize/"}, true},
		{golden.Request{ID: "auth-anonymize-query", Method: "POST", Path: "/api/v1/auth/x/anonymize/?a=1"}, true},
		{golden.Request{ID: "auth-refresh-a", Method: "POST", Path: "/api/v1/auth/refresh"}, false},
		{golden.Request{ID: "auth-chung-get-anon", Method: "GET", Path: "/api/v1/auth/x/anonymize"}, false},
	} {
		if got := laGoldenAnonSong(c.r); got != c.muon {
			t.Errorf("%s (%s %s): laGoldenAnonSong = %v, muốn %v", c.r.ID, c.r.Method, c.r.Path, got, c.muon)
		}
	}
}
