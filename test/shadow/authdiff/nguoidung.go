package authdiff

// Dòng iam.users của golden offline và authdiff lát 2b (spec SP2 §10.3 mục
// "DB", §12.5.3 "dbSau", §12.5.5; hợp đồng 2b §2 Task 10). Hash mật khẩu không
// bao giờ ra ngoài database test: dòng đọc về chỉ mang MatKhauChuan (phiên bản,
// cost, có khớp mật khẩu thử không) — salt bcrypt ngẫu nhiên nên không so byte.
//
// Bản JS của DocUser nằm ở scripts/probe/p-auth-offline.mjs (docUser): golden
// ghi dbSau của phía Nest, replay so với DocUser của phía Go bằng SoDongUser.

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

// DauMatKhauDai: dấu thay của mật khẩu lượt đệm "x" tới đúng DoDaiMatKhauDai
// ký tự (spec SP2 §12.5.3: hash phải khớp cả 100 ký tự lẫn 72 ký tự đầu).
// Không chồng lên DauMatKhau: ký tự sau "«matkhau" là "-", không phải "»".
const DauMatKhauDai = "«matkhau-dai»"

// DoDaiMatKhauDai: độ dài của mật khẩu mà DauMatKhauDai thay vào.
const DoDaiMatKhauDai = 100

// MatKhauDai: matKhau + "x" lặp tới đúng DoDaiMatKhauDai ký tự (vẫn qua Matches
// của LoginDto: chỉ thêm chữ). matKhau dài hơn ⇒ trả nguyên.
func MatKhauDai(matKhau string) string {
	if len(matKhau) >= DoDaiMatKhauDai {
		return matKhau
	}
	return matKhau + strings.Repeat("x", DoDaiMatKhauDai-len(matKhau))
}

// ThayDauMatKhau thay DauMatKhauDai rồi DauMatKhau trong than bằng mật khẩu của
// lượt (probe và replay cùng luật; dấu chỉ nằm trong `body` văn bản của mục).
func ThayDauMatKhau(than []byte, matKhau string) []byte {
	if than == nil {
		return nil
	}
	s := strings.ReplaceAll(string(than), DauMatKhauDai, MatKhauDai(matKhau))
	return []byte(strings.ReplaceAll(s, DauMatKhau, matKhau))
}

// MatKhauChuan: cột password ở dạng so được (spec SP2 §10.3 "DB"; hợp đồng 2b
// §0 "Không in, không ghi bí mật": hash bcrypt chỉ ở dạng tách trường).
type MatKhauChuan struct {
	// PhienBan: chữ phụ của bcrypt ("2a", "2b", "2y"); "khac" khi cột không
	// phải hash bcrypt (chuỗi giữ chỗ của seed, "__anonymized__"…).
	PhienBan string `json:"phienBan"`
	Cost     int    `json:"cost"`
	// KhopMatKhauThu: bcrypt so mật khẩu thử (nguyên văn) với hash — như
	// bcrypt.compare của Node: chỉ 72 byte đầu có nghĩa.
	KhopMatKhauThu bool `json:"khopMatKhauThu"`
	// Khop72Dau: so 72 byte đầu của mật khẩu thử (mật khẩu ngắn hơn ⇒ nguyên văn).
	Khop72Dau bool `json:"khop72Dau"`
}

// DongUser là một dòng iam.users (mọi cột trừ phone, avatar — auth không ghi).
type DongUser struct {
	ID        string       `json:"id"`
	Email     string       `json:"email"`
	Name      *string      `json:"name"`
	Role      string       `json:"role"`
	Status    int          `json:"status"`
	Deleted   int          `json:"deleted"`
	MatKhau   MatKhauChuan `json:"matKhau"`
	CreatedAt time.Time    `json:"createdAt"`
	UpdatedAt time.Time    `json:"updatedAt"`
}

// tienToBcrypt: "$2" — dựng bằng ghép chuỗi để file này không chứa chuỗi khớp
// mẫu hash bcrypt của quét bí mật (hợp đồng 2b §0).
var tienToBcrypt = "$" + "2"

// ChuanMatKhau: MatKhauChuan của hash với mật khẩu thử matKhauThu.
func ChuanMatKhau(hash, matKhauThu string) MatKhauChuan {
	var ra MatKhauChuan
	if len(hash) == 60 && strings.HasPrefix(hash, tienToBcrypt) && strings.ContainsRune("aby", rune(hash[2])) &&
		hash[3] == '$' && hash[6] == '$' && laChuSo(hash[4]) && laChuSo(hash[5]) {
		ra.PhienBan, ra.Cost = hash[1:3], int(hash[4]-'0')*10+int(hash[5]-'0')
	}
	if ra.PhienBan == "" {
		return MatKhauChuan{PhienBan: "khac"}
	}
	pw72 := matKhauThu
	if len(pw72) > 72 {
		pw72 = pw72[:72]
	}
	ra.KhopMatKhauThu = bcrypt.CompareHashAndPassword([]byte(hash), []byte(matKhauThu)) == nil
	ra.Khop72Dau = bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw72)) == nil
	return ra
}

func laChuSo(c byte) bool { return c >= '0' && c <= '9' }

// cauDocUser: dòng iam.users của một email (so phân biệt hoa thường, như
// findUnique của Prisma).
const cauDocUser = `SELECT id::text, email, name, role::text, status, deleted, password, created_at, updated_at
  FROM iam.users WHERE email = $1 ORDER BY id`

// DocUser đọc các dòng iam.users có email (0 hay 1 dòng: email là unique),
// password ở dạng MatKhauChuan với mật khẩu thử matKhauThu. created_at,
// updated_at (timestamp không múi giờ) đọc ra UTC.
func DocUser(ctx context.Context, pool *pgxpool.Pool, email, matKhauThu string) ([]DongUser, error) {
	rows, err := pool.Query(ctx, cauDocUser, email)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ra []DongUser
	for rows.Next() {
		var d DongUser
		var hash string
		if err := rows.Scan(&d.ID, &d.Email, &d.Name, &d.Role, &d.Status, &d.Deleted, &hash, &d.CreatedAt, &d.UpdatedAt); err != nil {
			return nil, err
		}
		d.MatKhau = ChuanMatKhau(hash, matKhauThu)
		d.CreatedAt, d.UpdatedAt = d.CreatedAt.UTC(), d.UpdatedAt.UTC()
		ra = append(ra, d)
	}
	return ra, rows.Err()
}

// SoDongUser so hai danh sách dòng iam.users theo thứ tự, mọi cột (spec SP2
// §10.3 "DB": created_at, updated_at tuyệt đối — đồng hồ ảo; password so dạng
// MatKhauChuan). Rỗng = khớp.
func SoDongUser(nest, goD []DongUser) []string {
	var lech []string
	if len(nest) != len(goD) {
		lech = append(lech, fmt.Sprintf("iam.users: Nest %d dòng, Go %d dòng", len(nest), len(goD)))
	}
	for i := range min(len(nest), len(goD)) {
		n, g := nest[i], goD[i]
		for _, c := range []struct {
			ten  string
			a, b string
		}{
			{"id", n.ID, g.ID}, {"email", n.Email, g.Email}, {"name", chuoiNull(n.Name), chuoiNull(g.Name)},
			{"role", n.Role, g.Role}, {"status", strconv.Itoa(n.Status), strconv.Itoa(g.Status)},
			{"deleted", strconv.Itoa(n.Deleted), strconv.Itoa(g.Deleted)},
			{"password", fmt.Sprintf("%+v", n.MatKhau), fmt.Sprintf("%+v", g.MatKhau)},
			{"created_at", n.CreatedAt.UTC().Format(time.RFC3339Nano), g.CreatedAt.UTC().Format(time.RFC3339Nano)},
			{"updated_at", n.UpdatedAt.UTC().Format(time.RFC3339Nano), g.UpdatedAt.UTC().Format(time.RFC3339Nano)},
		} {
			if c.a != c.b {
				lech = append(lech, fmt.Sprintf("iam.users[%d] %s: Nest %s, Go %s", i, c.ten, c.a, c.b))
			}
		}
	}
	return lech
}

// mauTenDBThu: tên database test của test/testdb (schema_selftest_<12 hex>).
var mauTenDBThu = regexp.MustCompile(`^schema_selftest_[0-9a-f]{12}$`)

// DatMatKhauSeed đặt cột password của MỌI dòng iam.users là MỘT hash bcrypt
// (golang.org/x/crypto/bcrypt, cost, chữ phụ "2b" như bcrypt của Node) của
// matKhau — như datLaiDB của app Nest offline. Chỉ chạy trên database test
// schema_selftest_<12 hex> (kiểm current_database() trước khi ghi). matKhau và
// hash không in, không trả ra.
func DatMatKhauSeed(ctx context.Context, pool *pgxpool.Pool, matKhau string, cost int) error {
	var ten string
	if err := pool.QueryRow(ctx, "SELECT current_database()").Scan(&ten); err != nil {
		return err
	}
	if !mauTenDBThu.MatchString(ten) {
		return fmt.Errorf("DatMatKhauSeed: database %q không phải database test schema_selftest_<12 hex>", ten)
	}
	h, err := bcrypt.GenerateFromPassword([]byte(matKhau), cost)
	if err != nil {
		return fmt.Errorf("DatMatKhauSeed: bcrypt: %w", err)
	}
	if len(h) < 3 || string(h[:3]) != tienToBcrypt+"a" {
		return fmt.Errorf("DatMatKhauSeed: bcrypt trả chữ phụ lạ")
	}
	h[2] = 'b'
	_, err = pool.Exec(ctx, "UPDATE iam.users SET password = $1", string(h))
	return err
}
