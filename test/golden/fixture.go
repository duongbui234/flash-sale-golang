package golden

// Fixture lưu theo hash nội dung (spec SP1 §12.5; việc hoãn M12 của lát 1b.2).
//
// scripts/capture-golden.sh vẫn dump fixture NGAY TRƯỚC từng request, cùng lượt
// chụp (không đổi khoảng hở dump → chụp), nhưng ghi file theo nội dung:
// fixtures/<12 ký tự hex đầu của sha256>.sql. Hai lần dump trùng từng byte dùng
// chung một file; lần dump lệch thành file mới, tức drift lộ ra trong git diff.
// Ánh xạ id golden → file nằm ở fixtures/chi-muc.yaml, cũng do capture ghi.
// File golden (responses/*.json) không mang tên file fixture: chỉ mục là nơi
// DUY NHẤT giữ ánh xạ, nên gộp fixture không đổi byte nào của golden.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"gopkg.in/yaml.v3"
)

// TenChiMucFixture là tên file chỉ mục trong FixturesDir().
const TenChiMucFixture = "chi-muc.yaml"

// mauFileFixture: tên một file fixture — 12 ký tự hex đầu của sha256 nội dung.
// Cùng biểu thức MAU_FILE_FIXTURE trong scripts/capture-golden.sh.
var mauFileFixture = regexp.MustCompile(`^[0-9a-f]{12}\.sql$`)

// TenFixtureTheoNoiDung trả tên file mà capture-golden.sh đặt cho một fixture có
// nội dung raw: 12 ký tự hex đầu của sha256(raw) + ".sql".
func TenFixtureTheoNoiDung(raw []byte) string {
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:])[:12] + ".sql"
}

// ChiMucFixture đọc fixtures/chi-muc.yaml của repo: id golden → tên file fixture.
func ChiMucFixture() (map[string]string, error) {
	return DocChiMuc(FixturesDir())
}

// DocChiMuc đọc file chỉ mục của thư mục fixture dir: map YAML <id golden>:
// <tên file>. Khoá trùng là lỗi (yaml.v3 từ chối), tên file sai dạng cũng là
// lỗi. File chỉ có comment ⇒ map rỗng. Lỗi nêu "fixtures/chi-muc.yaml" (không
// nêu đường dẫn tuyệt đối); thiếu file thì errors.Is(err, fs.ErrNotExist).
func DocChiMuc(dir string) (map[string]string, error) {
	raw, err := os.ReadFile(filepath.Join(dir, TenChiMucFixture))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("fixtures/%s không có (chạy ./scripts/capture-golden.sh?): %w", TenChiMucFixture, fs.ErrNotExist)
	}
	if err != nil {
		return nil, fmt.Errorf("đọc fixtures/%s: %w", TenChiMucFixture, err)
	}
	var m map[string]string
	if err := yaml.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("fixtures/%s hỏng: %w", TenChiMucFixture, err)
	}
	for _, id := range slices.Sorted(maps.Keys(m)) {
		if !mauFileFixture.MatchString(m[id]) {
			return nil, fmt.Errorf("fixtures/%s: golden %q trỏ tới %q — muốn <12 ký tự hex đầu của sha256>.sql",
				TenChiMucFixture, id, m[id])
		}
	}
	if m == nil {
		m = map[string]string{}
	}
	return m, nil
}

// FixtureFile trả tên file fixture (vd "4f919493c954.sql") của golden id, theo
// chỉ mục.
func FixtureFile(id string) (string, error) {
	m, err := ChiMucFixture()
	if err != nil {
		return "", err
	}
	f, ok := m[id]
	if !ok {
		return "", fmt.Errorf("golden %q không có mục trong fixtures/%s (chạy ./scripts/capture-golden.sh?)", id, TenChiMucFixture)
	}
	return f, nil
}

// DocFixture đọc nội dung file fixture ten (tên lấy từ chỉ mục): data do
// scripts/dump-fixture.sh sinh CÙNG LƯỢT chụp (pg_dump --data-only
// --column-inserts cho bảng nguyên, INSERT … json_populate_record cho phần tử
// WHERE), nạp được bằng pgx Exec (simple protocol, nhiều câu lệnh).
func DocFixture(ten string) (string, error) {
	if !mauFileFixture.MatchString(ten) {
		return "", fmt.Errorf("tên fixture %q sai dạng: muốn <12 ký tự hex đầu của sha256>.sql", ten)
	}
	raw, err := os.ReadFile(filepath.Join(FixturesDir(), ten))
	if err != nil {
		return "", fmt.Errorf("đọc fixture %s: %w (chạy ./scripts/capture-golden.sh?)", ten, err)
	}
	return string(raw), nil
}

// FixtureSQL đọc fixture của golden id: tra chỉ mục rồi DocFixture.
func FixtureSQL(id string) (string, error) {
	f, err := FixtureFile(id)
	if err != nil {
		return "", err
	}
	return DocFixture(f)
}

// KiemThuMucFixture là chốt của thư mục fixture dir (spec SP1 §12.5), chạy ở
// -short trên repo thật (TestFixture_ChiMucKhopFileVaGolden), trên thư mục tổng
// hợp, và trên thư mục mà chính scripts/capture-golden.sh vừa ghi
// (test/integration/capture_golden_test.go). coFixture là id các golden có
// request.fixture. Trả vi phạm theo thứ tự ổn định:
//   - chỉ mục đọc được (thiếu chỉ mục khi có golden kèm fixture là vi phạm);
//   - golden kèm fixture ⇔ có mục trong chỉ mục;
//   - file mà chỉ mục trỏ tới tồn tại;
//   - mọi file khác trong thư mục có tên <12 hex>.sql, đúng sha256 nội dung,
//     và được ít nhất một mục trỏ tới (không file mồ côi).
func KiemThuMucFixture(dir string, coFixture []string) []string {
	chiMuc, err := DocChiMuc(dir)
	if errors.Is(err, fs.ErrNotExist) && len(coFixture) == 0 {
		chiMuc, err = map[string]string{}, nil
	}
	if err != nil {
		return []string{err.Error()}
	}

	var bad []string
	laFixture := make(map[string]bool, len(coFixture))
	for _, id := range coFixture {
		laFixture[id] = true
		if _, co := chiMuc[id]; !co {
			bad = append(bad, fmt.Sprintf("golden %q kèm fixture nhưng %s không có mục cho nó — chụp lại bằng scripts/capture-golden.sh",
				id, TenChiMucFixture))
		}
	}
	duocTro := map[string]bool{}
	for _, id := range slices.Sorted(maps.Keys(chiMuc)) {
		ten := chiMuc[id]
		duocTro[ten] = true
		if !laFixture[id] {
			bad = append(bad, fmt.Sprintf("%s có mục %q nhưng không có golden %q kèm fixture — chụp lại, hoặc xoá mục đó",
				TenChiMucFixture, id, id))
		}
		if _, err := os.Stat(filepath.Join(dir, ten)); err != nil {
			bad = append(bad, fmt.Sprintf("golden %q trỏ tới fixtures/%s: %v", id, ten, err))
		}
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return append(bad, fmt.Sprintf("đọc thư mục fixtures: %v", err))
	}
	for _, e := range entries {
		ten := e.Name()
		if ten == TenChiMucFixture {
			continue
		}
		if e.IsDir() || !mauFileFixture.MatchString(ten) {
			bad = append(bad, fmt.Sprintf("fixtures/%s: tên không đúng dạng <12 ký tự hex đầu của sha256>.sql — "+
				"fixture chỉ do scripts/capture-golden.sh ghi", ten))
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, ten))
		if err != nil {
			bad = append(bad, fmt.Sprintf("fixtures/%s: %v", ten, err))
			continue
		}
		if muon := TenFixtureTheoNoiDung(raw); muon != ten {
			bad = append(bad, fmt.Sprintf("fixtures/%s: sha256 nội dung là %s — file đã bị sửa sau khi chụp; chụp lại", ten, muon))
		}
		if !duocTro[ten] {
			bad = append(bad, fmt.Sprintf("fixtures/%s mồ côi: không mục nào trong %s trỏ tới — xoá đi", ten, TenChiMucFixture))
		}
	}
	return bad
}
