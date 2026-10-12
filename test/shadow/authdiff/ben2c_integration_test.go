package authdiff

import (
	"context"
	"testing"

	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

// UserTheoID và AuditAnDanh của hai bên (lát 2c, spec SP2 §13.4.4 "Dump mỗi
// bước"; hợp đồng 2c §2 Task 10) trên database test thật: nạn nhân đọc THEO id
// (DocUserTheoID, có phone, avatar), dấu «matkhau» thay bằng mật khẩu của
// lượt; audit user.anonymized đọc theo entity_id = userId thô (DocAuditAnDanh),
// đúng thứ tự ghi, không lẫn entity_id khác hay action khác. Skip khi -short.
func TestBen_NanNhanVaAuditAnDanh(t *testing.T) {
	pool := moDBThuAuth(t)
	ctx := context.Background()
	const mk = "P0123456789abcdef0123456789abcdef1"
	if err := DatMatKhauSeed(ctx, pool, mk, 4); err != nil {
		t.Fatal(err)
	}
	const id = "5b2c0000-0000-7000-8000-00000000b007"
	if _, err := pool.Exec(ctx, `INSERT INTO platform.audit_logs (user_id, action, entity_type, entity_id, new_value, created_at)
		VALUES ($1::uuid, 'user.anonymized', 'User', '{'||$1||'}', '{"n":1}', '2026-10-05 06:00:01.000'),
		       ($1::uuid, 'user.anonymized', 'User', $1, '{"n":2}', '2026-10-05 06:00:02.000'),
		       ($1::uuid, 'auth.login', 'User', '{'||$1||'}', NULL, '2026-10-05 06:00:03.000'),
		       ($1::uuid, 'user.anonymized', 'User', '{'||$1||'}', '{"n":3}', '2026-10-05 06:00:04.000')`, id); err != nil {
		t.Fatal(err)
	}
	for _, b := range []Ben{&BenNest{Pool: pool, MatKhau: mk}, &BenGo{Pool: pool, MatKhau: mk}} {
		ds, err := b.UserTheoID(ctx, id, DauMatKhau)
		if err != nil || len(ds) != 1 || ds[0].Email != "sp2-anon-007@flashsale.test" || ds[0].Phone == nil ||
			*ds[0].Phone != "0900000007" || ds[0].MatKhau != (MatKhauChuan{PhienBan: "2b", Cost: 4, KhopMatKhauThu: true,
			Khop72Dau: true}) {
			t.Errorf("%T.UserTheoID(b007, «matkhau») = %+v, %v", b, ds, err)
		}
		ad, err := b.AuditAnDanh(ctx, "{"+id+"}")
		if err != nil || len(ad) != 2 || string(ad[0].NewValue) != `{"n": 1}` || string(ad[1].NewValue) != `{"n": 3}` ||
			ad[0].EntityID != "{"+id+"}" || ad[0].CorrelationID != nil {
			t.Errorf("%T.AuditAnDanh({b007}) = %+v, %v", b, ad, err)
		}
		if ad, err := b.AuditAnDanh(ctx, uuidDichAnon); err != nil || len(ad) != 0 {
			t.Errorf("%T.AuditAnDanh(dead) = %d dòng, %v; muốn 0", b, len(ad), err)
		}
	}
}

// BenGo.Xoa của lát 2c đặt lại database của G như datLaiDB của app offline sau
// Task 9: xoá trigger/function thử của bước auditLoi (thu_2c_audit_loi) và xoá
// sạch platform.audit_logs — audit anonymize đọc theo (action, entity_id), dòng
// của cặp trước không được lẫn (spec SP2 §13.4). Skip khi -short.
func TestBenGo_Xoa_XoaAuditNhuAppOffline(t *testing.T) {
	rdb := testredis.DB15(t)
	pool := moDBThuAuth(t)
	ctx := context.Background()
	for _, cau := range []string{
		`INSERT INTO platform.audit_logs (action, entity_type, entity_id, created_at)
		   VALUES ('user.anonymized', 'User', 'x', now()), ('auth.login', 'User', 'y', now())`,
		`CREATE FUNCTION public.thu_2c_audit_loi() RETURNS trigger LANGUAGE plpgsql
		   AS $$ BEGIN RAISE EXCEPTION 'thu 2c: audit loi'; END $$`,
		`CREATE TRIGGER thu_2c_audit_loi BEFORE INSERT ON platform.audit_logs
		   FOR EACH ROW EXECUTE FUNCTION public.thu_2c_audit_loi()`,
	} {
		if _, err := pool.Exec(ctx, cau); err != nil {
			t.Fatalf("%s: %v", cau, err)
		}
	}
	g := &BenGo{Redis: rdb, Pool: pool, MatKhau: "P0123456789abcdef0123456789abcdef1",
		DatHang:  func(u, h []string) {},
		LayVet:   func() [][]string { return nil },
		ChoAudit: func(context.Context) error { return nil },
	}
	if err := g.Xoa(ctx); err != nil {
		t.Fatal(err)
	}
	if n := demDong(t, pool, "SELECT count(*) FROM platform.audit_logs"); n != 0 {
		t.Errorf("sau Xoa còn %d dòng audit, muốn 0", n)
	}
	if n := demDong(t, pool, "SELECT count(*) FROM pg_trigger WHERE tgname = 'thu_2c_audit_loi'") +
		demDong(t, pool, "SELECT count(*) FROM pg_proc WHERE proname = 'thu_2c_audit_loi'"); n != 0 {
		t.Errorf("trigger/function thử của auditLoi còn %d", n)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO platform.audit_logs (action, entity_type, entity_id, created_at)
		VALUES ('user.anonymized', 'User', 'z', now())`); err != nil {
		t.Errorf("INSERT audit sau Xoa: %v (trigger thử còn?)", err)
	}
}
