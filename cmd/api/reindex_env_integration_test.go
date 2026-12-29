package main

import (
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/es"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

// Reindex qua router tạo index theo Env của config: production có một bản sao, môi trường khác
// không có. Nối thiếu Env thì production lặng lẽ mất bản sao.
func TestReindex_RouterThat_SoBanSaoTheoEnv(t *testing.T) {
	m := moCategory(t)
	rdb := testredis.DB15(t) // xoá sạch DB 15, nên phải ghi lại phiên
	if err := rdb.Set(t.Context(), "session:ks3-admin", fmt.Sprintf(`{"userId":%q,"role":"ADMIN"}`, uidKS3["ADMIN"]), time.Hour).Err(); err != nil {
		t.Fatal(err)
	}
	admin, ct, than := "ADMIN", "application/json", `{"targetVersion":"7"}`
	for i, c := range []struct{ env, muon string }{
		{"production", `"number_of_replicas":1`},
		{"development", `"number_of_replicas":0`},
	} {
		tao := ""
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var goc io.Reader = r.Body
			if r.Header.Get("Content-Encoding") == "gzip" {
				goc, _ = gzip.NewReader(r.Body)
			}
			b, _ := io.ReadAll(goc)
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Elastic-Product", "Elasticsearch")
			tra := `{"acknowledged":true}`
			switch {
			case r.Method == http.MethodGet:
				tra = `{}`
			case r.Method == http.MethodPut:
				tao = string(b)
			}
			_, _ = io.WriteString(w, tra)
		}))
		t.Cleanup(srv.Close)
		cl, err := es.New(&config.Config{ElasticsearchNode: srv.URL, ElasticsearchRequestTimeoutMS: 3000})
		if err != nil {
			t.Fatal(err)
		}
		d := testDeps()
		cfg := *d.Cfg
		cfg.Env, cfg.JWTSecret, cfg.JWTRefreshSecret = c.env, secretCIAccess, secretCIRefresh
		d.Cfg, d.Pool, d.Redis, d.Quyen, d.ES = &cfg, m.pool, rdb, nil, cl
		d.Now = func() time.Time { return m.luc }
		m.h = buildRouter(d)

		var req caRouterKS3
		req.Req.M, req.Req.P, req.Req.Auth, req.Req.Csrf, req.Req.Body, req.Req.Ct = "POST", "/admin/search/reindex", &admin, "co", &than, &ct
		if got := m.goi(t, req, i); got.Code != 201 {
			t.Fatalf("%s: %d %s", c.env, got.Code, got.Body)
		}
		if !strings.Contains(tao, c.muon) {
			t.Errorf("%s: thân tạo index không có %s: %.120s", c.env, c.muon, tao)
		}
	}
}
