// cmd/api/golden_auth_song_test.go
//
// Golden sống của route auth (spec SP2 §10.2(a), §11.5 bảng "Golden sống"; hợp
// đồng 2a Task 10): id auth-refresh-*, auth-logout-*, auth-chung-*, chụp từ
// Nest :8100 bằng scripts/capture-golden.sh, chỉ ca không đổi trạng thái
// nghiệp vụ. Hai nơi replay trên router Go:
//   - ở đây, -short: golden KHÔNG có `auth` — không cần hạ tầng (refresh không
//     cookie hay cookie rác hỏng ở handler/DocRefresh trước mọi lệnh Redis;
//     logout không token hay Bearer rác bị Verifier từ chối trước Redis; lỗi
//     body-parser và 404 đứng trước mọi guard; Limiter với rdb nil cho qua);
//   - TestGoldenFixture_ReplayRouterThat (golden_fixture_test.go): MỌI golden
//     sống auth (golden.Request.ReplayOCmdAPI), trên Redis DB 15 — gồm golden
//     `auth: golden` (logout 403 CSRF: phiên tạm của taoPhienGolden).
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
// logout có ≥ 3 golden sống (Task 11 --kiem cần), golden có `auth` chỉ là
// `golden` (phiên thật lúc chụp), và ít nhất một golden được replay ở đây.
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
	for _, route := range []string{"POST /api/v1/auth/refresh", "POST /api/v1/auth/logout"} {
		if theoRoute[route] < 3 {
			t.Errorf("%s có %d golden sống, muốn ≥ 3 (spec SP2 §10.2(b): --kiem của app offline cần ≥ 3 mỗi route)", route, theoRoute[route])
		}
	}
	if daReplay == 0 {
		t.Fatal("không golden sống auth nào được replay — chụp bằng CHI_MUC=auth-refresh- NEST_UPSTREAM=http://localhost:8100 ./scripts/capture-golden.sh")
	}
}
