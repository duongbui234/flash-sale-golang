package golden

// Trường `cursorFrom` (spec SP1 §12.5): golden trang sau của một route danh
// sách. requests.yaml khai path có đúng một chuỗi giữ chỗ ChoCursor và id của
// mục nguồn (đứng TRƯỚC, chụp trước trong cùng lượt); scripts/capture-golden.sh
// thay chuỗi đó bằng data.nextCursor mà NestJS vừa trả cho mục nguồn, rồi ghi
// path THẬT (cùng cursorFrom) vào golden. Replay chỉ đọc path của golden.

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// ChoCursor là chuỗi giữ chỗ trong path của mục có CursorFrom. Cùng giá trị với
// CHO_CURSOR trong scripts/capture-golden.sh.
const ChoCursor = "{cursor}"

// NextCursor trả data.nextCursor của response đã chụp. Lỗi khi thân không phải
// envelope, data không có nextCursor, hoặc nextCursor null / không phải chuỗi /
// rỗng — trang cuối không có trang sau để nối.
func (r Record) NextCursor() (string, error) {
	obj, ok := r.Body.(map[string]any)
	if !ok {
		return "", fmt.Errorf("golden %q: body không phải object JSON (%T)", r.Request.ID, r.Body)
	}
	data, ok := obj["data"].(map[string]any)
	if !ok {
		return "", fmt.Errorf("golden %q: body không có trường `data` dạng object", r.Request.ID)
	}
	v, co := data["nextCursor"]
	if !co {
		return "", fmt.Errorf("golden %q: data không có nextCursor", r.Request.ID)
	}
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("golden %q: data.nextCursor = %v, không phải chuỗi (trang cuối?)", r.Request.ID, v)
	}
	if s == "" {
		return "", fmt.Errorf("golden %q: data.nextCursor rỗng", r.Request.ID)
	}
	return s, nil
}

// kiemCursorFrom: luật của `cursorFrom` cho mục r của requests.yaml, với truoc
// là tập id các mục đứng TRƯỚC r. Cùng luật với kiem_thu_tu của
// scripts/capture-golden.sh (script kiểm trên lượt chụp, trước khi gọi mạng):
//   - có cursorFrom ⇔ path chứa ChoCursor, và chứa đúng MỘT lần;
//   - cursorFrom là id của một mục đứng TRƯỚC (capture chụp theo thứ tự file);
//   - không kèm special (special không đi qua đường gửi thường).
func kiemCursorFrom(r Request, truoc map[string]bool) error {
	n := strings.Count(r.Path, ChoCursor)
	if r.CursorFrom == "" {
		if n > 0 {
			return fmt.Errorf("path %q có %s nhưng không khai cursorFrom", r.Path, ChoCursor)
		}
		return nil
	}
	if r.Special != "" {
		return fmt.Errorf("cursorFrom %q: không được kèm special %q", r.CursorFrom, r.Special)
	}
	if n != 1 {
		return fmt.Errorf("cursorFrom %q: path %q phải chứa đúng một %s (có %d)", r.CursorFrom, r.Path, ChoCursor, n)
	}
	if !truoc[r.CursorFrom] {
		return fmt.Errorf("cursorFrom %q không phải id của một mục đứng TRƯỚC trong requests.yaml — "+
			"capture chụp theo thứ tự file, mục nguồn phải được chụp trước", r.CursorFrom)
	}
	return nil
}

// PathDaGui trả path mà capture-golden.sh đã GỬI cho mục r của requests.yaml:
// r.Path nguyên văn, hoặc — mục có CursorFrom — r.Path với ChoCursor thay bằng
// nextCursor của golden nguồn đã commit. Đó là path golden của r phải ghi.
func PathDaGui(r Request) (string, error) {
	return pathDaGui(r, Load)
}

func pathDaGui(r Request, load func(id string) (Record, error)) (string, error) {
	if r.CursorFrom == "" {
		return r.Path, nil
	}
	src, err := load(r.CursorFrom)
	if err != nil {
		return "", fmt.Errorf("mục %q: cursorFrom %q: %w", r.ID, r.CursorFrom, err)
	}
	cur, err := src.NextCursor()
	if err != nil {
		return "", fmt.Errorf("mục %q: cursorFrom %q: %w", r.ID, r.CursorFrom, err)
	}
	return strings.Replace(r.Path, ChoCursor, cur, 1), nil
}

// kiemCursorGolden là chốt -short trên golden đã commit (spec SP1 §12.5), recs
// theo id: golden có request.cursorFrom phải có golden nguồn, nguồn có
// data.nextCursor, và path của golden chứa ĐÚNG MỘT lần chuỗi đó — tức path đã
// gửi thật, không còn chuỗi giữ chỗ, không mang cursor nào khác. Trả vi phạm
// theo thứ tự id.
func kiemCursorGolden(recs map[string]Record) []string {
	var bad []string
	for _, id := range slices.Sorted(maps.Keys(recs)) {
		r := recs[id].Request
		if r.CursorFrom == "" {
			continue
		}
		src, co := recs[r.CursorFrom]
		if !co {
			bad = append(bad, fmt.Sprintf("golden %q: cursorFrom %q không có golden", id, r.CursorFrom))
			continue
		}
		cur, err := src.NextCursor()
		if err != nil {
			bad = append(bad, fmt.Sprintf("golden %q: cursorFrom %q: %v", id, r.CursorFrom, err))
			continue
		}
		if n := strings.Count(r.Path, cur); n != 1 || strings.Contains(r.Path, ChoCursor) {
			bad = append(bad, fmt.Sprintf("golden %q: path %q phải chứa đúng một lần nextCursor %q của golden %q (có %d) — chụp lại cả hai",
				id, r.Path, cur, r.CursorFrom, n))
		}
	}
	return bad
}
