package productview

import (
	"log/slog"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit"
)

// Hai route ghi: ProtectedCSRF và chạy tới cùng dù khách bỏ đi.
func TestMount_HaiRouteDungLai(t *testing.T) {
	r := chi.NewRouter()
	log := slog.New(slog.DiscardHandler)
	New(Deps{Guards: guard.Set{Limiter: ratelimit.New(nil, 100, time.Minute, log, nil), Quyen: quyenHet{}}, Logger: log}).Mount(r)
	var routes []string
	_ = chi.Walk(r, func(method, route string, _ http.Handler, mws ...func(http.Handler) http.Handler) error {
		routes = append(routes, method+" "+route)
		if len(mws) != 2 {
			t.Errorf("%s %s có %d middleware, muốn 2", method, route, len(mws))
		}
		return nil
	})
	slices.Sort(routes)
	if muon := []string{"POST /admin/product-view/_rebuild-all", "POST /admin/product-view/{id}/rebuild"}; !slices.Equal(routes, muon) {
		t.Errorf("route = %q, muốn %q", routes, muon)
	}
}
