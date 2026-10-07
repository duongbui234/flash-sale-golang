package pg

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
)

// NhanLoi trả nhãn cố định của một lỗi Postgres hay pgx, để ghi log mà không
// trích giá trị:
//   - *pgconn.PgError (kể cả khi bị bọc) ⇒ sqlstate = SQLSTATE, loai = "";
//   - lỗi khác ⇒ sqlstate = "" và loai = "het_han" (context.DeadlineExceeded),
//     "huy" (context.Canceled), còn lại là kiểu lỗi %T (vd. *pgconn.ConnectError,
//     *errors.errorString của "closed pool");
//   - nil ⇒ hai chuỗi rỗng.
//
// Không bao giờ dùng err.Error() trong log của đường ghi: chữ lỗi của pgx trích
// được giá trị cột hay đối số (22P02 chép nguyên chuỗi không phải uuid — với
// audit user.login.failed đó là email; spec SP2 §12.1 M6).
func NhanLoi(err error) (sqlstate, loai string) {
	if err == nil {
		return "", ""
	}
	var pe *pgconn.PgError
	switch {
	case errors.As(err, &pe):
		return pe.Code, ""
	case errors.Is(err, context.DeadlineExceeded):
		return "", "het_han"
	case errors.Is(err, context.Canceled):
		return "", "huy"
	}
	return "", fmt.Sprintf("%T", err)
}
