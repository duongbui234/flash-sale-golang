// internal/iam/sellerapp/service.go
//
// Port SellerApplicationService (seller-application.service.ts, SP3 lát 3c):
// cùng thứ tự kiểm, cùng message, cùng câu SQL. EventEmitter của approve/
// reject KHÔNG port: không listener nào trong Nest (phiếu module 3c, QĐ-1).
package sellerapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/iam/internal/iamdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

// Message nguyên văn của seller-application.service.ts.
const (
	errDaCoDon      = loiXungDot("Bạn đã có đơn đăng ký đang chờ duyệt hoặc đã được duyệt.")
	errKhongThayDon = loiKhongTimThay("Không tìm thấy đơn đăng ký")
	errDaXuLy       = loiXungDot("Đơn này đã được xử lý rồi")
)

type loiXungDot string

func (e loiXungDot) Error() string        { return string(e) }
func (e loiXungDot) Is(target error) bool { return target == httpx.ErrConflict }
func (e loiXungDot) UserMessage() string  { return string(e) }

type loiKhongTimThay string

func (e loiKhongTimThay) Error() string        { return string(e) }
func (e loiKhongTimThay) Is(target error) bool { return target == httpx.ErrNotFound }
func (e loiKhongTimThay) UserMessage() string  { return string(e) }

// errKhongCoDong: Prisma update/user.update không thấy dòng (P2025) ⇒ 500.
var errKhongCoDong = errors.New("sellerapp: update không thấy dòng (P2025)")

type service struct {
	pool *pgxpool.Pool
	q    *iamdb.Queries
	au   *audit.Bo
	now  func() time.Time
	han  pg.HanTx
	log  *slog.Logger
}

// luc: đồng hồ tiêm, UTC, cắt ms (Date của JS).
func (s *service) luc() time.Time { return s.now().UTC().Truncate(time.Millisecond) }

// donTu chuyển mọi dạng Row của sqlc (cùng 11 cột) sang Don.
func donTu[R iamdb.GetSellerAppByIDRow | iamdb.GetSellerAppByUserRow | iamdb.InsertSellerAppRow |
	iamdb.ReapplySellerAppRow | iamdb.RejectSellerAppRow | iamdb.ListPendingSellerAppsRow](r R) *Don {
	x := iamdb.GetSellerAppByIDRow(r)
	d := &Don{ID: x.ID, UserID: x.UserID, ShopName: x.ShopName, Description: x.Description, TaxCode: x.TaxCode,
		Status: x.Status, RejectReason: x.RejectReason, ReviewedBy: x.ReviewedBy,
		CreatedAt: httpx.NewTime(x.CreatedAt), UpdatedAt: httpx.NewTime(x.UpdatedAt)}
	if x.ReviewedAt != nil {
		t := httpx.NewTime(*x.ReviewedAt)
		d.ReviewedAt = &t
	}
	return d
}

// Apply port apply (service.ts:17-45): đơn có mà không REJECTED ⇒ 409; đơn
// REJECTED ⇒ dùng lại (key vắng giữ giá trị cũ, null ghi NULL); chưa có ⇒
// tạo mới. Không audit (Nest không audit apply).
func (s *service) Apply(ctx context.Context, userID string, in NopDon) (*Don, error) {
	cu, err := s.q.GetSellerAppByUser(ctx, userID)
	co := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if co && cu.Status != "REJECTED" {
		return nil, errDaCoDon
	}
	if co {
		r, err := s.q.ReapplySellerApp(ctx, iamdb.ReapplySellerAppParams{
			ShopName:       in.ShopName,
			SetDescription: in.Description.Co, Description: in.Description.conTro(),
			SetTaxCode: in.TaxCode.Co, TaxCode: in.TaxCode.conTro(),
			Luc: s.luc(), UserID: userID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("sellerapp reapply: %w", errKhongCoDong)
		}
		if err != nil {
			return nil, err
		}
		return donTu(r), nil
	}
	r, err := s.q.InsertSellerApp(ctx, iamdb.InsertSellerAppParams{
		UserID: userID, ShopName: in.ShopName, Description: in.Description.conTro(),
		TaxCode: in.TaxCode.conTro(), Luc: s.luc(),
	})
	if err != nil {
		return nil, err
	}
	return donTu(r), nil
}

// Approve port approve (service.ts:47-102): đọc đơn NGOÀI transaction (404),
// rồi trong transaction: updateMany có điều kiện PENDING (0 dòng ⇒ 409), tạo
// shop, nâng role SELLER. Audit sau COMMIT (fire-and-forget).
func (s *service) Approve(ctx context.Context, id, adminID string, ng audit.Nguon) (*KetQuaDuyet, error) {
	app, err := s.q.GetSellerAppByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errKhongThayDon
	}
	if err != nil {
		return nil, err
	}
	var shopID uuid.UUID
	tx, err := pg.BatDauTxHan(ctx, s.pool, s.han, s.log)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := tx.Chay(ctx, func(ctx context.Context, c pgx.Tx) error {
		q := iamdb.New(c)
		luc := s.luc()
		n, err := q.ApproveSellerApp(ctx, iamdb.ApproveSellerAppParams{AdminID: adminID, Luc: luc, ID: id})
		if err != nil {
			return err
		}
		if n == 0 {
			return errDaXuLy
		}
		if shopID, err = q.InsertShopForApp(ctx, iamdb.InsertShopForAppParams{
			Name: app.ShopName, Description: app.Description, OwnerID: app.UserID, Luc: luc,
		}); err != nil {
			return err
		}
		n, err = q.PromoteUserToSeller(ctx, iamdb.PromoteUserToSellerParams{Luc: luc, ID: app.UserID})
		if err != nil {
			return err
		}
		if n == 0 {
			return errKhongCoDong
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	s.au.Ghi(ctx, audit.Muc{UserID: adminID, Action: "seller_application.approved", EntityType: "SellerApplication",
		EntityID: id, OldValue: jsonTu(struct {
			Status string `json:"status"`
		}{app.Status}), NewValue: jsonTu(struct {
			Status    string    `json:"status"`
			NewShopID uuid.UUID `json:"newShopId"`
		}{"APPROVED", shopID}), Nguon: ng})
	return &KetQuaDuyet{ApplicationID: id, Status: "APPROVED", ShopID: shopID}, nil
}

// Reject port reject (service.ts:104-137): đọc trước (404, oldValue), update
// không điều kiện trạng thái (Nest cho reject cả đơn đã APPROVED), audit.
func (s *service) Reject(ctx context.Context, id, adminID, reason string, ng audit.Nguon) (*Don, error) {
	cu, err := s.q.GetSellerAppByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errKhongThayDon
	}
	if err != nil {
		return nil, err
	}
	r, err := s.q.RejectSellerApp(ctx, iamdb.RejectSellerAppParams{Reason: reason, AdminID: adminID, Luc: s.luc(), ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("sellerapp reject: %w", errKhongCoDong)
	}
	if err != nil {
		return nil, err
	}
	s.au.Ghi(ctx, audit.Muc{UserID: adminID, Action: "seller_application.rejected", EntityType: "SellerApplication",
		EntityID: id, OldValue: jsonTu(struct {
			Status string `json:"status"`
		}{cu.Status}), NewValue: jsonTu(struct {
			Status       string `json:"status"`
			RejectReason string `json:"rejectReason"`
		}{"REJECTED", reason}), Nguon: ng})
	return donTu(r), nil
}

// Mine port getMyApplication: không có ⇒ nil (data null).
func (s *service) Mine(ctx context.Context, userID string) (*Don, error) {
	r, err := s.q.GetSellerAppByUser(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return donTu(r), nil
}

// Pending port getPendingApplications: luôn mảng (rỗng ⇒ []).
func (s *service) Pending(ctx context.Context) ([]*Don, error) {
	rs, err := s.q.ListPendingSellerApps(ctx)
	if err != nil {
		return nil, err
	}
	ra := make([]*Don, 0, len(rs))
	for _, r := range rs {
		ra = append(ra, donTu(r))
	}
	return ra, nil
}

// jsonTu: giá trị audit (struct có thứ tự key) ⇒ JSON. Lỗi chỉ khi kiểu sai
// ⇒ panic (lỗi lập trình).
func jsonTu(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}
