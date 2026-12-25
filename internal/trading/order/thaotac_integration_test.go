package order

// Bốn thao tác đơn qua router thật (guard, idempotency, DB, Redis DB15).

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/idempotency"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

// quyenDon cho mọi role trừ SELLER, để có một vai thiếu quyền; chủ shop trong test
// là USER, như phần lớn chủ shop trên dev.
type quyenDon struct{}

func (quyenDon) CoQuyen(_ context.Context, role string, p authz.Permission) (bool, error) {
	return role != "SELLER" && (p == authz.OrderUpdate || p == authz.OrderRead), nil
}

type mayDon struct {
	*kho
	r                                  http.Handler
	mod                                *Module
	au                                 *audit.Bo
	mua, chu, la, admin                uuid.UUID
	shop                               uuid.UUID
	tokMua, tokChu, tokLa, tokAd, tokK string
}

func moMayDon(t *testing.T) *mayDon {
	t.Helper()
	const secret = "thaotac-test-secret-0123456789abcdef"
	rdb, ctx, log := testredis.DB15(t), context.Background(), slog.New(slog.DiscardHandler)
	m := &mayDon{kho: moKho(t, rdb)}
	tok := func(u uuid.UUID, role string) string {
		sid := "sid-" + role + "-" + u.String()
		if err := testauth.SeedSession(ctx, rdb, sid, u.String(), role, dongHoThu(), time.Minute); err != nil {
			t.Fatal(err)
		}
		s, err := testauth.MintAccess(secret, u.String(), role, sid, dongHoThu(), 300*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	m.mua, m.chu, m.la, m.admin = m.nguoi(), m.nguoi(), m.nguoi(), m.nguoi()
	m.shop = m.kho.shop(m.chu)
	m.tokMua, m.tokChu, m.tokLa, m.tokAd, m.tokK = tok(m.mua, "USER"), tok(m.chu, "USER"), tok(m.la, "USER"), tok(m.admin, "ADMIN"), tok(m.mua, "SELLER")
	chuyen, au := m.chuyenDu(rdb)
	m.au = au
	r := chi.NewRouter()
	r.Use(jsbody.Middleware(log))
	m.mod = New(Deps{DB: m.pool, Redis: rdb, Now: dongHoThu, Loc: time.UTC, Chuyen: chuyen,
		Idem: idempotency.New(idempotency.Deps{Pool: m.pool, Han: pg.HanTxTheoEnv("development"), Logger: log, Now: dongHoThu}),
		Guards: guard.Set{Verifier: authn.NewVerifier(&config.Config{JWTSecret: secret}, rdb, dongHoThu),
			Limiter: ratelimit.New(rdb, 1000, time.Minute, log, dongHoThu), Quyen: quyenDon{}}})
	r.Route("/api/v1", m.mod.Mount)
	m.r = r
	return m
}

type traLoi struct {
	st      int
	ma, msg string
	data    map[string]any
	tho     string
}

// goi gửi `METHOD hậu-tố` cho đơn id. khoa "-" ⇒ không header; than "" ⇒ không thân.
func (m *mayDon) goi(ctx context.Context, tok, thaoTac, id, khoa, than string, sua func(*http.Request)) traLoi {
	m.t.Helper()
	method, duoi, _ := strings.Cut(thaoTac, " ")
	var req *http.Request
	if than == "" {
		req = httptest.NewRequestWithContext(ctx, method, "/api/v1/orders/"+id+"/"+duoi, nil)
	} else {
		req = httptest.NewRequestWithContext(ctx, method, "/api/v1/orders/"+id+"/"+duoi, strings.NewReader(than))
		req.Header.Set("Content-Type", "application/json")
	}
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	req.Header.Set("Cookie", "XSRF-TOKEN=abc")
	req.Header.Set("X-XSRF-TOKEN", "abc")
	if khoa != "-" {
		req.Header.Set("Idempotency-Key", khoa)
	}
	if sua != nil {
		sua(req)
	}
	rec := httptest.NewRecorder()
	m.r.ServeHTTP(rec, req)
	var tv struct {
		Code, Msg string
		Data      map[string]any
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &tv)
	return traLoi{rec.Code, tv.Code, tv.Msg, tv.Data, rec.Body.String()}
}

const (
	huyDon     = "POST cancel"
	xacNhanDon = "PATCH confirm"
	giaoDon    = "PATCH ship"
	nhanDon    = "POST confirm-delivered"
	thanGiao   = `{"trackingNumber":"GHN-1","provider":"GHN"}`
)

// cacThaoTac: trạng thái nguồn đi được, đích, thân, status và msg của từng route.
var cacThaoTac = map[string]struct {
	tu, sang, than, msg, lyDo string
	st                        int
	nguoiMua                  bool
}{
	huyDon:     {"PAID", "CANCELLED", `{"reason":"đổi ý"}`, "Đã hủy đơn hàng", "đổi ý", 201, true},
	xacNhanDon: {"PAID", "PROCESSING", "", "Đã xác nhận đơn hàng", "seller-confirm", 200, false},
	giaoDon:    {"PROCESSING", "SHIPPED", thanGiao, "Đã giao đơn cho vận chuyển", "seller-ship", 200, false},
	nhanDon:    {"SHIPPED", "DELIVERED", "", "Đã xác nhận nhận hàng", "buyer-confirm-delivered", 201, true},
}

func (m *mayDon) donO(tt string) uuid.UUID {
	return m.don(m.shop, &m.mua, func(o *donTuy) { o.trangThai = tt })
}

func TestThaoTac_Quyen(t *testing.T) {
	m, ctx := moMayDon(t), context.Background()
	for tac, c := range cacThaoTac {
		for ten, x := range map[string]struct {
			tok  string
			ai   uuid.UUID
			duoc bool
		}{"người mua": {m.tokMua, m.mua, c.nguoiMua}, "chủ shop": {m.tokChu, m.chu, !c.nguoiMua}, "người lạ": {m.tokLa, m.la, false}, "admin": {m.tokAd, m.admin, true}} {
			id := m.donO(c.tu)
			tl := m.goi(ctx, x.tok, tac, id.String(), "k-"+tac+ten, c.than, nil)
			var st, ls string
			m.mot(&st, `SELECT status::text FROM trading.orders WHERE id = $1`, id)
			m.mot(&ls, `SELECT coalesce(string_agg(concat_ws(' ', from_status, to_status, reason, changed_by), ','), '') FROM trading.order_status_histories WHERE order_id = $1`, id)
			if !x.duoc {
				ma, msg := "ORDER_SELLER_ONLY", "Chỉ seller của shop hoặc admin được thực hiện hành động này"
				if c.nguoiMua {
					ma, msg = "ORDER_BUYER_ONLY", "Chỉ buyer hoặc admin được thực hiện hành động này"
				}
				if tl.st != 403 || tl.ma != ma || tl.msg != msg || st != c.tu || ls != "" {
					t.Errorf("%s, %s: %s; đơn %s, lịch sử %q", tac, ten, tl.tho, st, ls)
				}
				continue
			}
			if tl.st != c.st || tl.msg != c.msg || st != c.sang || ls != strings.Join([]string{c.tu, c.sang, c.lyDo, x.ai.String()}, " ") {
				t.Errorf("%s, %s: %d %s; đơn %s, lịch sử %q", tac, ten, tl.st, tl.tho, st, ls)
			}
			muon := fmt.Sprintf("map[fromStatus:%s orderId:%s toStatus:%s version:1]", c.tu, id, c.sang)
			if tac == nhanDon {
				muon = fmt.Sprintf("map[deliveredAt:2026-11-14T03:04:05.678Z orderId:%s]", id)
			}
			if co := fmt.Sprint(tl.data); co != muon {
				t.Errorf("%s, %s: data %s, muốn %s", tac, ten, co, muon)
			}
		}
	}
	var n int
	m.mot(&n, `SELECT count(*) FROM platform.idempotency_keys WHERE status <> 'COMPLETED'`)
	if n != 0 {
		t.Errorf("%d khoá còn giữ sau các lượt lỗi", n)
	}
}

func TestThaoTac_HTTP(t *testing.T) {
	m, ctx := moMayDon(t), context.Background()
	khongCSRF := func(r *http.Request) { r.Header.Del("X-XSRF-TOKEN") }
	for tac, c := range cacThaoTac {
		id := m.donO("CANCELLED").String()
		for _, x := range []struct {
			ten, tok, id, khoa string
			sua                func(*http.Request)
			muon               string
		}{
			{"không token", "", id, "k", nil, "401 UNAUTHORIZED"},
			{"thiếu CSRF", m.tokAd, id, "-", khongCSRF, "403 FORBIDDEN"},
			{"thiếu quyền", m.tokK, id, "-", nil, "403 FORBIDDEN"},
			{"thiếu khoá đứng trước id rác", m.tokAd, "rac", "-", nil, "400 IDEMPOTENCY_KEY_MISSING"},
			{"id rác", m.tokAd, "rac", "k", nil, "400 BAD_REQUEST"},
			{"đơn lạ", m.tokAd, uuid.NewString(), "k", nil, "404 ORDER_NOT_FOUND"},
			{"sai trạng thái", m.tokAd, id, "k", nil, "400 INVALID_ORDER_TRANSITION"},
		} {
			if tl := m.goi(ctx, x.tok, tac, x.id, x.khoa, c.than, x.sua); fmt.Sprintf("%d %s", tl.st, tl.ma) != x.muon {
				t.Errorf("%s, %s: %d %s, muốn %s", tac, x.ten, tl.st, tl.tho, x.muon)
			}
		}
		// Id viết hoa: chuyển đúng đơn, trả lại đúng chữ khách gửi (đọc lại từ DB thì chữ thường).
		don := m.donO(c.tu).String()
		tl, muon := m.goi(ctx, m.tokAd, tac, strings.ToUpper(don), "k-hoa", c.than, nil), strings.ToUpper(don)
		if tac == nhanDon {
			muon = don
		}
		if tl.st != c.st || tl.data["orderId"] != muon {
			t.Errorf("%s, id hoa: %d %s", tac, tl.st, tl.tho)
		}
	}
	// Thân sai được báo trước id rác và trước đơn lạ.
	for _, x := range [][3]string{{huyDon, "rac", `{"reason":5}`}, {giaoDon, "rac", `{}`}, {giaoDon, uuid.NewString(), `{}`}} {
		if tl := m.goi(ctx, m.tokAd, x[0], x[1], "k", x[2], nil); tl.ma != "VALIDATION_FAILED" {
			t.Errorf("%s, id %s, thân sai: %s", x[0], x[1], tl.tho)
		}
	}
}

func TestThaoTac_GuiLai(t *testing.T) {
	m, ctx := moMayDon(t), context.Background()
	for tac, c := range cacThaoTac {
		id := m.donO(c.tu).String()
		dau, lai := m.goi(ctx, m.tokAd, tac, id, "khoa", c.than, nil), m.goi(ctx, m.tokAd, tac, id, "khoa", c.than, nil)
		if dau.st != c.st || lai.st != dau.st || lai.msg != c.msg || fmt.Sprint(lai.data) != fmt.Sprint(dau.data) {
			t.Errorf("%s:\n lần đầu %d %s\n gửi lại %d %s", tac, dau.st, dau.tho, lai.st, lai.tho)
		}
		var n string
		m.mot(&n, `SELECT concat_ws(' ', (SELECT count(*) FROM trading.order_status_histories WHERE order_id::text = $1), (SELECT count(*) FROM platform.outbox_events WHERE aggregate_id = $1))`, id)
		if n != "1 1" {
			t.Errorf("%s: %s dòng lịch sử, outbox", tac, n)
		}
	}
	// Khoá tính theo mẫu đường dẫn, không theo đơn (NB-145): đơn khác, cùng khoá
	// và thân thì nhận lại kết quả của đơn đầu, đơn đó không đổi.
	khac := m.donO("PAID")
	tl := m.goi(ctx, m.tokAd, xacNhanDon, khac.String(), "khoa", "", nil)
	var st string
	m.mot(&st, `SELECT status::text FROM trading.orders WHERE id = $1`, khac)
	if tl.st != 200 || tl.data["orderId"] == khac.String() || st != "PAID" {
		t.Errorf("cùng khoá, đơn khác: %s; đơn %s", tl.tho, st)
	}
	if tl := m.goi(ctx, m.tokAd, huyDon, khac.String(), "khoa", `{"reason":"khác"}`, nil); tl.st != 422 || tl.ma != "IDEMPOTENCY_KEY_REUSE" {
		t.Errorf("cùng khoá, khác thân: %s", tl.tho)
	}
}

func TestThaoTac_ClientNgat_VanGhi(t *testing.T) {
	m := moMayDon(t)
	huy, cancel := context.WithCancel(context.Background())
	cancel()
	for tac, c := range cacThaoTac {
		id := m.donO(c.tu)
		tl := m.goi(huy, m.tokAd, tac, id.String(), "ngat", c.than, nil)
		var co string
		m.mot(&co, `SELECT concat_ws(' ', (SELECT status FROM trading.orders WHERE id = $1), (SELECT status FROM platform.idempotency_keys
			WHERE key = 'ngat' AND endpoint = $2 AND user_id = $3))`, id, strings.Replace(tac, " ", " /api/v1/orders/:id/", 1), m.admin)
		if tl.st != c.st || co != c.sang+" COMPLETED" {
			t.Errorf("%s: %d, %s", tac, tl.st, co)
		}
	}
}

// Admin huỷ đơn đã trả: yêu cầu hoàn vẫn là của người mua, audit ghi ai huỷ.
func TestHuy_DonDaTra_AdminHuy(t *testing.T) {
	m, ctx := moMayDon(t), context.Background()
	id := m.donO("PROCESSING")
	nguon := func(r *http.Request) { r.Header.Set("User-Agent", "ua-thu") }
	if tl := m.goi(ctx, m.tokAd, huyDon, id.String(), "k", "", nguon); tl.st != 201 { // không thân: reason vắng
		t.Fatalf("%d %s", tl.st, tl.tho)
	}
	if err := m.au.Cho(ctx); err != nil {
		t.Fatal(err)
	}
	var co string
	m.mot(&co, `SELECT concat_ws(' ', r.user_id, r.status, r.reason_text, a.user_id, a.new_value->>'cancelledBy', a.entity_id = r.id::text, a.user_agent)
		FROM trading.refund_requests r, platform.audit_logs a WHERE r.order_id = $1`, id)
	if muon := fmt.Sprintf("%s PENDING user-cancel %s %s t ua-thu", m.mua, m.admin, m.admin); co != muon {
		t.Errorf("co   %s\nmuốn %s", co, muon)
	}
}

func TestHuy_HaiNguoiCungLuc(t *testing.T) {
	m, ctx := moMayDon(t), context.Background()
	for vong := range 20 {
		id := m.donO("PAID")
		var wg sync.WaitGroup
		tl := make([]traLoi, 2)
		for i, tok := range []string{m.tokMua, m.tokAd} {
			wg.Go(func() { tl[i] = m.goi(ctx, tok, huyDon, id.String(), fmt.Sprintf("v%d-%d", vong, i), "", nil) })
		}
		wg.Wait()
		xong := 0
		for _, x := range tl {
			switch {
			case x.st == 201:
				xong++
			case x.ma != "ORDER_VERSION_MISMATCH" && x.ma != "INVALID_ORDER_TRANSITION":
				t.Errorf("bên thua: %d %s", x.st, x.tho)
			}
		}
		var n int
		m.mot(&n, `SELECT count(*) FROM trading.refund_requests WHERE order_id = $1`, id)
		if xong != 1 || n != 1 {
			t.Errorf("%d bên xong, %d yêu cầu hoàn", xong, n)
		}
	}
}

// Lý do có surrogate lẻ: jsonb của outbox từ chối nên cả lượt lùi lại (500), như Nest.
func TestHuy_LyDoSurrogateLe(t *testing.T) {
	m := moMayDon(t)
	id := m.donO("PAID")
	tl := m.goi(context.Background(), m.tokMua, huyDon, id.String(), "k", `{"reason":"\ud800"}`, nil)
	var st string
	m.mot(&st, `SELECT status::text FROM trading.orders WHERE id = $1`, id)
	if tl.st != 500 || st != "PAID" || m.dem("platform.idempotency_keys") != 0 {
		t.Errorf("%d %s; đơn %s", tl.st, tl.tho, st)
	}
}

// Lý do là chữ khách gõ (có thể có email, số điện thoại): không vào log.
func TestHuy_LyDoKhongVaoLog(t *testing.T) {
	k := moKho(t, nil)
	mua := k.nguoi()
	don := k.don(k.shop(k.nguoi()), &mua, func(o *donTuy) { o.trangThai = "PAID" })
	var log strings.Builder
	c := NewChuyen(ChuyenDeps{DB: k.pool, Env: "development", Now: dongHoThu, Logger: slog.New(slog.NewTextHandler(&log, nil))})
	if _, err := c.Chay(context.Background(), YeuCauChuyen{DonID: don, Sang: "CANCELLED", NguoiDoi: mua.String(), LyDo: "gọi 0900000000"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(log.String(), "Order transition") || strings.Contains(log.String(), "0900000000") {
		t.Errorf("log: %s", log.String())
	}
}

// ttPanic panic ở mọi thao tác.
type ttPanic struct{ thaoTacService }

func (ttPanic) XacNhan(context.Context, string, nguoi) (KetQuaChuyen, error) { panic("hỏng thử") }

// Panic giữa chừng cũng nhả khoá idempotency: gửi lại không bị 409 trong 30 giây.
func TestThaoTac_Panic_NhaKhoa(t *testing.T) {
	m, ctx := moMayDon(t), context.Background()
	id := m.donO("PAID").String()
	that := m.mod.h.tt
	m.mod.h.tt = ttPanic{that}
	func() {
		defer func() { _ = recover() }() // cmd/api có middleware Recover
		m.goi(ctx, m.tokAd, xacNhanDon, id, "k", "", nil)
	}()
	m.mod.h.tt = that
	if tl := m.goi(ctx, m.tokAd, xacNhanDon, id, "k", "", nil); tl.st != 200 {
		t.Errorf("gửi lại sau panic: %d %s", tl.st, tl.tho)
	}
}
