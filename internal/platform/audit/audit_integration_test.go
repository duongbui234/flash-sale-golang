package audit

// Integration của bộ ghi audit trên Postgres THẬT (spec SP2 §4.4, §4.5, A36;
// hợp đồng 2a §2 Task 7): database trắng riêng của test (test/testdb) dựng từ
// db/schema.sql, pool dựng bằng CHÍNH pg.New của production. Mốc so sánh là
// corpus testdata/audit-nest.jsonl do scripts/probe/p-audit-sql.mjs sinh từ
// AuditService.log THẬT của Nest: cùng byte request ⇒ cùng dòng. `make
// test-int` phủ ./internal/...; skip khi -short (testdb).

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

// poolAudit: database trắng có schema; thamSo thêm vào URL của pool (vd.
// pool_max_conns của pgxpool).
func poolAudit(t *testing.T, thamSo url.Values) *pgxpool.Pool {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	u, err := url.Parse(db.URL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	for k, v := range thamSo {
		q[k] = v
	}
	u.RawQuery = q.Encode()
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: u.String()})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	// Đăng ký SAU cleanup DROP của testdb ⇒ chạy TRƯỚC nó: đóng pool rồi mới xoá DB.
	t.Cleanup(pool.Close)
	return pool
}

// boThat: Bo trên pool thật, log JSON vào bộ đệm. now nil ⇒ đồng hồ thật.
func boThat(pool *pgxpool.Pool, now func() time.Time) (*Bo, *bytes.Buffer) {
	var buf bytes.Buffer
	return New(pool, now, slog.New(slog.NewJSONHandler(&buf, nil))), &buf
}

// dongDB là một dòng platform.audit_logs đọc lại, mọi cột trừ id; con trỏ nil
// là NULL. jsonb đọc dạng text của PG (đã chuẩn hoá). createdAt là giờ treo
// tường của cột timestamp(3) (pgx quét ra UTC).
type dongDB struct {
	userID, oldValue, newValue, ip, ua, corr *string
	action, entityType, entityID             string
	createdAt                                time.Time
}

func (d dongDB) String() string {
	s := func(p *string) string {
		if p == nil {
			return "NULL"
		}
		return strconv.Quote(*p)
	}
	return fmt.Sprintf("{user_id %s, action %q, entity_type %q, entity_id %q, old_value %s, new_value %s, ip %s, ua %s, corr %s, created_at %s}",
		s(d.userID), d.action, d.entityType, d.entityID, s(d.oldValue), s(d.newValue), s(d.ip), s(d.ua), s(d.corr),
		d.createdAt.Format(time.RFC3339Nano))
}

func bangDong(a, b dongDB) bool {
	eq := func(x, y *string) bool { return (x == nil) == (y == nil) && (x == nil || *x == *y) }
	return eq(a.userID, b.userID) && eq(a.oldValue, b.oldValue) && eq(a.newValue, b.newValue) && eq(a.ip, b.ip) &&
		eq(a.ua, b.ua) && eq(a.corr, b.corr) && a.action == b.action && a.entityType == b.entityType &&
		a.entityID == b.entityID && a.createdAt.Equal(b.createdAt)
}

func docDong(t *testing.T, pool *pgxpool.Pool, where string, args ...any) []dongDB {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT user_id::text, action, entity_type, entity_id, old_value::text,
		new_value::text, ip_address, user_agent, correlation_id, created_at FROM platform.audit_logs `+where+` ORDER BY id`, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ds []dongDB
	for rows.Next() {
		var d dongDB
		if err := rows.Scan(&d.userID, &d.action, &d.entityType, &d.entityID, &d.oldValue, &d.newValue, &d.ip, &d.ua,
			&d.corr, &d.createdAt); err != nil {
			t.Fatal(err)
		}
		ds = append(ds, d)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return ds
}

// Cùng byte request ⇒ cùng dòng audit với Nest. Với mỗi ca của corpus
// (AuditService.log THẬT trên Express của Nest, Prisma THẬT):
//   - Go: request thô qua server HTTP thật của Go, middleware.CorrelationID,
//     handler gọi Ghi với Nguon = NguonTu(r); đồng hồ giả = mốc của Nest cộng
//     0,999999 ms ở +07 (Go phải đổi sang UTC và cắt về ms: cột timestamp(3)
//     tự làm tròn .999999999 lên giây sau);
//   - Nest: câu Prisma nguyên văn với đúng tham số trên dây (chuỗi, kiểu do PG
//     suy như node-pg — simple protocol của pgx);
//   - hai dòng trùng mọi cột trừ id. Riêng user_id không phải uuid: hai bên
//     cùng lỗi 22P02, không dòng nào; Go nuốt lỗi và log đúng một warn.
//
// Corpus phủ: ba action của 2a; user_agent vắng ⇒ 'unknown', rỗng giữ rỗng,
// hai dòng (dòng đầu thắng, kể cả rỗng), khoảng trắng hai đầu, byte ≥ 0x80;
// XFF hai dòng, XFF và X-Correlation-ID có byte ≥ 0x80 (latin1); user_id hoa,
// {}, không gạch nối (PG chuẩn hoá), không phải uuid, vắng (câu 8 cột).
func TestBoGhi_KhopNestTheoCorpus(t *testing.T) {
	ds := docCorpusNest(t)
	pool := poolAudit(t, nil)
	ict := time.FixedZone("ICT", 7*3600)
	now := func() time.Time { return time.UnixMilli(ds[0].DongHoMs).Add(999999).In(ict) }
	b, buf := boThat(pool, now)

	srv := httptest.NewServer(middleware.CorrelationID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i, err := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/api/v1/thu/"))
		if err != nil || i < 0 || i >= len(ds) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		m := ds[i].Muc
		uid := ""
		if m.UserID != nil {
			uid = *m.UserID
		}
		b.Ghi(r.Context(), Muc{UserID: uid, Action: m.Action, EntityType: m.EntityType, EntityID: m.EntityID,
			NewValue: json.RawMessage(m.NewValueJSON), Nguon: NguonTu(r)})
		w.WriteHeader(http.StatusCreated)
	})))
	defer srv.Close()

	theoCa := map[string]caNest{}
	for _, c := range ds {
		theoCa[c.Ca] = c
		if c.DongHoMs != ds[0].DongHoMs {
			t.Fatalf("%s: dongHoMs %d khác ca đầu", c.Ca, c.DongHoMs)
		}
		byteYC, err := base64.StdEncoding.DecodeString(c.YeuCau)
		if err != nil {
			t.Fatal(err)
		}
		if st := guiTho(t, srv, byteYC); st != http.StatusCreated {
			t.Fatalf("%s: status %d, muốn 201", c.Ca, st)
		}
	}
	choXong(t, b)

	ctx := context.Background()
	for _, c := range ds {
		args := []any{pgx.QueryExecModeSimpleProtocol}
		for _, v := range c.ThamSo {
			args = append(args, v)
		}
		cot := make([]any, 11)
		for i := range cot {
			cot[i] = new(any)
		}
		errNest := pool.QueryRow(ctx, c.SQL, args...).Scan(cot...)
		got := docDong(t, pool, "WHERE correlation_id = $1", c.Nguon.CorrelationID)
		if c.Ca == "uid-khong-phai-uuid" {
			var pe *pgconn.PgError
			if !errors.As(errNest, &pe) || pe.Code != "22P02" {
				t.Errorf("%s: câu Prisma lỗi %v, muốn 22P02", c.Ca, errNest)
			}
			if len(got) != 0 {
				t.Errorf("%s: có %d dòng, muốn 0", c.Ca, len(got))
			}
			continue
		}
		if errNest != nil {
			t.Errorf("%s: câu Prisma: %v", c.Ca, errNest)
			continue
		}
		if len(got) != 2 || !bangDong(got[0], got[1]) {
			t.Errorf("%s: dòng (Go, Nest) = %v, muốn hai dòng trùng mọi cột trừ id", c.Ca, got)
		}
	}
	muonWarn := []string{"AuditLog write failed action=" + theoCa["uid-khong-phai-uuid"].Muc.Action + " sqlstate=22P02"}
	if w := canhBao(t, buf); !slices.Equal(w, muonWarn) {
		t.Errorf("warn = %q, muốn %q", w, muonWarn)
	}
	if strings.Contains(buf.String(), "khong-phai-uuid") {
		t.Errorf("warn lộ user_id: %s", buf.String())
	}
	if n := strings.Count(buf.String(), "\n"); n != 1 {
		t.Errorf("có %d dòng log, muốn 1:\n%s", n, buf.String())
	}

	// Vài ô cụ thể, để đọc test thấy luật mà không cần mở corpus.
	o := func(ca string) dongDB {
		ds := docDong(t, pool, "WHERE correlation_id = $1", theoCa[ca].Nguon.CorrelationID)
		if len(ds) == 0 {
			t.Fatalf("%s: không có dòng", ca)
		}
		return ds[0]
	}
	s := func(p *string) string {
		if p == nil {
			return "<NULL>"
		}
		return *p
	}
	createdAt := time.Date(2026, 10, 5, 3, 20, 30, 999000000, time.UTC)
	for _, k := range []struct{ ca, cot, got, muon string }{
		{"refreshed", "new_value", s(o("refreshed").newValue), `{"sid": "0f8b4c2e-3d1a-4b6f-9e2d-7a5c1b3e9f00"}`},
		{"reuse-token", "new_value", s(o("reuse-token").newValue),
			`{"sid": "0f8b4c2e-3d1a-4b6f-9e2d-7a5c1b3e9f00", "reason": "refresh_token_reuse_detected"}`},
		{"refreshed", "old_value", s(o("refreshed").oldValue), "<NULL>"},
		{"refreshed", "ip_address", s(o("refreshed").ip), "10.121.0.1"},
		{"xff-hai-dong", "ip_address", s(o("xff-hai-dong").ip), "10.121.0.200"},
		{"xff-byte-cao", "ip_address", s(o("xff-byte-cao").ip), "10.121.\xc3\xa9.\xc3\xbf"},
		{"corr-byte-cao", "correlation_id", s(o("corr-byte-cao").corr), "audit-thu-corr-byte-cao-\xc3\xa9\xc3\xbf"},
		{"ua-vang", "user_agent", s(o("ua-vang").ua), "unknown"},
		{"ua-rong", "user_agent", s(o("ua-rong").ua), ""},
		{"ua-hai-dong", "user_agent", s(o("ua-hai-dong").ua), "a"},
		{"ua-hai-dong-dau-rong", "user_agent", s(o("ua-hai-dong-dau-rong").ua), ""},
		{"ua-khoang-trang", "user_agent", s(o("ua-khoang-trang").ua), "a b"},
		{"ua-byte-cao", "user_agent", s(o("ua-byte-cao").ua), "x\xc2\x80y\xc3\xbf \xc3\x83\xc2\xa9"},
		{"uid-hoa", "user_id", s(o("uid-hoa").userID), uidThu},
		{"uid-ngoac", "user_id", s(o("uid-ngoac").userID), uidThu},
		{"uid-khong-gach", "user_id", s(o("uid-khong-gach").userID), uidThu},
		{"uid-khong-gach", "entity_id", o("uid-khong-gach").entityID, "5b2c0000000070008000000004994100"},
		{"uid-vang", "user_id", s(o("uid-vang").userID), "<NULL>"},
		{"logout", "created_at", o("logout").createdAt.Format(time.RFC3339Nano), createdAt.Format(time.RFC3339Nano)},
	} {
		if k.got != k.muon {
			t.Errorf("%s: %s = %q, muốn %q", k.ca, k.cot, k.got, k.muon)
		}
	}
}

// Lỗi INSERT bị nuốt, mỗi lần đúng một warn `AuditLog write failed` mang
// action và SQLSTATE (không chữ lỗi của pgx); lần ghi hợp lệ cùng lượt vẫn vào
// DB; Cho trả nil. Lỗi: user_id không phải uuid (22P02 — refresh với `sub` lạ
// ghi audit reuse sau GETDEL), pool đã đóng (DB sập, SQLSTATE rỗng, nhãn loai
// là kiểu lỗi "closed pool" của puddle: *errors.errorString). new_value
// không phải JSON thì MaskPiiDeep từ chối trước khi INSERT: warn `AuditLog mask
// failed`, dòng vẫn ghi với new_value NULL (không bao giờ ghi bản chưa mask).
func TestBoGhi_DBThat_LoiNuotVaCanhBao(t *testing.T) {
	pool := poolAudit(t, nil)
	b, buf := boThat(pool, nil)
	ng := Nguon{IP: "10.121.0.30", UserAgent: "ua", CorrelationID: "corr-loi"}
	b.Ghi(context.Background(), Muc{UserID: "abc", Action: "user.refresh_token.reuse_detected", EntityType: "User",
		EntityID: "abc", NewValue: json.RawMessage(`{"sid":"s","reason":"missing_session"}`), Nguon: ng})
	b.Ghi(context.Background(), Muc{UserID: uidThu, Action: "user.logout", EntityType: "User", EntityID: uidThu,
		NewValue: json.RawMessage(`{"sid":`), Nguon: ng})
	b.Ghi(context.Background(), Muc{UserID: uidThu, Action: "user.logout", EntityType: "User", EntityID: uidThu,
		NewValue: json.RawMessage(`{"sid":"s"}`), Nguon: ng})
	choXong(t, b)

	got := canhBao(t, buf)
	slices.Sort(got)
	muon := []string{
		"AuditLog mask failed action=user.logout loi=audit: new_value không phải JSON",
		"AuditLog write failed action=user.refresh_token.reuse_detected sqlstate=22P02",
	}
	if !slices.Equal(got, muon) {
		t.Errorf("warn = %q, muốn %q", got, muon)
	}
	if strings.Contains(buf.String(), `"abc"`) {
		t.Errorf("warn lộ user_id: %s", buf.String())
	}
	ds := docDong(t, pool, "WHERE correlation_id = 'corr-loi'")
	var nv []string
	for _, d := range ds {
		if d.newValue == nil {
			nv = append(nv, "<NULL>")
		} else {
			nv = append(nv, *d.newValue)
		}
	}
	slices.Sort(nv)
	if !slices.Equal(nv, []string{"<NULL>", `{"sid": "s"}`}) {
		t.Errorf("new_value của các dòng = %q, muốn [<NULL> {\"sid\": \"s\"}]", nv)
	}

	pool.Close()
	b2, buf2 := boThat(pool, nil)
	b2.Ghi(context.Background(), Muc{UserID: uidThu, Action: "user.logout", Nguon: ng})
	choXong(t, b2)
	const muonDong = "AuditLog write failed action=user.logout sqlstate= loai=*errors.errorString"
	if got := canhBao(t, buf2); len(got) != 1 || got[0] != muonDong {
		t.Errorf("pool đã đóng: warn = %q, muốn [%s]", got, muonDong)
	}
}

// Pool cạn (kết nối duy nhất bị giữ): lần ghi chờ tới hết hạn của nó (hạn 5 s
// bọc cả lấy kết nối; test rút còn 300 ms) rồi log warn mang nhãn loai=het_han
// và nuốt; Cho trả sau khoảng đó. Nhả kết nối ⇒ lần ghi sau vào DB.
func TestBoGhi_DBThat_PoolCan_HetHan(t *testing.T) {
	pool := poolAudit(t, url.Values{"pool_max_conns": {"1"}})
	giu, err := pool.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var mot sync.Once
	nha := func() { mot.Do(giu.Release) }
	t.Cleanup(nha)

	b, buf := boThat(pool, nil)
	b.han = 300 * time.Millisecond
	ng := Nguon{IP: "10.121.0.31", UserAgent: "ua", CorrelationID: "corr-pool-can"}
	_, troi := trongTran(t, 3*time.Second, func() struct{} {
		b.Ghi(context.Background(), Muc{UserID: uidThu, Action: "user.logout", Nguon: ng})
		choXong(t, b)
		return struct{}{}
	})
	const muonHetHan = "AuditLog write failed action=user.logout sqlstate= loai=het_han"
	if got := canhBao(t, buf); len(got) != 1 || got[0] != muonHetHan {
		t.Errorf("warn = %q, muốn [%s]", got, muonHetHan)
	}
	if troi < b.han || troi > 2*time.Second {
		t.Errorf("Cho trả sau %v, muốn khoảng %v", troi, b.han)
	}

	nha()
	b.Ghi(context.Background(), Muc{UserID: uidThu, Action: "user.token.refreshed", Nguon: ng})
	choXong(t, b)
	if ds := docDong(t, pool, "WHERE correlation_id = 'corr-pool-can'"); len(ds) != 1 || ds[0].action != "user.token.refreshed" {
		t.Errorf("dòng = %v, muốn đúng một dòng user.token.refreshed", ds)
	}
}

// Cho chờ hết: 40 lần Ghi từ 40 goroutine (pool thật, nhiều kết nối song
// song); ngay khi Cho trả nil thì đủ 40 dòng, không cần chờ thêm.
func TestBoCho_DBThat_ChoHet(t *testing.T) {
	pool := poolAudit(t, nil)
	b, buf := boThat(pool, nil)
	const n = 40
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b.Ghi(context.Background(), Muc{UserID: uidThu, Action: "user.token.refreshed", EntityType: "User",
				EntityID: uidThu, NewValue: json.RawMessage(`{"sid":"s` + strconv.Itoa(i) + `"}`),
				Nguon: Nguon{IP: "10.121.0.32", UserAgent: "ua", CorrelationID: "corr-cho-het"}})
		}()
	}
	wg.Wait()
	choXong(t, b)
	if ds := docDong(t, pool, "WHERE correlation_id = 'corr-cho-het'"); len(ds) != n {
		t.Errorf("ngay sau Cho có %d dòng, muốn %d", len(ds), n)
	}
	if buf.Len() != 0 {
		t.Errorf("có log: %s", buf.String())
	}
}

// Đồng hồ thật (now nil ⇒ clock.NowUTC): created_at trong khoảng chạy, chẵn
// mili giây. user_id "" và new_value nil ⇒ NULL; ip, user_agent, correlation
// rỗng ⇒ chuỗi rỗng, không NULL.
func TestBoGhi_DBThat_DongHoThatVaRong(t *testing.T) {
	pool := poolAudit(t, nil)
	b, buf := boThat(pool, nil)
	truoc := time.Now().UTC().Truncate(time.Millisecond)
	b.Ghi(context.Background(), Muc{Action: "user.login.failed", EntityType: "User", EntityID: "ai@flashsale.com"})
	choXong(t, b)
	sau := time.Now().UTC()
	ds := docDong(t, pool, "WHERE action = 'user.login.failed'")
	if buf.Len() != 0 || len(ds) != 1 {
		t.Fatalf("%d dòng, log %q", len(ds), buf.String())
	}
	d := ds[0]
	rong := ""
	muon := dongDB{action: "user.login.failed", entityType: "User", entityID: "ai@flashsale.com", ip: &rong, ua: &rong,
		corr: &rong, createdAt: d.createdAt}
	if !bangDong(d, muon) {
		t.Errorf("dòng = %v, muốn %v", d, muon)
	}
	if c := d.createdAt; c.Before(truoc) || c.After(sau) || c.Nanosecond()%int(time.Millisecond) != 0 {
		t.Errorf("created_at = %v, muốn trong [%v, %v] và chẵn mili giây", c, truoc, sau)
	}
}
