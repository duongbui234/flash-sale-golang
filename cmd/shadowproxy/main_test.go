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
//
// Bí mật là dấu dễ nhận lặp lại (biMatDai) để assert "không lộ" có nghĩa:
// output không được chứa nguyên giá trị, cũng không được chứa dấu — bắt cả lộ
// một phần (cắt ngắn, che nửa vời). Với "kkkk…" thì assert gần như rỗng: một
// dòng log in 8 byte đầu của bí mật vẫn lọt.
func TestShadowproxy_BiMatMirror(t *testing.T) {
	if os.Getenv(bienChayMain) == "1" {
		main()
		return
	}
	cases := []struct {
		ten, secret, muonLog, khongMuonLog string
	}{
		{"thieu", "", "SHADOW_MIRROR_SECRET", "nạp routes.yaml"},
		{"31 byte", biMatDai(31), "SHADOW_MIRROR_SECRET", "nạp routes.yaml"},
		{"du 32 byte", biMatDai(32), "nạp routes.yaml", "SHADOW_MIRROR_SECRET"},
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
			if tc.secret != "" && (strings.Contains(string(out), tc.secret) || strings.Contains(string(out), dauBiMat)) {
				t.Errorf("log lộ giá trị bí mật (hay một phần, dấu %q); output:\n%s", dauBiMat, out)
			}
		})
	}
}

// dauBiMat lặp kín mọi bí mật thử — chuỗi không bao giờ tự xuất hiện trong
// log. Vì bí mật là dauBiMat lặp lại, mọi đoạn con dài từ 2*len(dauBiMat)-1
// byte (9) của nó đều chứa trọn dauBiMat: lộ một phần (cắt đầu, cắt đuôi,
// che nửa vời) cũng bị bắt.
const dauBiMat = "BIMAT"

// biMatDai dựng bí mật thử dài đúng n byte bằng cách lặp dauBiMat.
func biMatDai(n int) string {
	return strings.Repeat(dauBiMat, n/len(dauBiMat)+1)[:n]
}
