package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/shadow/replaydiff"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

var bangFeatureFlag = []replaydiff.Bang{
	{Ten: "platform.feature_flags", SapTheo: []string{"name"}},
	{Ten: "platform.audit_logs", SapTheo: []string{"created_at", "id"}},
}

type moiTruongFeatureFlag struct {
	*moiTruongCat
	redis    *goredis.Client
	kenh     string
	choAudit func(context.Context) error
}

func moFeatureFlag(t *testing.T) *moiTruongFeatureFlag {
	t.Helper()
	m := &moiTruongFeatureFlag{moiTruongCat: moCategory(t), redis: testredis.DB15(t)}
	m.kenh = "ks3b-golden-" + strings.TrimPrefix(m.db.Ten, "schema_selftest_")
	d := testDeps()
	cfg := *d.Cfg
	cfg.Env, cfg.JWTSecret, cfg.JWTRefreshSecret, cfg.FeatureFlagsPubSubChannel = "development", secretCIAccess, secretCIRefresh, m.kenh
	d.Cfg, d.Pool, d.Redis, d.Quyen = &cfg, m.pool, m.redis, nil
	d.Now = func() time.Time { return m.luc }
	d.ChoPha2 = func(name string, cho func(context.Context) error) {
		if name == "drain-audit" {
			m.choAudit = cho
		}
	}
	m.h = buildRouter(d)
	if m.choAudit == nil {
		t.Fatal("router không đăng ký drain-audit")
	}
	t.Cleanup(func() {
		if err := m.choAudit(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return m
}

// Nest snapshots lock response bytes, every flag/audit column, and raw pub order.
func TestGoldenOffline_FeatureFlag_ReplayRouterThat(t *testing.T) {
	gs, err := golden.DocGoldenOffline(golden.OfflineDir(), "feature-flags-off-")
	if err != nil {
		t.Fatal(err)
	}
	if len(gs) != 110 {
		t.Fatalf("%d golden feature-flags, muốn 110", len(gs))
	}
	m := moFeatureFlag(t)
	ctx := context.Background()
	cotTG, err := replaydiff.CotThoiGian(ctx, m.pool, bangFeatureFlag)
	if err != nil {
		t.Fatal(err)
	}
	barrier := m.kenh + ":barrier"
	ps := m.redis.Subscribe(ctx, m.kenh, barrier)
	defer ps.Close()
	if _, err := ps.Receive(ctx); err != nil {
		t.Fatal(err)
	}
	for _, g := range gs {
		t.Run(g.ID, func(t *testing.T) {
			testdb.NapSeed(t, m.db, "feature-flags-ks3b.sql")
			if err := testdb.DatLaiIDTatDinh(ctx, m.pool); err != nil {
				t.Fatal(err)
			}
			if err := replaydiff.FlushDB15(ctx, m.redis); err != nil {
				t.Fatal(err)
			}
			if err := replaydiff.DatPhien(ctx, m.redis); err != nil {
				t.Fatal(err)
			}
			m.luc = time.UnixMilli(g.Muc.MsDongHo).UTC()
			truoc, err := replaydiff.DumpBang(ctx, m.pool, bangFeatureFlag)
			if err != nil {
				t.Fatal(err)
			}
			req, err := replaydiff.DungYeuCau("", g.Muc)
			if err != nil {
				t.Fatal(err)
			}
			t0 := time.Now()
			rec := httptest.NewRecorder()
			m.h.ServeHTTP(rec, req)
			if err := m.choAudit(ctx); err != nil {
				t.Fatal(err)
			}
			t1 := time.Now()
			sau, err := replaydiff.DumpBang(ctx, m.pool, bangFeatureFlag)
			if err != nil {
				t.Fatal(err)
			}
			replaydiff.ThayNowServer(truoc, sau, cotTG, m.luc, t0, t1)
			var muonDB replaydiff.Dump
			if err := json.Unmarshal(g.DBSau, &muonDB); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(muonDB, sau) {
				t.Errorf("dbSau lệch:\n got %s\nmuốn %s", jsonGonOffline(sau), jsonGonOffline(muonDB))
			}
			// A marker on a second private channel fences messages without sleeps.
			if err := m.redis.Publish(ctx, barrier, "done").Err(); err != nil {
				t.Fatal(err)
			}
			pub := []string{}
			for {
				v, err := ps.ReceiveTimeout(ctx, 5*time.Second)
				if err != nil {
					t.Fatal(err)
				}
				msg, ok := v.(*goredis.Message)
				if !ok {
					continue
				}
				if msg.Channel == barrier {
					break
				}
				pub = append(pub, msg.Payload)
			}
			if !reflect.DeepEqual(pub, g.Pub) {
				t.Errorf("pub got %q muốn %q", pub, g.Pub)
			}
			if rec.Code != g.Status {
				t.Fatalf("status %d (%s), muốn %d (%s)", rec.Code, rec.Body.String(), g.Status, g.Body)
			}
			if g.ID == "feature-flags-off-c-than-urlenc" {
				t.Log("chỉ so status, dbSau và pub (ID-023)")
				return
			}
			if body := string(replaydiff.ChuanEvaluatedAt(rec.Body.Bytes())); body != g.Body {
				t.Errorf("thân\n got %s\nmuốn %s", body, g.Body)
			}
			var hs [][2]string
			for k, vs := range rec.Header() {
				if volatileOffline[strings.ToLower(k)] {
					continue
				}
				for _, v := range vs {
					hs = append(hs, [2]string{strings.ToLower(k), v})
				}
			}
			if d := soHeaderOffline(g.Headers, hs); d != "" {
				t.Error(d)
			}
		})
	}
}
