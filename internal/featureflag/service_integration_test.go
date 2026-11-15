package featureflag

// Integration của Service admin (plan sp3b Task 5): database thử id tất định +
// seed KS3b, Redis DB 15, kênh Pub/Sub thử. Kỳ vọng từ KS3b (kq.jsonl).

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

type moiTruong struct {
	s    *Service
	pool *pgxpool.Pool
	rdb  *goredis.Client
	au   *audit.Bo
	lay  func(n int, d time.Duration) []string
	log  *bytes.Buffer
}

var ngThu = audit.Nguon{IP: "10.131.1.9", UserAgent: "ks3b-test", CorrelationID: "corr-1"}

func moiService(t *testing.T) *moiTruong {
	t.Helper()
	pool := poolKS3b(t)
	rdb := testredis.DB15(t)
	kenh := kenhThu(t)
	lay := nghe(t, rdb, kenh)
	buf := &bytes.Buffer{}
	log := slog.New(slog.NewJSONHandler(buf, nil))
	now := func() time.Time { return lucThu }
	au := audit.New(pool, now, log)
	s := NewService(pool, NewInvalidator(rdb, kenh, log), au, now, log)
	return &moiTruong{s: s, pool: pool, rdb: rdb, au: au, lay: lay, log: buf}
}

func (m *moiTruong) choAudit(t *testing.T) {
	t.Helper()
	ctx, huy := context.WithTimeout(context.Background(), 5*time.Second)
	defer huy()
	if err := m.au.Cho(ctx); err != nil {
		t.Fatal(err)
	}
}

// auditCo: các dòng audit "action|old.version|new.version|user|entity".
func (m *moiTruong) audit(t *testing.T) []string {
	t.Helper()
	m.choAudit(t)
	rows, err := m.pool.Query(context.Background(), `SELECT action, coalesce(old_value->>'version','-'), coalesce(new_value->>'version','-'),
		user_id::text, entity_type, ip_address, user_agent, correlation_id FROM platform.audit_logs ORDER BY created_at, id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ra []string
	for rows.Next() {
		var a, o, n, u, e, ip, ua, c string
		if err := rows.Scan(&a, &o, &n, &u, &e, &ip, &ua, &c); err != nil {
			t.Fatal(err)
		}
		ra = append(ra, strings.Join([]string{a, o, n, u, e, ip, ua, c}, "|"))
	}
	return ra
}

func statusLoi(err error) (int, string) { return httpx.StatusFor(err) }

func TestCreate_ToiThieu_GhiAuditVaPublish(t *testing.T) {
	m := moiService(t)
	f, err := m.s.Create(context.Background(), idAdminSeed, TaoFlag{Name: "ks_moi"}, ngThu)
	if err != nil {
		t.Fatal(err)
	}
	if f.ID.String() != "01a00000-0000-7000-8000-000000000001" || f.Version != 1 || f.Enabled || f.RolloutPercentage != 0 ||
		f.AllowedUserIDs == nil || f.AllowedRoles == nil || f.Description != nil || f.CreatedByID.String() != idAdminSeed {
		t.Fatalf("flag %+v", f)
	}
	if got := m.lay(1, 2*time.Second); len(got) != 1 || got[0] != `{"flagName":"ks_moi","version":1,"action":"updated"}` {
		t.Fatalf("pub %q", got)
	}
	if a := m.audit(t); len(a) != 1 || a[0] != "feature_flag.created|-|1|"+idAdminSeed+"|FeatureFlag|10.131.1.9|ks3b-test|corr-1" {
		t.Fatalf("audit %q", a)
	}
}

func TestCreate_TrungTen_500(t *testing.T) {
	m := moiService(t)
	_, err := m.s.Create(context.Background(), idAdminSeed, TaoFlag{Name: "ks_a"}, ngThu)
	if st, _ := statusLoi(err); st != http.StatusInternalServerError {
		t.Fatalf("status %d (%v)", st, err)
	}
	if a := m.audit(t); len(a) != 0 {
		t.Errorf("audit %q", a)
	}
	if got := m.lay(1, 300*time.Millisecond); len(got) != 0 {
		t.Errorf("pub %q", got)
	}
}

func TestUpdate_Ok_TangVersion(t *testing.T) {
	m := moiService(t)
	f, err := m.s.Update(context.Background(), "ks_a", idAdminSeed,
		SuaFlag{ExpectedVersion: 1, Enabled: Truong[bool]{Co: true, V: true}, Rollout: Truong[int64]{Co: true, V: 10}}, ngThu)
	if err != nil {
		t.Fatal(err)
	}
	if f.Version != 2 || !f.Enabled || f.RolloutPercentage != 10 || *f.Description != "A" || f.UpdatedByID.String() != idAdminSeed || !f.UpdatedAt.Time().Equal(lucThu) {
		t.Fatalf("flag %+v", f)
	}
	if got := m.lay(1, 2*time.Second); len(got) != 1 || got[0] != `{"flagName":"ks_a","version":2,"action":"updated"}` {
		t.Fatalf("pub %q", got)
	}
	if a := m.audit(t); len(a) != 1 || !strings.HasPrefix(a[0], "feature_flag.updated|1|2|") {
		t.Fatalf("audit %q", a)
	}
}

func TestUpdate_ChiExpectedVersion_VanTangVersion(t *testing.T) {
	m := moiService(t)
	f, err := m.s.Update(context.Background(), "ks_a", idAdminSeed, SuaFlag{ExpectedVersion: 1}, ngThu)
	if err != nil || f.Version != 2 {
		t.Fatalf("%+v %v", f, err)
	}
}

func TestUpdate_LechVersion_409Message(t *testing.T) {
	m := moiService(t)
	_, err := m.s.Update(context.Background(), "ks_b", idAdminSeed, SuaFlag{ExpectedVersion: 1}, ngThu)
	st, msg := statusLoi(err)
	if st != http.StatusConflict || msg != "Version mismatch: expected 1, got 3. Refresh và thử lại." {
		t.Fatalf("%d %q", st, msg)
	}
	if a := m.audit(t); len(a) != 0 {
		t.Errorf("audit %q", a)
	}
}

func TestUpdate_Vang_404(t *testing.T) {
	m := moiService(t)
	_, err := m.s.Update(context.Background(), "khong_co", idAdminSeed, SuaFlag{ExpectedVersion: 1}, ngThu)
	if st, msg := statusLoi(err); st != http.StatusNotFound || msg != `Feature flag "khong_co" not found` {
		t.Fatalf("%d %q", st, msg)
	}
}

func TestUpdate_NullTruongKhongNull_500KeCaVang(t *testing.T) {
	m := moiService(t)
	cac := []SuaFlag{
		{ExpectedVersion: 1, Enabled: Truong[bool]{Co: true, Null: true}},
		{ExpectedVersion: 1, Rollout: Truong[int64]{Co: true, Null: true}},
		{ExpectedVersion: 1, UserIDs: Truong[[]string]{Co: true, Null: true}},
		{ExpectedVersion: 1, Roles: Truong[[]string]{Co: true, Null: true}},
		{ExpectedVersion: 1, ClientVisible: Truong[bool]{Co: true, Null: true}},
		{ExpectedVersion: 1, KillSwitch: Truong[bool]{Co: true, Null: true}},
	}
	for i, in := range cac {
		for _, ten := range []string{"ks_a", "khong_co"} {
			_, err := m.s.Update(context.Background(), ten, idAdminSeed, in, ngThu)
			if st, _ := statusLoi(err); st != http.StatusInternalServerError {
				t.Errorf("ca %d %s: status %d (%v)", i, ten, st, err)
			}
		}
	}
	var v int32
	if err := m.pool.QueryRow(context.Background(), `SELECT version FROM platform.feature_flags WHERE name='ks_a'`).Scan(&v); err != nil || v != 1 {
		t.Fatalf("ks_a bị ghi: v=%d %v", v, err)
	}
}

func TestUpdate_DescriptionNull_GhiNULL(t *testing.T) {
	m := moiService(t)
	f, err := m.s.Update(context.Background(), "ks_a", idAdminSeed, SuaFlag{ExpectedVersion: 1, Description: Truong[string]{Co: true, Null: true}}, ngThu)
	if err != nil || f.Description != nil {
		t.Fatalf("%+v %v", f, err)
	}
}

func TestUpdate_KillSwitchDoi_Warn(t *testing.T) {
	m := moiService(t)
	if _, err := m.s.Update(context.Background(), "ks_kill", idAdminSeed, SuaFlag{ExpectedVersion: 1, Enabled: Truong[bool]{Co: true, V: false}}, ngThu); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(m.log.String(), `Kill switch flag \"ks_kill\" toggled to false by user `+idAdminSeed) {
		t.Fatalf("log %s", m.log.String())
	}
}

func TestDelete_Ok_PayloadVersionBeforeCong1(t *testing.T) {
	m := moiService(t)
	if err := m.s.Delete(context.Background(), "ks_b", idAdminSeed, ngThu); err != nil {
		t.Fatal(err)
	}
	if got := m.lay(1, 2*time.Second); len(got) != 1 || got[0] != `{"flagName":"ks_b","version":4,"action":"deleted"}` {
		t.Fatalf("pub %q", got)
	}
	if a := m.audit(t); len(a) != 1 || !strings.HasPrefix(a[0], "feature_flag.deleted|3|-|") {
		t.Fatalf("audit %q", a)
	}
}

func TestDelete_Vang_404KhongAudit(t *testing.T) {
	m := moiService(t)
	err := m.s.Delete(context.Background(), "khong_co", idAdminSeed, ngThu)
	if st, msg := statusLoi(err); st != http.StatusNotFound || msg != `Feature flag "khong_co" not found` {
		t.Fatalf("%d %q", st, msg)
	}
	if a := m.audit(t); len(a) != 0 {
		t.Errorf("audit %q", a)
	}
}

func TestGet_Vang_Nil(t *testing.T) {
	m := moiService(t)
	f, err := m.s.Get(context.Background(), "KS_A")
	if err != nil || f != nil {
		t.Fatalf("%+v %v", f, err)
	}
}

func TestGet_LoiPG_TraNull(t *testing.T) {
	m := moiService(t)
	f, err := m.s.Get(context.Background(), "a\x00b")
	if err != nil || f != nil {
		t.Fatalf("%+v %v", f, err)
	}
}

func TestList_SapTheoTen(t *testing.T) {
	m := moiService(t)
	ds, err := m.s.List(context.Background())
	if err != nil || len(ds) != 8 || ds[0].Name != "enable_review_images" || ds[7].Name != "new_search_algorithm" {
		t.Fatalf("%d %v", len(ds), err)
	}
}

func TestGhi_PublishLoi_500SauGhi(t *testing.T) {
	m := moiService(t)
	rdbLoi := goredis.NewClient(m.rdb.Options())
	t.Cleanup(func() { _ = rdbLoi.Close() })
	rdbLoi.AddHook(hookLoi{"publish"})
	m.s.iv = NewInvalidator(rdbLoi, kenhThu(t), nil)
	_, err := m.s.Create(context.Background(), idAdminSeed, TaoFlag{Name: "ks_moi"}, ngThu)
	if st, _ := statusLoi(err); st != http.StatusInternalServerError {
		t.Fatalf("status %d", st)
	}
	var n int
	_ = m.pool.QueryRow(context.Background(), `SELECT count(*) FROM platform.feature_flags WHERE name='ks_moi'`).Scan(&n)
	if n != 1 {
		t.Errorf("DB phải đã ghi: %d", n)
	}
	if a := m.audit(t); len(a) != 1 {
		t.Errorf("audit phải có: %q", a)
	}
}

func TestGhi_HDELLoi_VanThanhCong(t *testing.T) {
	m := moiService(t)
	rdbLoi := goredis.NewClient(m.rdb.Options())
	t.Cleanup(func() { _ = rdbLoi.Close() })
	rdbLoi.AddHook(hookLoi{"hdel"})
	kenh := kenhThu(t)
	lay := nghe(t, m.rdb, kenh)
	m.s.iv = NewInvalidator(rdbLoi, kenh, nil)
	if err := m.s.Delete(context.Background(), "ks_a", idAdminSeed, ngThu); err != nil {
		t.Fatal(err)
	}
	if got := lay(1, 2*time.Second); len(got) != 1 {
		t.Fatalf("pub %q", got)
	}
}

func TestUpdate_DuaCungVersion(t *testing.T) {
	m := moiService(t)
	for lan := 0; lan < 20; lan++ {
		if _, err := m.pool.Exec(context.Background(), `UPDATE platform.feature_flags SET version=1 WHERE name='ks_a'`); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		loi := make([]error, 2)
		for i := range 2 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, loi[i] = m.s.Update(context.Background(), "ks_a", idAdminSeed, SuaFlag{ExpectedVersion: 1, Rollout: Truong[int64]{Co: true, V: int64(i)}}, ngThu)
			}()
		}
		wg.Wait()
		ok, xd := 0, 0
		for _, e := range loi {
			switch {
			case e == nil:
				ok++
			case errors.Is(e, httpx.ErrConflict):
				xd++
			}
		}
		if ok != 1 || xd != 1 {
			t.Fatalf("lượt %d: %v", lan, loi)
		}
	}
	if got := m.lay(20, 3*time.Second); len(got) != 20 {
		t.Errorf("publish %d, muốn 20", len(got))
	}
	if a := m.audit(t); len(a) != 20 {
		t.Errorf("audit %d, muốn 20", len(a))
	}
}

func TestCreate_DuaTrungTen(t *testing.T) {
	m := moiService(t)
	for lan := 0; lan < 10; lan++ {
		if _, err := m.pool.Exec(context.Background(), `DELETE FROM platform.feature_flags WHERE name='ks_dua'`); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		loi := make([]error, 2)
		for i := range 2 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, loi[i] = m.s.Create(context.Background(), idAdminSeed, TaoFlag{Name: "ks_dua"}, ngThu)
			}()
		}
		wg.Wait()
		ok, n500 := 0, 0
		for _, e := range loi {
			if e == nil {
				ok++
			} else if st, _ := statusLoi(e); st == http.StatusInternalServerError {
				n500++
			}
		}
		if ok != 1 || n500 != 1 {
			t.Fatalf("lượt %d: %v", lan, loi)
		}
	}
}

func TestGet_KhongChamRedis(t *testing.T) {
	m := moiService(t)
	vet := testredis.GhiVet(m.rdb)
	f, err := m.s.Get(context.Background(), "ks_a")
	if err != nil || f == nil || f.Name != "ks_a" {
		t.Fatalf("Get: %+v %v", f, err)
	}
	if got := vet.Lay(); len(got) != 0 {
		t.Fatalf("ID-039: GET phát lệnh Redis %v", got)
	}
}
