package storage

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"testing"
)

// TestXoaNhuDaXoa: deleteBlobAndRow coi lỗi removeObject là "đã xoá" khi
// e.message của minio-js 8.0.7 khớp /NoSuchKey|NotFound/i. message là:
// thân XML có ⇒ <Message> của thân (parseError); không thân ⇒ chuỗi cố định
// theo mã (404 'Not Found' — có dấu cách, KHÔNG khớp), mã khác lấy
// x-minio-error-desc khi có cả x-minio-error-code (parseResponseError); lỗi
// mạng ⇒ message của Node (getaddrinfo ENOTFOUND khớp — NB-113); tên object
// sai ⇒ 'Invalid object name: <key>'.
func TestXoaNhuDaXoa(t *testing.T) {
	dns := func(notFound bool) error {
		return &url.Error{Op: "Delete", URL: "http://minio:9000/b/k",
			Err: &net.OpError{Op: "dial", Err: &net.DNSError{Err: "no such host", Name: "minio", IsNotFound: notFound}}}
	}
	cases := []struct {
		ten string
		err error
		key string
		co  bool
	}{
		{"404 không thân", &LoiS3{Status: 404}, "k", false},
		{"404 XML NoSuchKey chuẩn", &LoiS3{Status: 404, coThan: true, Code: "NoSuchKey", Msg: "The specified key does not exist."}, "k", false},
		{"XML Message có NoSuchKey", &LoiS3{Status: 404, coThan: true, Msg: "NoSuchKey: giả"}, "k", true},
		{"XML Message notfound thường", &LoiS3{Status: 500, coThan: true, Msg: "object notfound"}, "k", true},
		{"500 XML khác", &LoiS3{Status: 500, coThan: true, Code: "InternalError", Msg: "lỗi giả"}, "k", false},
		{"400 desc minio đủ code", &LoiS3{Status: 400, maMinio: "XMinio", moTaMinio: "Key NotFound"}, "k", true},
		{"400 desc thiếu code", &LoiS3{Status: 400, moTaMinio: "Key NotFound"}, "k", false},
		{"403 bỏ desc minio", &LoiS3{Status: 403, maMinio: "X", moTaMinio: "NotFound"}, "k", false},
		{"thân có thì bỏ desc", &LoiS3{Status: 400, coThan: true, Msg: "khác", maMinio: "X", moTaMinio: "NotFound"}, "k", false},
		{"DNS NXDOMAIN", dns(true), "k", true},
		{"DNS tạm thời", dns(false), "k", false},
		{"từ chối kết nối", &url.Error{Op: "Delete", URL: "u", Err: errors.New("connect: connection refused")}, "k", false},
		{"tên object sai chứa notfound", ErrTenObject, strings.Repeat("a", 1020) + "NotFound", true},
		{"tên object rỗng", ErrTenObject, "", false},
		{"bọc", fmt.Errorf("x: %w", &LoiS3{Status: 404, coThan: true, Msg: "NoSuchKey"}), "k", true},
	}
	for _, c := range cases {
		if got := xoaNhuDaXoa(c.err, c.key); got != c.co {
			t.Errorf("%s: xoaNhuDaXoa = %v, muốn %v (message JS %q)", c.ten, got, c.co, thongDiepJS(c.err, c.key))
		}
	}
}

// TestJobDonFile_MoiGio: @Cron(EVERY_HOUR) ⇒ phút 0 mỗi giờ, worker file-gc.
func TestJobDonFile_MoiGio(t *testing.T) {
	j := New(Deps{}).JobDonFile()
	if j.Ten != "file-gc" || j.BieuThuc != "0 0 * * * *" || j.Loc != nil || j.Chay == nil {
		t.Fatalf("JobDonFile = %+v", j)
	}
}
