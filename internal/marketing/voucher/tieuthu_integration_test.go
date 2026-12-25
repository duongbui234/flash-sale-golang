package voucher

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// tieuThu chạy TieuThu trong một tx rồi COMMIT; lỗi thì ROLLBACK như checkout.
func (k *khoMa) tieuThu(uid, nhom uuid.UUID, ma ...string) (KetQuaGiam, error) {
	k.t.Helper()
	var kq KetQuaGiam
	err := pgx.BeginFunc(context.Background(), k.pool, func(tx pgx.Tx) (err error) {
		kq, err = k.g.TieuThu(context.Background(), tx, uid, nhom, k.don(), ma)
		return err
	})
	return kq, err
}

func (k *khoMa) doc(sql string, args ...any) (s string) {
	k.t.Helper()
	if err := k.pool.QueryRow(context.Background(), sql, args...).Scan(&s); err != nil {
		k.t.Fatalf("%s: %v", sql, err)
	}
	return s
}

func (k *khoMa) coupon(code string) string {
	return k.doc(`SELECT concat_ws(' ', usage_count, version) FROM marketing.coupons WHERE code = $1`, code)
}

func muonLoi(t *testing.T, ten string, err error, ma, msg string) {
	t.Helper()
	if co := httpx.ThanLoiTu(err); co.Status != 409 || co.Code != ma || co.Msg != msg {
		t.Errorf("%s: %+v (%v), muốn 409 %s %q", ten, co, err, ma, msg)
	}
}

func TestTieuThu_DuBang(t *testing.T) {
	k := moKhoMa(t)
	k.ma("VC", maTuy{kind: "SHIPPING", giaTri: "10001", vi: "co"})
	k.ma("S2", maTuy{giaTri: "300", shop: &k.shop[1], vi: "co"})
	k.ma("NT", maTuy{loai: "PERCENTAGE", giaTri: "10", luot: 5, daDung: 4, vi: "co"})
	k.ma("S1", maTuy{giaTri: "200.5", shop: &k.shop[0]}) // chưa có trong ví: tự nhận
	k.ma("THUA", maTuy{vi: "co"})
	nhom := uuid.New()
	kq, err := k.tieuThu(k.uid, nhom, "VC", "", "S2", "NT", "S1")
	if err != nil || kq.TongGiam.String() != "30450.5" || len(kq.Chan) != 0 {
		t.Fatalf("%+v, %v", kq, err)
	}
	for code, muon := range map[string]string{"VC": "1 1", "S2": "1 1", "NT": "5 1", "S1": "1 1", "THUA": "0 0"} {
		if co := k.coupon(code); co != muon {
			t.Errorf("%s: lượt, version = %s, muốn %s", code, co, muon)
		}
	}
	if co := k.doc(`SELECT concat_ws(' ', count(*), count(*) FILTER (WHERE used_at = $1 AND order_group_id = $2), count(*) FILTER (WHERE used_at IS NULL AND order_group_id IS NULL))
		FROM marketing.voucher_wallets`, dongHoThu(), nhom); co != "5 4 1" {
		t.Errorf("ví: %s, muốn 5 dòng, 4 đã dùng cho nhóm, 1 còn nguyên", co)
	}
	// Nền tảng, từng shop theo thứ tự mã, rồi ship.
	muon := fmt.Sprintf("NT DISCOUNT - 19949.0000|S2 DISCOUNT %s 300.0000|S1 DISCOUNT %s 200.5000|VC SHIPPING - 10001.0000", k.shop[1], k.shop[0])
	if co := k.doc(`SELECT string_agg(concat_ws(' ', p.coupon_code, p.coupon_kind, coalesce(p.shop_id::text, '-'), p.discount_amount), '|' ORDER BY p.ctid)
		FROM marketing.payment_discounts p JOIN marketing.coupons c ON c.id = p.coupon_id AND c.code = p.coupon_code
		WHERE p.group_id = $1 AND p.created_at = $2`, nhom, dongHoThu()); co != muon {
		t.Errorf("payment_discounts\n co   %s\n muốn %s", co, muon)
	}
}

func TestTieuThu_BiChan(t *testing.T) {
	k := moKhoMa(t)
	k.ma("TAT", maTuy{tat: true, vi: "co"})
	k.ma("NT", maTuy{vi: "co"})
	_, err := k.tieuThu(k.uid, uuid.New(), "NT", "TAT", "VANG")
	muonLoi(t, "hai mã không dùng được", err, "VOUCHER_STACKING_VIOLATION", "TAT: Voucher đã bị tắt; Voucher VANG không tồn tại")
	if co := k.coupon("NT"); co != "0 0" {
		t.Errorf("bị chặn mà NT đã trừ lượt: %s", co)
	}
}

// Mã lặp (couponCodes và couponCode cùng một mã): version đọc trước cả hai lượt
// trừ, nên lượt hai thua (NB-131).
func TestTieuThu_MaLap_409(t *testing.T) {
	k := moKhoMa(t)
	k.ma("NT", maTuy{vi: "co"})
	_, err := k.tieuThu(k.uid, uuid.New(), "NT", "NT")
	muonLoi(t, "mã lặp", err, "VOUCHER_EXHAUSTED", "Voucher NT đã hết lượt hoặc bị tắt")
	if co := k.coupon("NT"); co != "0 0" {
		t.Errorf("rollback mà còn trừ lượt: %s", co)
	}
}

// ID-044: ví tự nhận nằm trong tx, đặt hàng hỏng thì mất theo.
func TestTieuThu_NhanTrongTx_RollbackMatVi(t *testing.T) {
	k := moKhoMa(t)
	k.ma("NT", maTuy{})
	err := pgx.BeginFunc(context.Background(), k.pool, func(tx pgx.Tx) error {
		if _, err := k.g.TieuThu(context.Background(), tx, k.uid, uuid.New(), k.don(), []string{"NT"}); err != nil {
			return err
		}
		return pgx.ErrTxClosed // bước sau của checkout hỏng
	})
	if err != pgx.ErrTxClosed || k.soVi() != 0 || k.coupon("NT") != "0 0" {
		t.Errorf("%v: %d ví, coupon %s", err, k.soVi(), k.coupon("NT"))
	}
}

func TestTieuThu_LuotCuoi_HaiNguoi(t *testing.T) {
	k := moKhoMa(t)
	ban := uuid.New()
	k.chay(`INSERT INTO iam.users (id, email, password, updated_at) VALUES ($1, 'ban@test', '!', now())`, ban)
	for vong := range 20 {
		code := fmt.Sprintf("CUOI%d", vong)
		k.ma(code, maTuy{luot: 5, daDung: 4})
		loi := make([]error, 2)
		var wg sync.WaitGroup
		for i, uid := range []uuid.UUID{k.uid, ban} {
			wg.Go(func() { _, loi[i] = k.tieuThu(uid, uuid.New(), code) })
		}
		wg.Wait()
		if (loi[0] == nil) == (loi[1] == nil) {
			t.Fatalf("vòng %d: %v, %v; muốn đúng một người được", vong, loi[0], loi[1])
		}
		for _, err := range loi {
			if err != nil && httpx.ThanLoiTu(err).Status != 409 {
				t.Fatalf("vòng %d: %v", vong, err)
			}
		}
		if co := k.coupon(code); co != "5 1" {
			t.Fatalf("vòng %d: lượt, version = %s", vong, co)
		}
	}
	if n := k.soVi(); n != 20 {
		t.Errorf("%d ví, muốn 20 (người thua không giữ ví)", n)
	}
}

// Ví bị dùng ở nơi khác giữa lúc kiểm và lúc đánh dấu.
func TestTieuThu_ViDungGiuaChung(t *testing.T) {
	k, ctx := moKhoMa(t), context.Background()
	k.ma("NT", maTuy{vi: "co"})
	khac, err := k.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = khac.Rollback(ctx) }() // không để pool.Close chờ mãi khi test dừng giữa chừng
	if _, err := khac.Exec(ctx, `UPDATE marketing.voucher_wallets SET used_at = now()`); err != nil {
		t.Fatal(err)
	}
	xong := make(chan error, 1)
	go func() { _, err := k.tieuThu(k.uid, uuid.New(), "NT"); xong <- err }()
	for han := time.Now().Add(10 * time.Second); k.doc(`SELECT count(*)::text FROM pg_stat_activity
		WHERE datname = current_database() AND wait_event_type = 'Lock'`) == "0"; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(han) {
			t.Fatal("TieuThu không chờ khoá ví")
		}
	}
	if err := khac.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	muonLoi(t, "ví đã dùng", <-xong, "VOUCHER_ALREADY_USED", "Voucher NT đã dùng")
	if co := k.coupon("NT"); co != "0 0" {
		t.Errorf("rollback mà còn trừ lượt: %s", co)
	}
}

// Trả lượt theo từng dòng payment_discounts; ví của người khác và của nhóm khác giữ
// nguyên. Version của mã không đổi.
func TestNha(t *testing.T) {
	k, ctx := moKhoMa(t), context.Background()
	for _, ma := range []string{"A", "B", "NGOAI"} {
		k.ma(ma, maTuy{vi: "co"})
	}
	nhom, khac := uuid.New(), uuid.New()
	if _, err := k.tieuThu(k.uid, nhom, "A"); err != nil {
		t.Fatal(err)
	}
	if _, err := k.tieuThu(k.uid, khac, "NGOAI"); err != nil {
		t.Fatal(err)
	}
	k.chay(`UPDATE marketing.coupons SET usage_count = 7 WHERE code = 'B'`)
	k.chay(`UPDATE marketing.voucher_wallets w SET used_at = now(), order_group_id = $1 FROM marketing.coupons c WHERE c.id = w.coupon_id AND c.code = 'B'`, nhom)
	k.chay(`INSERT INTO marketing.payment_discounts (group_id, coupon_id, coupon_code, coupon_kind, discount_amount)
		SELECT $1, id, code, 'DISCOUNT', 1 FROM marketing.coupons, generate_series(1, 2) WHERE code = 'B'`, nhom)
	ban := uuid.New()
	k.chay(`INSERT INTO iam.users (id, email, password, updated_at) VALUES ($1, 'ban@test', '!', now())`, ban)
	k.chay(`INSERT INTO marketing.voucher_wallets (user_id, coupon_id, used_at, order_group_id, expires_at) SELECT $1, id, now(), $2, now() FROM marketing.coupons WHERE code = 'A'`, ban, nhom)

	nha := func(n uuid.UUID) error {
		return pgx.BeginFunc(ctx, k.pool, func(tx pgx.Tx) error { return k.g.Nha(ctx, tx, n, k.uid) })
	}
	if err := nha(nhom); err != nil {
		t.Fatal(err)
	}
	if err := nha(uuid.New()); err != nil {
		t.Errorf("nhóm không mã: %v", err)
	}
	for code, muon := range map[string]string{"A": "0 1", "B": "5 0", "NGOAI": "1 1"} {
		if co := k.coupon(code); co != muon {
			t.Errorf("%s: lượt, version = %s, muốn %s", code, co, muon)
		}
	}
	if co := k.doc(`SELECT string_agg(concat_ws(' ', c.code, w.user_id = $1, w.used_at IS NULL, w.order_group_id IS NULL), '|' ORDER BY c.code, w.user_id = $1)
		FROM marketing.voucher_wallets w JOIN marketing.coupons c ON c.id = w.coupon_id`, k.uid); co != "A f f f|A t t t|B t t t|NGOAI t f f" {
		t.Errorf("ví: %s", co)
	}
	if co := k.doc(`SELECT (updated_at = $1)::text FROM marketing.coupons WHERE code = 'A'`, dongHoThu()); co != "true" {
		t.Error("updated_at của mã không theo đồng hồ app")
	}
}
