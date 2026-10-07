package audit

// Integration của bước mask trong Bo.Ghi trên Postgres THẬT (database test của
// test/testdb, pool dựng bằng pg.New như production; spec SP2 §12.1 M6, §4.5,
// A36; hợp đồng 2b §2 Task 4). Skip khi -short (testdb).

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ddevtk/flash-sale-golang/internal/platform/platformdb"
)

// Cột new_value nhận bản ĐÃ mask. Ca user.registered ({"email"} như Task 8
// gửi) đọc lại đúng chữ; rồi MỌI ca của corpus mask-node.jsonl đi qua Bo.Ghi
// và cột new_value phải bằng chính raJSON của Node khi Postgres đọc nó thành
// jsonb (Prisma gửi đúng văn bản JSON.stringify đó, xem audit-nest.jsonl):
//   - raJSON Postgres từ chối (surrogate lẻ do maskValue cắt giữa cặp, escape
//     của U+0000): Nest mất dòng, Go cũng không có dòng và log đúng một warn
//     mang SQLSTATE như câu kiểm;
//   - raJSON "null" (ca gt-null): new_value NULL, như `cleanedNew ?? undefined`.
func TestBoGhi_MaskTruocKhiGhi(t *testing.T) {
	ds := docCorpusMask(t)
	pool := poolAudit(t, nil)
	b, buf := boThat(pool, nil)
	ctx := context.Background()

	b.Ghi(ctx, Muc{UserID: uidThu, Action: "user.registered", EntityType: "User", EntityID: uidThu,
		NewValue: json.RawMessage(`{"email":"nguy` + "\xe1\xbb\x85" + `n.van.a@flashsale.com"}`),
		Nguon:    Nguon{IP: "10.121.0.34", UserAgent: "ua", CorrelationID: "mask-registered"}})
	for _, c := range ds {
		b.Ghi(ctx, Muc{UserID: uidThu, Action: "thu.mask", EntityType: "User", EntityID: c.ID,
			NewValue: json.RawMessage(c.VaoJSON),
			Nguon:    Nguon{IP: "10.121.0.34", UserAgent: "ua", CorrelationID: "mask-" + c.ID}})
	}
	choXong(t, b)

	if d := docDong(t, pool, "WHERE correlation_id = 'mask-registered'"); len(d) != 1 || d[0].newValue == nil ||
		*d[0].newValue != `{"email": "ng***@flashsale.com"}` {
		t.Errorf("user.registered: dòng = %v, muốn new_value {\"email\": \"ng***@flashsale.com\"}", d)
	}

	var muonWarn []string
	soLech := 0
	for _, c := range ds {
		got := docDong(t, pool, "WHERE correlation_id = $1", "mask-"+c.ID)
		if c.RaJSON == "null" {
			if len(got) != 1 || got[0].newValue != nil {
				t.Errorf("%s: dòng = %v, muốn một dòng new_value NULL", c.ID, got)
				soLech++
			}
			continue
		}
		var muon string
		if err := pool.QueryRow(ctx, "SELECT $1::text::jsonb::text", c.RaJSON).Scan(&muon); err != nil {
			var pe *pgconn.PgError
			if !errors.As(err, &pe) {
				t.Fatalf("%s: câu kiểm lỗi không phải của Postgres: %v", c.ID, err)
			}
			muonWarn = append(muonWarn, "AuditLog write failed action=thu.mask sqlstate="+pe.Code)
			if len(got) != 0 {
				t.Errorf("%s: Postgres từ chối raJSON của Node (%s) mà Go vẫn có dòng %v", c.ID, pe.Code, got)
				soLech++
			}
			continue
		}
		if len(got) != 1 || got[0].newValue == nil || *got[0].newValue != muon {
			t.Errorf("%s: dòng = %v, muốn new_value %s", c.ID, got, muon)
			soLech++
		}
		if soLech >= 20 {
			t.Fatalf("dừng sau %d ca lệch", soLech)
		}
	}
	got := canhBao(t, buf)
	slices.Sort(got)
	slices.Sort(muonWarn)
	if !slices.Equal(got, muonWarn) {
		t.Errorf("warn = %q, muốn %q", got, muonWarn)
	}
	t.Logf("%d ca corpus, %d ca Postgres từ chối cả hai bên", len(ds), len(muonWarn))
}

// INSERT lỗi với entity_id là email (user.login.failed: trigger thử từ chối
// dòng và trích entity_id vào thông điệp) hay user_id không phải uuid (22P02
// trích nguyên user_id): chữ lỗi của Postgres chứa email — kiểm trực tiếp trên
// câu GhiAudit —, nhưng warn của Bo chỉ mang action và SQLSTATE, log không
// chứa email (spec SP2 §12.1 M6; minor Task 7 lát 2a). Trigger chỉ tạo trên
// database test schema_selftest_<12 hex> (hợp đồng 2b §0 "Postgres").
func TestBoGhi_WarnKhongLoGiaTri(t *testing.T) {
	pool := poolAudit(t, nil)
	ctx := context.Background()
	var ten string
	if err := pool.QueryRow(ctx, "SELECT current_database()").Scan(&ten); err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^schema_selftest_[0-9a-f]{12}$`).MatchString(ten) {
		t.Fatalf("database %q không phải database test: không tạo trigger", ten)
	}
	for _, cau := range []string{
		`CREATE FUNCTION platform.audit_thu_tu_choi() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  RAISE EXCEPTION 'tu choi dong audit: entity_id=%', NEW.entity_id;
END $$`,
		`CREATE TRIGGER audit_thu_tu_choi BEFORE INSERT ON platform.audit_logs FOR EACH ROW
  WHEN (NEW.action = 'user.login.failed') EXECUTE FUNCTION platform.audit_thu_tu_choi()`,
	} {
		if _, err := pool.Exec(ctx, cau); err != nil {
			t.Fatal(err)
		}
	}

	const email = "nguyen.van.bi.mat@flashsale.com"
	q := platformdb.New(pool)
	luc := time.Now().UTC().Truncate(time.Millisecond)
	if err := q.GhiAudit(ctx, platformdb.GhiAuditParams{Action: "user.login.failed", EntityType: "User",
		EntityID: email, CreatedAt: luc}); err == nil || !strings.Contains(err.Error(), email) {
		t.Fatalf("trigger: lỗi %v, muốn chữ lỗi chứa email (để test có nghĩa)", err)
	}
	uid := email
	if err := q.GhiAudit(ctx, platformdb.GhiAuditParams{UserID: &uid, Action: "user.refresh_token.reuse_detected",
		EntityType: "User", EntityID: email, CreatedAt: luc}); err == nil || !strings.Contains(err.Error(), email) {
		t.Fatalf("user_id: lỗi %v, muốn chữ lỗi 22P02 chứa email", err)
	}

	b, buf := boThat(pool, nil)
	ng := Nguon{IP: "10.121.0.35", UserAgent: "ua", CorrelationID: "corr-warn-gia-tri"}
	b.Ghi(ctx, Muc{Action: "user.login.failed", EntityType: "User", EntityID: email,
		NewValue: json.RawMessage(`{"ip":"10.121.0.35","reason":"wrong_password"}`), Nguon: ng})
	b.Ghi(ctx, Muc{UserID: email, Action: "user.refresh_token.reuse_detected", EntityType: "User", EntityID: email,
		NewValue: json.RawMessage(`{"sid":"s","reason":"missing_session"}`), Nguon: ng})
	choXong(t, b)

	got := canhBao(t, buf)
	slices.Sort(got)
	muon := []string{
		"AuditLog write failed action=user.login.failed sqlstate=P0001",
		"AuditLog write failed action=user.refresh_token.reuse_detected sqlstate=22P02",
	}
	if !slices.Equal(got, muon) {
		t.Errorf("warn = %q, muốn %q", got, muon)
	}
	if strings.Contains(buf.String(), "bi.mat") {
		t.Errorf("log lộ email:\n%s", buf.String())
	}
	if ds := docDong(t, pool, "WHERE correlation_id = 'corr-warn-gia-tri'"); len(ds) != 0 {
		t.Errorf("có %d dòng, muốn 0", len(ds))
	}
}
