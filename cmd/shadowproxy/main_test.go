package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// bienChayMain: khi biến này bằng "1", TestShadowproxy_BiMatMirror chạy
// main() thật trong tiến trình con — cách duy nhất để quan sát os.Exit.
const bienChayMain = "SHADOWPROXY_TEST_CHAY_MAIN"

// TestShadowproxy_BiMatMirror: SHADOW_MIRROR_SECRET bắt buộc, tối thiểu 32
// byte (spec §4.2 mục 4). Thiếu hay ngắn hơn thì tiến trình exit 1 NGAY, trước
// cả khi nạp routes.yaml, và log không bao giờ chứa giá trị bí mật. Ca đủ 32
// byte chứng minh bước kiểm cho qua: tiến trình đi tiếp tới routes.yaml (trỏ
// vào file không tồn tại nên dừng ở đó, không mở cổng nào).
func TestShadowproxy_BiMatMirror(t *testing.T) {
	if os.Getenv(bienChayMain) == "1" {
		main()
		return
	}
	cases := []struct {
		ten, secret, muonLog, khongMuonLog string
	}{
		{"thieu", "", "SHADOW_MIRROR_SECRET", "nạp routes.yaml"},
		{"31 byte", strings.Repeat("k", 31), "SHADOW_MIRROR_SECRET", "nạp routes.yaml"},
		{"du 32 byte", strings.Repeat("k", 32), "nạp routes.yaml", "SHADOW_MIRROR_SECRET"},
	}
	for _, tc := range cases {
		t.Run(tc.ten, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestShadowproxy_BiMatMirror$")
			// Biến trùng khoá: exec dùng giá trị CUỐI, nên các dòng dưới đè
			// SHADOW_MIRROR_SECRET có sẵn trong môi trường của người chạy.
			cmd.Env = append(os.Environ(),
				bienChayMain+"=1",
				"SHADOW_MIRROR_SECRET="+tc.secret,
				"ROUTES_FILE="+filepath.Join(t.TempDir(), "khong-ton-tai.yaml"),
			)
			out, err := cmd.CombinedOutput()
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
				t.Fatalf("err = %v, muốn exit 1; output:\n%s", err, out)
			}
			if !strings.Contains(string(out), tc.muonLog) {
				t.Errorf("log thiếu %q; output:\n%s", tc.muonLog, out)
			}
			if strings.Contains(string(out), tc.khongMuonLog) {
				t.Errorf("log không được chứa %q; output:\n%s", tc.khongMuonLog, out)
			}
			if tc.secret != "" && strings.Contains(string(out), tc.secret) {
				t.Errorf("log lộ giá trị bí mật; output:\n%s", out)
			}
		})
	}
}
