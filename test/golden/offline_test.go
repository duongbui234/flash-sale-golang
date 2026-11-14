package golden

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDocGoldenOffline_TuChoiThieuDbSau(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "category-off-x.json"),
		[]byte(`{"id":"category-off-x","nguon":"probe:p-offline","muc":{"method":"POST","path":"/api/v1/categories"},"status":201,"headers":[],"body":"{}"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := DocGoldenOffline(dir, "category-off-"); err == nil {
		t.Fatal("muốn lỗi khi thiếu dbSau")
	}
}

func TestDocGoldenOffline_IDTrungTenFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "category-off-x.json"),
		[]byte(`{"id":"category-off-y","nguon":"probe:p-offline","muc":{"method":"POST","path":"/p"},"status":201,"headers":[],"body":"{}","dbSau":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := DocGoldenOffline(dir, "category-off-"); err == nil {
		t.Fatal("muốn lỗi khi id khác tên file")
	}
}

// Golden category-off-* đã commit đọc được và đủ 65 ca KS3.
func TestDocGoldenOffline_Category(t *testing.T) {
	gs, err := DocGoldenOffline(OfflineDir(), "category-off-")
	if err != nil {
		t.Fatal(err)
	}
	if len(gs) != 65 {
		t.Fatalf("%d golden, muốn 65", len(gs))
	}
}
