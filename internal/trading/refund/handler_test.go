package refund

// Route thật qua Mount với guard thật (Redis DB15), quyền giả ghi lại; service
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
	secretThu = "refund-handler-test-secret-0123456789"
	sidThu    = "refund-handler-sid"
)

var dongHoThu = func() time.Time { return time.UnixMilli(msGoc).UTC() }

type quyenGhi struct{ hoi []authz.Permission }

func (q *quyenGhi) CoQuyen(_ context.Context, _ string, p authz.Permission) (bool, error) {
	q.hoi = append(q.hoi, p)
	return true, nil
}

type serviceGia struct{ goi []string }

func (g *serviceGia) CuaToi(_ context.Context, uid uuid.UUID, b boLoc) (*Trang[YeuCau], error) {
	g.goi = append(g.goi, "me "+uid.String()+" "+b.Status)
	return &Trang[YeuCau]{Items: []YeuCau{}}, nil
}

func (g *serviceGia) CuaNguoi(_ context.Context, uid uuid.UUID, id string) (*YeuCau, error) {
	g.goi = append(g.goi, "mot "+uid.String()+" "+id)
	return &YeuCau{}, nil
}

func (g *serviceGia) DanhSachAdmin(_ context.Context, b boLoc) (*Trang[YeuCauAdmin], error) {
	g.goi = append(g.goi, "admin "+b.Cursor)
	return &Trang[YeuCauAdmin]{Items: []YeuCauAdmin{}}, nil
}

func (g *serviceGia) ChoAdmin(_ context.Context, id string) (*YeuCauAdmin, error) {
	g.goi = append(g.goi, "admin-mot "+id)
	return &YeuCauAdmin{}, nil
}

func TestHandler_HoanTien(t *testing.T) {
	rdb := testredis.DB15(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	uid := uidThu.String()
	if err := testauth.SeedSession(context.Background(), rdb, sidThu, uid, "USER", dongHoThu(), time.Minute); err != nil {
		t.Fatal(err)
	}
	tok, err := testauth.MintAccess(secretThu, uid, "USER", sidThu, dongHoThu(), 300*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	q := &quyenGhi{}
	m := New(Deps{Guards: guard.Set{
		Verifier: authn.NewVerifier(&config.Config{JWTSecret: secretThu}, rdb, dongHoThu),
		Limiter:  ratelimit.New(rdb, 1000, time.Minute, log, dongHoThu),
		Quyen:    q,
	}})
	svc := &serviceGia{}
	m.h.svc = svc
	r := chi.NewRouter()
	r.Route("/api/v1", m.Mount)
	id := idThu.String()
	for _, c := range []struct {
		path string
		ma   int
		msg  string
	}{
		{"/refund-requests/me?status=pending", 200, httpx.DefaultOKMessage},
		{"/refund-requests/me?limit=51", 400, "limit must not be greater than 50"},
		{"/refund-requests/" + id, 200, httpx.DefaultOKMessage},
		{"/refund-requests/rac", 400, jsquery.MsgPathUUID},
		{"/admin/refund-requests?cursor=x", 200, httpx.DefaultOKMessage},
		{"/admin/refund-requests/" + id, 200, httpx.DefaultOKMessage},
		{"/admin/refund-requests/rac", 400, jsquery.MsgPathUUID},
	} {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1"+c.path, http.NoBody)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		var tv struct {
			Msg string `json:"msg"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &tv); err != nil || rec.Code != c.ma || tv.Msg != c.msg {
			t.Errorf("%s = %d %s (%v)", c.path, rec.Code, rec.Body, err)
		}
	}
	if muon := []string{"me " + uid + " PENDING", "mot " + uid + " " + id, "admin x", "admin-mot " + id}; !slices.Equal(svc.goi, muon) {
		t.Errorf("gọi service %q, muốn %q", svc.goi, muon)
	}
	muon := []authz.Permission{authz.OrderRead, authz.OrderRead, authz.OrderRead, authz.OrderRead,
		authz.RefundManage, authz.RefundManage, authz.RefundManage}
	if !slices.Equal(q.hoi, muon) {
		t.Errorf("quyền hỏi %v, muốn %v", q.hoi, muon)
	}
}
