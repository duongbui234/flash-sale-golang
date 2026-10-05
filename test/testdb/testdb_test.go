package testdb

// Unit test của phần không cần Postgres (chạy ở -short): đường dẫn seed và
// luật tên seed của NapSeed. Phần nạp thật được integration của module dùng
// seed khoá (internal/iam/rbac: TestNapSeed_RBAC_DuDong), vì `make test-int`
// không quét ./test/testdb/.

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestDuongDanSeed_TroThuMucSeed: đường tuyệt đối tới test/testdb/seed/<ten>,
// và fixture RBAC có ở đó.
func TestDuongDanSeed_TroThuMucSeed(t *testing.T) {
	p := DuongDanSeed("rbac.sql")
	if !filepath.IsAbs(p) || !strings.HasSuffix(p, filepath.Join("test", "testdb", "seed", "rbac.sql")) {
		t.Fatalf("DuongDanSeed(rbac.sql) = %q, muốn đường tuyệt đối …/test/testdb/seed/rbac.sql", p)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("fixture RBAC: %v", err)
	}
}

// tbGhiFatal ghi thông điệp Fatalf rồi dừng goroutine như testing.T, để test
// được nhánh Fatal của NapSeed mà không làm đỏ test bao ngoài.
type tbGhiFatal struct {
	testing.TB
	loi string
}

func (g *tbGhiFatal) Helper() {}

func (g *tbGhiFatal) Fatalf(format string, a ...any) {
	g.loi = fmt.Sprintf(format, a...)
	runtime.Goexit()
}

// TestNapSeed_TenKhongPhaiFile_Fatal: tên rỗng, ".", "..", có dấu phân cách
// (đi ra ngoài test/testdb/seed hay vào thư mục con) ⇒ Fatal TRƯỚC khi đọc
// file hay chạm database.
func TestNapSeed_TenKhongPhaiFile_Fatal(t *testing.T) {
	for _, ten := range []string{"", ".", "..", "../../db/schema.sql", "seed/rbac.sql", "/etc/hostname", "rbac.sql/"} {
		g := &tbGhiFatal{TB: t}
		xong := make(chan struct{})
		go func() {
			defer close(xong)
			// NapSeed đi tiếp (không từ chối tên) thì chạm db.Conn nil và
			// panic: ghi lại thay vì làm sập cả binary test.
			defer func() {
				if r := recover(); r != nil {
					g.loi = fmt.Sprint("panic: ", r)
				}
			}()
			NapSeed(g, &DB{}, ten)
		}()
		<-xong
		if !strings.Contains(g.loi, "không phải tên file") {
			t.Errorf("NapSeed(%q): Fatal %q, muốn từ chối tên", ten, g.loi)
		}
	}
}
