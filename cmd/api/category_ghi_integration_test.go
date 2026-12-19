// cmd/api/category_ghi_integration_test.go
//
// Bốn route ghi category qua router THẬT (buildRouter, rbac thật, Redis DB 15,
// database thử có id tất định + seed KS3), so với hành vi Nest đã đo:
// internal/catalog/category/testdata/ks3-hop-dong.jsonl (plan sp3a Task 7).
// So status, msg, thứ tự key của data và mọi giá trị không đổi theo lượt chạy
// (id mới và thời gian khác seed bỏ qua: chúng đổi giữa hai lượt chụp). Dump
// DB đã so ở internal/catalog/category (TestService_GhiKhopKS3).
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

const fileKS3 = "../../internal/catalog/category/testdata/ks3-hop-dong.jsonl"

var uidKS3 = map[string]string{
	"ADMIN":  "5b2c0000-0000-7000-8000-000000000a01",
	"SELLER": "5b2c0000-0000-7000-8000-000000000a02",
	"USER":   "5b2c0000-0000-7000-8000-000000049941",
}

type caRouterKS3 struct {
	Ca  string `json:"ca"`
	Req struct {
		M    string  `json:"m"`
		P    string  `json:"p"`
		Auth *string `json:"auth"`
		Csrf string  `json:"csrf"`
		Ct   *string `json:"ct"`
		Body *string `json:"body"`
	} `json:"req"`
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body"`
}

func docRouterKS3(t *testing.T) []caRouterKS3 {
	t.Helper()
	raw, err := os.ReadFile(fileKS3)
	if err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	var ra []caRouterKS3
	for n := 1; sc.Scan(); n++ {
		if n == 1 {
			continue
		}
		var c caRouterKS3
		if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
			t.Fatalf("dòng %d: %v", n, err)
		}
		ra = append(ra, c)
	}
	return ra
}

// khoaTheoThuTu: các key của object JSON theo thứ tự xuất hiện.
func khoaTheoThuTu(t *testing.T, raw json.RawMessage) []string {
	t.Helper()
	d := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return nil
	}
	var ra []string
	for d.More() {
		k, _ := d.Token()
		ra = append(ra, k.(string))
		var bo json.RawMessage
		_ = d.Decode(&bo)
	}
	return ra
}

type moiTruongCat struct {
	h    http.Handler
	db   *testdb.DB
	pool *pgxpool.Pool
	luc  time.Time
}

func moCategory(t *testing.T) *moiTruongCat {
	t.Helper()
	ctx := context.Background()
	db := testdb.TaoDatabaseIDTatDinh(t)
	for _, s := range []string{"rbac.sql", "auth-seed.sql", "category-ks3.sql"} {
		testdb.NapSeed(t, db, s)
	}
	pool, err := pg.New(ctx, &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	rdb := testredis.DB15(t)
	m := &moiTruongCat{db: db, pool: pool, luc: time.Date(2026, 11, 14, 3, 4, 5, 678_000_000, time.UTC)}
	d := testDeps()
	cfg := *d.Cfg
	cfg.Env, cfg.JWTSecret, cfg.JWTRefreshSecret = "development", secretCIAccess, secretCIRefresh
	d.Cfg, d.Pool, d.Redis, d.Quyen = &cfg, pool, rdb, nil
	d.Now = func() time.Time { return m.luc }
	m.h = buildRouter(d)
	for role, uid := range uidKS3 {
		sid := "ks3-" + strings.ToLower(role)
		if err := rdb.Set(ctx, "session:"+sid, fmt.Sprintf(`{"userId":%q,"role":%q}`, uid, role), time.Hour).Err(); err != nil {
			t.Fatal(err)
		}
	}
	return m
}

func (m *moiTruongCat) goi(t *testing.T, c caRouterKS3, i int) *httptest.ResponseRecorder {
	t.Helper()
	var than *strings.Reader
	if c.Req.Body != nil {
		than = strings.NewReader(*c.Req.Body)
	}
	var req *http.Request
	if than != nil {
		req = httptest.NewRequest(c.Req.M, "/api/v1"+c.Req.P, than)
	} else {
		req = httptest.NewRequest(c.Req.M, "/api/v1"+c.Req.P, nil)
	}
	if c.Req.Ct != nil {
		req.Header.Set("Content-Type", *c.Req.Ct)
	}
	req.Header.Set("X-Forwarded-For", fmt.Sprintf("10.130.1.%d", i+1))
	if c.Req.Auth != nil {
		role := *c.Req.Auth
		tok, err := testauth.MintAccess(secretCIAccess, uidKS3[role], role, "ks3-"+strings.ToLower(role), m.luc, 900*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		switch c.Req.Csrf {
		case "co":
			req.Header.Set("Cookie", "XSRF-TOKEN="+hexAuth)
			req.Header.Set("X-XSRF-TOKEN", hexAuth)
		case "lech":
			req.Header.Set("Cookie", "XSRF-TOKEN="+hexAuth)
			req.Header.Set("X-XSRF-TOKEN", strings.Repeat("cd", 32))
		}
	}
	rec := httptest.NewRecorder()
	m.h.ServeHTTP(rec, req)
	return rec
}

const seedISO = "2026-01-01T00:00:00.000Z"

// lechCoChuYKS3: ca mà Go lệch Nest có chủ đích — chỉ so status.
//   - c-than-urlenc: ID-023 — Go không parse thân urlencoded (thân Undefined ⇒
//     400 của field đầu), Nest parse bằng qs ⇒ 400 của position. Cùng 400.
var lechCoChuYKS3 = map[string]string{"c-than-urlenc": "ID-023"}

// soData: so data của Go với Nest — thứ tự key; mọi giá trị trừ id của dòng
// mới và thời gian khác seed (đổi theo lượt chạy).
func soData(t *testing.T, ca string, nest, goB json.RawMessage) {
	t.Helper()
	var n, g struct {
		Data json.RawMessage `json:"data"`
	}
	_ = json.Unmarshal(nest, &n)
	_ = json.Unmarshal(goB, &g)
	if kn, kg := khoaTheoThuTu(t, n.Data), khoaTheoThuTu(t, g.Data); strings.Join(kn, ",") != strings.Join(kg, ",") {
		t.Errorf("%s: key data %v, muốn %v", ca, kg, kn)
		return
	}
	var mn, mg map[string]any
	_ = json.Unmarshal(n.Data, &mn)
	_ = json.Unmarshal(g.Data, &mg)
	moi := mn["createdAt"] != nil && mn["createdAt"] != seedISO
	for k, vn := range mn {
		vg := mg[k]
		switch {
		case k == "id" && moi:
			if s, _ := vg.(string); !strings.HasPrefix(s, "01a00000-0000-7000-8000-") {
				t.Errorf("%s: id mới %v không phải id tất định", ca, vg)
			}
		case k == "createdAt" || k == "updatedAt":
			if (vn == seedISO) != (vg == seedISO) {
				t.Errorf("%s: %s = %v, muốn %v", ca, k, vg, vn)
			}
		default:
			if fmt.Sprint(vn) != fmt.Sprint(vg) {
				t.Errorf("%s: %s = %v, muốn %v", ca, k, vg, vn)
			}
		}
	}
}

func TestCategoryGhi_RouterThat(t *testing.T) {
	m := moCategory(t)
	ds := docRouterKS3(t)
	if len(ds) != 65 {
		t.Fatalf("%d ca, muốn 65", len(ds))
	}
	for i, c := range ds {
		t.Run(c.Ca, func(t *testing.T) {
			testdb.NapSeed(t, m.db, "category-ks3.sql")
			rec := m.goi(t, c, i)
			if rec.Code != c.Status {
				t.Fatalf("status %d (%s), muốn %d (%s)", rec.Code, rec.Body.String(), c.Status, c.Body)
			}
			if lech := lechCoChuYKS3[c.Ca]; lech != "" {
				t.Logf("%s: chỉ so status (%s)", c.Ca, lech)
				return
			}
			var n, g struct {
				Success bool   `json:"success"`
				Msg     string `json:"msg"`
			}
			_ = json.Unmarshal(c.Body, &n)
			// Hợp đồng KS3 ghi ở Nest e250ac0 (thân lỗi cũ); thân lỗi mới
			// (19055f1) hạ về dạng cũ khi nhất quán để so phần hợp đồng.
			thanGo := rec.Body.Bytes()
			if !n.Success {
				thanGo = []byte(httpxtest.Cu(rec.Body.String()))
			}
			if err := json.Unmarshal(thanGo, &g); err != nil {
				t.Fatalf("thân không phải JSON: %s", rec.Body.String())
			}
			if g != n {
				t.Errorf("thân %+v, muốn %+v", g, n)
			}
			if kn, kg := khoaTheoThuTu(t, c.Body), khoaTheoThuTu(t, thanGo); strings.Join(kn, ",") != strings.Join(kg, ",") {
				t.Errorf("key thân %v, muốn %v", kg, kn)
			}
			if n.Success {
				soData(t, c.Ca, c.Body, rec.Body.Bytes())
			}
		})
	}
}
