package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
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

// A missing/default/foreign channel must fail before even importing Nest;
// the deliberately absent backend and invalid DB URL expose late checks.
func TestPOffline_FeatureFlag_TuChoiKenhMacDinh(t *testing.T) {
	for _, channel := range []string{"", "feature-flags:invalidate", "foreign-channel"} {
		t.Run(channel, func(t *testing.T) {
			var env []string
			for _, e := range os.Environ() {
				if !strings.HasPrefix(e, "FEATURE_FLAGS_PUBSUB_CHANNEL=") && !strings.HasPrefix(e, "NEST_BACKEND=") && !strings.HasPrefix(e, "DIRECT_URL=") {
					env = append(env, e)
				}
			}
			env = append(env, "NEST_BACKEND="+t.TempDir(), "DIRECT_URL=invalid")
			if channel != "" {
				env = append(env, "FEATURE_FLAGS_PUBSUB_CHANNEL="+channel)
			}
			out, errOut, code := chayNodeEnv(t, env, probePOffline, "--module", "feature-flags", "--phuc-vu", "0")
			if code != 2 || !strings.Contains(errOut, "FEATURE_FLAGS_PUBSUB_CHANNEL") || out != "" {
				t.Fatalf("channel %q: exit=%d stdout=%s stderr=%s", channel, code, out, errOut)
			}
		})
	}
}

func envProbeFeatureFlag(t *testing.T) (*testdb.DB, []string, *goredis.Client) {
	t.Helper()
	canNestDistCo(t, "probe feature-flags", "Build lại backend/dist rồi chạy lại.",
		"modules/admin/feature-flags-admin.controller.js", "modules/feature-flags/feature-flags.controller.js")
	rdb := testredis.DB15(t)
	db := testdb.TaoDatabaseIDTatDinh(t)
	for _, s := range []string{"rbac.sql", "auth-seed.sql", "feature-flags-ks3b.sql"} {
		testdb.NapSeed(t, db, s)
	}
	t.Setenv("FEATURE_FLAGS_PUBSUB_CHANNEL", "ks3b-probe-test-"+strings.TrimPrefix(db.Ten, "schema_selftest_"))
	return db, append(os.Environ(), "PROBE_DATABASE_URL="+db.URL, "PROBE_KHOA_DB15=da-giu"), rdb
}

func TestPOffline_FeatureFlag_XoaWarmL1(t *testing.T) {
	db, _, _ := envProbeFeatureFlag(t)
	b := replaydiff.MoAppNest(t, "../..", "feature-flags", db.URL)
	const ms = int64(1794625445678)
	if err := b.DatDongHo(ms); err != nil {
		t.Fatal(err)
	}
	admin, ct := "ADMIN", "application/json"
	gui := func(method, body string, status int, contains string) {
		t.Helper()
		m := golden.MucOffline{Method: method, Path: "/api/v1/admin/feature-flags/ks_a", Auth: &admin, Csrf: "co", MsDongHo: ms}
		if body != "" {
			m.Body, m.ContentType = &body, &ct
		}
		r, err := b.Gui(context.Background(), m)
		if err != nil || r.Status != status || !strings.Contains(string(r.Than), contains) {
			t.Fatalf("%s: %d %s err=%v", method, r.Status, r.Than, err)
		}
	}
	gui("GET", "", 200, `"description":"A"`)
	gui("PATCH", `{"expectedVersion":1,"description":"moi"}`, 200, `"description":"moi"`)
	gui("GET", "", 200, `"description":"moi"`)
	if err := b.Xoa(context.Background()); err != nil {
		t.Fatal(err)
	}
	gui("GET", "", 200, `"description":"A"`)
	gui("DELETE", "", 204, "")
	gui("GET", "", 200, `"data":null`)
	if err := b.Xoa(context.Background()); err != nil {
		t.Fatal(err)
	}
	gui("GET", "", 200, `"description":"A"`)
}

func TestPOffline_FeatureFlag_AuditPubVaAuthorization(t *testing.T) {
	db, env, rdb := envProbeFeatureFlag(t)
	f := filepath.Join(t.TempDir(), "muc.json")
	chup := func(m map[string]any) struct {
		ketQuaChup
		Pub []string `json:"pub"`
	} {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{"muc": m})
		if err := os.WriteFile(f, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		out, errOut, code := chayNodeEnv(t, env, probePOffline, "--module", "feature-flags", "--chup", f)
		if code != 0 {
			t.Fatalf("--chup exit %d: %s %s", code, out, errOut)
		}
		var kq struct {
			ketQuaChup
			Pub []string `json:"pub"`
		}
		lines := strings.Split(strings.TrimSpace(out), "\n")
		if err := json.Unmarshal([]byte(lines[len(lines)-1]), &kq); err != nil {
			t.Fatal(err, out)
		}
		return kq
	}
	m := mucKS3("POST", "/api/v1/admin/feature-flags", "ADMIN", `{"name":"ks_moi"}`)
	m["module"] = "feature-flags"
	r := chup(m)
	if r.Status != 201 || len(r.DBSau["platform.audit_logs"]) != 1 || !reflect.DeepEqual(r.Pub, []string{`{"flagName":"ks_moi","version":1,"action":"updated"}`}) {
		t.Fatalf("capture lost mutation/audit/pub: %+v", r)
	}
	m = mucKS3("GET", "/api/v1/feature-flags/bootstrap", "SELLER", "")
	m["authorization"] = "Bearer broken"
	r = chup(m)
	if r.Status != 200 || !strings.Contains(r.Body, `"loyalty_program":false`) || !strings.Contains(r.Body, `"evaluatedAt":"<now>"`) || len(r.Pub) != 0 {
		t.Fatalf("raw authorization/evaluatedAt: %+v", r)
	}
	// The control endpoint drains messages from external writers too.
	b := replaydiff.MoAppNest(t, "../..", "feature-flags", db.URL)
	if err := rdb.Publish(context.Background(), os.Getenv("FEATURE_FLAGS_PUBSUB_CHANNEL"), `{"flagName":"ks_a","version":2,"action":"updated"}`).Err(); err != nil {
		t.Fatal(err)
	}
	for i, want := range [][]string{{`{"flagName":"ks_a","version":2,"action":"updated"}`}, {}} {
		res, err := http.Post(b.URLDieuKhien+"/__dieu-khien/pub", "application/json", strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(res.Body)
		res.Body.Close()
		var got []string
		if err := json.Unmarshal(raw, &got); err != nil || res.StatusCode != 200 || !reflect.DeepEqual(got, want) {
			t.Fatalf("pub drain %d: status=%d body=%s err=%v", i, res.StatusCode, raw, err)
		}
	}
}

func TestPOffline_FeatureFlag_GoldenLapLaiVaSoPub(t *testing.T) {
	_, env, _ := envProbeFeatureFlag(t)
	// Capture/check modes choose their own private channel when absent.
	for i := len(env) - 1; i >= 0; i-- {
		if strings.HasPrefix(env[i], "FEATURE_FLAGS_PUBSUB_CHANNEL=") {
			env = append(env[:i], env[i+1:]...)
		}
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "offline"), 0o700); err != nil {
		t.Fatal(err)
	}
	env = append(env, "GOLDEN_DIR="+dir)
	f := filepath.Join(dir, "muc.jsonl")
	m := mucKS3("POST", "/api/v1/admin/feature-flags", "ADMIN", `{"name":"ks_moi"}`)
	m["module"] = "feature-flags"
	raw, _ := json.Marshal(map[string]any{"id": "feature-flags-off-create", "muc": m})
	if err := os.WriteFile(f, append(raw, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"--ghi-golden", f}, {"--kiem-golden"}} {
		out, errOut, code := chayNodeEnv(t, env, append([]string{probePOffline, "--module", "feature-flags"}, args...)...)
		if code != 0 {
			t.Fatalf("%v exit %d: %s %s", args, code, out, errOut)
		}
	}
	file := filepath.Join(dir, "offline", "feature-flags-off-create.json")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var g map[string]any
	if err := json.Unmarshal(raw, &g); err != nil {
		t.Fatal(err)
	}
	g["pub"] = []string{}
	raw, _ = json.Marshal(g)
	if err := os.WriteFile(file, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	_, errOut, code := chayNodeEnv(t, env, probePOffline, "--module", "feature-flags", "--kiem-golden")
	if code != 1 || !strings.Contains(errOut, "LỆCH feature-flags-off-create.json") {
		t.Fatalf("missing pub must differ: exit %d: %s", code, errOut)
	}
}

// A real blocked INSERT must keep cho-audit pending until it is durable.
func TestPOffline_FeatureFlag_ChoAuditDoiPromise(t *testing.T) {
	db, _, _ := envProbeFeatureFlag(t)
	b := replaydiff.MoAppNest(t, "../..", "feature-flags", db.URL)
	ctx := context.Background()
	tx, err := db.Conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "LOCK TABLE platform.audit_logs IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	admin, ct, body := "ADMIN", "application/json", `{"expectedVersion":1,"description":"moi"}`
	const ms = int64(1794625445678)
	if err := b.DatDongHo(ms); err != nil {
		t.Fatal(err)
	}
	r, err := b.Gui(ctx, golden.MucOffline{Method: "PATCH", Path: "/api/v1/admin/feature-flags/ks_a", Auth: &admin, Csrf: "co", ContentType: &ct, Body: &body, MsDongHo: ms})
	if err != nil || r.Status != 200 {
		t.Fatalf("PATCH: %d %s err=%v", r.Status, r.Than, err)
	}
	xong := make(chan error, 1)
	go func() {
		c := &http.Client{Timeout: 5 * time.Second}
		res, err := c.Post(b.URLDieuKhien+"/__dieu-khien/cho-audit", "application/json", strings.NewReader("{}"))
		if err == nil {
			res.Body.Close()
			if res.StatusCode != 200 {
				err = fmt.Errorf("cho-audit status %d", res.StatusCode)
			}
		}
		xong <- err
	}()
	select {
	case err := <-xong:
		t.Fatalf("cho-audit returned before blocked INSERT: %v", err)
	case <-time.After(75 * time.Millisecond):
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-xong; err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.Conn.QueryRow(ctx, "SELECT count(*) FROM platform.audit_logs").Scan(&n); err != nil || n != 1 {
		t.Fatalf("durable audit count %d err=%v", n, err)
	}
}
