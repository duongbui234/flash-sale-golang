package golden

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"testing"
)

// TestGolden_KhongLoBiMat chốt chặn mật khẩu seed (và hash/token) quay lại
// requests.yaml hay responses/*.json. KHÔNG bao giờ in giá trị bí mật: lỗi chỉ
// nêu tên file và tên biến/mẫu.
//
// Hai phần:
//   - Giá trị của SMOKE_USER_PASSWORD, SEED_USER_PASSWORD: chỉ kiểm khi biến
//     có trong môi trường. `make test` có thể chạy không nạp `.env`; khi đó
//     phần này tự bỏ qua và chỉ còn phần regex — hành vi chấp nhận được. Nạp
//     `.env` (set -a && . ./.env && set +a) để kiểm đủ.
//   - Không phụ thuộc env: không file nào chứa hash bcrypt hay JWT.
func TestGolden_KhongLoBiMat(t *testing.T) {
	files := []string{RequestsPath()}
	resp, err := filepath.Glob(filepath.Join(ResponsesDir(), "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	files = append(files, resp...)
	sort.Strings(files)
	if len(resp) == 0 {
		t.Fatal("không thấy file responses/*.json nào — đường dẫn sai?")
	}

	bi := map[string][]byte{}
	for _, name := range []string{"SMOKE_USER_PASSWORD", "SEED_USER_PASSWORD"} {
		if v := os.Getenv(name); v != "" {
			bi[name] = []byte(v)
		}
	}
	mau := map[string]*regexp.Regexp{
		"hash bcrypt": regexp.MustCompile(`\$2[aby]\$[0-9]{2}\$`),
		"JWT":         regexp.MustCompile(`eyJ[A-Za-z0-9_-]{8,}\.eyJ`),
	}

	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		ten := filepath.Base(f)
		for name, v := range bi {
			if bytes.Contains(raw, v) {
				t.Errorf("%s chứa giá trị của biến %s", ten, name)
			}
		}
		for loai, re := range mau {
			if re.Match(raw) {
				t.Errorf("%s chứa %s", ten, loai)
			}
		}
	}
}
