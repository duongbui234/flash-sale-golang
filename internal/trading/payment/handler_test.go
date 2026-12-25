package payment

// Route thật qua Mount với guard thật (Redis DB15), quyền giả cho qua; service
// giả ghi lại lời gọi. Skip khi -short.

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

const (
	secretThu = "payment-handler-test-secret-0123456789"
	sidThu    = "payment-handler-sid"
	uidThu    = "5b2c0000-0000-7000-8000-000000049941"
	idThu     = "0192a4c4-7c5e-7d10-8a3b-1f2e3d4c5b6a"
)

var dongHoThu = func() time.Time { return time.UnixMilli(msGoc).UTC() }

type quyenHet struct{}

func (quyenHet) CoQuyen(context.Context, string, authz.Permission) (bool, error) { return true, nil }

type serviceGia struct{ goi []string }

func (g *serviceGia) CuaNguoi(_ context.Context, id string, uid uuid.UUID) (*ThanhToan, error) {
	g.goi = append(g.goi, "cua "+id+" "+uid.String())
	return &ThanhToan{}, nil
}

func (g *serviceGia) DanhSachAdmin(_ context.Context, b boLoc) ([]ThanhToanAdmin, error) {
	g.goi = append(g.goi, "admin "+b.Status)
	return []ThanhToanAdmin{}, nil
}

func (g *serviceGia) GiaoDich(_ context.Context, id string) ([]GiaoDich, error) {
	g.goi = append(g.goi, "giaodich "+id)
	return []GiaoDich{}, nil
}

type may struct {
	t   *testing.T
	r   http.Handler
	svc *serviceGia
	tok string
}

func moMay(t *testing.T) *may {
	t.Helper()
	rdb := testredis.DB15(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := testauth.SeedSession(context.Background(), rdb, sidThu, uidThu, "USER", dongHoThu(), time.Minute); err != nil {
		t.Fatal(err)
	}
	tok, err := testauth.MintAccess(secretThu, uidThu, "USER", sidThu, dongHoThu(), 300*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	m := New(Deps{Env: "production", Guards: guard.Set{
		Verifier: authn.NewVerifier(&config.Config{JWTSecret: secretThu}, rdb, dongHoThu),
		Limiter:  ratelimit.New(rdb, 1000, time.Minute, log, dongHoThu),
		Quyen:    quyenHet{},
	}})
	svc := &serviceGia{}
	m.h.svc = svc
	r := chi.NewRouter()
	r.Route("/api/v1", m.Mount)
	return &may{t: t, r: r, svc: svc, tok: tok}
}

func (m *may) goi(path string, coToken bool) *httptest.ResponseRecorder {
	m.t.Helper()
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1"+path, http.NoBody)
	if coToken {
		req.Header.Set("Authorization", "Bearer "+m.tok)
	}
	rec := httptest.NewRecorder()
	m.r.ServeHTTP(rec, req)
	return rec
}

func msgCua(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var tv struct {
		Msg string `json:"msg"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &tv); err != nil {
		t.Fatalf("thân %q: %v", rec.Body.String(), err)
	}
	return tv.Msg
}

func TestHandler_ThanhToan(t *testing.T) {
	m := moMay(t)
	for _, c := range []struct {
		path string
		ma   int
		msg  string
	}{
		{"/payments/providers", 200, httpx.DefaultOKMessage},
		{"/payments/" + idThu, 200, httpx.DefaultOKMessage},
		{"/payments/rac", 400, jsquery.MsgPathUUID},
		{"/admin/payments?status=PENDING", 200, httpx.DefaultOKMessage},
		{"/admin/payments?limit=0", 400, "limit must not be less than 1"},
		{"/admin/payments/" + idThu + "/transactions", 200, httpx.DefaultOKMessage},
		{"/admin/payments/rac/transactions", 400, jsquery.MsgPathUUID},
	} {
		if rec := m.goi(c.path, true); rec.Code != c.ma || msgCua(t, rec) != c.msg {
			t.Errorf("%s = %d %s", c.path, rec.Code, rec.Body)
		}
	}
	if muon := []string{"cua " + idThu + " " + uidThu, "admin PENDING", "giaodich " + idThu}; !slices.Equal(m.svc.goi, muon) {
		t.Errorf("gọi service %q, muốn %q", m.svc.goi, muon)
	}
}

func TestHandler_VNPayReturn(t *testing.T) {
	m := moMay(t)
	rec := m.goi("/webhooks/vnpay/return?vnp_TxnRef=p1", false)
	if rec.Code != 200 || rec.Body.String() != `{"success":false,"paymentId":"p1"}` ||
		rec.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Errorf("= %d %q %s", rec.Code, rec.Header().Get("Content-Type"), rec.Body)
	}
}

// TestHandler_GioiHan: ngưỡng riêng của từng route (TestHopDongRouteGuard
// không so số).
func TestHandler_GioiHan(t *testing.T) {
	m := moMay(t)
	for _, c := range []struct {
		path string
		max  int
		tok  bool
	}{
		{"/payments/providers", 60, true},
		{"/payments/" + idThu, 60, true},
		{"/admin/payments", 30, true},
		{"/webhooks/vnpay/return", 30, false},
	} {
		n := 0
		for m.goi(c.path, c.tok).Code == http.StatusOK && n <= c.max {
			n++
		}
		if n != c.max {
			t.Errorf("%s: %d request qua, muốn %d", c.path, n, c.max)
		}
	}
}
