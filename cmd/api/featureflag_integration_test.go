package main

import (
	"github.com/ddevtk/flash-sale-golang/test/testauth"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFeatureFlag_RouterThat(t *testing.T) {
	m := moCategory(t)
	testdb.NapSeed(t, m.db, "feature-flags-ks3b.sql")
	admin, user := "ADMIN", "USER"
	ct := "application/json"
	for i, c := range []struct {
		method, path, body string
		role               *string
		csrf               string
		status             int
		contains           string
	}{
		{"GET", "/admin/feature-flags", "", nil, "", 401, "Token không tồn tại"},
		{"GET", "/admin/feature-flags", "", &user, "", 403, "Permission denied"},
		{"POST", "/admin/feature-flags", `{"name":"ks_moi"}`, &admin, "", 403, "CSRF"},
		{"POST", "/admin/feature-flags", `{"name":"ks_moi"}`, &admin, "co", 201, `"data":{"data":{`},
		{"PATCH", "/admin/feature-flags/ks_moi", `{"expectedVersion":1}`, &admin, "co", 200, `"version":2`},
		{"GET", "/admin/feature-flags/ks_vang", "", &admin, "", 200, `"data":{"data":null}`},
		{"GET", "/admin/feature-flags/a%00b", "", &admin, "", 200, `"data":{"data":null}`},
		{"GET", "/feature-flags/bootstrap", "", nil, "", 200, `"evaluatedAt":"2026-11-14T03:04:05.678Z"`},
		{"DELETE", "/admin/feature-flags/ks_moi", "", &admin, "co", 204, ""},
	} {
		var req caRouterKS3
		req.Req.M, req.Req.P, req.Req.Auth, req.Req.Csrf = c.method, c.path, c.role, c.csrf
		if c.body != "" {
			req.Req.Body, req.Req.Ct = &c.body, &ct
		}
		got := m.goi(t, req, i)
		if got.Code != c.status || !strings.Contains(got.Body.String(), c.contains) {
			t.Errorf("%s %s: %d %s", c.method, c.path, got.Code, got.Body.String())
		}
		if c.status == 204 && (got.Body.Len() != 0 || got.Header().Get("Content-Type") != "") {
			t.Errorf("204: %v %s", got.Header(), got.Body.String())
		}
	}
}

func TestFeatureFlag_BootstrapStringClaim(t *testing.T) {
	m := moFeatureFlag(t)
	testdb.NapSeed(t, m.db, "feature-flags-ks3b.sql")
	for _, c := range []struct {
		payload string
		status  int
		body    string
	}{
		{`{"sub":[1e400],"tokenType":"access"}`, 200, `"ks_b":true`},
		{`{"sub":{"toString":null},"tokenType":"access"}`, 500, `"msg":"Internal server error"`},
	} {
		tok, err := testauth.KyTho("HS256", secretCIAccess, []byte(`{"alg":"HS256","typ":"JWT"}`), []byte(c.payload))
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("GET", "/api/v1/feature-flags/bootstrap", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		m.h.ServeHTTP(rec, req)
		if rec.Code != c.status || !strings.Contains(rec.Body.String(), c.body) {
			t.Errorf("%s: %d %s", c.payload, rec.Code, rec.Body.String())
		}
	}
}
