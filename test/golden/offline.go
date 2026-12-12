package golden

// Golden offline của route ghi SP3 (spec SP3 §7.1; plan sp3a Task 9): chụp
// bằng `node scripts/probe/p-offline.mjs --module <m> --ghi-golden
// test/golden/offline/<m>.muc.jsonl` từ app Nest offline trên dist thật, đặt ở
// test/golden/offline/ — KHÔNG ở responses/: IDs() và các test golden cũ đọc
// mọi file responses/ theo định dạng Record, còn requests.yaml đọc strict.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// MucOffline là một mục của <m>.muc.jsonl (định dạng "muc" của p-offline.mjs).
type MucOffline struct {
	Module        string  `json:"module"`
	Method        string  `json:"method"`
	Path          string  `json:"path"`
	Auth          *string `json:"auth"`
	Authorization *string `json:"authorization,omitempty"`
	// Sub, Sid (lát 3e): thay sub/sid của JWT mint theo Auth (mặc định UID[role],
	// off-<role>) — phiên thêm của <seed>.redis.json.
	Sub         *string `json:"sub,omitempty"`
	Sid         *string `json:"sid,omitempty"`
	Csrf        string  `json:"csrf"`
	ContentType *string `json:"contentType"`
	Body        *string `json:"body"`
	MsDongHo    int64   `json:"msDongHo"`
	// IdemKey (lát 3g): header Idempotency-Key ("" vẫn gửi header rỗng).
	IdemKey *string `json:"idemKey,omitempty"`
}

// GoldenOffline là một file test/golden/offline/<id>.json.
type GoldenOffline struct {
	ID      string          `json:"id"`
	Nguon   string          `json:"nguon"`
	Muc     MucOffline      `json:"muc"`
	Status  int             `json:"status"`
	Headers [][2]string     `json:"headers"`
	Body    string          `json:"body"`
	DBSau   json.RawMessage `json:"dbSau"`
	Pub     []string        `json:"pub,omitempty"`
}

// OfflineDir trả đường dẫn tuyệt đối tới test/golden/offline.
func OfflineDir() string { return filepath.Join(filepath.Dir(ResponsesDir()), "offline") }

// DocGoldenOffline đọc mọi <tienTo>*.json của dir, đã sắp theo tên. Lỗi khi id
// khác tên file, nguon khác "probe:p-offline", thiếu method/path hay dbSau.
func DocGoldenOffline(dir, tienTo string) ([]GoldenOffline, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var ten []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), tienTo) && strings.HasSuffix(e.Name(), ".json") {
			ten = append(ten, e.Name())
		}
	}
	sort.Strings(ten)
	ra := make([]GoldenOffline, 0, len(ten))
	for _, f := range ten {
		raw, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			return nil, err
		}
		var g GoldenOffline
		if err := json.Unmarshal(raw, &g); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		switch {
		case g.ID+".json" != f:
			return nil, fmt.Errorf("%s: id %q khác tên file", f, g.ID)
		case g.Nguon != "probe:p-offline":
			return nil, fmt.Errorf("%s: nguon %q", f, g.Nguon)
		case g.Muc.Method == "" || g.Muc.Path == "":
			return nil, fmt.Errorf("%s: muc thiếu method/path", f)
		case len(g.DBSau) == 0 || string(g.DBSau) == "null":
			return nil, fmt.Errorf("%s: thiếu dbSau", f)
		}
		ra = append(ra, g)
	}
	return ra, nil
}
