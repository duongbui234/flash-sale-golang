package payment

// Integration test trên Postgres THẬT (database trắng dựng từ db/schema.sql,
// test/testdb); skip khi -short.

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/trading/internal/tradingdb"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

const msGoc int64 = 1794625445678

type kho struct {
	t    *testing.T
	pool *pgxpool.Pool
	s    *service
}

func moKho(t *testing.T) *kho {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	t.Cleanup(pool.Close)
	return &kho{t: t, pool: pool, s: &service{q: tradingdb.New(pool), dong: &storeDong{db: pool},
		loc: time.FixedZone("ICT", 7*3600)}}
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
	k.chay(`INSERT INTO iam.users (id, email, password, updated_at) VALUES ($1, $2, '!khong-dang-nhap', '2026-09-19 09:00:00')`,
		id, id.String()+"@payment.test")
	return id
}

// paymentTuy là một payment COMPLETED qua MOCK, trừ khi sua đổi.
type paymentTuy struct {
	nguoi          *uuid.UUID
	soTien, status string
	tao            time.Time
}

func (k *kho) payment(sua func(*paymentTuy)) uuid.UUID {
	k.t.Helper()
	o := paymentTuy{soTien: "100000", status: "COMPLETED", tao: time.UnixMilli(msGoc).UTC()}
	if sua != nil {
		sua(&o)
	}
	id := uuid.New()
	k.chay(`INSERT INTO trading.payments (id, group_id, user_id, amount, provider, status, expired_at, created_at, updated_at)
		VALUES ($1, $2, $3, $4::text::numeric, 'MOCK', $5::text::trading."PaymentStatus", $6, $6, $6)`,
		id, uuid.New(), o.nguoi, o.soTien, o.status, o.tao)
	return id
}

// danhSach chạy query nguyên văn qua DTO như handler.
func (k *kho) danhSach(query string) ([]uuid.UUID, error) {
	k.t.Helper()
	v, err := schemaAdmin.Validate(jsquery.Parse(query))
	if err != nil {
		k.t.Fatalf("%q: DTO từ chối: %v", query, err)
	}
	ds, err := k.s.DanhSachAdmin(context.Background(), boLocTu(v))
	if err == nil && ds == nil {
		k.t.Errorf("%q: danh sách nil, muốn []", query)
	}
	ra := make([]uuid.UUID, len(ds))
	for i, d := range ds {
		ra[i] = d.ID
	}
	return ra, err
}

func (k *kho) muon(query string, ids ...uuid.UUID) {
	k.t.Helper()
	co, err := k.danhSach(query)
	if err != nil {
		k.t.Errorf("%q: %v", query, err)
		return
	}
	if !slices.Equal(co, ids) {
		k.t.Errorf("%q = %v, muốn %v", query, co, ids)
	}
}

func (k *kho) muon500(query string) {
	k.t.Helper()
	if _, err := k.danhSach(query); err == nil || httpx.ThanLoiTu(err).Status != 500 {
		k.t.Errorf("%q: err = %v, muốn 500", query, err)
	}
}

func muon404(t *testing.T, ten string, err error, id string) {
	t.Helper()
	if err == nil {
		t.Errorf("%s: không lỗi, muốn 404", ten)
		return
	}
	than := httpx.ThanLoiTu(err)
	if than.Status != 404 || than.Code != "" && than.Code != "NOT_FOUND" || than.Msg != "Payment "+id+" not found" || len(than.Details) != 0 {
		t.Errorf("%s: = %+v (%v)", ten, than, err)
	}
}

func TestThanhToan_NguoiKhac_404(t *testing.T) {
	k, ctx := moKho(t), context.Background()
	chu, la := k.nguoi(), k.nguoi()
	id := k.payment(func(o *paymentTuy) { o.nguoi = &chu })
	khach := k.payment(nil)
	if p, err := k.s.CuaNguoi(ctx, id.String(), chu); err != nil || p.ID != id {
		t.Errorf("chủ xem: %+v, %v", p, err)
	}
	khong := strings.ToUpper(uuid.NewString())
	for ten, c := range map[string]string{"nguoi-khac": id.String(), "nguoi-khac-hoa": strings.ToUpper(id.String()),
		"user-null": khach.String(), "khong-co": khong} {
		_, err := k.s.CuaNguoi(ctx, c, la)
		muon404(t, ten, err, c)
	}
}

func TestAdminDanhSach_Tien(t *testing.T) {
	k := moKho(t)
	voi := func(tien string, phut int) uuid.UUID {
		return k.payment(func(o *paymentTuy) { o.soTien, o.tao = tien, o.tao.Add(time.Duration(phut)*time.Minute) })
	}
	d, c, b, a := voi("99999.9999", 1), voi("100000", 2), voi("200000", 3), voi("200000.0001", 4)
	k.muon("minAmount=1e5&maxAmount=0x30D40", b, c)
	k.muon("minAmount=&maxAmount=", a, b, c, d)
	k.muon("minAmount=200000.0001", a)
	k.muon("maxAmount=NaN", a, b, c, d) // numeric NaN lớn hơn mọi số
	k.muon("minAmount=Infinity")
	for _, q := range []string{"minAmount=abc", "maxAmount=%205", "minAmount=1&minAmount=2", "maxAmount=1&maxAmount="} {
		k.muon500(q)
	}
}

func TestAdminDanhSach_ConTro(t *testing.T) {
	k := moKho(t)
	var muon []uuid.UUID
	for range 5 {
		muon = append(muon, k.payment(nil))
	}
	slices.SortFunc(muon, func(a, b uuid.UUID) int { return -slices.Compare(a[:], b[:]) })
	var co []uuid.UUID
	con := ""
	for range 3 {
		tr, err := k.danhSach("limit=2" + con)
		if err != nil {
			t.Fatal(err)
		}
		co = append(co, tr...)
		if len(tr) > 0 {
			con = "&cursor=" + tr[len(tr)-1].String()
		}
	}
	if !slices.Equal(co, muon) {
		t.Errorf("ba trang = %v, muốn %v", co, muon)
	}
	k.muon("cursor=", muon...)
	k.muon("cursor=" + uuid.NewString())
	k.muon500("cursor=abc")
	k.muon500("cursor=" + muon[0].String() + "&cursor=" + muon[1].String())
	// Mốc nằm ngoài filter: OFFSET 1 nuốt một dòng hợp lệ.
	k.chay(`UPDATE trading.payments SET status = 'FAILED' WHERE id = $1`, muon[1])
	k.muon("status=COMPLETED&cursor="+muon[1].String(), muon[3], muon[4])
}

func TestAdminDanhSach_Ngay(t *testing.T) {
	k := moKho(t)
	moc := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	voi := func(luc time.Time) uuid.UUID { return k.payment(func(o *paymentTuy) { o.tao = luc }) }
	truoc, dung, sau := voi(moc.Add(-time.Millisecond)), voi(moc), voi(moc.Add(time.Millisecond))
	k.muon("fromDate=2026-12-01", sau, dung) // chỉ ngày ⇒ UTC
	k.muon("toDate=2026-12-01T00:00:00.000Z", dung, truoc)
	k.muon("fromDate=2026-12-01T07:00:00", sau, dung) // không múi giờ ⇒ Loc (+07)
	k.muon("fromDate=2026-12-01&toDate=2026-12-01", dung)
	k.muon500("fromDate=2026-W51")
	k.muon("fromDate=0001-01-01", sau, dung, truoc)
	k.muon500("fromDate=0000-12-31") // năm <= 0: Postgres từ chối chuỗi của Prisma
	k.muon500("toDate=0000-01-01")
}

func TestAdminDanhSach_Loc(t *testing.T) {
	k := moKho(t)
	uid := k.nguoi()
	a := k.payment(func(o *paymentTuy) { o.nguoi, o.status = &uid, "PENDING" })
	k.payment(nil)
	var nhom uuid.UUID
	if err := k.pool.QueryRow(context.Background(), `SELECT group_id FROM trading.payments WHERE id = $1`, a).Scan(&nhom); err != nil {
		t.Fatal(err)
	}
	k.muon("status=PENDING", a)
	k.muon("userId="+uid.String(), a)
	k.muon("groupId="+nhom.String()+"&provider=MOCK", a)
	k.muon("provider=VNPAY")
}

func TestGiaoDich(t *testing.T) {
	k, ctx := moKho(t), context.Background()
	id := k.payment(nil)
	ds, err := k.s.GiaoDich(ctx, id.String())
	if err != nil || ds == nil || len(ds) != 0 {
		t.Errorf("chưa giao dịch: %v, %v, muốn []", ds, err)
	}
	k.chay(`INSERT INTO trading.payment_transactions (payment_id, type, status, amount, provider_ref, created_at) VALUES
		($1, 'CHARGE', 'SUCCESS', 1, 'cu', '2026-12-01 00:00:00'), ($1, 'WEBHOOK', 'SUCCESS', 1, 'moi', '2026-12-02 00:00:00')`, id)
	if ds, err = k.s.GiaoDich(ctx, id.String()); err != nil || len(ds) != 2 || *ds[0].ProviderRef != "moi" || *ds[1].ProviderRef != "cu" {
		t.Errorf("giao dịch: %+v, %v", ds, err)
	}
	khong := strings.ToUpper(uuid.NewString())
	_, err = k.s.GiaoDich(ctx, khong)
	muon404(t, "khong-co", err, khong)
}
