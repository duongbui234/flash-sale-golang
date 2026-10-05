// internal/iam/auth/store.go
//
// Module iam/auth là phần PHÁT HÀNH của xác thực (spec SP2 §3.1, §11.3): chủ
// bảng iam.users (db/ownership.yaml); lát 2a có POST /auth/refresh và POST
// /auth/logout, lát 2b thêm login, register, lát 2c anonymize. Ký JWT, phiên
// Redis và CSRF nằm ở platform/authn, ghi audit ở platform/audit, mảng
// permissions ở iam/rbac; module này nối chúng theo đúng luồng của
// AuthService/AuthController.
//
// File này bọc code sqlc của db/query/iam/auth.sql (ADR-004 §5 "store.go").
package auth

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/iam/internal/iamdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
)

// khoUser là phần đọc iam.users mà service dùng — interface nhỏ không export
// (ADR-004 §5): unit test thay bằng kho giả.
//
// userTheoID trả (user, true, nil) khi có dòng, (_, false, nil) khi không có;
// lỗi khác — kể cả 22P02 khi id không phải uuid, hết hạn lấy kết nối — trả
// nguyên cho service (Nest: lỗi Prisma không ai bắt ⇒ 500).
type khoUser interface {
	userTheoID(ctx context.Context, id string) (authn.NguoiDung, bool, error)
}

// store chạy câu trên một kết nối lấy từ pool, chờ lấy tối đa han
// (pg.HanLayKetNoi ở production): như pg.Pool{connectionTimeoutMillis:
// 10_000} của Nest (prisma.service.ts:14-19), pg-pool áp hạn cho cả chờ pool
// cạn lẫn mở kết nối mới. Service chạy dưới context.WithoutCancel (spec SP2
// A37), nên đây là hạn DUY NHẤT của việc lấy kết nối. Hạn chỉ bọc Acquire:
// câu chạy dưới ctx gốc, không hạn, như mẫu poolCoHan của search (spec SP1
// §13.A2).
type store struct {
	pool *pgxpool.Pool
	han  time.Duration
}

var _ khoUser = (*store)(nil)

// userTheoID chạy UserTheoID (db/query/iam/auth.sql). ID trả về là uuid dạng
// chuẩn của PG (chữ thường, có gạch nối), đúng chuỗi Prisma trả cho user.id;
// Role là nhãn enum iam."Role".
func (s *store) userTheoID(ctx context.Context, id string) (authn.NguoiDung, bool, error) {
	ctxHan, huy := context.WithTimeout(ctx, s.han)
	c, err := s.pool.Acquire(ctxHan)
	huy()
	if err != nil {
		return authn.NguoiDung{}, false, err
	}
	defer c.Release()
	row, err := iamdb.New(c).UserTheoID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return authn.NguoiDung{}, false, nil
	}
	if err != nil {
		return authn.NguoiDung{}, false, err
	}
	return authn.NguoiDung{ID: row.ID.String(), Role: row.Role}, true, nil
}
