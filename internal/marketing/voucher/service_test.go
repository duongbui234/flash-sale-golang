package voucher

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ddevtk/flash-sale-golang/internal/marketing/internal/marketingdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// Luật "Chặn số lẻ" cho voucher FIXED_AMOUNT (QĐ4b-16, assertFixedAmountIsInteger của Nest 3533369):
// discountValue là tiền nên phải là chuỗi chữ số ASCII; PERCENTAGE vẫn nhận số lẻ. Replaydiff đã phủ
// luật này qua route thật; test bảng ở đây chạy trong CI không cần Postgres.

// dbGia là marketingdb.DBTX giả: ghi lại mọi lệnh, QueryRow lần lượt trả các hàng trong hang.
type dbGia struct {
	hang   []pgx.Row
	soLenh int
	soGhi  int // Exec + Query: lệnh ghi hay đọc nhiều hàng
}

func (d *dbGia) Exec(context.Context, string, ...interface{}) (pgconn.CommandTag, error) {
	d.soLenh++
	d.soGhi++
	return pgconn.CommandTag{}, errors.New("dbGia: Exec không được gọi")
}

func (d *dbGia) Query(context.Context, string, ...interface{}) (pgx.Rows, error) {
	d.soLenh++
	d.soGhi++
	return nil, errors.New("dbGia: Query không được gọi")
}

func (d *dbGia) QueryRow(context.Context, string, ...interface{}) pgx.Row {
	d.soLenh++
	if len(d.hang) == 0 {
		return hangGia{err: errors.New("dbGia: QueryRow ngoài dự kiến")}
	}
	h := d.hang[0]
	d.hang = d.hang[1:]
	return h
}

// hangGia là pgx.Row: có err ⇒ Scan trả err; không ⇒ ghi id vào đích đầu tiên.
type hangGia struct {
	id  uuid.UUID
	err error
}

func (h hangGia) Scan(dest ...any) error {
	if h.err != nil {
		return h.err
	}
	*(dest[0].(*uuid.UUID)) = h.id
	return nil
}

func svcGia(d *dbGia) *service { return &service{q: marketingdb.New(d)} }

var errSauKiemTra = errors.New("lệnh DB sau bước kiểm tiền")

func kiemLoiTienLe(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("muốn lỗi 400 VOUCHER_AMOUNT_NOT_INTEGER, nhận nil")
	}
	than := httpx.ThanLoiTu(err)
	if than.Status != http.StatusBadRequest || than.Code != "VOUCHER_AMOUNT_NOT_INTEGER" ||
		than.Msg != "discountValue phải là số nguyên đồng khi type = FIXED_AMOUNT" {
		t.Fatalf("thân lỗi = %+v, muốn 400 VOUCHER_AMOUNT_NOT_INTEGER với message của Nest", than)
	}
}

var bangTien = []struct {
	ten, kieu, giaTri string
	le                bool // true ⇒ 400 VOUCHER_AMOUNT_NOT_INTEGER
}{
	{"FIXED số lẻ", "FIXED_AMOUNT", "1000.5", true},
	{"FIXED dấu cộng", "FIXED_AMOUNT", "+1", true},
	{"FIXED âm không", "FIXED_AMOUNT", "-0", true},
	{"FIXED bắt đầu bằng chấm", "FIXED_AMOUNT", ".5", true},
	{"FIXED đuôi .00", "FIXED_AMOUNT", "15000.00", true},
	{"FIXED số nguyên", "FIXED_AMOUNT", "15000", false},
	{"PERCENTAGE số lẻ", "PERCENTAGE", "12.5", false},
}

func TestKiemTienNguyen(t *testing.T) {
	for _, c := range bangTien {
		t.Run(c.ten, func(t *testing.T) {
			err := kiemTienNguyen(TaoVoucher{Type: c.kieu, DiscountValue: c.giaTri})
			if c.le {
				kiemLoiTienLe(t, err)
				return
			}
			if err != nil {
				t.Fatalf("muốn nil, nhận %v", err)
			}
		})
	}
}

// CreateSeller: tìm shop trước (không shop ⇒ 403 kể cả khi tiền lẻ), rồi kiểm tiền trước mọi lệnh ghi.
func TestCreateSeller_ThuTuKiemTra(t *testing.T) {
	ctx := context.Background()
	uid := uuid.New()

	t.Run("không có shop ⇒ 403 trước 400", func(t *testing.T) {
		d := &dbGia{hang: []pgx.Row{hangGia{err: pgx.ErrNoRows}}}
		_, err := svcGia(d).CreateSeller(ctx, uid, TaoVoucher{Type: "FIXED_AMOUNT", DiscountValue: "1000.5"})
		than := httpx.ThanLoiTu(err)
		if than.Status != http.StatusForbidden || than.Msg != "Chưa có shop" {
			t.Fatalf("thân lỗi = %+v, muốn 403 \"Chưa có shop\"", than)
		}
		if d.soLenh != 1 {
			t.Fatalf("số lệnh DB = %d, muốn 1 (chỉ tìm shop)", d.soLenh)
		}
	})

	for _, c := range bangTien {
		t.Run("có shop, "+c.ten, func(t *testing.T) {
			d := &dbGia{hang: []pgx.Row{hangGia{id: uuid.New()}, hangGia{err: errSauKiemTra}}}
			tv := TaoVoucher{Type: c.kieu, DiscountValue: c.giaTri,
				StartDate: "2027-01-01T00:00:00.000Z", EndDate: "2027-02-01T00:00:00.000Z"}
			_, err := svcGia(d).CreateSeller(ctx, uid, tv)
			if c.le {
				kiemLoiTienLe(t, err)
				if d.soLenh != 1 || d.soGhi != 0 {
					t.Fatalf("lệnh DB = %d (ghi %d), muốn chỉ 1 lệnh tìm shop", d.soLenh, d.soGhi)
				}
				return
			}
			// Qua bước kiểm tiền ⇒ tới lệnh tạo campaign (dbGia trả errSauKiemTra).
			if !errors.Is(err, errSauKiemTra) {
				t.Fatalf("muốn qua kiểm tiền tới lệnh tạo campaign, nhận %v", err)
			}
		})
	}
}

// CreateAdmin kiểm tiền trước mọi lệnh DB (kể cả khi có campaignId).
func TestCreateAdmin_TienLeTruocMoiLenhDB(t *testing.T) {
	for _, c := range bangTien {
		if !c.le {
			continue
		}
		t.Run(c.ten, func(t *testing.T) {
			d := &dbGia{}
			_, err := svcGia(d).CreateAdmin(context.Background(),
				TaoVoucher{Type: c.kieu, DiscountValue: c.giaTri, CampaignID: uuid.NewString()})
			kiemLoiTienLe(t, err)
			if d.soLenh != 0 {
				t.Fatalf("số lệnh DB = %d, muốn 0", d.soLenh)
			}
		})
	}
}
