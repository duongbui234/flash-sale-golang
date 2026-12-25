package voucher

// Integration test trên Postgres THẬT (database trắng dựng từ db/schema.sql,
// test/testdb); skip khi -short.

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

var dongHoThu = func() time.Time { return time.UnixMilli(1794625445678).UTC() }

type khoMa struct {
	t        *testing.T
	pool     *pgxpool.Pool
	g        *GiamGia
	uid      uuid.UUID
	shop     [2]uuid.UUID // hai shop có trong đơn
	shopKhac uuid.UUID
}

func (k *khoMa) chay(sql string, args ...any) {
	k.t.Helper()
	if _, err := k.pool.Exec(context.Background(), sql, args...); err != nil {
		k.t.Fatalf("%s: %v", sql, err)
	}
}

func moKhoMa(t *testing.T) *khoMa {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	k := &khoMa{t: t, pool: pool, g: NewGiamGia(dongHoThu), uid: uuid.New(), shop: [2]uuid.UUID{shopThu(1), shopThu(2)}, shopKhac: shopThu(9)}
	k.chay(`INSERT INTO iam.users (id, email, password, updated_at) VALUES ($1, 'mua@test', '!', now())`, k.uid)
	for _, id := range []uuid.UUID{k.shop[0], k.shop[1], k.shopKhac} {
		chu := uuid.New() // mỗi người một shop (unique owner_id)
		k.chay(`INSERT INTO iam.users (id, email, password, updated_at) VALUES ($1, $2, '!', now())`, chu, chu.String()+"@test")
		k.chay(`INSERT INTO catalog.shops (id, owner_id, name, updated_at) VALUES ($1, $2, 'Shop', now())`, id, chu)
	}
	return k
}

// maTuy mô tả một mã; giá trị rỗng là mã nền tảng cố định 1000, dùng được.
type maTuy struct {
	kind, loai, giaTri, toiThieu string
	shop                         *uuid.UUID
	tat, xoa, campaignTat        bool
	batDau, ketThuc              time.Duration // so với bây giờ; 0 ⇒ -1h, +1h
	luot, daDung                 int
	vi                           string // "" chưa nhận, "co", "da-dung", "het-han", "het-dung-bay-gio"
}

func hoac[T comparable](v, macDinh T) T {
	var khong T
	if v == khong {
		return macDinh
	}
	return v
}

func (k *khoMa) ma(code string, m maTuy) {
	k.t.Helper()
	now, cid, id := dongHoThu(), uuid.New(), uuid.New()
	k.chay(`INSERT INTO marketing.campaigns (id, name, start_date, end_date, is_active) VALUES ($1, 'c', $2, $3, $4)`,
		cid, now.Add(hoac(m.batDau, -time.Hour)), now.Add(hoac(m.ketThuc, time.Hour)), !m.campaignTat)
	xoa := 0
	if m.xoa {
		xoa = 1
	}
	var toiThieu *string
	if m.toiThieu != "" {
		toiThieu = &m.toiThieu
	}
	k.chay(`INSERT INTO marketing.coupons (id, campaign_id, code, kind, type, discount_value, min_order_value, usage_limit, usage_count, is_active, deleted, shop_id)
		VALUES ($1, $2, $3, $4::text::marketing."CouponKind", $5::text::marketing."DiscountType", $6::text::numeric, $7::text::numeric, $8, $9, $10, $11, $12)`,
		id, cid, code, hoac(m.kind, "DISCOUNT"), hoac(m.loai, "FIXED_AMOUNT"), hoac(m.giaTri, "1000"), toiThieu, m.luot, m.daDung, !m.tat, xoa, m.shop)
	if m.vi == "" {
		return
	}
	het, dung := now.Add(time.Hour), (*time.Time)(nil)
	switch m.vi {
	case "da-dung":
		dung = &now
	case "het-han":
		het = now.Add(-time.Millisecond)
	case "het-dung-bay-gio":
		het = now
	}
	k.chay(`INSERT INTO marketing.voucher_wallets (user_id, coupon_id, claimed_at, used_at, expires_at) VALUES ($1, $2, $3, $4, $5)`, k.uid, id, now, dung, het)
}

// don: hai đơn 100.000 đồng, mỗi đơn phí ship 30.000.
func (k *khoMa) don() []DonTinh {
	d := func(i int) DonTinh {
		return DonTinh{ShopID: k.shop[i], TienHang: dec(k.t, "100000"), PhiShip: dec(k.t, "30000")}
	}
	return []DonTinh{d(0), d(1)}
}

func (k *khoMa) tinh(cd CheDoVi, ma ...string) KetQuaGiam {
	k.t.Helper()
	kq, err := k.g.Tinh(context.Background(), k.pool, k.uid, k.don(), ma, cd)
	if err != nil {
		k.t.Fatalf("Tinh(%v): %v", ma, err)
	}
	return kq
}

func (k *khoMa) soVi() (n int) {
	k.t.Helper()
	if err := k.pool.QueryRow(context.Background(), `SELECT count(*) FROM marketing.voucher_wallets`).Scan(&n); err != nil {
		k.t.Fatal(err)
	}
	return n
}

func TestTinh_TungLyDoChan(t *testing.T) {
	k := moKhoMa(t)
	s1, khac := &k.shop[0], &k.shopKhac
	for _, c := range []struct {
		code string
		ma   *maTuy // nil ⇒ không tạo
		cd   CheDoVi
		lyDo string // "" ⇒ áp được
	}{
		{"DUNG", &maTuy{vi: "co"}, KhongNhan, ""},
		{"VANG", nil, KhongNhan, "Voucher VANG không tồn tại"},
		{"XOA", &maTuy{xoa: true, vi: "co"}, KhongNhan, "Voucher XOA không tồn tại"},
		{"TAT", &maTuy{tat: true, vi: "co"}, KhongNhan, "TAT: Voucher đã bị tắt"},
		{"CPTAT", &maTuy{campaignTat: true, vi: "co"}, KhongNhan, "CPTAT: Voucher hết hạn hoặc chưa bắt đầu"},
		{"HETHAN", &maTuy{ketThuc: -time.Millisecond, vi: "co"}, KhongNhan, "HETHAN: Voucher hết hạn hoặc chưa bắt đầu"},
		{"SAPTOI", &maTuy{batDau: time.Millisecond, vi: "co"}, KhongNhan, "SAPTOI: Voucher hết hạn hoặc chưa bắt đầu"},
		{"HETLUOT", &maTuy{luot: 5, daDung: 5, vi: "co"}, KhongNhan, "HETLUOT: Voucher đã hết lượt"},
		{"CONLUOT", &maTuy{luot: 5, daDung: 4, vi: "co"}, KhongNhan, ""},
		{"CHUAVI", &maTuy{}, KhongNhan, "Voucher CHUAVI chưa có trong ví"},
		{"CHUAVI2", &maTuy{}, CoiNhuDaNhan, ""},
		{"DADUNG", &maTuy{vi: "da-dung"}, KhongNhan, "Voucher DADUNG đã sử dụng"},
		{"VIHET", &maTuy{vi: "het-han"}, KhongNhan, "Voucher VIHET đã hết hạn"},
		{"VIDUNGGIO", &maTuy{vi: "het-dung-bay-gio"}, CoiNhuDaNhan, "Voucher VIDUNGGIO đã hết hạn"},
		{"SHOP", &maTuy{shop: s1, vi: "co"}, KhongNhan, ""},
		{"SHOPLA", &maTuy{shop: khac, vi: "co"}, KhongNhan, "Voucher SHOPLA: shop không có trong đơn"},
		{"Tết 50%", &maTuy{vi: "co"}, KhongNhan, ""},
	} {
		if c.ma != nil {
			k.ma(c.code, *c.ma)
		}
		muon := []string{}
		if c.lyDo != "" {
			muon = []string{c.lyDo}
		}
		kq := k.tinh(c.cd, c.code)
		if !reflect.DeepEqual(kq.Chan, muon) {
			t.Errorf("%s: Chan = %q, muốn %q", c.code, kq.Chan, muon)
		}
		if apDuoc := kq.TongGiam.IsPositive(); apDuoc != (c.lyDo == "") {
			t.Errorf("%s: TongGiam = %s", c.code, kq.TongGiam)
		}
	}
}

func TestTinh_NhieuMaCungLoai(t *testing.T) {
	k := moKhoMa(t)
	k.ma("NT1", maTuy{giaTri: "1000", vi: "co"})
	k.ma("NT2", maTuy{giaTri: "2000", vi: "co"})
	k.ma("S1", maTuy{giaTri: "300", shop: &k.shop[0], vi: "co"})
	k.ma("S1B", maTuy{giaTri: "400", shop: &k.shop[0], vi: "co"})
	k.ma("VC1", maTuy{kind: "SHIPPING", giaTri: "10", vi: "co"})
	k.ma("VC2", maTuy{kind: "SHIPPING", giaTri: "20", vi: "co"})
	kq := k.tinh(KhongNhan, "NT1", "S1", "S1B", "NT2", "VC1", "VC2")
	muon := []string{"Mỗi shop chỉ được 1 voucher (S1B bị bỏ)", "Chỉ chọn 1 voucher platform", "Chỉ chọn 1 voucher ship"}
	if !reflect.DeepEqual(kq.Chan, muon) {
		t.Errorf("Chan = %q, muốn %q", kq.Chan, muon)
	}
	// Mã đầu của mỗi loại vẫn được tính.
	if kq.TongGiam.String() != "1310" {
		t.Errorf("TongGiam = %s, muốn 1310", kq.TongGiam)
	}
}

// Chuỗi của bộ tính (chưa đủ mức) đứng trước chuỗi kiểm mã, dù mã sai gửi trước.
func TestTinh_ThuTuChan(t *testing.T) {
	k := moKhoMa(t)
	k.ma("CAO", maTuy{toiThieu: "200001", vi: "co"})
	kq := k.tinh(KhongNhan, "VANG", "CAO")
	muon := []string{"Voucher CAO cần đơn ≥ 200001", "Voucher VANG không tồn tại"}
	if !reflect.DeepEqual(kq.Chan, muon) {
		t.Errorf("Chan = %q, muốn %q", kq.Chan, muon)
	}
}

func TestTinh_MaRongVaLap(t *testing.T) {
	k := moKhoMa(t)
	k.ma("NT", maTuy{giaTri: "1000", vi: "co"})
	if kq := k.tinh(KhongNhan, "", "NT", "NT", ""); kq.TongGiam.String() != "1000" || len(kq.Chan) != 0 {
		t.Errorf("mã lặp: TongGiam %s, Chan %q; muốn 1000 và không chặn", kq.TongGiam, kq.Chan)
	}
	if kq := k.tinh(KhongNhan, "", ""); kq.PhaiTra.String() != "260000" || len(kq.Don) != 2 {
		t.Errorf("toàn mã rỗng: PhaiTra %s, %d đơn; muốn 260000 và 2", kq.PhaiTra, len(kq.Don))
	}
}

// ID-044: chỉ NhanTrongTx ghi ví, và ghi trong tx của bên gọi.
func TestTinh_GhiVi(t *testing.T) {
	k, ctx := moKhoMa(t), context.Background()
	k.ma("NT", maTuy{giaTri: "1000"})
	k.ma("HETLUOT", maTuy{luot: 1, daDung: 1})
	k.tinh(KhongNhan, "NT")
	if kq := k.tinh(CoiNhuDaNhan, "NT", "HETLUOT"); len(kq.Chan) != 1 || !strings.HasPrefix(kq.Chan[0], "HETLUOT") {
		t.Fatalf("CoiNhuDaNhan: Chan = %q", kq.Chan)
	}
	if n := k.soVi(); n != 0 {
		t.Fatalf("chưa vào tx mà có %d ví", n)
	}
	tx, err := k.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	kq, err := k.g.Tinh(ctx, tx, k.uid, k.don(), []string{"NT", "HETLUOT"}, NhanTrongTx)
	if err != nil || kq.TongGiam.String() != "1000" {
		t.Fatalf("NhanTrongTx: %s, %v", kq.TongGiam, err)
	}
	var claimed, het time.Time
	var dung *time.Time
	if err := tx.QueryRow(ctx, `SELECT claimed_at, used_at, expires_at FROM marketing.voucher_wallets`).Scan(&claimed, &dung, &het); err != nil {
		t.Fatalf("muốn đúng một dòng ví: %v", err)
	}
	// Hạn ví = min(hết campaign, +30 ngày), như route claim.
	if !claimed.Equal(dongHoThu()) || dung != nil || !het.Equal(dongHoThu().Add(time.Hour)) {
		t.Errorf("ví: claimed %v, used %v, expires %v", claimed, dung, het)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if n := k.soVi(); n != 0 {
		t.Errorf("rollback mà còn %d ví", n)
	}
}
