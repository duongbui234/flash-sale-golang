package refund

// Integration test trên Postgres THẬT (database trắng dựng từ db/schema.sql,
// test/testdb); skip khi -short.

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/trading/internal/tradingdb"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

const msGoc int64 = 1794625445678

type kho struct {
	t    *testing.T
	pool *pgxpool.Pool
	s    *service
	shop uuid.UUID
	seq  int
}

func moKho(t *testing.T) *kho {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	t.Cleanup(pool.Close)
	k := &kho{t: t, pool: pool, shop: uuid.New(), s: &service{q: tradingdb.New(pool), dong: &storeDong{db: pool}}}
	k.chay(`INSERT INTO catalog.shops (id, owner_id, name, status, deleted, updated_at)
		VALUES ($1, $2, 'Shop hoàn', 1, 0, '2026-09-19 09:00:00')`, k.shop, k.nguoi())
	return k
}

func (k *kho) chay(sql string, args ...any) {
	k.t.Helper()
	if _, err := k.pool.Exec(context.Background(), sql, args...); err != nil {
		k.t.Fatalf("%s: %v", sql, err)
	}
}

func (k *kho) nguoi() uuid.UUID {
	k.t.Helper()
	id := uuid.New()
	k.chay(`INSERT INTO iam.users (id, email, password, name, updated_at) VALUES ($1, $2, '!khong-dang-nhap', 'Người mua', '2026-09-19 09:00:00')`,
		id, id.String()+"@refund.test")
	return id
}

// yeuCau chèn một đơn DELIVERED (nhom nil ⇒ đơn không nhóm) kèm một yêu cầu
// hoàn PENDING lúc msGoc.
func (k *kho) yeuCau(uid uuid.UUID, nhom, payment *uuid.UUID) (yc, don uuid.UUID) {
	k.t.Helper()
	k.seq++
	luc := time.UnixMilli(msGoc).UTC()
	yc, don = uuid.New(), uuid.New()
	k.chay(`INSERT INTO trading.orders (id, order_number, group_id, user_id, shop_id, shop_name, sub_total, total_price, shipping_address, status, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, 'Shop hoàn', 100000, 100000, '{}', 'DELIVERED', $6, $6)`, don, fmt.Sprintf("ORD-%d", k.seq), nhom, uid, k.shop, luc)
	k.chay(`INSERT INTO trading.order_items (order_id, sku_id, sku_info, price, quantity) VALUES ($1, $2, '{"name":"Áo"}', 100000, 1)`, don, uuid.New())
	k.chay(`INSERT INTO trading.refund_requests (id, order_id, user_id, reason_code, reason_text, payment_id, created_at)
		VALUES ($1, $2, $3, 'DAMAGED', 'hỏng', $4, $5)`, yc, don, uid, payment, luc)
	return yc, don
}

func (k *kho) payment(nhom uuid.UUID, phut int) uuid.UUID {
	k.t.Helper()
	id, luc := uuid.New(), time.UnixMilli(msGoc).UTC().Add(time.Duration(phut)*time.Minute)
	k.chay(`INSERT INTO trading.payments (id, group_id, amount, provider, status, expired_at, created_at, updated_at)
		VALUES ($1, $2, 100000, 'MOCK', 'COMPLETED', $3, $3, $3)`, id, nhom, luc)
	return id
}

func muonLoi(t *testing.T, ten string, err error, status int, msg string) {
	t.Helper()
	if err == nil {
		t.Errorf("%s: không lỗi, muốn %d", ten, status)
		return
	}
	if than := httpx.ThanLoiTu(err); than.Status != status || than.Msg != msg {
		t.Errorf("%s: = %d %q (%v), muốn %d %q", ten, than.Status, than.Msg, err, status, msg)
	}
}

func giam(ds []uuid.UUID) []uuid.UUID {
	slices.SortFunc(ds, func(a, b uuid.UUID) int { return -slices.Compare(a[:], b[:]) })
	return ds
}

func TestCuaToi_LatTrang(t *testing.T) {
	k, ctx := moKho(t), context.Background()
	uid, la := k.nguoi(), k.nguoi()
	var muon []uuid.UUID
	for range 5 {
		yc, _ := k.yeuCau(uid, nil, nil)
		muon = append(muon, yc)
	}
	k.yeuCau(la, nil, nil)
	giam(muon)
	var co []uuid.UUID
	b := boLoc{Limit: 2}
	for trang := 1; trang <= 3; trang++ {
		tr, err := k.s.CuaToi(ctx, uid, b)
		if err != nil {
			t.Fatal(err)
		}
		for _, y := range tr.Items {
			co = append(co, y.ID)
		}
		if (tr.NextCursor == nil) != (trang == 3) {
			t.Fatalf("trang %d: nextCursor = %v", trang, tr.NextCursor)
		}
		if tr.NextCursor != nil {
			if *tr.NextCursor != tr.Items[1].ID {
				t.Errorf("trang %d: nextCursor = %v, muốn id dòng cuối", trang, tr.NextCursor)
			}
			b.Cursor = tr.NextCursor.String()
		}
	}
	if !slices.Equal(co, muon) {
		t.Errorf("ba trang = %v, muốn %v", co, muon)
	}
	k.chay(`UPDATE trading.refund_requests SET status = 'REJECTED' WHERE id = $1`, muon[2])
	tr, err := k.s.CuaToi(ctx, uid, boLoc{Limit: 20, Status: "REJECTED"})
	if err != nil || len(tr.Items) != 1 || tr.Items[0].ID != muon[2] {
		t.Errorf("lọc status: %+v, %v", tr, err)
	}
	if tr, err = k.s.CuaToi(ctx, k.nguoi(), boLoc{Limit: 20}); err != nil || tr.Items == nil || len(tr.Items) != 0 {
		t.Errorf("người chưa có yêu cầu: %+v, %v", tr, err)
	}
	if _, err := k.s.CuaToi(ctx, uid, boLoc{Limit: 20, Cursor: "abc"}); err == nil || httpx.ThanLoiTu(err).Status != 500 {
		t.Errorf("cursor không phải uuid: %v, muốn 500", err)
	}
}

func TestMotYeuCau_Quyen(t *testing.T) {
	k, ctx := moKho(t), context.Background()
	uid, la := k.nguoi(), k.nguoi()
	yc, don := k.yeuCau(uid, nil, nil)
	if y, err := k.s.CuaNguoi(ctx, uid, yc.String()); err != nil || y.ID != yc || y.OrderID != don {
		t.Errorf("chủ xem: %+v, %v", y, err)
	}
	_, err := k.s.CuaNguoi(ctx, la, yc.String())
	muonLoi(t, "nguoi-khac", err, 403, "Not your refund request")
	_, err = k.s.CuaNguoi(ctx, uid, uuid.NewString())
	muonLoi(t, "khong-co", err, 404, "Refund request not found")
	_, err = k.s.ChoAdmin(ctx, uuid.NewString())
	muonLoi(t, "admin-khong-co", err, 404, "Refund request not found")
	y, err := k.s.ChoAdmin(ctx, yc.String())
	if err != nil {
		t.Fatal(err)
	}
	if y.ID != yc || y.Order.ID != don || len(y.Order.Items) != 1 || y.Order.Items[0].Name != "Áo" ||
		y.User.ID != uid || y.User.Email != uid.String()+"@refund.test" || y.User.Name == nil || y.Order.Payment != nil {
		t.Errorf("admin xem: %+v", y)
	}
}

func TestAdmin_Payment(t *testing.T) {
	k, ctx := moKho(t), context.Background()
	uid := k.nguoi()
	nhom, mat := uuid.New(), uuid.New()
	cu, moi := k.payment(nhom, 1), k.payment(nhom, 2)
	theoID, _ := k.yeuCau(uid, &nhom, &cu)
	khongCon, _ := k.yeuCau(uid, &nhom, &mat)
	theoNhom, _ := k.yeuCau(uid, &nhom, nil)
	khongNhom, _ := k.yeuCau(uid, nil, nil)
	muon := map[uuid.UUID]*uuid.UUID{theoID: &cu, khongCon: nil, theoNhom: &moi, khongNhom: nil}

	tr, err := k.s.DanhSachAdmin(ctx, boLoc{Limit: 20})
	if err != nil || len(tr.Items) != 4 || tr.NextCursor != nil {
		t.Fatalf("danh sách: %+v, %v", tr, err)
	}
	for _, y := range tr.Items {
		mot, err := k.s.ChoAdmin(ctx, y.ID.String())
		if err != nil {
			t.Fatal(err)
		}
		if a, b := jsonCua(t, y), jsonCua(t, mot); a != b {
			t.Errorf("danh sách và chi tiết khác nhau:\n%s\n%s", a, b)
		}
		p := y.Order.Payment
		if m := muon[y.ID]; (p == nil) != (m == nil) || p != nil && p.ID != *m {
			t.Errorf("yêu cầu %s: payment %+v, muốn %v", y.ID, p, m)
		}
	}
	trang, err := k.s.DanhSachAdmin(ctx, boLoc{Limit: 3, Status: "PENDING"})
	if err != nil || len(trang.Items) != 3 || trang.NextCursor == nil || *trang.NextCursor != trang.Items[2].ID {
		t.Fatalf("trang 1: %+v, %v", trang, err)
	}
	if trang, err = k.s.DanhSachAdmin(ctx, boLoc{Limit: 3, Cursor: trang.NextCursor.String()}); err != nil || len(trang.Items) != 1 || trang.NextCursor != nil {
		t.Errorf("trang 2: %+v, %v", trang, err)
	}
	if trang, err = k.s.DanhSachAdmin(ctx, boLoc{Limit: 3, Status: "CANCELLED"}); err != nil || trang.Items == nil || len(trang.Items) != 0 {
		t.Errorf("rỗng: %+v, %v", trang, err)
	}
}
