package authdiff

// Hai bên của authdiff (spec SP2 §10.4; A44): BenNest — app Nest offline
// `scripts/probe/p-auth-offline.mjs --phuc-vu --dieu-khien` qua HTTP; BenGo —
// server của router Go, cộng một BenNest trên database của G cho route chưa
// cắt (login). Hai bên dùng chung Redis DB 15 (FLUSHDB đầu mỗi lượt) nhưng
// mỗi bên một database test.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"
)

// moiClient: không nén (Transport không tự thêm Accept-Encoding), không giữ
// kết nối (thân 110 kB bị trả lời trước khi đọc hết làm hỏng kết nối giữ lại).
func moiClient() *http.Client {
	return &http.Client{Timeout: time.Minute, Transport: &http.Transport{DisableCompression: true, DisableKeepAlives: true}}
}

// GuiHTTP gửi y tới goc (http://127.0.0.1:<cổng>) đúng header và thân của
// kịch bản; «matkhau» trong thân thay bằng matKhau. Header nhiều giá trị gửi
// thành nhiều dòng.
func GuiHTTP(ctx context.Context, c *http.Client, goc string, y YeuCau, matKhau string) (PhanHoi, error) {
	var than io.Reader = http.NoBody
	if y.Than != nil {
		than = bytes.NewReader(bytes.ReplaceAll(y.Than, []byte(DauMatKhau), []byte(matKhau)))
	}
	req, err := http.NewRequestWithContext(ctx, y.Method, goc+y.Path, than)
	if err != nil {
		return PhanHoi{}, err
	}
	for k, vs := range y.Header {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	resp, err := c.Do(req)
	if err != nil {
		return PhanHoi{}, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return PhanHoi{}, err
	}
	return PhanHoi{Status: resp.StatusCode, Header: resp.Header, Than: b}, nil
}

// thaoTac chạy một bước dựng không HTTP: SET/DEL thẳng trên Redis DB 15, xoá
// user trên database của bên.
func thaoTac(ctx context.Context, rdb *goredis.Client, pool *pgxpool.Pool, b Buoc) error {
	switch {
	case b.RedisSet != nil && b.RedisSet.Ex > 0:
		return rdb.Do(ctx, "SET", b.RedisSet.Key, b.RedisSet.Value, "EX", b.RedisSet.Ex).Err()
	case b.RedisSet != nil:
		return rdb.Do(ctx, "SET", b.RedisSet.Key, b.RedisSet.Value).Err()
	case b.RedisDel != "":
		return rdb.Del(ctx, b.RedisDel).Err()
	case b.XoaUser != "":
		tag, err := pool.Exec(ctx, "DELETE FROM iam.users WHERE id = $1::text::uuid", b.XoaUser)
		if err == nil && tag.RowsAffected() != 1 {
			err = fmt.Errorf("xoá user %s: %d dòng", b.XoaUser, tag.RowsAffected())
		}
		return err
	}
	return fmt.Errorf("bước %s: không có thao tác", b.Ten)
}

// trangThai: dump Redis DB 15 và dòng audit của correlation id (bên gọi đã
// chờ bộ ghi audit của mình).
func trangThai(ctx context.Context, rdb *goredis.Client, pool *pgxpool.Pool, corr string) (TrangThai, error) {
	dump, err := DumpRedis(ctx, rdb)
	if err != nil {
		return TrangThai{}, err
	}
	ad, err := DocAudit(ctx, pool, corr, 0)
	if err != nil {
		return TrangThai{}, err
	}
	return TrangThai{Redis: dump, Audit: ad}, nil
}

// ── BenNest ─────────────────────────────────────────────────────────────────

// BenNest là app Nest offline chạy --phuc-vu: URL của app và của cổng điều
// khiển, Redis DB 15 (dump, bước dựng), pool của database test mà app dùng
// (audit, xoá user), mật khẩu của lượt (PROBE_MAT_KHAU của app).
type BenNest struct {
	URL, URLDieuKhien string
	Redis             *goredis.Client
	Pool              *pgxpool.Pool
	MatKhau           string

	client  *http.Client
	ms      int64
	datMs   bool
	uuid    []string
	hex32   []string
	datHang bool
	daGui   bool
	vet     [][]string
	conLai  hangConLai
}

// hangConLai: phần "hangDoi" của GET /__dieu-khien/vet.
type hangConLai struct {
	UUID  []string `json:"uuid"`
	Hex32 []string `json:"hex32"`
	Loi   []string `json:"loi"`
}

func (b *BenNest) layClient() *http.Client {
	if b.client == nil {
		b.client = moiClient()
	}
	return b.client
}

// dieuKhien gọi cổng điều khiển; v ≠ nil ⇒ thân JSON; ra ≠ nil ⇒ đọc JSON trả về.
func (b *BenNest) dieuKhien(ctx context.Context, method, duong string, v, ra any) error {
	var than io.Reader = http.NoBody
	if v != nil {
		raw, err := json.Marshal(v)
		if err != nil {
			return err
		}
		than = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, b.URLDieuKhien+"/__dieu-khien/"+duong, than)
	if err != nil {
		return err
	}
	resp, err := b.layClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("điều khiển %s %s: %d %s", method, duong, resp.StatusCode, raw)
	}
	if ra != nil {
		return json.Unmarshal(raw, ra)
	}
	return nil
}

// DatDongHo ghi nhớ; lần Gui kế đặt đồng hồ ảo của app trước khi gửi.
func (b *BenNest) DatDongHo(ms int64) { b.ms, b.datMs = ms, true }

// DatHangDoi ghi nhớ; lần Gui kế thay hàng đợi của app (một lần).
func (b *BenNest) DatHangDoi(uuid, hex32 []string) {
	b.uuid, b.hex32, b.datHang, b.daGui = slices.Clone(uuid), slices.Clone(hex32), true, false
}

// Gui đặt đồng hồ, hàng đợi (nếu có ghi nhớ), gửi y tới app, rồi lấy vết lệnh
// Redis và trạng thái hàng đợi (GET /vet chờ cả bộ ghi audit của app).
func (b *BenNest) Gui(ctx context.Context, y YeuCau) (PhanHoi, error) {
	if b.datMs {
		if err := b.dieuKhien(ctx, http.MethodPost, "dong-ho", map[string]int64{"ms": b.ms}, nil); err != nil {
			return PhanHoi{}, err
		}
		b.datMs = false
	}
	if b.datHang {
		if err := b.dieuKhien(ctx, http.MethodPost, "hang-doi", map[string][]string{"uuid": nonNil(b.uuid), "hex32": nonNil(b.hex32)}, nil); err != nil {
			return PhanHoi{}, err
		}
		b.datHang = false
	}
	ph, err := GuiHTTP(ctx, b.layClient(), b.URL, y, b.MatKhau)
	if err != nil {
		return PhanHoi{}, err
	}
	var v struct {
		Vet     [][]string `json:"vet"`
		HangDoi hangConLai `json:"hangDoi"`
	}
	if err := b.dieuKhien(ctx, http.MethodGet, "vet", nil, &v); err != nil {
		return PhanHoi{}, err
	}
	b.vet = append(b.vet, v.Vet...)
	b.conLai.UUID, b.conLai.Hex32 = v.HangDoi.UUID, v.HangDoi.Hex32
	b.conLai.Loi = append(b.conLai.Loi, v.HangDoi.Loi...)
	b.daGui = true
	return ph, nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// Vet trả vết của các lần Gui từ lần gọi trước, rồi xoá.
func (b *BenNest) Vet() [][]string {
	v := b.vet
	b.vet = nil
	return v
}

// Xoa: app chờ audit, kiểm db=15 rồi FLUSHDB, nạp lại seed và mật khẩu, xoá
// vết và hàng đợi.
func (b *BenNest) Xoa(ctx context.Context) error {
	b.vet, b.daGui, b.datHang, b.datMs, b.conLai = nil, false, false, false, hangConLai{}
	return b.dieuKhien(ctx, http.MethodPost, "xoa", nil, nil)
}

// ThaoTac chạy bước dựng trên Redis DB 15 và database của app.
func (b *BenNest) ThaoTac(ctx context.Context, bc Buoc) error {
	return thaoTac(ctx, b.Redis, b.Pool, bc)
}

// loiHang: hàng đợi của lần DatHangDoi gần nhất dùng thiếu hay thừa.
func (b *BenNest) loiHang() []string {
	if !b.daGui {
		return nil
	}
	ra := slices.Clone(b.conLai.Loi)
	if n := len(b.conLai.UUID); n > 0 {
		ra = append(ra, fmt.Sprintf("thừa %d uuid", n))
	}
	if n := len(b.conLai.Hex32); n > 0 {
		ra = append(ra, fmt.Sprintf("thừa %d hex32", n))
	}
	return ra
}

// TrangThai: dump DB 15, audit của corr trên database của app, lỗi hàng đợi.
func (b *BenNest) TrangThai(ctx context.Context, corr string) (TrangThai, error) {
	tt, err := trangThai(ctx, b.Redis, b.Pool, corr)
	tt.LoiHang = b.loiHang()
	b.daGui, b.conLai = false, hangConLai{}
	return tt, err
}

// ── BenGo ───────────────────────────────────────────────────────────────────

// BenGo là router Go (URL của httptest.NewServer(buildRouter(d))) với đồng
// hồ, hàng đợi, vết và bộ ghi audit do bên gọi (cmd/api) nối vào; request của
// RouteChuaCat2a đi Nest (app offline trên database của G).
type BenGo struct {
	URL     string
	Nest    *BenNest
	Redis   *goredis.Client // DB 15, client KHÔNG gắn vết (dump, bước dựng)
	Pool    *pgxpool.Pool   // database của G
	MatKhau string

	DatNow   func(ms int64)              // đồng hồ của router
	DatHang  func(uuid, hex32 []string)  // hàng đợi SinhSID, SinhHex32
	HangLoi  func() []string             // hàng đợi đã đặt dùng thiếu/thừa
	LayVet   func() [][]string           // vết của router từ lần gọi trước, rồi xoá
	ChoAudit func(context.Context) error // chờ mọi dòng audit đang ghi

	client           *http.Client
	uuid, hex32      []string
	hangCho          bool
	dungGo, dungNest bool
}

func laRouteNest(path string) bool {
	return slices.ContainsFunc(RouteChuaCat2a, func(p string) bool { return path == p || strings.HasPrefix(path, p+"?") })
}

// Gui: route chưa cắt ⇒ Nest; còn lại ⇒ router Go. Hàng đợi ghi nhớ đi tới
// đúng backend nhận request, một lần.
func (b *BenGo) Gui(ctx context.Context, y YeuCau) (PhanHoi, error) {
	if laRouteNest(y.Path) {
		if b.hangCho {
			b.Nest.DatHangDoi(b.uuid, b.hex32)
			b.hangCho = false
		}
		b.dungNest = true
		return b.Nest.Gui(ctx, y)
	}
	if b.hangCho {
		b.DatHang(b.uuid, b.hex32)
		b.hangCho = false
	}
	b.dungGo = true
	if b.client == nil {
		b.client = moiClient()
	}
	return GuiHTTP(ctx, b.client, b.URL, y, b.MatKhau)
}

// DatDongHo đặt đồng hồ của router và ghi nhớ cho app Nest.
func (b *BenGo) DatDongHo(ms int64) {
	b.DatNow(ms)
	b.Nest.DatDongHo(ms)
}

// DatHangDoi ghi nhớ hàng đợi cho request kế.
func (b *BenGo) DatHangDoi(uuid, hex32 []string) {
	b.uuid, b.hex32, b.hangCho, b.dungGo, b.dungNest = slices.Clone(uuid), slices.Clone(hex32), true, false, false
}

// Vet: vết của router Go rồi của app Nest (một bước chỉ chạm một trong hai).
func (b *BenGo) Vet() [][]string { return append(b.LayVet(), b.Nest.Vet()...) }

// Xoa: chờ audit của router, app Nest FLUSHDB và nạp lại database của G, xoá
// vết và hàng đợi của router.
func (b *BenGo) Xoa(ctx context.Context) error {
	if err := b.ChoAudit(ctx); err != nil {
		return err
	}
	if err := b.Nest.Xoa(ctx); err != nil {
		return err
	}
	b.LayVet()
	b.DatHang(nil, nil)
	b.hangCho, b.dungGo, b.dungNest = false, false, false
	return nil
}

// ThaoTac chạy bước dựng trên Redis DB 15 và database của G.
func (b *BenGo) ThaoTac(ctx context.Context, bc Buoc) error { return thaoTac(ctx, b.Redis, b.Pool, bc) }

// TrangThai: chờ audit của router, dump DB 15, audit của corr trên database
// của G, lỗi hàng đợi của backend đã nhận request.
func (b *BenGo) TrangThai(ctx context.Context, corr string) (TrangThai, error) {
	if err := b.ChoAudit(ctx); err != nil {
		return TrangThai{}, err
	}
	tt, err := trangThai(ctx, b.Redis, b.Pool, corr)
	if b.dungGo {
		tt.LoiHang = append(tt.LoiHang, b.HangLoi()...)
	}
	nest := b.Nest.loiHang()
	if b.dungNest {
		tt.LoiHang = append(tt.LoiHang, nest...)
	}
	b.Nest.daGui, b.Nest.conLai = false, hangConLai{}
	b.dungGo, b.dungNest = false, false
	return tt, err
}

var (
	_ Ben = (*BenNest)(nil)
	_ Ben = (*BenGo)(nil)
)
