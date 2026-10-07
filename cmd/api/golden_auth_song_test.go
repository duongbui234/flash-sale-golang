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
package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/test/golden"
)

// TestRouter_KhopGoldenAuthSong_KhongCanHaTang: cạnh
// TestRouter_KhopGoldenNestJS_KhongCanHaTang (router_test.go), cùng cách so —
// buildRouter(testDeps()) qua một server HTTP thật (Content-Length, gzip, thân
// 110 kB đi đúng như lúc chụp): status; thân so BYTE với envelope dựng lại theo
// thứ tự key của Nest (byteNestJS), trừ khi msg có ký tự mà ID-009 escape thì
// so có cấu trúc; header hai chiều trừ volatile. Chốt: mỗi route refresh,
// logout, login, register có ≥ 3 golden sống (--kiem của app offline cần: Task
// 11 lát 2a, Task 10 lát 2b), golden có `auth` chỉ là `golden` (phiên thật lúc
// chụp), và ít nhất một golden được replay ở đây.
func TestRouter_KhopGoldenAuthSong_KhongCanHaTang(t *testing.T) {
	ids, err := golden.IDs()
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(buildRouter(testDeps()))
	defer srv.Close()

	theoRoute := map[string]int{}
	daReplay := 0
	for _, id := range ids {
		rec, err := golden.Load(id)
		if err != nil {
			t.Fatal(err)
		}
		r := rec.Request
		if !r.LaGoldenAuthSong() {
			continue
		}
		theoRoute[r.Method+" "+strings.SplitN(r.Path, "?", 2)[0]]++
		if r.Auth != "" {
			if r.Auth != golden.AuthGolden {
				t.Errorf("golden %q: auth %q — golden sống auth chỉ dùng %q (phiên login thật lúc chụp)", id, r.Auth, golden.AuthGolden)
			}
			continue // cần Redis: TestGoldenFixture_ReplayRouterThat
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
		t.Run(id, func(t *testing.T) {
			resp, body := replayQuaServer(t, srv, r)
			if resp.StatusCode != rec.Status {
				t.Errorf("status = %d, golden NestJS = %d; body Go: %s", resp.StatusCode, rec.Status, body)
			}
			muon := byteNestJS(t, rec)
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
		"POST /api/v1/auth/login", "POST /api/v1/auth/register"} {
		if theoRoute[route] < 3 {
			t.Errorf("%s có %d golden sống, muốn ≥ 3 (spec SP2 §10.2(b), §12.5.2: --kiem của app offline cần ≥ 3 mỗi route)", route, theoRoute[route])
		}
	}
	if daReplay == 0 {
		t.Fatal("không golden sống auth nào được replay — chụp bằng CHI_MUC=auth-refresh- NEST_UPSTREAM=http://localhost:8100 ./scripts/capture-golden.sh")
	}
}
