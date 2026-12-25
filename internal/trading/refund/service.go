// internal/trading/refund/service.go
//
// Phần đọc của RefundService (Nest 3ed244e). Tạo, huỷ, duyệt, từ chối còn ở
// Nest (lát 5).
package refund

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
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

func loiKhongCo() error {
	return loiHTTP{loai: httpx.ErrNotFound, msg: "Refund request not found"}
}

func loiNguoiKhac() error {
	return loiHTTP{loai: httpx.ErrForbidden, msg: "Not your refund request"}
}

type service struct {
	q    *tradingdb.Queries
	dong *storeDong
}

// CuaToi port listMine.
func (s *service) CuaToi(ctx context.Context, uid uuid.UUID, b boLoc) (*Trang[YeuCau], error) {
	rows, tiep, err := s.trang(ctx, &uid, b)
	if err != nil {
		return nil, err
	}
	ra := &Trang[YeuCau]{Items: make([]YeuCau, len(rows)), NextCursor: tiep}
	for i, r := range rows {
		ra.Items[i] = yeuCauTu(r)
	}
	return ra, nil
}

// DanhSachAdmin port listAdmin.
func (s *service) DanhSachAdmin(ctx context.Context, b boLoc) (*Trang[YeuCauAdmin], error) {
	rows, tiep, err := s.trang(ctx, nil, b)
	if err != nil {
		return nil, err
	}
	items, err := s.kemChiTiet(ctx, rows)
	if err != nil {
		return nil, err
	}
	return &Trang[YeuCauAdmin]{Items: items, NextCursor: tiep}, nil
}

// trang đọc limit+1 dòng để biết còn trang sau.
func (s *service) trang(ctx context.Context, uid *uuid.UUID, b boLoc) ([]dongYeuCau, *uuid.UUID, error) {
	rows, err := s.dong.danhSach(ctx, locYeuCau{userID: uid, status: b.Status, cursor: b.Cursor, lay: b.Limit + 1})
	if err != nil {
		return nil, nil, err
	}
	if len(rows) <= b.Limit {
		return rows, nil, nil
	}
	rows = rows[:b.Limit]
	return rows, &rows[b.Limit-1].ID, nil
}

func (s *service) theoID(ctx context.Context, id string) (dongYeuCau, error) {
	yid, err := uuid.Parse(id)
	if err != nil {
		return dongYeuCau{}, fmt.Errorf("refund: id %q: %w", id, err)
	}
	r, err := s.q.YeuCauTheoID(ctx, yid)
	if errors.Is(err, pgx.ErrNoRows) {
		return dongYeuCau{}, loiKhongCo()
	}
	return dongYeuCau(r), err
}

// CuaNguoi port getOne với isAdmin=false: của người khác là 403, kể cả ADMIN.
func (s *service) CuaNguoi(ctx context.Context, uid uuid.UUID, id string) (*YeuCau, error) {
	d, err := s.theoID(ctx, id)
	if err != nil {
		return nil, err
	}
	if d.UserID != uid {
		return nil, loiNguoiKhac()
	}
	y := yeuCauTu(d)
	return &y, nil
}

// ChoAdmin port getAdminOne.
func (s *service) ChoAdmin(ctx context.Context, id string) (*YeuCauAdmin, error) {
	d, err := s.theoID(ctx, id)
	if err != nil {
		return nil, err
	}
	ds, err := s.kemChiTiet(ctx, []dongYeuCau{d})
	if err != nil {
		return nil, err
	}
	return &ds[0], nil
}

// kemChiTiet port include { order.items, user } rồi attachPayment từng dòng.
func (s *service) kemChiTiet(ctx context.Context, rows []dongYeuCau) ([]YeuCauAdmin, error) {
	ra := make([]YeuCauAdmin, len(rows))
	if len(rows) == 0 {
		return ra, nil
	}
	var donIDs, nguoiIDs, paymentIDs []uuid.UUID
	for _, r := range rows {
		donIDs, nguoiIDs = append(donIDs, r.OrderID), append(nguoiIDs, r.UserID)
		if r.PaymentID != nil {
			paymentIDs = append(paymentIDs, *r.PaymentID)
		}
	}
	don, err := s.donTheoID(ctx, donIDs)
	if err != nil {
		return nil, err
	}
	nguoi := make(map[uuid.UUID]NguoiMua, len(rows))
	us, err := s.q.NguoiYeuCau(ctx, nguoiIDs)
	if err != nil {
		return nil, err
	}
	for _, u := range us {
		nguoi[u.ID] = NguoiMua(u)
	}
	payment := map[uuid.UUID]*PaymentHoan{}
	if len(paymentIDs) > 0 {
		ps, err := s.q.PaymentTheoLo(ctx, paymentIDs)
		if err != nil {
			return nil, err
		}
		for _, p := range ps {
			payment[p.ID] = paymentTu(p)
		}
	}
	for i, r := range rows {
		d := don[r.OrderID]
		switch {
		case r.PaymentID != nil: // dòng không còn ⇒ null, không lùi sang nhóm
			d.don.Payment = payment[*r.PaymentID]
		case d.nhom != nil:
			p, err := s.q.PaymentCuoiCuaNhom(ctx, *d.nhom)
			if err == nil {
				d.don.Payment = paymentTu(tradingdb.PaymentTheoLoRow(p))
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return nil, err
			}
		}
		ra[i] = YeuCauAdmin{YeuCau: yeuCauTu(r), Order: d.don, User: nguoi[r.UserID]}
	}
	return ra, nil
}

type donKemNhom struct {
	don  DonHoan
	nhom *uuid.UUID
}

func (s *service) donTheoID(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]donKemNhom, error) {
	hang, err := s.q.DongHangCuaDon(ctx, ids)
	if err != nil {
		return nil, err
	}
	items := make(map[uuid.UUID][]DongHoan, len(ids))
	for _, h := range hang {
		ten, err := tenHang(h.SkuInfo, h.SkuID)
		if err != nil {
			return nil, err
		}
		items[h.OrderID] = append(items[h.OrderID], DongHoan{ID: h.ID, Name: ten, Quantity: h.Quantity,
			UnitPrice: h.Price.String(), ThumbnailURL: h.ProductImg})
	}
	ds, err := s.q.DonCuaYeuCau(ctx, ids)
	if err != nil {
		return nil, err
	}
	ra := make(map[uuid.UUID]donKemNhom, len(ds))
	for _, d := range ds {
		o := DonHoan{ID: d.ID, OrderNumber: d.OrderNumber, Status: d.Status, DeliveredAt: gio(d.DeliveredAt),
			TotalPrice: d.TotalPrice.String(), Items: items[d.ID]}
		if o.Items == nil {
			o.Items = []DongHoan{}
		}
		ra[d.ID] = donKemNhom{don: o, nhom: d.GroupID}
	}
	return ra, nil
}

func paymentTu(p tradingdb.PaymentTheoLoRow) *PaymentHoan {
	return &PaymentHoan{ID: p.ID, Provider: p.Provider, Amount: p.Amount.String(), Status: p.Status}
}
