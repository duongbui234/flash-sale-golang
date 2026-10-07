package pg

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

// NhanLoi: lỗi Postgres ⇒ SQLSTATE (kể cả khi bị bọc), loai rỗng; lỗi khác ⇒
// sqlstate rỗng và nhãn cố định — het_han, huy (kể cả khi bị bọc) hay kiểu lỗi
// %T. Không nhãn nào mang chữ lỗi: chữ lỗi của pgx trích được giá trị cột
// (22P02 chép nguyên chuỗi không phải uuid, đây là email).
func TestNhanLoi_NhanCoDinhKhongGiaTri(t *testing.T) {
	const biMat = "bi.mat@x.com"
	pgLoi := &pgconn.PgError{Severity: "ERROR", Code: "22P02", Message: `invalid input syntax for type uuid: "` + biMat + `"`}
	for _, c := range []struct {
		ten            string
		err            error
		sqlstate, loai string
	}{
		{"nil", nil, "", ""},
		{"PgError", pgLoi, "22P02", ""},
		{"PgError bị bọc", fmt.Errorf("ghi %s: %w", biMat, pgLoi), "22P02", ""},
		{"hết hạn", context.DeadlineExceeded, "", "het_han"},
		{"hết hạn bị bọc", fmt.Errorf("acquire %s: %w", biMat, context.DeadlineExceeded), "", "het_han"},
		{"huỷ", context.Canceled, "", "huy"},
		{"huỷ bị bọc", fmt.Errorf("rollback %s: %w", biMat, context.Canceled), "", "huy"},
		{"lỗi chữ", errors.New("mất kết nối khi gửi " + biMat), "", "*errors.errorString"},
		{"lỗi mạng", &net.OpError{Op: "dial", Net: "tcp", Err: errors.New(biMat)}, "", "*net.OpError"},
	} {
		t.Run(c.ten, func(t *testing.T) {
			sqlstate, loai := NhanLoi(c.err)
			if sqlstate != c.sqlstate || loai != c.loai {
				t.Errorf("NhanLoi = (%q, %q), muốn (%q, %q)", sqlstate, loai, c.sqlstate, c.loai)
			}
			if strings.Contains(sqlstate+loai, "bi.mat") {
				t.Errorf("nhãn lộ giá trị: (%q, %q)", sqlstate, loai)
			}
		})
	}
}
