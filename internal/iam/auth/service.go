// internal/iam/auth/service.go
package auth

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
)

// Thông điệp đã chụp của AuthController/AuthService (spec SP2 §5.4, §5.5,
// §11.3; auth.controller.ts:81, 87, 98; auth.service.ts:165, 174, 181, 185).
const (
	msgKhongCoRefresh    = "Không có refresh token"
	msgRefreshKhongHopLe = "Refresh token không hợp lệ"
	msgPhienThuHoi       = "Phiên đăng nhập đã bị thu hồi"
	msgUserKhongTonTai   = "User không tồn tại"
	msgLamMoi            = "Làm mới token thành công"
	msgDangXuat          = "Đăng xuất thành công"
)

// Lý do thu hồi ghi vào new_value của audit reuse_detected (auth.service.ts:173, 180).
const (
	lyDoMatPhien = "missing_session"
	lyDoDungLai  = "refresh_token_reuse_detected"
)

// loiAuth là UnauthorizedException(msg) của Nest: httpx.Fail ra 401 với đúng
// chuỗi đã chụp (Is(httpx.ErrUnauthorized) + UserMessage).
type loiAuth struct{ msg string }

func (e *loiAuth) Error() string       { return e.msg }
func (e *loiAuth) Is(muc error) bool   { return muc == httpx.ErrUnauthorized }
func (e *loiAuth) UserMessage() string { return e.msg }

func loi401(msg string) error { return &loiAuth{msg: msg} }

// ghiAudit là phần platform/audit mà service dùng (*audit.Bo ở production).
type ghiAudit interface {
	Ghi(ctx context.Context, m audit.Muc)
}

// quyen là phần iam/rbac mà service dùng (*rbac.Module ở production; spec
// SP2 §11.3): mảng permissions của role như getPermissionsForRole.
type quyen interface {
	QuyenCuaRole(ctx context.Context, role string) ([]string, error)
}

// ketQuaPhat là kết quả một lượt refresh: hai token mới và permissions của
// role lấy từ DB.
type ketQuaPhat struct {
	Access, Refresh string
	Permissions     []string
}

// service nối primitive của platform/authn, platform/audit, iam/rbac và
// store theo đúng luồng AuthService (auth.service.ts:136-249). Mọi hàm chạy
// dưới ctx mà handler đã bọc context.WithoutCancel (spec SP2 A37): client
// ngắt không cắt ngang chuỗi lệnh Redis, câu SQL hay audit, như Node.
//
// rdb là client Redis của bộ đếm login_attempts (dem.go, lát 2b): CÙNG client
// với phien (Deps.Redis), giữ riêng vì BoPhien chỉ lo key của phiên.
type service struct {
	phien         *authn.BoPhien
	rdb           *goredis.Client
	kho           khoUser
	audit         ghiAudit
	quyen         quyen
	secretRefresh string
	now           func() time.Time
	log           *slog.Logger
}

// LamMoi = refreshTokens (auth.service.ts:158-197) rồi generateTokens với sid
// cũ (:199-249), spec SP2 §5.4 bước 2–8. cookie là giá trị refreshToken khác
// rỗng (handler đã trả 401 "Không có refresh token" khi vắng hay rỗng); ng là
// cột chung của audit, handler đọc trước WithoutCancel.
//
//  1. authn.DocRefresh với JWT_REFRESH_SECRET — MỘT lần đọc đồng hồ, trước ba
//     lần đọc của PhatHanh (Nest: verifyAsync đọc Date.now trước
//     generateTokens). ErrRefreshHong ⇒ lỗi thường (500, NB-033);
//     ErrRefreshSaiLoai ⇒ 401 "Refresh token không hợp lệ". Không chạm Redis.
//  2. sid hay sub không phải chuỗi khác rỗng ⇒ 401 "Phiên đăng nhập đã bị thu
//     hồi", không chạm Redis, không audit (ID-028; Nest ghép "undefined" vào
//     key).
//  3. CoPhien (GET session:<sid>) false ⇒ thuHoi(missing_session) ⇒ 401
//     "Phiên đăng nhập đã bị thu hồi" (NB-034: blocklist về 900 s).
//  4. LayVaXoaRefresh (GETDEL refresh_token:<sid>) false ⇒
//     thuHoi(refresh_token_reuse_detected) ⇒ 401 "Refresh token không hợp lệ".
//  5. userTheoID(sub): không có ⇒ 401 "User không tồn tại", không thu hồi
//     (refresh_token đã mất, phiên còn); lỗi PG (kể cả 22P02 khi sub không
//     phải uuid) ⇒ 500 SAU GETDEL.
//  6. audit user.token.refreshed {sid} — TRƯỚC PhatHanh; user_id, entity_id
//     là sub THÔ của token (Nest ghi user_id = payload.sub).
//  7. PhatHanh(user từ DB, sid) — role luôn từ DB (A21, spec SP2 §4.3); rồi
//     log info auth.phat_phien (sid, userId; correlationId do handler log
//     của platform/log thêm từ ctx; A47). Không log token, cookie hay thân.
//  8. QuyenCuaRole(role từ DB).
//
// Lỗi Redis/PG ở bước nào trả nguyên ở bước đó (Nest: await ném ⇒ 500), không
// chạy bước sau.
func (s *service) LamMoi(ctx context.Context, cookie string, ng audit.Nguon) (ketQuaPhat, error) {
	cl, err := authn.DocRefresh(s.secretRefresh, cookie, s.now())
	if errors.Is(err, authn.ErrRefreshSaiLoai) {
		return ketQuaPhat{}, loi401(msgRefreshKhongHopLe)
	}
	if err != nil {
		return ketQuaPhat{}, err
	}
	if cl.SID == "" || cl.Sub == "" {
		return ketQuaPhat{}, loi401(msgPhienThuHoi)
	}
	co, err := s.phien.CoPhien(ctx, cl.SID)
	if err != nil {
		return ketQuaPhat{}, err
	}
	if !co {
		if err := s.thuHoi(ctx, cl, lyDoMatPhien, ng); err != nil {
			return ketQuaPhat{}, err
		}
		return ketQuaPhat{}, loi401(msgPhienThuHoi)
	}
	khop, err := s.phien.LayVaXoaRefresh(ctx, cl.SID, cookie)
	if err != nil {
		return ketQuaPhat{}, err
	}
	if !khop {
		if err := s.thuHoi(ctx, cl, lyDoDungLai, ng); err != nil {
			return ketQuaPhat{}, err
		}
		return ketQuaPhat{}, loi401(msgRefreshKhongHopLe)
	}
	u, co, err := s.kho.userTheoID(ctx, cl.Sub)
	if err != nil {
		return ketQuaPhat{}, err
	}
	if !co {
		return ketQuaPhat{}, loi401(msgUserKhongTonTai)
	}
	s.ghi(ctx, "user.token.refreshed", cl.Sub, giaTriSID{SID: cl.SID}, ng)
	tok, err := s.phien.PhatHanh(ctx, u, cl.SID)
	if err != nil {
		return ketQuaPhat{}, err
	}
	s.log.InfoContext(ctx, "auth.phat_phien", slog.String("sid", tok.SID), slog.String("userId", u.ID))
	ds, err := s.quyen.QuyenCuaRole(ctx, u.Role)
	if err != nil {
		return ketQuaPhat{}, err
	}
	return ketQuaPhat{Access: tok.Access, Refresh: tok.Refresh, Permissions: ds}, nil
}

// thuHoi = revokeSession (auth.service.ts:271-284): BoPhien.ThuHoi với uid là
// sub thô, rồi audit user.refresh_token.reuse_detected {sid, reason} — SAU ba
// lệnh Redis; lệnh lỗi ⇒ trả lỗi, không audit.
func (s *service) thuHoi(ctx context.Context, cl authn.RefreshClaims, lyDo string, ng audit.Nguon) error {
	if err := s.phien.ThuHoi(ctx, cl.SID, cl.Sub); err != nil {
		return err
	}
	s.ghi(ctx, "user.refresh_token.reuse_detected", cl.Sub, giaTriSIDLyDo{SID: cl.SID, Reason: lyDo}, ng)
	return nil
}

// DangXuat = logout (auth.service.ts:136-156), spec SP2 §5.5 bước 1–3: u là
// user của lượt JWT thứ hai (guard.JWTLai); BoPhien.DangXuat (DEL, ZREM, rồi
// blocklist theo exp — một lần đọc đồng hồ), rồi audit user.logout {sid} với
// user_id = sub của access token. Lỗi Redis ⇒ trả lỗi, không audit.
func (s *service) DangXuat(ctx context.Context, u *authn.User, ng audit.Nguon) error {
	if err := s.phien.DangXuat(ctx, u.SID, u.ID, u.Exp); err != nil {
		return err
	}
	s.ghi(ctx, "user.logout", u.ID, giaTriSID{SID: u.SID}, ng)
	return nil
}

// giaTriSID, giaTriSIDLyDo: newValue của AuditService.log ({ sid } và
// { sid, reason }), đúng thứ tự key của object literal bên Nest.
type giaTriSID struct {
	SID string `json:"sid"`
}

type giaTriSIDLyDo struct {
	SID    string `json:"sid"`
	Reason string `json:"reason"`
}

// ghi gửi một dòng audit (fire-and-forget, platform/audit): entity_type
// "User", entity_id = user_id = uid; new_value là byte JSON.stringify.
func (s *service) ghi(ctx context.Context, action, uid string, giaTri any, ng audit.Nguon) {
	nv, err := jsonJS(giaTri)
	if err != nil { // không tới được: giá trị chỉ có field chuỗi
		s.log.WarnContext(ctx, "auth: dựng new_value của audit lỗi", slog.String("action", action),
			slog.String("loi", err.Error()))
	}
	s.audit.Ghi(ctx, audit.Muc{UserID: uid, Action: action, EntityType: "User", EntityID: uid, NewValue: nv, Nguon: ng})
}

// jsonJS trả byte JSON.stringify(v) (spec SP2 A39): json.Marshal giữ thứ tự
// field nhưng escape <, >, &, U+2028, U+2029 (ID-009); jsjson.Normalize in
// lại như JSON.stringify. sid trong token do người ký đặt, nên có thể chứa
// các ký tự đó.
func jsonJS(v any) (json.RawMessage, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return jsjson.Normalize(b)
}
