package flashsale

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

type coGia bool

func (c coGia) Bat(_ context.Context, ten, userID string) bool {
	return bool(c) && ten == "flash_sale_kill_switch" && userID != ""
}

// banThu là một chiến dịch đang bán 10 suất một SKU (giá 900.5, tối đa 2 suất một
// người) và một người đang cầm vé.
type banThu struct {
	t   *testing.T
	b   *bo
	s   *muaHang
	cd  uuid.UUID
	sku uuid.UUID
	uid uuid.UUID
}

func moMua(t *testing.T) *banThu {
	t.Helper()
	b := moBo(t)
	m := &banThu{t: t, b: b, sku: b.sku(100), uid: b.nguoi()}
	m.cd = b.chienDich("ACTIVE", gioThu.Add(-time.Hour), gioThu.Add(time.Hour), 10, m.sku)
	b.cauHinhHang(m.cd.String(), "ACTIVE", gioThu.Add(-time.Hour), gioThu.Add(time.Hour))
	m.dat(m.khoaSuat(), "10")
	m.dat(m.khoaVe(), "1")
	// Như đường thật: client không gửi lại lệnh.
	o := *b.rdb.Options()
	o.MaxRetries = -1
	rdbMua := goredis.NewClient(&o)
	t.Cleanup(func() { _ = rdbMua.Close() })
	m.s = &muaHang{rdb: b.rdb, rdbMua: rdbMua, db: b.pool, han: pg.HanTxTheoEnv("test"), co: coGia(true), phat: b.phat,
		now: func() time.Time { return gioThu }, nhom: uuid.New, ngau3: func() [3]byte { return [3]byte{0x0a, 0x0b, 0x0c} },
		log: slog.New(slog.NewTextHandler(b.nhat, nil))}
	return m
}

func (m *banThu) khoaSuat() string { return appredis.Keys.FlashStock(m.cd.String(), m.sku.String()) }
func (m *banThu) khoaHanMuc() string {
	return appredis.Keys.FlashUserLimit(m.cd.String(), m.uid.String(), m.sku.String())
}
func (m *banThu) khoaVe() string { return appredis.Keys.FlashCheckout(m.cd.String(), m.uid.String()) }

func (m *banThu) dat(khoa, v string) {
	m.t.Helper()
	if err := m.b.rdb.Set(context.Background(), khoa, v, 0).Err(); err != nil {
		m.t.Fatal(err)
	}
}

// doc trả giá trị khoá, "-" khi không có.
func (m *banThu) doc(khoa string) string {
	m.t.Helper()
	v, err := m.b.rdb.Get(context.Background(), khoa).Result()
	if err == goredis.Nil {
		return "-"
	}
	if err != nil {
		m.t.Fatal(err)
	}
	return v
}

func (m *banThu) mua(soLuong int32) error {
	m.t.Helper()
	_, err := m.s.Mua(context.Background(), m.cd.String(), m.uid, Mua{SkuID: m.sku.String(), SoLuong: soLuong})
	return err
}

func (m *banThu) soDon() (n int) {
	m.t.Helper()
	m.b.quet(`SELECT count(*) FROM trading.orders WHERE user_id = $1`, []any{m.uid}, &n)
	return n
}

// muonAnh so "suất|hạn mức|vé|số đơn" sau một lượt mua.
func (m *banThu) muonAnh(ten, muon string) {
	m.t.Helper()
	got := strings.Join([]string{m.doc(m.khoaSuat()), m.doc(m.khoaHanMuc()), m.doc(m.khoaVe()), string(rune('0' + m.soDon()))}, "|")
	if got != muon {
		m.t.Errorf("%s: %s, muốn %s", ten, got, muon)
	}
}

func (m *banThu) muonKetQua(ten, cau string) {
	m.t.Helper()
	muon := []string{}
	if cau != "" {
		muon = []string{"user:" + m.uid.String() + " order_result {campaignId:" + m.cd.String() + ",status:failed,message:" + cau + "}"}
	}
	if got := m.b.phat.lay(); !slices.Equal(got, muon) {
		m.t.Errorf("%s: sự kiện %q, muốn %q", ten, got, muon)
	}
}

func TestMua_ThanhCong(t *testing.T) {
	m := moMua(t)
	d, err := m.s.Mua(context.Background(), m.cd.String(), m.uid, Mua{SkuID: m.sku.String(), SoLuong: 2})
	if err != nil {
		t.Fatal(err)
	}
	if d.OrderNumber != "FS-20261114-0A0B0C" || d.Status != "PENDING" || d.UserID == nil || *d.UserID != m.uid || d.GroupID == nil ||
		d.IdempotencyKey == nil || *d.IdempotencyKey == d.GroupID.String() || d.ShopID != m.b.shop || d.ShopName != "S" ||
		d.SubTotal != "1801" || d.TotalPrice != "1801" || d.ShippingFee != "0" || d.Discount != "0" || d.CurrencyCode != "VND" ||
		string(d.ShippingAddress) != "{}" || d.CreatedAt.Time() != gioThu || len(d.Items) != 1 {
		t.Errorf("đơn %+v", d)
	}
	var info map[string]any
	if len(d.Items) == 1 {
		it := d.Items[0]
		if it.OrderID != d.ID || it.SkuID != m.sku || it.Price != "900.5" || it.Quantity != 2 || it.ProductImg != nil {
			t.Errorf("dòng %+v", it)
		}
		if err := json.Unmarshal(it.SkuInfo, &info); err != nil {
			t.Fatal(err)
		}
	}
	muonInfo := map[string]any{"source": "flash-sale", "campaignId": m.cd.String(), "productName": "P", "attributes": map[string]any{},
		"originalPrice": "1000", "flashSalePrice": "900.5"}
	if a, b := jsonCua(info), jsonCua(muonInfo); a != b {
		t.Errorf("skuInfo %s, muốn %s", a, b)
	}
	m.muonAnh("sau mua", "8|2|-|1")
	if got := m.b.kho(m.sku); got != "90/8/2" {
		t.Errorf("kho %s", got)
	}
	if n := m.b.daBan(m.cd, m.sku); n != 2 {
		t.Errorf("sold_count %d", n)
	}
	muonOutbox := []string{
		`Inventory inventory.changed ` + m.sku.String() + ` {"skuId": "` + m.sku.String() + `", "productId": "` + m.b.sp.String() + `"}`,
		`FlashSaleOrder flash-sale.order.placed ` + d.ID.String() + ` {"skuId": "` + m.sku.String() + `", "userId": "` + m.uid.String() +
			`", "orderId": "` + d.ID.String() + `", "quantity": 2, "campaignId": "` + m.cd.String() + `", "totalPrice": "1801", "orderNumber": "` +
			d.OrderNumber + `", "currencyCode": "VND", "flashSalePrice": "900.5"}`,
	}
	if got := m.b.outbox(); !slices.Equal(got, muonOutbox) {
		t.Errorf("outbox\n%q\nmuốn\n%q", got, muonOutbox)
	}
	muon := []string{"user:" + m.uid.String() + " order_result {campaignId:" + m.cd.String() + ",status:success,orderId:" + d.ID.String() + ",message:Đặt hàng thành công}"}
	if got := m.b.phat.lay(); !slices.Equal(got, muon) {
		t.Errorf("sự kiện %q", got)
	}
}

func jsonCua(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// sauLenh chạy lam ngay sau lần thứ n của lệnh ten trên client.
type sauLenh struct {
	ten   string
	n     int32
	dem   atomic.Int32
	lam   func(context.Context) error // lỗi trả về thay cho kết quả của lệnh
	truoc bool                        // chạy trước khi gửi, không gửi nếu lam lỗi
}

func (*sauLenh) DialHook(next goredis.DialHook) goredis.DialHook { return next }
func (h *sauLenh) ProcessHook(next goredis.ProcessHook) goredis.ProcessHook {
	return func(ctx context.Context, c goredis.Cmder) error {
		if c.Name() != h.ten || h.dem.Add(1) != h.n {
			return next(ctx, c)
		}
		if h.truoc {
			if err := h.lam(ctx); err != nil {
				c.SetErr(err)
				return err
			}
			return next(ctx, c)
		}
		err := next(ctx, c)
		if e := h.lam(ctx); e != nil {
			c.SetErr(e)
			return e
		}
		return err
	}
}
func (*sauLenh) ProcessPipelineHook(next goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return next
}

// TestMua_ThuTuKiem: mỗi điều kiện của bảng thứ tự kiểm, không lượt nào tạo đơn, trừ
// suất hay gửi sự kiện.
func TestMua_ThuTuKiem(t *testing.T) {
	const hetHang = "Rất tiếc, sản phẩm đã hết hàng"
	khongBan := func(tt string) string {
		return "Chiến dịch đang ở trạng thái " + tt + ", không thể thực hiện thao tác này"
	}
	for _, c := range []struct {
		ten              string
		dung             func(m *banThu)
		nhom             error
		ma, msg, chiTiet string
		anh              string
	}{
		{"công tắc tắt, chẳng cần cấu hình", func(m *banThu) { m.s.co = coGia(false); m.b.rdb.FlushDB(context.Background()) },
			httpx.ErrUnavailable, "", "Flash sale tạm thời không khả dụng — vui lòng thử lại sau ít phút.", "", "-|-|-|0"},
		{"mất cấu hình", func(m *banThu) { m.b.rdb.Del(context.Background(), appredis.Keys.FlashCampaign(m.cd.String())) },
			httpx.ErrNotFound, "FLASH_SALE_CAMPAIGN_NOT_FOUND", "", "", "10|-|1|0"},
		{"chưa mở bán", func(m *banThu) {
			m.b.cauHinhHang(m.cd.String(), "PRE_WARMING", gioThu.Add(time.Hour), gioThu.Add(2*time.Hour))
		},
			httpx.ErrBadRequest, "FLASH_SALE_CAMPAIGN_NOT_ACTIVE", khongBan("PRE_WARMING"), `currentStatus="PRE_WARMING";`, "10|-|1|0"},
		{"trước giờ 1 ms", func(m *banThu) {
			m.b.cauHinhHang(m.cd.String(), "ACTIVE", gioThu.Add(time.Millisecond), gioThu.Add(time.Hour))
		},
			httpx.ErrBadRequest, "FLASH_SALE_CAMPAIGN_TIME_BOUND", "Chiến dịch chưa bắt đầu", `reason="BEFORE_START";`, "10|-|1|0"},
		{"đúng giờ đóng", func(m *banThu) { m.b.cauHinhHang(m.cd.String(), "ACTIVE", gioThu.Add(-time.Hour), gioThu) },
			httpx.ErrBadRequest, "FLASH_SALE_CAMPAIGN_TIME_BOUND", "Chiến dịch đã kết thúc", `reason="AFTER_END";`, "10|-|1|0"},
		{"không có vé, hết suất", func(m *banThu) { m.b.rdb.Del(context.Background(), m.khoaVe()); m.dat(m.khoaSuat(), "0") },
			httpx.ErrBadRequest, "FLASH_SALE_CHECKOUT_TOKEN_MISSING", "Bạn chưa được gọi vào checkout hoặc thời gian đã hết. Vui lòng quay lại hàng chờ.", "", "0|-|-|0"},
		{"vé rỗng", func(m *banThu) { m.dat(m.khoaVe(), "") },
			httpx.ErrBadRequest, "FLASH_SALE_CHECKOUT_TOKEN_MISSING", "Bạn chưa được gọi vào checkout hoặc thời gian đã hết. Vui lòng quay lại hàng chờ.", "", "10|-||0"},
		{"hết suất", func(m *banThu) { m.dat(m.khoaSuat(), "1") }, httpx.ErrConflict, "FLASH_SALE_OUT_OF_STOCK", hetHang, "", "1|-|1|0"},
		{"mất khoá suất", func(m *banThu) { m.b.rdb.Del(context.Background(), m.khoaSuat()) },
			httpx.ErrConflict, "FLASH_SALE_OUT_OF_STOCK", hetHang, "", "0|-|1|0"},
		{"quá hạn mức", func(m *banThu) { m.dat(m.khoaHanMuc(), "1") }, httpx.ErrConflict, "FLASH_SALE_USER_LIMIT_EXCEEDED",
			"Bạn đã đạt giới hạn mua (tối đa 2 sản phẩm/người)", "maxUserPerSku=2;", "10|1|1|0"},
		// Cấu hình đổi giữa lượt đọc của Go và script: script chặn, câu lỗi mang trạng thái
		// đã đọc trước đó.
		{"Lua thấy đã đóng", func(m *banThu) {
			m.s.rdbMua.AddHook(&sauLenh{ten: "get", n: 2, lam: func(context.Context) error {
				m.b.cauHinhHang(m.cd.String(), "ENDED", gioThu.Add(-time.Hour), gioThu.Add(time.Hour))
				return nil
			}})
		}, httpx.ErrBadRequest, "FLASH_SALE_CAMPAIGN_NOT_ACTIVE", khongBan("ACTIVE"), `currentStatus="ACTIVE";`, "10|-|1|0"},
	} {
		t.Run(c.ten, func(t *testing.T) {
			m := moMua(t)
			c.dung(m)
			err := m.mua(2)
			msg := c.msg
			if c.ma == "FLASH_SALE_CAMPAIGN_NOT_FOUND" {
				msg, c.chiTiet = "Không tìm thấy chiến dịch "+m.cd.String(), `campaignIdOrSlug="`+m.cd.String()+`";`
			}
			muonLoi(t, c.ten, err, c.nhom, c.ma, msg, c.chiTiet)
			m.muonAnh(c.ten, c.anh)
			m.muonKetQua(c.ten, "")
		})
	}
}

// Vé không bị tiêu nguyên tử (NB-180): lượt chạy khi lượt kia đã qua Lua mà chưa xoá
// vé vẫn mua được. Chỉ hạn mức chặn lại.
func TestMua_MotVeHaiLuot(t *testing.T) {
	m := moMua(t)
	// Nạp sẵn: script chưa nạp thì EVALSHA đầu lỗi NOSCRIPT, hook chạy trước khi trừ.
	if err := luaMua.Load(context.Background(), m.b.rdb).Err(); err != nil {
		t.Fatal(err)
	}
	var so atomic.Int32 // ngau3 cố định thì hai đơn trùng order_number
	m.s.ngau3 = func() [3]byte { return [3]byte{0, 0, byte(so.Add(1))} }
	var trong error
	m.s.rdbMua.AddHook(&sauLenh{ten: "evalsha", n: 1, lam: func(context.Context) error {
		trong = m.mua(1)
		return nil
	}})
	if ngoai := m.mua(1); ngoai != nil || trong != nil {
		t.Fatalf("lượt ngoài %v, lượt trong %v", ngoai, trong)
	}
	m.muonAnh("một vé hai lượt", "8|2|-|2")
}

// SKU ngoài chiến dịch trả "hết hàng" và để lại khoá suất 0 không hạn (hành vi của Nest).
func TestMua_SkuNgoaiChienDich(t *testing.T) {
	m := moMua(t)
	m.sku = uuid.New()
	muonLoi(t, "sku lạ", m.mua(1), httpx.ErrConflict, "FLASH_SALE_OUT_OF_STOCK", "Rất tiếc, sản phẩm đã hết hàng", "")
	m.muonAnh("sku lạ", "0|-|1|0")
	if ttl := m.b.rdb.TTL(context.Background(), m.khoaSuat()).Val(); ttl != -1 {
		t.Errorf("hạn %v", ttl)
	}
}

func TestMua_DongGiuaChung_KhongTra(t *testing.T) {
	m := moMua(t)
	m.b.chay(`UPDATE marketing.flash_sale_campaigns SET status = 'ENDED' WHERE id = $1`, m.cd)
	muonLoi(t, "DB đã đóng", m.mua(2), httpx.ErrBadRequest, "FLASH_SALE_CAMPAIGN_NOT_ACTIVE",
		"Chiến dịch đang ở trạng thái ENDED, không thể thực hiện thao tác này", `currentStatus="ENDED";`)
	// Suất không trả: đối soát tính theo đơn thật.
	m.muonAnh("DB đã đóng", "8|2|1|0")
	m.muonKetQua("DB đã đóng", "Chiến dịch đã kết thúc")
}

// Kết thúc chiến dịch đang giữ khoá ghi: lượt mua phải chờ rồi thấy ENDED, không được
// đọc trạng thái cũ mà tạo đơn.
func TestMua_ChoKhoaChienDich(t *testing.T) {
	m := moMua(t)
	ctx := context.Background()
	tx, err := m.b.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `UPDATE marketing.flash_sale_campaigns SET status = 'ENDED' WHERE id = $1`, m.cd); err != nil {
		t.Fatal(err)
	}
	xong := make(chan error, 1)
	go func() { xong <- m.mua(1) }()
	select {
	case err := <-xong:
		t.Fatalf("mua không chờ khoá chiến dịch: %v", err)
	case <-time.After(500 * time.Millisecond):
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	muonLoi(t, "sau khi đóng", <-xong, httpx.ErrBadRequest, "FLASH_SALE_CAMPAIGN_NOT_ACTIVE",
		"Chiến dịch đang ở trạng thái ENDED, không thể thực hiện thao tác này", `currentStatus="ENDED";`)
	if n := m.soDon(); n != 0 {
		t.Errorf("%d đơn", n)
	}
}

const (
	loiTaoDon  = "Đã xảy ra lỗi khi tạo đơn hàng. Số lượng tồn kho đã được hoàn lại."
	cauThatBai = "Đặt hàng thất bại — vui lòng thử lại"
)

func muonLoiTaoDon(t *testing.T, ten string, err error) {
	t.Helper()
	muonLoi(t, ten, err, errTaoDon, "FLASH_SALE_ORDER_DB_FAIL", loiTaoDon, "")
}

func TestMua_TxHong_TraSuat(t *testing.T) {
	for _, c := range []struct {
		ten string
		sql []string
	}{
		{"DB không còn chiến dịch", []string{`DELETE FROM marketing.flash_sale_items`, `DELETE FROM marketing.flash_sale_campaigns`}},
		{"DB không còn item", []string{`DELETE FROM marketing.flash_sale_items`}},
		{"quá suất cấp", []string{`UPDATE marketing.flash_sale_items SET allocated_stock = 1`}},
		{"không có dòng kho", []string{`DELETE FROM catalog.inventories`}},
	} {
		t.Run(c.ten, func(t *testing.T) {
			m := moMua(t)
			for _, q := range c.sql {
				m.b.chay(q)
			}
			muonLoiTaoDon(t, c.ten, m.mua(2))
			m.muonAnh(c.ten, "10|-|1|0")
			m.muonKetQua(c.ten, cauThatBai)
			if got := m.b.outbox(); len(got) != 0 {
				t.Errorf("outbox %q", got)
			}
		})
	}
}

func TestMua_MatCauHinh_KhongTra(t *testing.T) {
	m := moMua(t)
	m.b.chay(`DELETE FROM marketing.flash_sale_items`)
	m.s.rdbMua.AddHook(&sauLenh{ten: "evalsha", n: 1, lam: func(context.Context) error {
		return m.b.rdb.Del(context.Background(), appredis.Keys.FlashCampaign(m.cd.String())).Err()
	}})
	muonLoiTaoDon(t, "mất cấu hình", m.mua(2))
	m.muonAnh("mất cấu hình", "8|2|1|0")
	m.muonKetQua("mất cấu hình", cauThatBai)
}

func TestMua_TraSuatHong(t *testing.T) {
	m := moMua(t)
	m.b.chay(`DELETE FROM marketing.flash_sale_items`)
	// EVALSHA thứ hai là script trả suất.
	m.s.rdbMua.AddHook(&sauLenh{ten: "evalsha", n: 2, truoc: true, lam: func(context.Context) error {
		return errors.New("mạng đứt")
	}})
	muonLoiTaoDon(t, "trả suất hỏng", m.mua(2))
	m.muonAnh("trả suất hỏng", "8|2|1|0")
	m.muonKetQua("trả suất hỏng", cauThatBai)
	if !strings.Contains(m.b.nhat.String(), "COMPENSATION FAILED") {
		t.Errorf("log %s", m.b.nhat.String())
	}
}

// matTraLoiMang chuyển byte hai chiều; thấy EVALSHA thì gửi tới Redis, đợi trả lời rồi
// cắt kết nối, không đưa trả lời về.
func matTraLoiMang(t *testing.T, dich string) (string, *atomic.Int32) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	var dem atomic.Int32
	var mu sync.Mutex
	var mo []net.Conn
	t.Cleanup(func() {
		mu.Lock()
		defer mu.Unlock()
		for _, c := range mo {
			_ = c.Close()
		}
	})
	go func() {
		for {
			ra, err := l.Accept()
			if err != nil {
				return
			}
			vao, err := net.Dial("tcp", dich)
			if err != nil {
				_ = ra.Close()
				continue
			}
			mu.Lock()
			mo = append(mo, ra, vao)
			mu.Unlock()
			var cat atomic.Bool
			go func() {
				buf := make([]byte, 64<<10)
				for {
					n, err := ra.Read(buf)
					if n > 0 {
						if strings.Contains(strings.ToLower(string(buf[:n])), "evalsha") {
							dem.Add(1)
							cat.Store(true)
						}
						if _, err := vao.Write(buf[:n]); err != nil {
							return
						}
					}
					if err != nil {
						_ = vao.Close()
						return
					}
				}
			}()
			go func() {
				buf := make([]byte, 64<<10)
				for {
					n, err := vao.Read(buf)
					if n > 0 {
						if cat.Load() {
							_ = ra.Close()
							_ = vao.Close()
							return
						}
						if _, err := ra.Write(buf[:n]); err != nil {
							return
						}
					}
					if err != nil {
						if !errors.Is(err, io.EOF) {
							_ = ra.Close()
						}
						return
					}
				}
			}()
		}
	}()
	return l.Addr().String(), &dem
}

// Redis chạy script xong mà trả lời mất: không gửi lại (ID-050), nên suất chỉ bị trừ
// một lần và lượt mua ra 500.
func TestMua_RedisMatTraLoi_GuiMotLan(t *testing.T) {
	m := moMua(t)
	ctx := context.Background()
	if err := luaMua.Load(ctx, m.b.rdb).Err(); err != nil {
		t.Fatal(err)
	}
	dich, dem := matTraLoiMang(t, m.b.rdb.Options().Addr)
	o := *m.s.rdbMua.Options()
	o.Addr, o.MaxRetries = dich, -1 // Options() đã đổi -1 thành 0, tức mặc định 3
	qua := goredis.NewClient(&o)
	t.Cleanup(func() { _ = qua.Close() })
	m.s.rdbMua = qua
	err := m.mua(1)
	var l loi
	if err == nil || errors.As(err, &l) {
		t.Fatalf("lỗi %v, muốn lỗi mạng (500)", err)
	}
	if n := dem.Load(); n != 1 {
		t.Errorf("EVALSHA gửi %d lần", n)
	}
	m.muonAnh("mất trả lời", "9|1|1|0")
	m.muonKetQua("mất trả lời", "")
}
