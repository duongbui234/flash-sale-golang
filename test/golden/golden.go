// Package golden đọc các response NestJS đã chụp trong test/golden/responses/
// để test Go dùng chúng làm nguồn chân lý, thay vì CHÉP TAY lại giá trị.
//
// Vì sao package này tồn tại: 10 golden đầu tiên được chụp xong rồi KHÔNG AI
// ĐỌC. Tệ hơn, đúng những chuỗi được chụp để ghim hợp đồng ("Token không tồn
// tại", "Phiên đăng nhập đã bị thu hồi", "property hacker should not exist")
// lại được gõ lại bằng tay trong test — nghĩa là chụp lại golden sau một thay
// đổi bên NestJS sẽ không làm gì đỏ cả, và một golden đã trôi vẫn "khớp" với
// một hằng số Go cũng đã trôi theo cùng hướng. Đọc từ file phá vỡ vòng đó:
// chỉ có MỘT bản sao của sự thật, và nó là bản chụp từ NestJS.
//
// Package này nằm dưới test/ và chỉ được import từ file _test.go — nó không
// bao giờ đi vào binary production.
package golden

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// Request là phần mô tả request đã được ghi kèm vào mỗi bản chụp — đủ để
// REPLAY lại chính request đó sang một backend khác.
type Request struct {
	ID      string            `json:"id"`
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Body    string            `json:"body"`
	Headers map[string]string `json:"headers"`
	// Special != "" nghĩa là request KHÔNG dựng lại được bằng một lệnh gọi
	// HTTP đơn (xem SPECIAL_CASES trong scripts/capture-golden.sh).
	Special string `json:"special"`
	Note    string `json:"note"`
}

// Record là một bản chụp response thô từ NestJS.
type Record struct {
	Request Request `json:"request"`
	Status  int     `json:"status"`
	// Headers đã LOẠI sẵn các header volatile lúc chụp.
	Headers map[string]string `json:"headers"`
	// VolatileHeaders là TÊN các header đã bị loại — giữ lại để biết
	// response có set chúng hay không, và để phía so sánh loại đúng cùng
	// một tập thay vì tự bịa danh sách riêng.
	VolatileHeaders []string `json:"volatileHeaders"`
	// Body là JSON đã parse; nil khi response không phải JSON (lúc đó
	// BodyRaw giữ nguyên văn).
	Body    any     `json:"body"`
	BodyRaw *string `json:"bodyRaw"`
}

// Msg trả về trường `msg` của envelope. Lỗi nếu body không phải envelope —
// im lặng trả "" sẽ biến một assertion thành `got == ""` luôn đúng với một
// response rỗng.
func (r Record) Msg() (string, error) {
	obj, ok := r.Body.(map[string]any)
	if !ok {
		return "", fmt.Errorf("golden %q: body không phải object JSON (%T)", r.Request.ID, r.Body)
	}
	msg, ok := obj["msg"].(string)
	if !ok {
		return "", fmt.Errorf("golden %q: body không có trường `msg` dạng chuỗi", r.Request.ID)
	}
	return msg, nil
}

// VolatileSet trả về tập header volatile dạng lower-case để tra nhanh.
func (r Record) VolatileSet() map[string]bool {
	m := make(map[string]bool, len(r.VolatileHeaders))
	for _, h := range r.VolatileHeaders {
		m[strings.ToLower(h)] = true
	}
	return m
}

// ResponsesDir trả về đường dẫn tuyệt đối tới test/golden/responses.
//
// Dùng runtime.Caller thay vì đường dẫn tương đối: package này được import
// từ nhiều thư mục khác nhau (internal/platform/httpx, internal/platform/
// authn, test/integration, test/contract), mỗi nơi có working directory
// riêng khi `go test` chạy, nên "../golden/responses" chỉ đúng ở một chỗ.
func ResponsesDir() string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		panic("golden: không xác định được vị trí package")
	}
	return filepath.Join(filepath.Dir(file), "responses")
}

// Load đọc một bản chụp theo id (tên file không đuôi .json).
func Load(id string) (Record, error) {
	var rec Record
	path := filepath.Join(ResponsesDir(), id+".json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return rec, fmt.Errorf("đọc golden %q: %w (chạy ./scripts/capture-golden.sh?)", id, err)
	}
	if err := json.Unmarshal(raw, &rec); err != nil {
		return rec, fmt.Errorf("golden %q hỏng: %w", id, err)
	}
	if rec.Request.ID != id {
		return rec, fmt.Errorf("golden %q: request.id bên trong là %q — tên file và id đã lệch nhau",
			id, rec.Request.ID)
	}
	return rec, nil
}

// Msg là lối tắt cho trường hợp dùng nhiều nhất: lấy nguyên văn chuỗi `msg`
// mà NestJS trả, để test Go so khớp thay vì gõ lại bằng tay.
func Msg(id string) (string, error) {
	rec, err := Load(id)
	if err != nil {
		return "", err
	}
	return rec.Msg()
}

// IDs liệt kê mọi golden hiện có, đã sắp xếp.
func IDs() ([]string, error) {
	entries, err := os.ReadDir(ResponsesDir())
	if err != nil {
		return nil, fmt.Errorf("đọc %s: %w", ResponsesDir(), err)
	}
	var ids []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		ids = append(ids, strings.TrimSuffix(e.Name(), ".json"))
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("không có golden nào trong %s", ResponsesDir())
	}
	sort.Strings(ids)
	return ids, nil
}
