package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
)

// Đọc thân response và nối trang cho kịch bản route danh sách (spec SP1 §12.5).
// Ở mode shadow, client chỉ thấy response của NestJS (proxy trả), nên mọi con
// số ở đây là của NestJS; response của Go đã được differ so ở từng cặp.

// tranThanTrang: trần đọc thân một response danh sách. Trang reviews lớn nhất
// (limit 50) chỉ vài chục KB; thân vượt trần thì JSON bị cắt, không đếm.
const tranThanTrang = 1 << 20

// ketQua là kết quả của MỘT request đã bắn. Chỉ status có nghĩa với biến thể
// không đọc thân (kịch bản cũ: hành vi và output không đổi).
type ketQua struct {
	status int
	// coItems: status 2xx và data.items là mảng khác rỗng.
	coItems bool
	// noiTrang: request đã gửi kèm nextCursor thật mà cùng người dùng ảo nhận
	// được ở lượt trước cho cùng khoá (xem boTrang).
	noiTrang bool
	// nextCursor: data.nextCursor của response 2xx; "" nếu null, thiếu hoặc
	// thân không đọc được.
	nextCursor string
	// coSanPham: biến thể DocSanPham, status 2xx và data.products là mảng
	// khác rỗng (route suggest, docSanPham).
	coSanPham bool
	// tre: từ lúc gửi request tới lúc đọc hết thân response (demTre, dotai.go).
	tre time.Duration
}

// docTrang đọc thân response dạng {success, data: {items, nextCursor}, msg}.
// Thân không phải JSON, data không phải object, hay items không phải mảng đều
// cho (false, ""): không đếm, không có cursor để nối. Status ngoài 2xx cũng
// vậy — thân lỗi {success:false, data:null, msg} không có trang nào.
func docTrang(status int, r io.Reader) (coItems bool, nextCursor string) {
	raw, err := io.ReadAll(io.LimitReader(r, tranThanTrang))
	if err != nil || status < 200 || status > 299 {
		return false, ""
	}
	var body struct {
		Data *struct {
			Items      []json.RawMessage `json:"items"`
			NextCursor *string           `json:"nextCursor"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &body) != nil || body.Data == nil {
		return false, ""
	}
	if body.Data.NextCursor != nil {
		nextCursor = *body.Data.NextCursor
	}
	return len(body.Data.Items) > 0, nextCursor
}

// docSanPham đọc thân response của GET /search/suggest, dạng {success, data:
// {products, suggestions}, msg}: true khi status 2xx và data.products là mảng
// khác rỗng — con số DoD "response có data.products khác rỗng" của suggest
// (spec SP1 §13.A). Thân không phải JSON, data không phải object, products
// không phải mảng, hay status ngoài 2xx đều cho false.
func docSanPham(status int, r io.Reader) bool {
	raw, err := io.ReadAll(io.LimitReader(r, tranThanTrang))
	if err != nil || status < 200 || status > 299 {
		return false
	}
	var body struct {
		Data *struct {
			Products []json.RawMessage `json:"products"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &body) != nil || body.Data == nil {
		return false
	}
	return len(body.Data.Products) > 0
}

// createdAtCursor: createdAt của cursor do trafficgen tự dựng. Server chỉ bind
// id vào SQL; createdAt chỉ cần là ngày hợp lệ để decodeCursor của NestJS nhận
// cursor (KS1c mảng reviews, bản sửa C5 ý 3).
const createdAtCursor = "2026-01-01T00:00:00.000Z"

// cursorTuDung dựng cursor đúng định dạng shared/utils/cursor.ts của NestJS
// (spec SP1 §12.3): base64url KHÔNG padding của JSON.stringify({id,
// createdAt}). Chỉ dùng thư viện chuẩn — trafficgen không import
// internal/platform/pagination.
func cursorTuDung(id string) string {
	raw, err := json.Marshal(struct {
		ID        string `json:"id"`
		CreatedAt string `json:"createdAt"`
	}{id, createdAtCursor})
	if err != nil {
		panic(err) // hai chuỗi: không thể lỗi
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

// khoaTrang: khoá nối trang — người dùng ảo, path, và query gốc của biến thể
// (sort + filter + limit, không có cursor). Mỗi biến thể nối trang của một kịch
// bản có (path, sort, filter) riêng và một limit cố định, nên khoá này tương
// đương khoá (path, sort, filter) của spec §12.5.
type khoaTrang struct {
	nguoi int
	path  string
	query string
}

// boTrang giữ trạng thái nối trang của một lượt Run.
//
// Biến thể NoiTrang tự nối: lần đầu (chưa có cursor) nó đi như trang 1 và
// không được đếm; response có nextCursor thì lần kế tiếp của CÙNG người dùng
// ảo với CÙNG khoá gửi kèm cursor đó; nextCursor null (hết trang) thì lần kế
// tiếp lại là trang 1. Các request cùng khoá chạy NỐI TIẾP theo thứ tự lập
// lịch (request sau chờ request trước xong), nên "lượt trước" luôn là request
// liền trước của khoá đó, bất kể -rps. Cùng khoá thì cùng (IP, path), nên
// Schedule đã giao chúng thời điểm không giảm.
type boTrang struct {
	khoa   []*khoaTrang      // theo chỉ số request; nil ⇒ không nối trang
	truoc  []<-chan struct{} // "xong" của request liền trước cùng khoá; nil nếu là request đầu
	xong   []chan struct{}   // đóng khi request xong (kể cả khi lỗi)
	mu     sync.Mutex        // giữ cursor
	cursor map[khoaTrang]string
}

// moBoTrang dựng chuỗi nối tiếp cho các request NoiTrang của lịch bắn.
func moBoTrang(reqs []ScheduledRequest) *boTrang {
	bt := &boTrang{
		khoa:   make([]*khoaTrang, len(reqs)),
		truoc:  make([]<-chan struct{}, len(reqs)),
		xong:   make([]chan struct{}, len(reqs)),
		cursor: map[khoaTrang]string{},
	}
	cuoi := map[khoaTrang]chan struct{}{}
	for i, sr := range reqs {
		if !sr.Variant.NoiTrang {
			continue
		}
		k := khoaTrang{nguoi: sr.Nguoi, path: sr.Variant.Path, query: sr.Variant.Query}
		bt.khoa[i] = &k
		if ch, ok := cuoi[k]; ok {
			bt.truoc[i] = ch
		}
		bt.xong[i] = make(chan struct{})
		cuoi[k] = bt.xong[i]
	}
	return bt
}

// cho chờ request liền trước cùng khoá xong; ctx bị huỷ thì trả lỗi của ctx.
func (bt *boTrang) cho(ctx context.Context, i int) error {
	if bt.truoc[i] == nil {
		return nil
	}
	select {
	case <-bt.truoc[i]:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// lay trả nextCursor đang chờ của khoá của request i; "" nếu không có.
func (bt *boTrang) lay(i int) string {
	if bt.khoa[i] == nil {
		return ""
	}
	bt.mu.Lock()
	defer bt.mu.Unlock()
	return bt.cursor[*bt.khoa[i]]
}

// ghi lưu nextCursor mà request i vừa nhận; "" (null, lỗi, thân hỏng) xoá cursor
// đang chờ, để lần kế tiếp là trang 1.
func (bt *boTrang) ghi(i int, next string) {
	if bt.khoa[i] == nil {
		return
	}
	bt.mu.Lock()
	defer bt.mu.Unlock()
	if next == "" {
		delete(bt.cursor, *bt.khoa[i])
		return
	}
	bt.cursor[*bt.khoa[i]] = next
}

// danhDauXong đóng kênh "xong" của request i (nếu nó nối trang).
func (bt *boTrang) danhDauXong(i int) {
	if bt.xong[i] != nil {
		close(bt.xong[i])
	}
}

// demThan: hai con số DoD của route danh sách (spec §12.5), cộng số lần gửi
// nextCursor thật để người đọc thấy tỉ lệ, và con số DoD của route suggest
// (spec §13.A).
type demThan struct {
	coItems   int // response 2xx có data.items khác rỗng
	noiTrang  int // request gửi nextCursor thật VÀ trang nhận về khác rỗng
	guiCursor int // request gửi nextCursor thật
	coSanPham int // response 2xx có data.products khác rỗng
}

func (d *demThan) cong(kq ketQua) {
	if kq.coItems {
		d.coItems++
	}
	if kq.coSanPham {
		d.coSanPham++
	}
	if kq.noiTrang {
		d.guiCursor++
		if kq.coItems {
			d.noiTrang++
		}
	}
}

// kiemNguong trả lỗi (main exit 1) khi một trong hai con số dưới ngưỡng.
// Ngưỡng 0 là không kiểm.
func (d demThan) kiemNguong(minCoItems, minNoiTrang int) error {
	var thieu []string
	if d.coItems < minCoItems {
		thieu = append(thieu, fmt.Sprintf("có items %d < -min-co-items %d", d.coItems, minCoItems))
	}
	if d.noiTrang < minNoiTrang {
		thieu = append(thieu, fmt.Sprintf("nối trang %d < -min-noi-trang %d", d.noiTrang, minNoiTrang))
	}
	if len(thieu) > 0 {
		return fmt.Errorf("dưới ngưỡng DoD của route danh sách (spec SP1 §12.5): %s", strings.Join(thieu, "; "))
	}
	return nil
}

// kiemNguongSanPham trả lỗi (main exit 1) khi số response có data.products
// khác rỗng dưới ngưỡng -min-co-products (spec SP1 §13.A, mức 100). Ngưỡng 0
// là không kiểm.
func (d demThan) kiemNguongSanPham(minCoProducts int) error {
	if d.coSanPham < minCoProducts {
		return fmt.Errorf("dưới ngưỡng DoD của route suggest (spec SP1 §13.A): có products %d < -min-co-products %d",
			d.coSanPham, minCoProducts)
	}
	return nil
}
