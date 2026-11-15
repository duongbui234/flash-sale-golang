package main

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/shadow/replaydiff"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
	"github.com/google/uuid"
)

func TestFeatureFlag_GoGhiXoaL1Nest(t *testing.T)           { kiemXuyenFlag(t, true) }
func TestFeatureFlag_GoKhongPublish_NestGiuCu(t *testing.T) { kiemXuyenFlag(t, false) }

func kiemXuyenFlag(t *testing.T, cungKenh bool) {
	t.Helper()
	if testing.Short() {
		t.Skip("bỏ qua kiểm chéo Nest ở chế độ -short")
	}
	be := os.Getenv("NEST_BACKEND")
	if be == "" {
		be = "/home/ddevtk/code/flash-sale/backend"
	}
	if _, err := os.Stat(filepath.Join(be, "dist", "modules", "admin", "feature-flags-admin.controller.js")); err != nil {
		if os.Getenv("RUN_REPLAYDIFF") == "1" {
			t.Fatal(err)
		}
		t.Skipf("KHÔNG CHẠY — thiếu dist NestJS (CI không có): %v", err)
	}
	ctx := context.Background()
	rdb := testredis.DB15(t)
	db, pool := moDatabaseReplay(t)
	testdb.NapSeed(t, db, "feature-flags-ks3b.sql")
	kenh := "ks3b-xuyen-" + uuid.NewString()
	t.Setenv("FEATURE_FLAGS_PUBSUB_CHANNEL", kenh)
	n := replaydiff.MoAppNest(t, "../..", "feature-flags", db.URL)
	const ms int64 = 1794625445678
	if err := n.DatDongHo(ms); err != nil {
		t.Fatal(err)
	}
	d := testDeps()
	cfg := *d.Cfg
	cfg.Env, cfg.JWTSecret, cfg.FeatureFlagsPubSubChannel = "development", secretCIAccess, kenh
	if !cungKenh {
		cfg.FeatureFlagsPubSubChannel += "-khac"
	}
	d.Cfg, d.Pool, d.Redis, d.Quyen = &cfg, pool, rdb, nil
	d.Now = func() time.Time { return time.UnixMilli(ms).UTC() }
	var cho func(context.Context) error
	d.ChoPha2 = func(name string, f func(context.Context) error) {
		if name == "drain-audit" {
			cho = f
		}
	}
	h := buildRouter(d)
	t.Cleanup(func() {
		if err := cho(ctx); err != nil {
			t.Error(err)
		}
	})
	admin, ct := "ADMIN", "application/json"
	muc := func(method, path, body string) golden.MucOffline {
		m := golden.MucOffline{Module: "feature-flags", Method: method, Path: "/api/v1/admin/feature-flags" + path, Auth: &admin, Csrf: "co", MsDongHo: ms}
		if body != "" {
			m.Body = &body
			m.ContentType = &ct
		}
		return m
	}
	read := func(name string) string {
		p, err := n.Gui(ctx, muc("GET", "/"+name, ""))
		if err != nil {
			t.Fatal(err)
		}
		if p.Status != 200 {
			t.Fatalf("Nest GET: %d %s", p.Status, p.Than)
		}
		return string(p.Than)
	}
	for _, c := range []struct {
		name, method, body, before, after string
		status                            int
	}{
		{"ks_a", "PATCH", `{"expectedVersion":1,"description":"moi"}`, `"description":"A"`, `"description":"moi"`, 200},
		{"ks_b", "DELETE", "", `"name":"ks_b"`, `"data":{"data":null}`, 204},
		{"ks_moi", "POST", `{"name":"ks_moi"}`, `"data":{"data":null}`, `"name":"ks_moi"`, 201},
	} {
		if got := read(c.name); !strings.Contains(got, c.before) {
			t.Fatalf("before %s: %s", c.name, got)
		}
		path := "/" + c.name
		if c.method == "POST" {
			path = ""
		}
		req, err := replaydiff.DungYeuCau("", muc(c.method, path, c.body))
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != c.status {
			t.Fatalf("Go %s: %d %s", c.method, rec.Code, rec.Body.String())
		}
		want := c.after
		if !cungKenh {
			want = c.before
		}
		deadline := time.Now().Add(2 * time.Second)
		for {
			got := read(c.name)
			if strings.Contains(got, want) {
				break
			}
			if !cungKenh || time.Now().After(deadline) {
				t.Fatalf("after %s: %s, muốn %s", c.name, got, want)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
}
