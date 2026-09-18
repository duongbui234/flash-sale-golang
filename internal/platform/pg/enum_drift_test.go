package pg

import (
	"os"
	"regexp"
	"sort"
	"testing"
)

// EnumTypes là một danh sách CHÉP TAY 21 tên enum. Nó nằm NGOÀI mọi gate
// hiện có:
//   - CI drift gate chỉ so db/schema.sql (với Prisma migrations) và code
//     sqlc sinh ra trong internal/ (với `sqlc generate`) — không đụng tới
//     EnumTypes.
//   - SelfTest lặp trên chính EnumTypes, nên nó pass bất kể danh sách có
//     đầy đủ hay không: một enum thứ 22 do Prisma thêm sẽ KHÔNG được đăng
//     ký, KHÔNG có gì đỏ, và chỉ lộ ra ở runtime khi một query chạm vào
//     cột đó ("unknown oid" hoặc scan sai kiểu).
//
// Test này đóng đúng cái lỗ đó: đọc db/schema.sql (đã là artifact được CI
// gate so với Prisma migrations) và so BẰNG TẬP với EnumTypes. Không cần
// database — chạy được cả ở -short, cả trên CI job `unit`.
//
// Hệ quả dây chuyền có chủ đích: schema.sql đổi ⇒ test này đỏ ⇒ người sửa
// buộc phải nhìn EnumTypes. Đó chính là thứ trước đây không tồn tại.
var createEnumRx = regexp.MustCompile(`(?m)^CREATE TYPE ([a-z_][a-z0-9_]*)\."([^"]+)" AS ENUM`)

func enumsTuSchemaSQL(t *testing.T) []string {
	t.Helper()
	// Đường dẫn tương đối từ internal/platform/pg/ về gốc repo.
	raw, err := os.ReadFile("../../../db/schema.sql")
	if err != nil {
		t.Fatalf("db/schema.sql phải tồn tại (đã commit) nhưng đọc lỗi: %v", err)
	}
	ms := createEnumRx.FindAllStringSubmatch(string(raw), -1)
	if len(ms) == 0 {
		t.Fatal("không parse được CREATE TYPE ... AS ENUM nào từ db/schema.sql — " +
			"pg_dump đã đổi định dạng? Sửa createEnumRx, ĐỪNG nới lỏng assertion.")
	}
	out := make([]string, 0, len(ms))
	for _, m := range ms {
		out = append(out, m[1]+"."+m[2])
	}
	return out
}

func TestEnumTypes_KhopDbSchemaSQL(t *testing.T) {
	want := enumsTuSchemaSQL(t)

	inSchema := map[string]bool{}
	for _, n := range want {
		inSchema[n] = true
	}
	inGo := map[string]bool{}
	for _, n := range EnumTypes {
		if inGo[n] {
			t.Errorf("pg.EnumTypes có %q hai lần", n)
		}
		inGo[n] = true
	}

	var thieu, thua []string
	for n := range inSchema {
		if !inGo[n] {
			thieu = append(thieu, n)
		}
	}
	for n := range inGo {
		if !inSchema[n] {
			thua = append(thua, n)
		}
	}
	sort.Strings(thieu)
	sort.Strings(thua)

	if len(thieu) > 0 {
		t.Errorf("db/schema.sql có %d enum mà pg.EnumTypes THIẾU: %v\n"+
			"  ⇒ AfterConnect sẽ không đăng ký chúng; query chạm vào cột đó hỏng "+
			"ở RUNTIME chứ không ở build. Thêm vào EnumTypes.", len(thieu), thieu)
	}
	if len(thua) > 0 {
		t.Errorf("pg.EnumTypes có %d enum mà db/schema.sql KHÔNG có: %v\n"+
			"  ⇒ LoadType sẽ lỗi \"type does not exist\" và MỌI lần lấy connection "+
			"đều hỏng. Gỡ khỏi EnumTypes.", len(thua), thua)
	}

	// Comment trên EnumTypes nói "21 enum". Con số đó cũng là một khẳng định
	// có thể trôi — chốt luôn để lần sau đổi phải đổi cả comment.
	if len(EnumTypes) != len(want) {
		t.Errorf("len(EnumTypes) = %d, db/schema.sql có %d", len(EnumTypes), len(want))
	}
}

// Thứ tự trong EnumTypes không ảnh hưởng hành vi, nhưng giữ nó sorted làm
// diff review đọc được và khiến việc chèn thêm enum trở nên máy móc.
func TestEnumTypes_DaSapXep(t *testing.T) {
	if !sort.StringsAreSorted(EnumTypes) {
		t.Error("pg.EnumTypes chưa sắp xếp — giữ sorted để diff dễ đọc khi Prisma thêm enum")
	}
}
