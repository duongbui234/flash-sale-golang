// cmd/api/golden_fixture_test.go
//
// Golden kèm fixture (spec SP1 §10.1): route đọc DB chỉ so được với golden
// NestJS khi Go đọc ĐÚNG dữ liệu lúc chụp. capture-golden.sh dump data các
// bảng trong `fixture` của mục requests.yaml CÙNG LƯỢT chụp, vào
// test/golden/fixtures/<id>.sql. Test ở đây dựng DB trắng từ db/schema.sql +
// fixture đó, dựng router THẬT (buildRouter) với pool và Redis thật, replay
// đúng request đã chụp qua một server thật (httptest.NewServer — net/http bỏ
// thân của HEAD như server thật), rồi so:
//   - status + body bằng CHÍNH proxy.JSONDiffer mà shadowproxy dùng (có cấu
//     trúc, lá tuyệt đối, số so theo literal) — "khớp" ở đây và "match" trong
//     phiên shadow là một định nghĩa;
//   - header hai chiều trừ volatile (soSanhHeaderGolden, router_test.go).
//
// test/contract bỏ qua các golden này TƯỜNG MINH (golden_replay_test.go):
// GO_UPSTREAM đang chạy đọc DB dev, không phải fixture.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/proxy"
	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

// lechCoChuY: golden kèm fixture mà Go CỐ Ý trả khác NestJS (sai khác đã đăng
// ký ở docs/intentional-diffs.md). Test không bỏ qua chúng: nó khoá (1) golden
// vẫn đúng status Nest đã ghi ở đây — Nest đổi hành vi thì đỏ để xem lại — và
// (2) Go trả ĐÚNG như golden `giong` (status, body, header).
var lechCoChuY = map[string]struct {
	ma         string // mã trong docs/intentional-diffs.md
	nestStatus int    // status golden NestJS phải có
	giong      string // golden mà response Go phải khớp
}{
	"categories-tree-if-none-match": {ma: "ID-001", nestStatus: http.StatusNotModified, giong: "categories-tree"},
}

// goldenCoFixture: id các golden có request.fixture, đã sắp xếp.
func goldenCoFixture(t *testing.T) []string {
	t.Helper()
	ids, err := golden.IDs()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, id := range ids {
		rec, err := golden.Load(id)
		if err != nil {
			t.Fatal(err)
		}
		if len(rec.Request.Fixture) > 0 {
			out = append(out, id)
		}
	}
	return out
}

// Chạy cả ở -short (chỉ đọc file): requests.yaml, golden và fixture phải khớp
// nhau theo cả hai chiều, và lechCoChuY không được mục. Nhờ vậy xoá một golden
// kèm fixture (hay quên chụp một mục mới) là đỏ, thay vì replay bên dưới lặng
// lẽ bớt đi một ca.
func TestGoldenFixture_KhopRequestsYAMLVaFile(t *testing.T) {
	reqs, err := golden.YeuCauChup()
	if err != nil {
		t.Fatal(err)
	}
	khai := map[string][]string{}
	for _, r := range reqs {
		if len(r.Fixture) > 0 {
			khai[r.ID] = r.Fixture
		}
	}
	coFixture := goldenCoFixture(t)

	for id, bang := range khai {
		rec, err := golden.Load(id)
		if err != nil {
			t.Errorf("requests.yaml khai %q kèm fixture %v nhưng chưa có golden (%v) — chạy scripts/capture-golden.sh", id, bang, err)
			continue
		}
		if !slices.Equal(rec.Request.Fixture, bang) {
			t.Errorf("golden %q ghi fixture %v, requests.yaml khai %v — chụp lại", id, rec.Request.Fixture, bang)
		}
	}
	for _, id := range coFixture {
		if _, co := khai[id]; !co {
			t.Errorf("golden %q kèm fixture nhưng requests.yaml không khai mục đó kèm fixture", id)
		}
		if _, err := golden.FixtureSQL(id); err != nil {
			t.Errorf("golden %q: %v", id, err)
		}
	}

	files, err := os.ReadDir(golden.FixturesDir())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	for _, f := range files {
		id := strings.TrimSuffix(f.Name(), ".sql")
		if !slices.Contains(coFixture, id) {
			t.Errorf("fixtures/%s không thuộc golden nào kèm fixture — xoá hoặc chụp lại", f.Name())
		}
	}

	for id, l := range lechCoChuY {
		for _, can := range []string{id, l.giong} {
			if !slices.Contains(coFixture, can) {
				t.Errorf("lechCoChuY[%q] (%s) trỏ tới golden %q không có (hoặc không kèm fixture)", id, l.ma, can)
			}
		}
	}
}

// replayQuaServer gửi đúng request đã chụp tới srv và trả response (thân đã đọc).
func replayQuaServer(t *testing.T, srv *httptest.Server, r golden.Request) (*http.Response, []byte) {
	t.Helper()
	var body io.Reader
	if r.Body != "" {
		body = strings.NewReader(r.Body)
	}
	req, err := http.NewRequest(r.Method, srv.URL+r.Path, body)
	if err != nil {
		t.Fatal(err)
	}
	if r.Body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range r.Headers {
		req.Header.Set(k, v)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("gọi router (%s %s): %v", r.Method, r.Path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, raw
}

func TestGoldenFixture_ReplayRouterThat(t *testing.T) {
	ids := goldenCoFixture(t)
	if len(ids) == 0 {
		t.Skip("chưa có golden nào kèm fixture — chụp theo bước \"Chụp golden thật\" của plan lát 1a (Task 17), cần NestJS ở :8100")
	}
	d, rdb := depsRedisThat(t)
	ctx := context.Background()

	for _, id := range ids {
		t.Run(id, func(t *testing.T) {
			rec, err := golden.Load(id)
			if err != nil {
				t.Fatal(err)
			}
			if rec.Request.Special != "" {
				t.Fatalf("golden %q là special %q — không replay được bằng một request", id, rec.Request.Special)
			}

			db := testdb.TaoDatabaseCoSchema(t)
			fixture, err := golden.FixtureSQL(id)
			if err != nil {
				t.Fatal(err)
			}
			if err := testdb.NapSchema(ctx, db.Conn, fixture); err != nil {
				t.Fatalf("nạp fixtures/%s.sql: %v", id, err)
			}
			pool, err := pg.New(ctx, &config.Config{DatabaseURL: db.URL})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(pool.Close)

			u, err := url.Parse(rec.Request.Path)
			if err != nil {
				t.Fatal(err)
			}
			// IP riêng cho subject rate limit: không đụng bucket của NestJS
			// thật hay test song song; key được xoá khi test xong.
			ip := ipRieng(t, rdb, u.EscapedPath())
			dd := d
			dd.Pool = pool
			h := buildRouter(dd)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				r.RemoteAddr = ip + ":40000"
				h.ServeHTTP(w, r)
			}))
			defer srv.Close()

			resp, goBody := replayQuaServer(t, srv, rec.Request)

			muon, muonID := rec, id
			if l, co := lechCoChuY[id]; co {
				if rec.Status != l.nestStatus {
					t.Fatalf("golden %q: NestJS trả %d, lechCoChuY (%s) ghi %d — Nest đổi hành vi? xem lại sai khác đã đăng ký",
						id, rec.Status, l.ma, l.nestStatus)
				}
				t.Logf("%s: NestJS %d; Go cố ý trả như golden %q", l.ma, rec.Status, l.giong)
				if muon, err = golden.Load(l.giong); err != nil {
					t.Fatal(err)
				}
				muonID = l.giong
			}
			nestBody, err := golden.BodyNest(muonID)
			if err != nil {
				t.Fatal(err)
			}

			var out bytes.Buffer
			req, _ := http.NewRequest(rec.Request.Method, rec.Request.Path, nil)
			proxy.NewDiffer(&out, nil).Compare("golden:"+id, req,
				&proxy.Captured{Status: muon.Status, Body: nestBody},
				&proxy.Captured{Status: resp.StatusCode, Header: resp.Header, Body: goBody})
			var kq proxy.Result
			if err := json.Unmarshal(out.Bytes(), &kq); err != nil {
				t.Fatalf("đọc kết quả differ %q: %v", out.String(), err)
			}
			if kq.Outcome != proxy.OutcomeMatch {
				t.Errorf("differ: outcome=%s diffs=%q\n  Go body = %s", kq.Outcome, kq.Diffs, goBody)
			}
			soSanhHeaderGolden(t, muon, resp.Header)
		})
	}
}
