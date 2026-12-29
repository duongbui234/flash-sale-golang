package notification

import (
	"context"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/realtime"
)

// nspThongBao là namespace của NotificationGateway.
const nspThongBao = "/notifications"

// phat gửi sự kiện tới socket đang nối vào Nest (realtime.BoPhat).
type phat interface {
	Phat(ctx context.Context, nsp string, ds ...realtime.SuKien)
}

// phongCua: uid giữ đúng chữ của nguồn (JWT hay thân sự kiện), như gateway Nest.
func phongCua(uid string) string { return "user:" + uid }

func skMoi(uid, id, loai, tieuDe, noiDung string, metadata any, luc time.Time) realtime.SuKien {
	return realtime.SuKien{Phong: phongCua(uid), Ten: "notification:new", DuLieu: realtime.Doi{{Khoa: "id", GiaTri: id}, {Khoa: "type", GiaTri: loai},
		{Khoa: "title", GiaTri: tieuDe}, {Khoa: "body", GiaTri: noiDung}, {Khoa: "metadata", GiaTri: metadata}, {Khoa: "createdAt", GiaTri: luc}}}
}

func skDaDoc(uid, id string) realtime.SuKien {
	return realtime.SuKien{Phong: phongCua(uid), Ten: "notification:read", DuLieu: realtime.Doi{{Khoa: "id", GiaTri: id}}}
}

func skSoChuaDoc(uid string, n int64) realtime.SuKien {
	return realtime.SuKien{Phong: phongCua(uid), Ten: "notification:unread-count", DuLieu: realtime.Doi{{Khoa: "count", GiaTri: n}}}
}
