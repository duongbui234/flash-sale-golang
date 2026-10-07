package authdiff

// Chạy app Nest offline ở chế độ phục vụ cho authdiff (cmd/api) và cho test
// tích hợp của chính chế độ đó (test/integration).

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"testing"
	"time"
)

// ScriptAuthOffline: đường dẫn app Nest offline, tính từ gốc repo.
const ScriptAuthOffline = "scripts/probe/p-auth-offline.mjs"

// MatKhauNgauNhien: mật khẩu của một lượt authdiff, qua LoginDto (chữ, số, ≥ 8
// ký tự): "P" + 32 hex + "1". Không in, không ghi.
func MatKhauNgauNhien() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "P" + hex.EncodeToString(b) + "1", nil
}

// boDemKhoa: stderr của app, đọc được khi app còn ghi.
type boDemKhoa struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (w *boDemKhoa) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

func (w *boDemKhoa) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.String()
}

// MoAppNest chạy `node scripts/probe/p-auth-offline.mjs --phuc-vu 0
// --dieu-khien 0` ở gocRepo trên database test dbURL (testdb, tên
// schema_selftest_<12 hex>), secret CI, NODE_ENV=development,
// PROBE_MAT_KHAU=matKhau, PROBE_BCRYPT_ROUNDS=CostMatKhauSeed và
// PROBE_KHOA_DB15=da-giu — bên gọi PHẢI đang giữ khoá Redis DB 15
// (testredis.DB15). Chờ dòng sẵn sàng (≤ 2 phút), trả URL của app và của cổng
// điều khiển. Cleanup đóng stdin (app dọn dẹp rồi thoát); quá 30 s thì kill.
func MoAppNest(t testing.TB, ten, gocRepo, dbURL, matKhau string) (url, urlDieuKhien string) {
	t.Helper()
	cmd := exec.Command("node", ScriptAuthOffline, "--phuc-vu", "0", "--dieu-khien", "0")
	cmd.Dir = gocRepo
	cmd.Env = append(os.Environ(), "PROBE_DATABASE_URL="+dbURL, "JWT_SECRET="+SecretCIAccess,
		"JWT_REFRESH_SECRET="+SecretCIRefresh, "NODE_ENV=development", "PROBE_KHOA_DB15=da-giu", "PROBE_MAT_KHAU="+matKhau,
		"PROBE_BCRYPT_ROUNDS="+strconv.Itoa(CostMatKhauSeed))
	vao, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	ra, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	loi := &boDemKhoa{}
	cmd.Stderr = loi
	if err := cmd.Start(); err != nil {
		t.Fatalf("chạy app Nest offline %s: %v", ten, err)
	}
	dong := make(chan string, 1)
	docXong := make(chan struct{})
	go func() {
		defer close(docXong)
		sc := bufio.NewScanner(ra)
		if sc.Scan() {
			dong <- sc.Text()
		} else {
			dong <- ""
		}
		_, _ = io.Copy(io.Discard, ra)
	}()
	t.Cleanup(func() {
		_ = vao.Close()
		xong := make(chan error, 1)
		go func() {
			<-docXong
			xong <- cmd.Wait()
		}()
		select {
		case <-xong:
		case <-time.After(30 * time.Second):
			_ = cmd.Process.Kill()
			<-xong
		}
	})
	var s struct {
		SanSang       bool `json:"sanSang"`
		Cong          int  `json:"cong"`
		CongDieuKhien int  `json:"congDieuKhien"`
	}
	select {
	case d := <-dong:
		if err := json.Unmarshal([]byte(d), &s); err != nil || !s.SanSang || s.Cong == 0 || s.CongDieuKhien == 0 {
			t.Fatalf("app Nest offline %s không sẵn sàng (dòng %q):\n%s", ten, d, loi.String())
		}
	case <-time.After(2 * time.Minute):
		t.Fatalf("app Nest offline %s: chờ dòng sẵn sàng quá 2 phút:\n%s", ten, loi.String())
	}
	return fmt.Sprintf("http://127.0.0.1:%d", s.Cong), fmt.Sprintf("http://127.0.0.1:%d", s.CongDieuKhien)
}
