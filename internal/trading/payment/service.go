// internal/trading/payment/service.go
//
// Phần đọc của PaymentService (Nest 3ed244e). Tạo thanh toán ở tao.go, webhook ở
// webhook.go; hoàn tiền còn ở Nest (lát 5).
package payment

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/internal/trading/internal/tradingdb"
)

// loiHTTP là HttpException của Nest chỉ mang thông điệp (không code riêng).
type loiHTTP struct {
	loai error // sentinel httpx quyết status
	msg  string
}

func (e loiHTTP) Error() string       { return e.msg }
func (e loiHTTP) Is(t error) bool     { return t == e.loai }
func (e loiHTTP) UserMessage() string { return e.msg }

func loiKhongCo(id string) error {
	return loiHTTP{loai: httpx.ErrNotFound, msg: "Payment " + id + " not found"}
}

// errGiaTriHong: `new Date` ra Invalid Date, `new Prisma.Decimal` ném, hay key
// lặp chỗ Prisma đòi chuỗi — DTO không chặn, Nest ném lúc chạy ⇒ 500.
var errGiaTriHong = errors.New("payment: giá trị lọc Prisma từ chối")

type service struct {
	q    *tradingdb.Queries
	dong *storeDong
	loc  *time.Location
}

func (s *service) theoID(ctx context.Context, id string) (dongPayment, error) {
	pid, err := uuid.Parse(id)
	if err != nil {
		return dongPayment{}, fmt.Errorf("payment: id %q: %w", id, err)
	}
	r, err := s.q.PaymentTheoID(ctx, pid)
	if errors.Is(err, pgx.ErrNoRows) {
		return dongPayment{}, loiKhongCo(id)
	}
	return dongPayment(r), err
}

// CuaNguoi port getPaymentForUser: của người khác cũng là 404, kể cả với ADMIN.
func (s *service) CuaNguoi(ctx context.Context, id string, uid uuid.UUID) (*ThanhToan, error) {
	d, err := s.theoID(ctx, id)
	if err != nil {
		return nil, err
	}
	if d.UserID == nil || *d.UserID != uid {
		return nil, loiKhongCo(id)
	}
	t := thanhToanTu(d)
	return &t, nil
}

// GiaoDich port getTransactionsForAdmin.
func (s *service) GiaoDich(ctx context.Context, id string) ([]GiaoDich, error) {
	d, err := s.theoID(ctx, id)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.GiaoDichCuaPayment(ctx, d.ID)
	if err != nil {
		return nil, err
	}
	ra := make([]GiaoDich, len(rows))
	for i, r := range rows {
		if ra[i], err = giaoDichTu(dongGiaoDich(r)); err != nil {
			return nil, err
		}
	}
	return ra, nil
}

// DanhSachAdmin port listForAdmin: mảng trần, take đúng limit (không +1).
func (s *service) DanhSachAdmin(ctx context.Context, b boLoc) ([]ThanhToanAdmin, error) {
	l := locAdmin{status: b.Status, provider: b.Provider, userID: b.UserID, groupID: b.GroupID, lay: b.Limit}
	var err error
	if l.tu, err = s.ngay(b.FromDate); err != nil {
		return nil, err
	}
	if l.den, err = s.ngay(b.ToDate); err != nil {
		return nil, err
	}
	if l.tienTu, err = soTien(b.MinAmount); err != nil {
		return nil, err
	}
	if l.tienDen, err = soTien(b.MaxAmount); err != nil {
		return nil, err
	}
	if len(b.Cursor) > 1 {
		return nil, fmt.Errorf("%w: cursor lặp", errGiaTriHong)
	}
	if len(b.Cursor) == 1 {
		l.cursor = b.Cursor[0]
	}
	rows, err := s.dong.danhSachAdmin(ctx, l)
	if err != nil {
		return nil, err
	}
	ra := make([]ThanhToanAdmin, len(rows))
	for i, d := range rows {
		if ra[i], err = thanhToanAdminTu(d); err != nil {
			return nil, err
		}
	}
	return ra, nil
}

// ngay là `new Date(s)`; "" ⇒ vắng.
func (s *service) ngay(v string) (*time.Time, error) {
	if v == "" {
		return nil, nil //nolint:nilnil // vắng là một kết quả
	}
	ms, ok := jsquery.NgayJS(v, s.loc)
	if !ok {
		return nil, fmt.Errorf("%w: ngày %q", errGiaTriHong, v)
	}
	t := time.UnixMilli(ms).UTC()
	if t.Year() <= 0 { // Prisma gửi năm <= 0 thành chuỗi Postgres từ chối ⇒ 500
		return nil, fmt.Errorf("%w: ngày %q", errGiaTriHong, v)
	}
	return &t, nil
}

// soTien là `if (v) new Prisma.Decimal(v)`; "" ⇒ không lọc.
func soTien(vs []string) (string, error) {
	switch {
	case len(vs) > 1:
		return "", fmt.Errorf("%w: số tiền lặp", errGiaTriHong)
	case len(vs) == 0 || vs[0] == "":
		return "", nil
	}
	d, err := jsquery.DecimalJS(vs[0])
	if err != nil {
		return "", fmt.Errorf("%w: %w", errGiaTriHong, err)
	}
	return d, nil
}
