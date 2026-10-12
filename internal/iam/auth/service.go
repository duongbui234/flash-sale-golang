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
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/redis"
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

// Thông điệp của login (spec SP2 §12.2 bảng lỗi; auth.controller.ts:66,
// auth.service.ts:93, :96, :108).
const (
	msgDangNhap   = "Đăng nhập thành công"
	msgSaiMatKhau = "Email hoặc mật khẩu không chính xác"
	msgKhoaEmail  = "Tài khoản bị tạm khóa do sai quá 5 lần. Vui lòng thử lại sau 15 phút."
	msgKhoaIP     = "IP bị tạm khóa do sai quá nhiều lần. Vui lòng thử lại sau 1 giờ."
)

// Thông điệp của register (spec SP2 §12.3 bảng lỗi; auth.controller.ts:50
// @ResponseMessage, auth.service.ts:51 ConflictException).
const (
	msgDangKy      = "Đăng ký thành công"
	msgEmailTonTai = "Email đã tồn tại"
)

// Thông điệp của anonymize (lát 2c; spec SP2 §13.2 bước 3, 9): NotFoundException
// của user-anonymization.service.ts:29 và `return { message }` của
// auth.controller.ts:127. userId THÔ (đã decode một lần ở DecodePathParams)
// ghép nguyên văn. 201 không có @ResponseMessage ⇒ msg là
// httpx.DefaultOKMessage (transform.interceptor.ts:21).
func msgKhongThayUser(id string) string { return "User " + id + " not found" }

func msgDaAnDanh(id string) string { return "User " + id + " anonymized" }

// duLieuAnDanh là data của 201 anonymize: { message } (auth.controller.ts:127).
type duLieuAnDanh struct {
	Message string `json:"message"`
}

// Lỗi 500 của anonymize (chữ cố định, không mang nội dung reason):
//   - errThanUndefined: thân Undefined (không thân thật, Content-Type không
//     phải JSON, urlencoded theo ID-023) ⇒ `dto.reason` của controller ném
//     TypeError SAU mọi guard, trước SQL (spec SP2 §13.2 bước 2);
//   - errAnDanhKhongDong: UPDATE không trúng dòng nào (Prisma P2025; spec SP2
//     §13.1 M6) ⇒ ROLLBACK;
//   - errAnDanhLogNem: String(reason) của dòng log :76 ném (chuoiJSNem) SAU khi
//     đã scrub, ghi audit, huỷ phiên (NB-054; spec SP2 §13.2 bước 9).
var (
	errThanUndefined   = errors.New("auth: anonymize thân Undefined (dto.reason ném TypeError)")
	errAnDanhKhongDong = errors.New("auth: UPDATE của anonymize không trúng dòng nào (như P2025)")
	errAnDanhLogNem    = errors.New("auth: String(reason) của dòng log anonymize ném TypeError (NB-054)")
)

// msgHuyPhienADLoi: warn khi một lệnh Redis của khối huỷ phiên anonymize lỗi
// (user-anonymization.service.ts:72-74 logger.warn): khối dừng, request vẫn đi
// tiếp (best-effort).
const msgHuyPhienADLoi = "auth: huỷ phiên của anonymize lỗi"

// Lý do thu hồi ghi vào new_value của audit reuse_detected (auth.service.ts:173, 180).
const (
	lyDoMatPhien = "missing_session"
	lyDoDungLai  = "refresh_token_reuse_detected"
)

// Lý do của audit user.login.failed (auth.service.ts:106: `!user ?
// 'user_not_found' : 'wrong_password'`).
const (
	lyDoKhongCoUser = "user_not_found"
	lyDoSaiMatKhau  = "wrong_password"
)

// loiAuth là UnauthorizedException(msg) của Nest: httpx.Fail ra 401 với đúng
// chuỗi đã chụp (Is(httpx.ErrUnauthorized) + UserMessage).
type loiAuth struct{ msg string }

func (e *loiAuth) Error() string       { return e.msg }
func (e *loiAuth) Is(muc error) bool   { return muc == httpx.ErrUnauthorized }
func (e *loiAuth) UserMessage() string { return e.msg }

func loi401(msg string) error { return &loiAuth{msg: msg} }

// loiXungDot là ConflictException(msg) của Nest: httpx.Fail ra 409 với đúng
// chuỗi đã chụp (Is(httpx.ErrConflict) + UserMessage). Chỉ register dùng
// ("Email đã tồn tại"); 23505 khi đua KHÔNG đi qua đây (NB-044: 500).
type loiXungDot struct{ msg string }

func (e *loiXungDot) Error() string       { return e.msg }
func (e *loiXungDot) Is(muc error) bool   { return muc == httpx.ErrConflict }
func (e *loiXungDot) UserMessage() string { return e.msg }

func loi409(msg string) error { return &loiXungDot{msg: msg} }

// loiKhongThay là NotFoundException(msg) của Nest: httpx.Fail ra 404 với đúng
// chuỗi (Is(httpx.ErrNotFound) + UserMessage). Chỉ anonymize dùng ("User <id>
// not found").
type loiKhongThay struct{ msg string }

func (e *loiKhongThay) Error() string       { return e.msg }
func (e *loiKhongThay) Is(muc error) bool   { return muc == httpx.ErrNotFound }
func (e *loiKhongThay) UserMessage() string { return e.msg }

func loi404(msg string) error { return &loiKhongThay{msg: msg} }

// ghiAudit là phần platform/audit mà service dùng (*audit.Bo ở production).
type ghiAudit interface {
	Ghi(ctx context.Context, m audit.Muc)
}

// quyen là phần iam/rbac mà service dùng (*rbac.Module ở production; spec
// SP2 §11.3): mảng permissions của role như getPermissionsForRole.
type quyen interface {
	QuyenCuaRole(ctx context.Context, role string) ([]string, error)
}

// ketQuaPhat là kết quả một lượt phát phiên (refresh, login, register): hai
// token mới và permissions của role lấy từ DB.
type ketQuaPhat struct {
	Access, Refresh string
	Permissions     []string
}

// service nối primitive của platform/authn, platform/audit, iam/rbac và
// store theo đúng luồng AuthService (auth.service.ts:74-249). Mọi hàm chạy
// dưới ctx mà handler đã bọc context.WithoutCancel (spec SP2 A37): client
// ngắt không cắt ngang chuỗi lệnh Redis, câu SQL hay audit, như Node.
//
// rdb là client Redis của bộ đếm login_attempts (dem.go, lát 2b) và của khối
// huỷ phiên anonymize (huyPhienAnDanh, lát 2c): CÙNG client với phien
// (Deps.Redis), giữ riêng vì BoPhien chỉ lo key của phiên.
//
// dummy là hash bcrypt hợp lệ cost 12 sinh lúc boot (Deps.DummyBcrypt, M7):
// login so mật khẩu với nó khi email không có user (NB-040), và so thêm khi
// hash của user không phải bcrypt chuẩn (ID-037). khop là phép so mật khẩu:
// nil ⇒ khopMatKhau (production); test chèn bản ghi nhật ký để thấy bcrypt
// LUÔN chạy và đếm lời gọi với dummy.
//
// cost, hanTx, bam là của register (lát 2b): cost băm = phần nguyên của
// BCRYPT_ROUNDS (New), hanTx = hạn của transaction đăng ký (maxWait, timeout),
// bam là phép băm: nil ⇒ bamMatKhau (production); test chèn bản chậm hay bản
// đếm.
type service struct {
	phien         *authn.BoPhien
	rdb           *goredis.Client
	kho           khoUser
	audit         ghiAudit
	quyen         quyen
	secretRefresh string
	now           func() time.Time
	log           *slog.Logger
	dummy         string
	khop          func(hash, pw string) bool
	cost          int
	hanTx         hanTx
	bam           func(pw string, cost int) (string, error)
	// lyDo tuần tự reason của anonymize; nil ⇒ jsonLyDo (test thay để đếm và định vị lời gọi).
	lyDo func(reason jsbody.Value) ([]byte, error)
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

// DangNhap = AuthService.login (auth.service.ts:74-124) rồi generateTokens với
// sid mới (:199-249), spec SP2 §12.2 bước 5–10. email, matKhau đã qua
// schemaDangNhap (handler); ng là cột chung của audit, handler đọc trước
// WithoutCancel; key login_attempts:ip dùng ng.IP (req.ip theo latin1 như
// @Ip() của Nest, M2).
//
//  1. docDem: GET login_attempts:email:<email> rồi GET login_attempts:ip:<ip>
//     (khoá: parseInt ≥ 5 / ≥ 20).
//  2. userTheoEmail (so phân biệt hoa thường, không lọc status/deleted —
//     NB-041, NB-036).
//  3. So mật khẩu LUÔN chạy, kể cả khi đã bị khoá: hash của user, không có
//     user thì s.dummy (H-05 của Nest; A11, NB-040). User có mà hash không
//     phải bcrypt chuẩn (laHashBcryptChuan false: "__anonymized__", rỗng, hash
//     lạ) ⇒ so hash đó (false tức thì như Nest) rồi so THÊM với s.dummy, bỏ
//     kết quả (ID-037, NB-040 "kênh hai": Nest trả false gần như tức thì nên
//     dò được email đã anonymize qua thời gian). Mỗi login vẫn đúng một phép
//     bcrypt chạy đủ cost; chỉ thời gian khác Nest, HTTP và state giữ.
//  4. Khoá email ⇒ 401 msgKhoaEmail; không thì khoá IP ⇒ 401 msgKhoaIP.
//     Không INCR, không audit.
//  5. Không có user hay sai mật khẩu ⇒ tangDem (lỗi ⇒ trả lỗi, không audit),
//     audit user.login.failed (user_id NULL, entity_id = email như gửi,
//     {"ip","reason"}), 401 msgSaiMatKhau.
//  6. Đúng ⇒ xoaDem (một DEL hai key của request); audit user.login.success
//     (user_id = entity_id = id từ DB, {"ip"}) TRƯỚC PhatHanh — PhatHanh lỗi
//     vẫn để lại dòng audit như Nest; PhatHanh(user từ DB, "") (sid mới, không
//     đọc phiên cũ); log info auth.phat_phien (sid, userId; A47);
//     QuyenCuaRole(role từ DB).
//
// Lỗi Redis/PG ở bước nào trả nguyên ở bước đó (Nest: await ném ⇒ 500), không
// chạy bước sau.
func (s *service) DangNhap(ctx context.Context, email, matKhau string, ng audit.Nguon) (ketQuaPhat, error) {
	keyEmail, keyIP := redis.Keys.LoginAttemptsEmail(email), redis.Keys.LoginAttemptsIP(ng.IP)
	khoaEmail, khoaIP, err := s.docDem(ctx, keyEmail, keyIP)
	if err != nil {
		return ketQuaPhat{}, err
	}
	u, co, err := s.kho.userTheoEmail(ctx, email)
	if err != nil {
		return ketQuaPhat{}, err
	}
	khop := s.khop
	if khop == nil {
		khop = khopMatKhau
	}
	hash := s.dummy
	if co {
		hash = u.MatKhau
	}
	dung := khop(hash, matKhau)
	if co && !laHashBcryptChuan(hash) {
		khop(s.dummy, matKhau) // ID-037: kết quả bỏ đi, dung giữ false như Nest
	}
	if khoaEmail {
		return ketQuaPhat{}, loi401(msgKhoaEmail)
	}
	if khoaIP {
		return ketQuaPhat{}, loi401(msgKhoaIP)
	}
	if !co || !dung {
		if err := s.tangDem(ctx, keyEmail, keyIP); err != nil {
			return ketQuaPhat{}, err
		}
		lyDo := lyDoSaiMatKhau
		if !co {
			lyDo = lyDoKhongCoUser
		}
		s.ghiMuc(ctx, "user.login.failed", "", email, giaTriIPLyDo{IP: ng.IP, Reason: lyDo}, ng)
		return ketQuaPhat{}, loi401(msgSaiMatKhau)
	}
	if err := s.xoaDem(ctx, keyEmail, keyIP); err != nil {
		return ketQuaPhat{}, err
	}
	s.ghi(ctx, "user.login.success", u.ID, giaTriIP{IP: ng.IP}, ng)
	tok, err := s.phien.PhatHanh(ctx, u.NguoiDung, "")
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

// DangKy = AuthService.register (auth.service.ts:48-72) rồi generateTokens với
// sid mới (:199-249), spec SP2 §12.3 bước 4–12. email, matKhau, ten đã qua
// schemaDangKy (handler, ChuoiUTF8: surrogate lẻ của name thành U+FFFD như pg
// của Nest); ng là cột chung của audit, handler đọc trước WithoutCancel.
//
//  1. batDauDangKy(s.hanTx): lấy kết nối với hạn maxWait (quá ⇒ 500, không
//     SQL, không Redis — ID-035), BEGIN, hẹn giờ timeout. Mọi lỗi sau đó ⇒
//     tx.rollback (ROLLBACK rồi trả kết nối; đã COMMIT hay đã hết hạn thì
//     không làm gì) trước khi trả. defer bỏ lỗi của rollback: store tự warn
//     msgRollbackLoi (nhãn cố định), kết nối hỏng bị huỷ, request vẫn trả lỗi
//     gốc.
//  2. tx.userTheoEmail (so phân biệt hoa thường — NB-041): có ⇒ 409 "Email đã
//     tồn tại", CHƯA băm, không lệnh Redis nào.
//  3. Băm (s.bam, nil ⇒ bamMatKhau) với cost của BCRYPT_ROUNDS, giữ kết nối
//     trong lúc băm như Nest.
//  4. luc := now() (một lần đọc cho created_at và updated_at), tx.taoUser —
//     lỗi (23505 khi đua — NB-044; 22021 khi name có NUL; errTxHetHan khi đã
//     quá hạn) ⇒ 500.
//  5. PhatHanh(user mới, "") (sid mới) rồi log info auth.phat_phien (sid,
//     userId; A47: sid của phiên có thể mồ côi vẫn có trong log), rồi
//     QuyenCuaRole(role từ INSERT … RETURNING) — cả hai TRƯỚC COMMIT, như
//     generateTokens chạy trong callback $transaction (NB-045). Lỗi ⇒ 500;
//     lệnh Redis đã gửi giữ nguyên.
//  6. tx.commit: lỗi (P0001 của trigger hoãn, errTxHetHan khi đã quá hạn —
//     không gửi COMMIT) ⇒ 500, phiên Redis mồ côi như Nest, KHÔNG audit.
//  7. Audit user.registered (user_id = entity_id = id mới, new_value
//     {"email"} — Bo.Ghi tự mask) SAU khi commit trả nil (ID-031: Nest gửi
//     trước generateTokens, trên kết nối khác).
func (s *service) DangKy(ctx context.Context, email, matKhau, ten string, ng audit.Nguon) (ketQuaPhat, error) {
	tx, err := s.kho.batDauDangKy(ctx, s.hanTx)
	if err != nil {
		return ketQuaPhat{}, err
	}
	defer func() { _ = tx.rollback(ctx) }()
	if _, co, err := tx.userTheoEmail(ctx, email); err != nil {
		return ketQuaPhat{}, err
	} else if co {
		return ketQuaPhat{}, loi409(msgEmailTonTai)
	}
	bam := s.bam
	if bam == nil {
		bam = bamMatKhau
	}
	hash, err := bam(matKhau, s.cost)
	if err != nil {
		return ketQuaPhat{}, err
	}
	luc := s.now()
	u, err := tx.taoUser(ctx, email, hash, ten, luc)
	if err != nil {
		return ketQuaPhat{}, err
	}
	tok, err := s.phien.PhatHanh(ctx, u, "")
	if err != nil {
		return ketQuaPhat{}, err
	}
	s.log.InfoContext(ctx, "auth.phat_phien", slog.String("sid", tok.SID), slog.String("userId", u.ID))
	ds, err := s.quyen.QuyenCuaRole(ctx, u.Role)
	if err != nil {
		return ketQuaPhat{}, err
	}
	if err := tx.commit(ctx); err != nil {
		return ketQuaPhat{}, err
	}
	s.ghi(ctx, "user.registered", u.ID, giaTriEmail{Email: email}, ng)
	return ketQuaPhat{Access: tok.Access, Refresh: tok.Refresh, Permissions: ds}, nil
}

// AnDanh = UserAnonymizationService.anonymize (user-anonymization.service.ts:
// 27-77), spec SP2 §13.2 bước 3–10. idTho là userId THÔ của path (đã decode
// một lần): dùng nguyên văn ở câu SQL (PG tự parse thành uuid), entity_id, key
// Redis và msg 404. than là thân đã parse, khác Undefined (handler đã trả 500):
// object ⇒ reason = giá trị key "reason" (vắng ⇒ Undefined); mảng ⇒ Undefined.
//
//  0. lyDo, loiLyDo := jsonLyDo(reason) — ĐÚNG MỘT lần, TRƯỚC khi mở
//     transaction: hàm thuần, không đọc đồng hồ, không I/O, nên thân xấu nhất
//     (vài chục ms CPU) không giữ kết nối hay khoá dòng (đợt sửa cuối 2c, A-1).
//     Lỗi của nó chỉ trả ở bước 3.
//  1. batDauAnDanh (Acquire hạn pg.HanLayKetNoi — quá ⇒ 500, không SQL; ID-035),
//     rồi defer rollback: mọi nhánh lỗi hay trả sớm ROLLBACK rồi mới trả kết
//     nối; sau COMMIT thì không gửi gì.
//  2. userChoAnDanh: lỗi (22P02 khi idTho không phải uuid…) ⇒ 500; không có ⇒
//     404 "User <idTho> not found"; deleted = 1 ⇒ nil (201 idempotent). Ba nhánh
//     này thắng lỗi của reason, không đọc đồng hồ, không Redis.
//  3. loiLyDo (errLyDoQuaSau, errLyDoNem, errLyDoID036) ⇒ 500 SAU SELECT, TRƯỚC
//     UPDATE (ID-024, ID-034, ID-036): không scrub.
//  4. luc1 := now(); anDanhUser(idTho, emailAnDanh(email đọc từ DB), luc1): lỗi
//     (23505 — NB-057) ⇒ 500; 0 dòng ⇒ errAnDanhKhongDong (500).
//  5. luc2 := now(); new_value = newValueAnDanh(lyDo, luc2) (byte của bước 0,
//     không tuần tự reason lần hai; anonymizedAt); luc3 := now();
//     ghiAuditAnDanh(idTho, new_value, luc3) (created_at): lỗi PG (22P05 NUL,
//     22P02 surrogate lẻ, trigger…) ⇒ 500, ROLLBACK cả UPDATE.
//  6. commit: lỗi ⇒ 500, KHÔNG lệnh Redis nào.
//  7. huyPhienAnDanh (best-effort, không bao giờ làm request lỗi).
//  8. chuoiJSNem(reason) ⇒ errAnDanhLogNem (500 sau mọi tác dụng phụ, như dòng
//     log :76 của Nest ném); không thì log info auth.an_danh (userId thô, số
//     phiên đã huỷ; correlationId do handler log của platform/log thêm từ ctx)
//     — KHÔNG ghi nội dung reason.
//
// Ba mốc luc1, luc2, luc3 là ba lần đọc đồng hồ riêng, đúng thứ tự Nest
// (@updatedAt, toISOString, created_at; spec SP2 §13.2 "Mốc đồng hồ"); store tự
// đổi UTC và cắt ms.
func (s *service) AnDanh(ctx context.Context, idTho string, than jsbody.Value) error {
	reason, _ := than.Lay("reason")
	lyDo, loiLyDo := s.tinhLyDo(reason)
	tx, err := s.kho.batDauAnDanh(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.rollback(ctx) }()
	email, deleted, co, err := tx.userChoAnDanh(ctx, idTho)
	if err != nil {
		return err
	}
	if !co {
		return loi404(msgKhongThayUser(idTho))
	}
	if deleted == 1 {
		return nil
	}
	if loiLyDo != nil {
		return loiLyDo
	}
	luc1 := s.now()
	n, err := tx.anDanhUser(ctx, idTho, emailAnDanh(email), luc1)
	if err != nil {
		return err
	}
	if n == 0 {
		return errAnDanhKhongDong
	}
	luc2 := s.now()
	nv := newValueAnDanh(lyDo, luc2)
	luc3 := s.now()
	if err := tx.ghiAuditAnDanh(ctx, idTho, nv, luc3); err != nil {
		return err
	}
	if err := tx.commit(ctx); err != nil {
		return err
	}
	soPhien := s.huyPhienAnDanh(ctx, idTho)
	if chuoiJSNem(reason) {
		return errAnDanhLogNem
	}
	s.log.InfoContext(ctx, "auth.an_danh", slog.String("userId", idTho), slog.Int("soPhienHuy", soPhien))
	return nil
}

// tinhLyDo là jsonLyDo(reason), hay s.lyDo khi test đặt.
func (s *service) tinhLyDo(reason jsbody.Value) ([]byte, error) {
	if s.lyDo != nil {
		return s.lyDo(reason)
	}
	return jsonLyDo(reason)
}

// huyPhienAnDanh là khối try/catch huỷ phiên của anonymize
// (user-anonymization.service.ts:62-74; spec SP2 §13.2 bước 8), key theo idTho
// THÔ (dạng hoa, {…}, không gạch không khớp zset lưu uuid thường ⇒ không huỷ
// phiên nào — NB-053):
//
//	ZRANGE user_sessions:<idTho> 0 -1
//	với từng sid theo thứ tự trả về: DEL session:<sid> refresh_token:<sid>;
//	  SETEX blocklist:sid:<sid> 900 anonymized (lệnh SETEX, không SET … EX)
//	DEL user_sessions:<idTho> (cả khi zset vắng; sid mồ côi vẫn DEL + SETEX)
//
// Lệnh lỗi ⇒ dừng khối (lệnh sau không gửi), warn msgHuyPhienADLoi, trả số sid
// đã huỷ xong (DEL và SETEX đều qua) tới lúc đó. Mỗi lệnh gửi riêng, như await
// tuần tự của Nest (không pipeline, không MULTI).
func (s *service) huyPhienAnDanh(ctx context.Context, idTho string) int {
	khoa := redis.Keys.UserSessions(idTho)
	canhBao := func(lenh string, err error) {
		s.log.WarnContext(ctx, msgHuyPhienADLoi, slog.String("userId", idTho), slog.String("lenh", lenh),
			slog.String("loi", err.Error()))
	}
	sids, err := s.rdb.ZRange(ctx, khoa, 0, -1).Result()
	if err != nil {
		canhBao("ZRANGE", err)
		return 0
	}
	n := 0
	for _, sid := range sids {
		if err := s.rdb.Del(ctx, redis.Keys.Session(sid), redis.Keys.RefreshToken(sid)).Err(); err != nil {
			canhBao("DEL", err)
			return n
		}
		if err := s.rdb.SetEx(ctx, redis.Keys.BlocklistSID(sid), "anonymized", 15*time.Minute).Err(); err != nil {
			canhBao("SETEX", err)
			return n
		}
		n++
	}
	if err := s.rdb.Del(ctx, khoa).Err(); err != nil {
		canhBao("DEL", err)
	}
	return n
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

// giaTriIP, giaTriIPLyDo: newValue của user.login.success ({ ip }) và
// user.login.failed ({ ip, reason }) (auth.service.ts:120, :106).
type giaTriIP struct {
	IP string `json:"ip"`
}

type giaTriIPLyDo struct {
	IP     string `json:"ip"`
	Reason string `json:"reason"`
}

// giaTriEmail: newValue của user.registered ({ email: dto.email },
// auth.service.ts:67) — bản chưa mask; Bo.Ghi chạy MaskPiiDeep trước khi ghi.
type giaTriEmail struct {
	Email string `json:"email"`
}

// ghi gửi một dòng audit (fire-and-forget, platform/audit): entity_type
// "User", entity_id = user_id = uid; new_value là byte JSON.stringify.
func (s *service) ghi(ctx context.Context, action, uid string, giaTri any, ng audit.Nguon) {
	s.ghiMuc(ctx, action, uid, uid, giaTri, ng)
}

// ghiMuc như ghi với user_id và entity_id riêng: user.login.failed có user_id
// "" (NULL) và entity_id là email như gửi (spec SP2 §4.5).
func (s *service) ghiMuc(ctx context.Context, action, uid, entityID string, giaTri any, ng audit.Nguon) {
	nv, err := jsonJS(giaTri)
	if err != nil { // không tới được: giá trị chỉ có field chuỗi
		s.log.WarnContext(ctx, "auth: dựng new_value của audit lỗi", slog.String("action", action),
			slog.String("loi", err.Error()))
	}
	s.audit.Ghi(ctx, audit.Muc{UserID: uid, Action: action, EntityType: "User", EntityID: entityID, NewValue: nv, Nguon: ng})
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
