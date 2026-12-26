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

// BuocWorker là một bước của replay worker SP4a (spec SP4 §6.1): "message"
// đưa một message vào consumer của worker, "nhip" chạy một nhịp cron hay
// publisher. Một dòng của test/golden/offline/worker-<tên>.muc.jsonl là
// {"id", "buoc": [BuocWorker…]} (replaydiff.DocMucWorker).
type BuocWorker struct {
	Loai       string          `json:"loai"` // "message" | "nhip"
	Worker     string          `json:"worker"`
	Queue      string          `json:"queue,omitempty"`
	RoutingKey string          `json:"routingKey,omitempty"`
	Payload    json.RawMessage `json:"payload,omitempty"` // thân message, đúng byte trong file
	MessageID  *string         `json:"messageId,omitempty"`
	Headers    map[string]any  `json:"headers,omitempty"`
	MsDongHo   int64           `json:"msDongHo"`
	// BrokerTuChoi: bộ ghi AMQP trả lỗi mỗi lần publish (broker nack).
	BrokerTuChoi bool `json:"brokerTuChoi,omitempty"`
	// MatKetNoi: bộ ghi AMQP báo mất kết nối (connected=false).
	MatKetNoi bool `json:"matKetNoi,omitempty"`
	// ESTraVe: kịch bản response của ES giả — một {"status","body"} cho mọi
	// request, hay mảng dùng lần lượt (hết thì lặp phần tử cuối). Vắng ⇒ 200 {}.
	ESTraVe json.RawMessage `json:"esTraVe,omitempty"`
	// Seed: file SQL trong test/testdb/seed nạp ngay trước bước (thời điểm
	// tính tương đối theo NOW() của database lúc nạp — spec SP4 §6.1).
	Seed string `json:"seed,omitempty"`
	// GiuKhoaAdvisory: chuỗi khoá (vd "outbox-cleanup-cron"); bên chạy giữ
	// pg_advisory_xact_lock(hashtext(chuỗi)) trong một tx mở trên kết nối
	// RIÊNG suốt bước rồi rollback — biến thể "khoá đang bị phiên khác giữ"
	// của cron (spec SP4 §6.2).
	GiuKhoaAdvisory string `json:"giuKhoaAdvisory,omitempty"`
	// RedisDat: key ⇒ giá trị bên chạy SET (EX 600) vào Redis DB 15 ngay trước
	// bước, sau seed — vd khoá cron:file-garbage-collector "đang bị pod khác
	// giữ" (spec SP4 §6.2).
	RedisDat map[string]string `json:"redisDat,omitempty"`
	// RedisLoi: suốt bước, mọi lệnh Redis mà WORKER gửi trả lỗi trả lời
	// (ReplyError READONLY) — bên chạy tráo client Redis của worker, không
	// chạm Redis thật; dump Redis của bộ so vẫn đọc thật.
	RedisLoi bool `json:"redisLoi,omitempty"`
	// RedisHang: key ⇒ các phần tử, ZADD theo thứ tự (điểm 1, 2, …) ngay trước bước —
	// phòng chờ của flash sale (SP5 lát 2).
	RedisHang map[string][]string `json:"redisHang,omitempty"`
	// Viec, ChienDich: tên job BullMQ và campaignId của bước "nhip" worker flash-sale.
	Viec      string `json:"viec,omitempty"`
	ChienDich string `json:"chienDich,omitempty"`
}
