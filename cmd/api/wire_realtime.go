package main

import (
	"net/http"
	"strings"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
	"github.com/ddevtk/flash-sale-golang/internal/platform/realtime"
	goredis "github.com/redis/go-redis/v9"
)

// dungRealtime dựng máy chủ Socket.IO. rdbPub là client Pub/Sub chung với BoNgat, BoPhat; máy
// chủ mở một kết nối nghe riêng từ nó.
func dungRealtime(d routerDeps, rdbPub *goredis.Client) *realtime.MayChu {
	return realtime.NewMayChu(realtime.CauHinh{
		XacThuc: authn.NewVerifier(d.Cfg, d.Redis, d.Now), Redis: rdbPub, Reg: d.Obs.Registry(), Log: d.Logger, Now: d.Now,
	})
}

// handlerAPI đưa /socket.io/ cho rt, mọi đường khác cho router chi. Socket đứng ngoài chi vì
// kết nối sống hàng giờ: vào bộ đếm drain thì lúc tắt máy pha 2 chờ hết 20 giây, và nối lại
// sau mỗi lần deploy sẽ ăn hết rate limit. Nest chỉ gắn CORS trước engine.io.
func handlerAPI(cfg *config.Config, router, rt http.Handler) http.Handler {
	socket := middleware.CORS(cfg)(rt)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.EscapedPath(), realtime.DuongDan) {
			socket.ServeHTTP(w, r)
			return
		}
		router.ServeHTTP(w, r)
	})
}
