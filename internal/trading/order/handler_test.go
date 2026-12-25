package order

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
	secretThu = "order-handler-test-secret-0123456789"
	sidThu    = "order-handler-sid"
	uidThu    = "5b2c0000-0000-7000-8000-000000049941"
)

type quyenDoc struct{}

func (quyenDoc) CoQuyen(_ context.Context, _ string, p authz.Permission) (bool, error) {
	return p == authz.OrderRead, nil
}

type serviceGia struct{ goi []string }

func (g *serviceGia) DanhSach(_ context.Context, uid uuid.UUID, b boLoc) (*TrangDon, error) {
	j, _ := json.Marshal(b)
	g.goi = append(g.goi, "list "+uid.String()+" "+string(j))
	return &TrangDon{Items: []Don[Dong]{}}, nil
}

func (g *serviceGia) ThongKe(_ context.Context, u nguoi) (json.RawMessage, error) {
	g.goi = append(g.goi, "stats "+u.ID.String()+" "+u.Role)
	return json.RawMessage(`{"paid":1}`), nil
}

func (g *serviceGia) ChiTiet(_ context.Context, id string, u nguoi) (*Don[DongChiTiet], error) {
	g.goi = append(g.goi, "chitiet "+id+" "+u.Role)
	return &Don[DongChiTiet]{Items: []DongChiTiet{}, ShippingAddress: json.RawMessage("null")}, nil
}

func (g *serviceGia) DongThoiGian(_ context.Context, id string, u nguoi) ([]LichSu, error) {
	g.goi = append(g.goi, "timeline "+id+" "+u.Role)
	return []LichSu{}, nil
}

// goi gửi các GET qua router thật, trả status và msg từng cái.
func goi(t *testing.T, paths ...string) (ra []string, lenh []string) {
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
	m := New(Deps{Redis: rdb, Now: dongHoThu, Guards: guard.Set{
		Verifier: authn.NewVerifier(&config.Config{JWTSecret: secretThu}, rdb, dongHoThu),
		Limiter:  ratelimit.New(rdb, 1000, time.Minute, log, dongHoThu),
		Quyen:    quyenDoc{},
	}})
	svc := &serviceGia{}
	m.h.svc = svc
	r := chi.NewRouter()
	r.Route("/api/v1", m.Mount)
	for _, p := range paths {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1"+p, http.NoBody)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		var tv struct {
			Msg string `json:"msg"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &tv); err != nil {
			t.Fatalf("%s: thân %q: %v", p, rec.Body.String(), err)
		}
		ra = append(ra, http.StatusText(rec.Code)+": "+tv.Msg)
	}
	return ra, svc.goi
}

func TestHandler_PathRac(t *testing.T) {
	ra, lenh := goi(t, "/orders/rac", "/orders/rac/timeline")
	muon := "Bad Request: " + jsquery.MsgPathUUID
	if !slices.Equal(ra, []string{muon, muon}) || len(lenh) != 0 {
		t.Errorf("= %q, gọi service %q", ra, lenh)
	}
}

func TestHandler_CursorRong(t *testing.T) {
	ra, lenh := goi(t, "/orders?cursor=", "/orders?limit=0")
	if !slices.Equal(ra, []string{"OK: " + httpx.DefaultOKMessage, "Bad Request: limit must not be less than 1"}) ||
		!slices.Equal(lenh, []string{"list " + uidThu + ` {"Cursor":"","Limit":20,"Status":"","Statuses":null,"GroupID":"","Scope":""}`}) {
		t.Errorf("= %q, gọi service %q", ra, lenh)
	}
}

func TestHandler_ThongKeKhongLaID(t *testing.T) {
	ra, lenh := goi(t, "/orders/seller/stats", "/orders/"+uuidThu, "/orders/"+uuidThu+"/timeline")
	ok := "OK: " + httpx.DefaultOKMessage
	if !slices.Equal(ra, []string{ok, ok, ok}) ||
		!slices.Equal(lenh, []string{"stats " + uidThu + " USER", "chitiet " + uuidThu + " USER", "timeline " + uuidThu + " USER"}) {
		t.Errorf("= %q, gọi service %q", ra, lenh)
	}
}
