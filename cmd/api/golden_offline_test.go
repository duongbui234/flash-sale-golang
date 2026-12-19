// cmd/api/golden_offline_test.go
//
// Replay golden offline category-off-* (chụp từ app Nest offline
// scripts/probe/p-offline.mjs trên dist thật; spec SP3 §7.1, plan sp3a Task 9)
// qua router Go trên database id tất định + seed KS3: status, header không
// volatile, thân và dbSau (dump hai bảng, NOW() server thay "<now-server>")
// phải trùng.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/shadow/replaydiff"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

// Bảng dump của module category (cùng MODULE.category.bang của p-offline.mjs).
var bangCategory = []replaydiff.Bang{
	{Ten: "catalog.categories", SapTheo: []string{"id"}},
	{Ten: "catalog.category_closures", SapTheo: []string{"ancestor_id", "descendant_id"}},
	// Nest 475ac71 (ab2a4b5): move sửa category_path của cây con và ghi outbox.
	{Ten: "catalog.product_view", SapTheo: []string{"id"}},
	{Ten: "platform.outbox_events", SapTheo: []string{"id"}},
}

// lechCoChuYOffline: golden mà Go lệch có chủ đích — chỉ so status và dbSau.
var lechCoChuYOffline = map[string]string{"category-off-c-than-urlenc": "ID-023"}

// csrfOffline, csrfLechOffline: cặp CSRF của p-offline.mjs.
const (
	csrfOffline     = "9a8b7c6d5e4f30211203f4e5d6c7b8a99a8b7c6d5e4f30211203f4e5d6c7b8a9"
	csrfLechOffline = "cdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcd"
)

var volatileOffline = map[string]bool{"date": true, "content-length": true, "etag": true, "x-correlation-id": true,
	"set-cookie": true, "connection": true, "keep-alive": true, "x-ratelimit-remaining": true, "x-ratelimit-reset": true,
	"retry-after": true}

func TestGoldenOffline_ReplayRouterThat(t *testing.T) {
	gs, err := golden.DocGoldenOffline(golden.OfflineDir(), "category-off-")
	if err != nil {
		t.Fatal(err)
	}
	m := moCategory(t)
	ctx := context.Background()
	pool := m.pool
	cotTG, err := replaydiff.CotThoiGian(ctx, pool, bangCategory)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range gs {
		t.Run(g.ID, func(t *testing.T) {
			testdb.NapSeed(t, m.db, "category-ks3.sql")
			if err := testdb.DatLaiIDTatDinh(ctx, pool); err != nil {
				t.Fatal(err)
			}
			m.luc = time.UnixMilli(g.Muc.MsDongHo).UTC()
			truoc, err := replaydiff.DumpBang(ctx, pool, bangCategory)
			if err != nil {
				t.Fatal(err)
			}
			var than *bytes.Reader
			if g.Muc.Body != nil {
				than = bytes.NewReader([]byte(*g.Muc.Body))
			}
			var req *http.Request
			if than != nil {
				req = httptest.NewRequest(g.Muc.Method, g.Muc.Path, than)
			} else {
				req = httptest.NewRequest(g.Muc.Method, g.Muc.Path, nil)
			}
			if g.Muc.ContentType != nil {
				req.Header.Set("Content-Type", *g.Muc.ContentType)
			}
			req.Header.Set("X-Forwarded-For", "10.140.0.1")
			req.Header.Set("X-Correlation-ID", "ks3a-offline")
			req.Header.Set("User-Agent", "ks3a-probe")
			if g.Muc.Auth != nil {
				role := *g.Muc.Auth
				tok, err := testauth.MintAccess(secretCIAccess, uidKS3[role], role, "ks3-"+strings.ToLower(role), m.luc, 900*time.Second)
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Authorization", "Bearer "+tok)
				if g.Muc.Csrf == "co" || g.Muc.Csrf == "lech" {
					req.Header.Set("Cookie", "XSRF-TOKEN="+csrfOffline)
					h := csrfOffline
					if g.Muc.Csrf == "lech" {
						h = csrfLechOffline
					}
					req.Header.Set("X-XSRF-TOKEN", h)
				}
			}
			t0 := time.Now()
			rec := httptest.NewRecorder()
			m.h.ServeHTTP(rec, req)
			t1 := time.Now()
			sau, err := replaydiff.DumpBang(ctx, pool, bangCategory)
			if err != nil {
				t.Fatal(err)
			}
			replaydiff.ThayNowServer(truoc, sau, cotTG, m.luc, t0, t1)
			if rec.Code != g.Status {
				t.Fatalf("status %d (%s), muốn %d (%s)", rec.Code, rec.Body.String(), g.Status, g.Body)
			}
			var muonDB replaydiff.Dump
			if err := json.Unmarshal(g.DBSau, &muonDB); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(muonDB, sau) {
				t.Errorf("dbSau lệch:\n got %s\nmuốn %s", jsonGonOffline(sau), jsonGonOffline(muonDB))
			}
			if lech := lechCoChuYOffline[g.ID]; lech != "" {
				t.Logf("chỉ so status và dbSau (%s)", lech)
				return
			}
			if rec.Body.String() != g.Body {
				t.Errorf("thân\n got %s\nmuốn %s", rec.Body.String(), g.Body)
			}
			var hGo [][2]string
			for k, vs := range rec.Header() {
				if volatileOffline[strings.ToLower(k)] {
					continue
				}
				for _, v := range vs {
					hGo = append(hGo, [2]string{strings.ToLower(k), v})
				}
			}
			if d := soHeaderOffline(g.Headers, hGo); d != "" {
				t.Error(d)
			}
		})
	}
}

// soHeaderOffline: cùng tập (tên thường, giá trị), không xét thứ tự.
func soHeaderOffline(nest [][2]string, goH [][2]string) string {
	dem := map[string]int{}
	for _, h := range nest {
		dem[strings.ToLower(h[0])+": "+h[1]]++
	}
	for _, h := range goH {
		dem[h[0]+": "+h[1]]--
	}
	var lech []string
	for k, n := range dem {
		if n != 0 {
			lech = append(lech, fmt.Sprintf("%s (Nest − Go = %d)", k, n))
		}
	}
	if len(lech) == 0 {
		return ""
	}
	return "header lệch: " + strings.Join(lech, "; ")
}

func jsonGonOffline(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
