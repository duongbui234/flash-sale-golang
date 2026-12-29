package testes

import (
	"net/url"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// giuKhoa giữ khoá file theo cổng của Elasticsearch tạm tới hết t: mỗi gói test
// là một tiến trình, và hai gói cùng xoá products_v* thì làm hỏng nhau. Đường dẫn
// cố định ở /tmp, không theo TMPDIR, vì các gói có thể chạy với TMPDIR khác nhau
// mà vẫn chung một Elasticsearch.
func giuKhoa(t *testing.T, dc string) {
	t.Helper()
	u, err := url.Parse(dc)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join("/tmp", "flash-sale-golang-es-"+u.Port()+".lock"), os.O_RDWR|os.O_CREATE, 0o666)
	if err != nil {
		t.Fatalf("testes: khoá: %v", err)
	}
	for {
		if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != syscall.EINTR {
			break
		}
	}
	if err != nil {
		t.Fatalf("testes: khoá: %v", err)
	}
	t.Cleanup(func() { _ = f.Close() }) // đóng file là nhả khoá
}
