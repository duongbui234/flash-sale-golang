package authdiff

// Hai bên của authdiff (spec SP2 §10.4, §12.5.5; A44): BenNest — app Nest
// offline `scripts/probe/p-auth-offline.mjs --phuc-vu --dieu-khien` qua HTTP;
// BenGo — server của router Go, cộng một BenNest trên database của G cho route
// chưa cắt (RouteNest; lát 2b rỗng: mọi route đi Go). Hai bên dùng chung Redis
// DB 15 (FLUSHDB đầu mỗi lượt) nhưng mỗi bên một database test.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

// moiClient: không nén (Transport không tự thêm Accept-Encoding), không giữ
// kết nối (thân 110 kB bị trả lời trước khi đọc hết làm hỏng kết nối giữ lại).
func moiClient() *http.Client {
	return &http.Client{Timeout: time.Minute, Transport: &http.Transport{DisableCompression: true, DisableKeepAlives: true}}
}

// GuiHTTP gửi y tới goc (http://127.0.0.1:<cổng>) đúng header và thân của
// kịch bản; «matkhau-dai», «matkhau» trong thân thay bằng mật khẩu của lượt
// (ThayDauMatKhau). Header nhiều giá trị gửi thành nhiều dòng.
func GuiHTTP(ctx context.Context, c *http.Client, goc string, y YeuCau, matKhau string) (PhanHoi, error) {
	var than io.Reader = http.NoBody
	if y.Than != nil {
		than = bytes.NewReader(ThayDauMatKhau(y.Than, matKhau))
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

// LenhRedisDuoc: lệnh mà bước dựng RedisLenh được gửi — lệnh ghi đơn giản
// trên một key (chữ hoa, so phân biệt hoa thường). Không bao giờ lệnh đổi
// database, xoá cả database, đổi cấu hình hay chạy script (SELECT, SWAPDB,
// MOVE, COPY … DB, FLUSHDB, FLUSHALL, CONFIG, EVAL…): Redis DB 15 của test
// nằm chung instance với dev (sự cố SWAPDB 15 0 ngày 2026-10-07). Nguồn duy
// nhất: golden.LenhRedisDuoc (bước redisLenh của golden offline) trỏ vào biến
// này; LENH_REDIS_DUOC của scripts/capture-golden.sh và p-auth-offline.mjs
// cùng danh sách (golden khoá văn bản hai script).
var LenhRedisDuoc = []string{"SET", "HSET", "ZADD", "SADD", "INCR", "EXPIRE", "PEXPIRE", "DEL"}

// kiemLenhRedis: lenh có tên (phần tử đầu) thuộc LenhRedisDuoc — xét TRƯỚC
// khi gửi bất cứ gì tới Redis.
func kiemLenhRedis(lenh []string) error {
	if len(lenh) == 0 {
		return errors.New("redisLenh: cần [tên lệnh, đối số…]")
	}
	if !slices.Contains(LenhRedisDuoc, lenh[0]) {
		return fmt.Errorf("redisLenh %q: lệnh không thuộc LenhRedisDuoc %q (chỉ lệnh ghi đơn giản trên một key)",
			lenh[0], LenhRedisDuoc)
	}
	return nil
}

// thaoTac chạy một bước dựng không HTTP: SET/DEL hay một lệnh thuộc
// LenhRedisDuoc (kiểm trước khi gửi) thẳng trên Redis DB 15, xoá hay sửa user,
// đổi default cột id trên database của bên (ba thao tác DB sau chỉ trên
// database test schema_selftest_<12 hex>).
func thaoTac(ctx context.Context, rdb *goredis.Client, pool *pgxpool.Pool, b Buoc) error {
	switch {
	case b.RedisSet != nil && b.RedisSet.Ex > 0:
		return rdb.Do(ctx, "SET", b.RedisSet.Key, b.RedisSet.Value, "EX", b.RedisSet.Ex).Err()
	case b.RedisSet != nil:
		return rdb.Do(ctx, "SET", b.RedisSet.Key, b.RedisSet.Value).Err()
	case b.RedisDel != "":
		return rdb.Del(ctx, b.RedisDel).Err()
	case len(b.RedisLenh) > 0:
		if err := kiemLenhRedis(b.RedisLenh); err != nil {
			return err
		}
		lenh := make([]any, len(b.RedisLenh))
		for i, s := range b.RedisLenh {
			lenh[i] = s
		}
		if err := rdb.Do(ctx, lenh...).Err(); err != nil && !errors.Is(err, goredis.Nil) {
			return fmt.Errorf("redisLenh %s: %w", b.RedisLenh[0], err)
		}
		return nil
	}
	if err := kiemDBThu(ctx, pool); err != nil {
		return err
	}
	switch {
	case b.XoaUser != "":
		tag, err := pool.Exec(ctx, "DELETE FROM iam.users WHERE id = $1::text::uuid", b.XoaUser)
		if err == nil && tag.RowsAffected() != 1 {
			err = fmt.Errorf("xoá user %s: %d dòng", b.XoaUser, tag.RowsAffected())
		}
		return err
	case b.SuaUser != nil:
		return suaUser(ctx, pool, *b.SuaUser)
	case b.IDUserMoi != "":
		if !mauUUID.MatchString(b.IDUserMoi) {
			return fmt.Errorf("idUserMoi %q không phải uuid", b.IDUserMoi)
		}
		_, err := pool.Exec(ctx, "ALTER TABLE iam.users ALTER COLUMN id SET DEFAULT '"+b.IDUserMoi+"'::uuid")
		return err
	}
	return fmt.Errorf("bước %s: không có thao tác", b.Ten)
}

var (
	mauUUID   = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	mauGiuCho = regexp.MustCompile(`^[!-~]+$`)
	mauIDSeed = regexp.MustCompile(`(?m)^\s*\('([0-9a-f-]{36})',`)
)

// suaUser: UPDATE iam.users theo s (ít nhất một cột; password chỉ chuỗi giữ
// chỗ ASCII không khoảng trắng, không phải hash bcrypt), đúng một dòng.
func suaUser(ctx context.Context, pool *pgxpool.Pool, s SuaUser) error {
	var cot []string
	ts := []any{s.ID}
	if s.Status != nil {
		ts = append(ts, *s.Status)
		cot = append(cot, fmt.Sprintf("status = $%d", len(ts)))
	}
	if s.Deleted != nil {
		ts = append(ts, *s.Deleted)
		cot = append(cot, fmt.Sprintf("deleted = $%d", len(ts)))
	}
	if s.Password != nil {
		if !mauGiuCho.MatchString(*s.Password) || ChuanMatKhau(*s.Password, "").PhienBan != "khac" {
			return fmt.Errorf("suaUser %s: password phải là chuỗi giữ chỗ ASCII không khoảng trắng, không phải bcrypt", s.ID)
		}
		ts = append(ts, *s.Password)
		cot = append(cot, fmt.Sprintf("password = $%d", len(ts)))
	}
	if len(cot) == 0 {
		return fmt.Errorf("suaUser %s: không có cột nào", s.ID)
	}
	tag, err := pool.Exec(ctx, "UPDATE iam.users SET "+strings.Join(cot, ", ")+" WHERE id = $1::text::uuid", ts...)
	if err == nil && tag.RowsAffected() != 1 {
		err = fmt.Errorf("suaUser %s: %d dòng", s.ID, tag.RowsAffected())
	}
	return err
}

// kiemDBThu: pool đang ở database test schema_selftest_<12 hex> (hợp đồng 2b
// §0 "Postgres") — trước mọi thao tác ghi trên database của bên: thaoTac
// (XoaUser, SuaUser, IDUserMoi), datLaiDB, DatMatKhauSeed. Tên đọc qua
// docTenDB.
func kiemDBThu(ctx context.Context, pool *pgxpool.Pool) error {
	ten, err := docTenDB(ctx, pool)
	if err != nil {
		return err
	}
	if !mauTenDBThu.MatchString(ten) {
		return fmt.Errorf("database %q không phải database test schema_selftest_<12 hex>", ten)
	}
	return nil
}

// docTenDB đọc current_database() của pool. Biến của gói để test thuần
// (TestKiemDBThu_TruocMoiThaoTacGhi) thay bằng bản giả trả tên database dev
// trên pool trỏ địa chỉ chết: khoá việc mọi thao tác ghi gọi kiemDBThu mà không
// chạm Postgres thật.
var docTenDB = func(ctx context.Context, pool *pgxpool.Pool) (string, error) {
	var ten string
	err := pool.QueryRow(ctx, "SELECT current_database()").Scan(&ten)
	return ten, err
}

// datLaiDB đặt lại database test của G như datLaiDB của app Nest offline
// (p-auth-offline.mjs; hợp đồng 2b §2 Task 10, Task 11; hợp đồng 2c §2 Task
// 9): kiểm tên database, xoá trigger thử của commitLoi và của auditLoi (lát
// 2c), xoá sạch platform.audit_logs (lát 2c: audit anonymize đọc theo
// (action, entity_id), dòng của cặp trước không được lẫn), trả default cột id
// về public.uuid_generate_v7(), xoá mọi user không có trong seed, nạp lại
// test/testdb/seed/auth-seed.sql (idempotent), rồi DatMatKhauSeed(matKhau,
// cost). Xoá TRƯỚC khi nạp (như app offline sau lượt sửa 1 của Task 10): user
// ngoài seed mang email của một dòng seed đã xoá sẽ chặn INSERT của seed
// (23505).
func datLaiDB(ctx context.Context, pool *pgxpool.Pool, matKhau string, cost int) error {
	if err := kiemDBThu(ctx, pool); err != nil {
		return err
	}
	for _, cau := range []string{
		"DROP TRIGGER IF EXISTS thu_2b_commit_loi ON iam.users",
		"DROP FUNCTION IF EXISTS public.thu_2b_commit_loi()",
		"DROP TRIGGER IF EXISTS thu_2c_audit_loi ON platform.audit_logs",
		"DROP FUNCTION IF EXISTS public.thu_2c_audit_loi()",
		"DELETE FROM platform.audit_logs",
		"ALTER TABLE iam.users ALTER COLUMN id SET DEFAULT public.uuid_generate_v7()",
	} {
		if _, err := pool.Exec(ctx, cau); err != nil {
			return fmt.Errorf("%s: %w", cau, err)
		}
	}
	seed, err := os.ReadFile(testdb.DuongDanSeed("auth-seed.sql"))
	if err != nil {
		return err
	}
	var ids []string
	for _, m := range mauIDSeed.FindAllStringSubmatch(string(seed), -1) {
		ids = append(ids, m[1])
	}
	if len(ids) == 0 {
		return errors.New("không đọc được id nào trong auth-seed.sql")
	}
	if _, err := pool.Exec(ctx, "DELETE FROM iam.users WHERE NOT (id = ANY($1::text[]::uuid[]))", ids); err != nil {
		return fmt.Errorf("xoá user ngoài seed: %w", err)
	}
	// Không tham số ⇒ pgx gửi bằng simple protocol: cả file một lần (như testdb.NapSeed).
	if _, err := pool.Exec(ctx, string(seed)); err != nil {
		return fmt.Errorf("nạp lại auth-seed.sql: %w", err)
	}
	return DatMatKhauSeed(ctx, pool, matKhau, cost)
}

// flushDB15: FLUSHDB sau khi CLIENT INFO báo db=15 (hợp đồng 2b §0 "Redis DB
// 15"), cả hai lệnh trên CÙNG một kết nối (như testredis.DB15): FLUSHDB chỉ
// đi trên kết nối mà chính nó đã kiểm.
func flushDB15(ctx context.Context, rdb *goredis.Client) error {
	cn := rdb.Conn()
	defer cn.Close()
	info, err := cn.Do(ctx, "CLIENT", "INFO").Text()
	if err != nil {
		return err
	}
	if !slices.Contains(strings.Fields(info), "db=15") {
		return fmt.Errorf("kết nối Redis không ở DB 15: %s", info)
	}
	return cn.FlushDB(ctx).Err()
}

// trangThai: dump Redis DB 15, dòng audit của correlation id và số dòng toàn
// platform.audit_logs (B2-M2 của review lát 2c: dòng thừa ngoài bộ lọc
// correlation_id hay (action, entity_id) cũng phải lộ) — bên gọi đã chờ bộ ghi
// audit của mình; Xoa của cả hai bên xoá sạch bảng audit đầu mỗi cặp.
func trangThai(ctx context.Context, rdb *goredis.Client, pool *pgxpool.Pool, corr string) (TrangThai, error) {
	dump, err := DumpRedis(ctx, rdb)
	if err != nil {
		return TrangThai{}, err
	}
	ad, err := DocAudit(ctx, pool, corr, 0)
	if err != nil {
		return TrangThai{}, err
	}
	var n int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM platform.audit_logs").Scan(&n); err != nil {
		return TrangThai{}, err
	}
	return TrangThai{Redis: dump, Audit: ad, SoDongAudit: n}, nil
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

// UserTheoEmail: DocUser trên database của app; dấu mật khẩu của matKhauThu
// thay bằng mật khẩu của lượt.
func (b *BenNest) UserTheoEmail(ctx context.Context, email, matKhauThu string) ([]DongUser, error) {
	return DocUser(ctx, b.Pool, email, string(ThayDauMatKhau([]byte(matKhauThu), b.MatKhau)))
}

// UserTheoID: DocUserTheoID trên database của app (nạn nhân anonymize); dấu
// mật khẩu của matKhauThu thay bằng mật khẩu của lượt.
func (b *BenNest) UserTheoID(ctx context.Context, id, matKhauThu string) ([]DongUserAD, error) {
	return DocUserTheoID(ctx, b.Pool, id, string(ThayDauMatKhau([]byte(matKhauThu), b.MatKhau)))
}

// AuditAnDanh: DocAuditAnDanh trên database của app (Nest ghi audit anonymize
// bằng await trong service, trước response).
func (b *BenNest) AuditAnDanh(ctx context.Context, entityID string) ([]DongAudit, error) {
	return DocAuditAnDanh(ctx, b.Pool, entityID)
}

// ── BenGo ───────────────────────────────────────────────────────────────────

// BenGo là router Go (URL của httptest.NewServer(buildRouter(d))) với đồng
// hồ, hàng đợi, vết và bộ ghi audit do bên gọi (cmd/api) nối vào; request có
// path thuộc RouteNest đi Nest (app offline trên database của G).
type BenGo struct {
	URL string
	// RouteNest: path của route chưa cắt ở lát đang xét — gửi app Nest offline
	// trên database của G (A44). nil ⇒ mọi route đi router Go (lát 2b:
	// RouteChuaCat rỗng, spec §12.5.5; hồi quy 2a cũng vậy).
	RouteNest []string
	Nest      *BenNest        // nil được khi RouteNest rỗng
	Redis     *goredis.Client // DB 15, client KHÔNG gắn vết (dump, bước dựng)
	Pool      *pgxpool.Pool   // database của G
	MatKhau   string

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

func (b *BenGo) laRouteNest(path string) bool {
	return slices.ContainsFunc(b.RouteNest, func(p string) bool { return path == p || strings.HasPrefix(path, p+"?") })
}

// Gui: path thuộc RouteNest ⇒ Nest; còn lại ⇒ router Go. Hàng đợi ghi nhớ đi
// tới đúng backend nhận request, một lần.
func (b *BenGo) Gui(ctx context.Context, y YeuCau) (PhanHoi, error) {
	if b.laRouteNest(y.Path) {
		if b.Nest == nil {
			return PhanHoi{}, fmt.Errorf("BenGo: %s thuộc RouteNest mà Nest nil", y.Path)
		}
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

// DatDongHo đặt đồng hồ của router và ghi nhớ cho app Nest (nếu có).
func (b *BenGo) DatDongHo(ms int64) {
	b.DatNow(ms)
	if b.Nest != nil {
		b.Nest.DatDongHo(ms)
	}
}

// DatHangDoi ghi nhớ hàng đợi cho request kế.
func (b *BenGo) DatHangDoi(uuid, hex32 []string) {
	b.uuid, b.hex32, b.hangCho, b.dungGo, b.dungNest = slices.Clone(uuid), slices.Clone(hex32), true, false, false
}

// Vet: vết của router Go rồi của app Nest (một bước chỉ chạm một trong hai).
func (b *BenGo) Vet() [][]string {
	if b.Nest == nil {
		return b.LayVet()
	}
	return append(b.LayVet(), b.Nest.Vet()...)
}

// Xoa: chờ audit của router; app Nest (nếu có) tự đặt lại; rồi FLUSHDB Redis
// DB 15 (kiểm db=15), đặt lại database của G như app Nest offline và
// DatMatKhauSeed(MatKhau, CostMatKhauSeed) — hash bcrypt do Go sinh (spec
// §12.5.5); xoá vết và hàng đợi của router.
func (b *BenGo) Xoa(ctx context.Context) error {
	if err := b.ChoAudit(ctx); err != nil {
		return err
	}
	if b.Nest != nil {
		if err := b.Nest.Xoa(ctx); err != nil {
			return err
		}
	}
	if err := flushDB15(ctx, b.Redis); err != nil {
		return err
	}
	if err := datLaiDB(ctx, b.Pool, b.MatKhau, CostMatKhauSeed); err != nil {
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
	if b.Nest != nil {
		nest := b.Nest.loiHang()
		if b.dungNest {
			tt.LoiHang = append(tt.LoiHang, nest...)
		}
		b.Nest.daGui, b.Nest.conLai = false, hangConLai{}
	}
	b.dungGo, b.dungNest = false, false
	return tt, err
}

// UserTheoEmail: DocUser trên database của G; dấu mật khẩu của matKhauThu thay
// bằng mật khẩu của lượt.
func (b *BenGo) UserTheoEmail(ctx context.Context, email, matKhauThu string) ([]DongUser, error) {
	return DocUser(ctx, b.Pool, email, string(ThayDauMatKhau([]byte(matKhauThu), b.MatKhau)))
}

// UserTheoID: DocUserTheoID trên database của G; dấu mật khẩu của matKhauThu
// thay bằng mật khẩu của lượt.
func (b *BenGo) UserTheoID(ctx context.Context, id, matKhauThu string) ([]DongUserAD, error) {
	return DocUserTheoID(ctx, b.Pool, id, string(ThayDauMatKhau([]byte(matKhauThu), b.MatKhau)))
}

// AuditAnDanh: DocAuditAnDanh trên database của G (Go ghi audit anonymize
// trong transaction, trước response).
func (b *BenGo) AuditAnDanh(ctx context.Context, entityID string) ([]DongAudit, error) {
	return DocAuditAnDanh(ctx, b.Pool, entityID)
}

var (
	_ Ben = (*BenNest)(nil)
	_ Ben = (*BenGo)(nil)
)
