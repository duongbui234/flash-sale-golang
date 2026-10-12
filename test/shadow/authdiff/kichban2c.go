package authdiff

// Kịch bản authdiff của lát 2c (spec SP2 §13.4.4 bảng "authdiff"; hợp đồng 2c
// §2 Task 10): 29 biến thể của route anonymize, tên và thứ tự đúng bảng — 16
// biến thể ghi DB (ThuTu 1…16) rồi 13 biến thể không ghi (ThuTu 17…29). Lượt
// G chạy mọi bước trên router Go (RouteNest rỗng). Mỗi cặp một nạn nhân và
// một chuỗi userId thô riêng: sau bước đích, ChayCap so dòng iam.users của
// nạn nhân THEO id (Ben.UserTheoID, có phone, avatar) và dòng audit
// user.anonymized theo (action, entity_id) (Ben.AuditAnDanh); số dòng audit
// mà N phải có khai ở KichBan.SoAuditAnDanh.
//
// Ca có mã sai khác (urlencoded, utf16, audit-loi, NUL, surrogate, bộ tuần tự
// Prisma ném, độ sâu, role lạ hay không phải chuỗi, ID-036) không nằm ở đây:
// golden offline khoá chúng với lechCoChuYAuth. Ca treo NB-058 không bao giờ
// có: kiemTruocCap (gọi đầu ChayCap) và dungYeuCau từ chối mọi thân mà
// LaCaTreoNB058 nhận ra, trước mọi request.

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// routeAnDanh: tên route anonymize trong KichBan.Route.
const routeAnDanh = "anonymize"

// SoCapMoiBienThe: số cặp mỗi biến thể (spec §13.4.4: 7). Nạn nhân của biến
// thể ghi tính theo (ThuTu, cặp) với đúng số này, nên ChayCap từ chối cặp
// ngoài [0, SoCapMoiBienThe) ở route anonymize (nạn nhân sẽ trùng biến thể
// khác).
const SoCapMoiBienThe = 7

// Nạn nhân của route anonymize (KichBan.NanNhan; hợp đồng 2c §0 "Tài khoản",
// §2 Task 10). Seed auth-seed.sql có sp2-anon-001…120 (id …b001…b120).
const (
	// NanNhanTheoCap: biến thể ghi DB — sp2-anon-NNN, NNN = (ThuTu−1)·7 + cặp
	// + 1 (001…112): mỗi (biến thể, cặp) một nạn nhân, không dùng lại.
	NanNhanTheoCap = "theo-cap"
	// NanNhanDuTru: biến thể không ghi — sp2-anon-(113 + cặp) (113…119), không
	// biến thể ghi nào chạm: dòng so được ở hai bên phải nguyên như seed.
	NanNhanDuTru = "du-tru"
	// NanNhanTrungEmail: sp2-anon-120 — email ẩn danh của nó là email của dòng
	// …bfff ⇒ UPDATE 23505 (NB-057), không ghi.
	NanNhanTrungEmail = "trung-email"
	// NanNhanSeed: tài khoản USER xoay vòng user_049941…049970 của cặp
	// (emailSeedCap, dấu «email-seed») — da-xoa.
	NanNhanSeed = "seed"
	// NanNhanKhongCo: uuid đích không tồn tại (hợp đồng 2c §0 UUID_DICH_ANON).
	NanNhanKhongCo = "khong-co"
)

// uuidDichAnon: uuid đích không tồn tại, duy nhất của lát 2c (hợp đồng 2c §0
// "Tài khoản"; cùng giá trị với uuidDichAnon của golden và UUID_DICH_ANON của
// capture-golden.sh).
const uuidDichAnon = "5b2c0000-0000-7000-8000-00000000dead"

// idNanNhan, emailNanNhan: id và email của sp2-anon-NNN trong auth-seed.sql.
func idNanNhan(so int) string    { return fmt.Sprintf("5b2c0000-0000-7000-8000-00000000b%03d", so) }
func emailNanNhan(so int) string { return fmt.Sprintf("sp2-anon-%03d@flashsale.test", so) }

// NanNhanCap: nạn nhân (uuid chuẩn, email) của cặp ở route anonymize theo
// kb.NanNhan; uuid đích không có email. Route khác hay NanNhan lạ ⇒ ("", "").
func NanNhanCap(kb KichBan, cap int) (id, email string) {
	if kb.Route != routeAnDanh {
		return "", ""
	}
	switch kb.NanNhan {
	case NanNhanTheoCap:
		so := (kb.ThuTu-1)*SoCapMoiBienThe + cap + 1
		return idNanNhan(so), emailNanNhan(so)
	case NanNhanDuTru:
		return idNanNhan(113 + cap), emailNanNhan(113 + cap)
	case NanNhanTrungEmail:
		return idNanNhan(120), emailNanNhan(120)
	case NanNhanSeed:
		so := soSeedCap(kb, cap)
		return fmt.Sprintf("5b2c0000-0000-7000-8000-0000000499%02d", so), fmt.Sprintf("user_0499%02d@flashsale.com", so)
	case NanNhanKhongCo:
		return uuidDichAnon, ""
	}
	return "", ""
}

// mauPathAnDanh: path của route anonymize — một segment userId (thô, chưa
// decode) giữa /api/v1/auth/ và /anonymize.
var mauPathAnDanh = regexp.MustCompile(`^/api/v1/auth/([^/?#]+)/anonymize$`)

// UserIDTho: userId thô của path anonymize — segment decode ĐÚNG MỘT LẦN như
// DecodePathParams của Go và decodeURIComponent của Express ("%7B…%7D" ⇒
// "{…}", "%2541" ⇒ "%41"). Đây là chuỗi mà cả hai bên ghi vào entity_id của
// audit và dùng ở key Redis.
func UserIDTho(path string) (string, error) {
	m := mauPathAnDanh.FindStringSubmatch(path)
	if m == nil {
		return "", fmt.Errorf("path %q không phải /api/v1/auth/<userId>/anonymize", path)
	}
	s, err := url.PathUnescape(m[1])
	if err != nil {
		return "", fmt.Errorf("path %q: segment userId không decode được: %w", path, err)
	}
	return s, nil
}

// docAnDanh: sau bước đích của route anonymize, đọc ở bên b dòng iam.users của
// nạn nhân theo id (mật khẩu thử «matkhau»: trước scrub khớp hash của lượt,
// sau scrub là "__anonymized__" ⇒ "khac") và dòng audit user.anonymized theo
// entity_id = UserIDTho(path) của bước đích.
func docAnDanh(ctx context.Context, b Ben, nanNhan, path string, tt *TrangThai) error {
	ds, err := b.UserTheoID(ctx, nanNhan, DauMatKhau)
	if err != nil {
		return fmt.Errorf("dòng iam.users của nạn nhân %s: %w", nanNhan, err)
	}
	eid, err := UserIDTho(path)
	if err != nil {
		return err
	}
	ad, err := b.AuditAnDanh(ctx, eid)
	if err != nil {
		return fmt.Errorf("audit user.anonymized của %q: %w", eid, err)
	}
	tt.UserAD, tt.AuditAnDanh = ds, ad
	return nil
}

// errCaTreoNB058: thân là ca treo NB-058 (spec SP2 §13.7 điểm 5; hợp đồng 2c
// §0 "LUẬT AN TOÀN" mục 6): Decimal giả trong values làm event loop của app
// Nest treo SAU UPDATE — chỉ được chạy trong tiến trình con có hạn giờ của
// p-anonymize-ly-do.mjs.
var errCaTreoNB058 = errors.New("thân là ca treo NB-058 (Decimal giả, LaCaTreoNB058) — authdiff không bao giờ gửi")

// thanTreoNB058: thân của y là ca treo NB-058 — xét văn bản thô, và văn bản
// sau giải nén khi Content-Encoding có gzip hay deflate (body-parser giải nén
// trước JSON.parse). Giải nén lỗi ⇒ chỉ xét văn bản thô (app trả 400 trước
// handler).
func thanTreoNB058(y YeuCau) bool {
	if LaCaTreoNB058(y.Than) {
		return true
	}
	for k, vs := range y.Header {
		if !strings.EqualFold(k, "Content-Encoding") {
			continue
		}
		for _, v := range vs {
			for _, ma := range strings.Split(strings.ToLower(v), ",") {
				var r io.Reader
				var err error
				switch strings.TrimSpace(ma) {
				case "gzip", "x-gzip":
					r, err = gzip.NewReader(bytes.NewReader(y.Than))
				case "deflate":
					r, err = zlib.NewReader(bytes.NewReader(y.Than))
				default:
					continue
				}
				if err != nil {
					continue
				}
				if b, err := io.ReadAll(io.LimitReader(r, 8<<20)); err == nil && LaCaTreoNB058(b) {
					return true
				}
			}
		}
	}
	return false
}

// kiemTruocCap: chốt của bộ dựng kịch bản, chạy đầu ChayCap TRƯỚC mọi thao tác
// ở cả hai bên: thân của MỌI bước HTTP (mọi route) không phải ca treo NB-058;
// ở route anonymize thêm: 0 ≤ cap < SoCapMoiBienThe và NanNhan hợp lệ.
func kiemTruocCap(kb KichBan, cap int) error {
	for i, b := range kb.Buoc {
		if b.YeuCau.Method != "" && thanTreoNB058(b.YeuCau) {
			return fmt.Errorf("bước %d %s: %w", i, b.Ten, errCaTreoNB058)
		}
	}
	if kb.Route != routeAnDanh {
		return nil
	}
	if cap < 0 || cap >= SoCapMoiBienThe {
		return fmt.Errorf("cặp %d ngoài [0, %d): nạn nhân sẽ trùng biến thể khác", cap, SoCapMoiBienThe)
	}
	if id, _ := NanNhanCap(kb, cap); id == "" {
		return fmt.Errorf("NanNhan %q lạ", kb.NanNhan)
	}
	return nil
}

// KichBan2c trả 29 biến thể authdiff của route anonymize (bảng §13.4.4).
func KichBan2c() []KichBan {
	ds := kichBanAnDanh()
	for i := range ds {
		ds[i].Route, ds[i].ThuTu = routeAnDanh, i+1
	}
	return ds
}

const (
	emailAdmin  = "sp2-admin@flashsale.test"
	emailSeller = "sp2-seller@flashsale.test"
	// pathAnDanh: path đích theo id chuẩn của nạn nhân.
	pathAnDanh = "/api/v1/auth/«nan-nhan»/anonymize"
)

// escFF, escLS, escEmoji: byte FF (UTF-8 hỏng), U+2028, U+1F600 — viết bằng
// escape byte để mã nguồn không chứa escape unicode dạng văn bản.
const (
	escFF    = "\xff"
	escLS    = "\xe2\x80\xa8"
	escEmoji = "\xf0\x9f\x98\x80"
)

func kichBanAnDanh() []KichBan {
	ct := hdr("Content-Type", "application/json")
	bearer := hdr("Authorization", "Bearer «access@login»")
	csrf := hdr("Cookie", "XSRF-TOKEN=«xsrf@login»", "X-XSRF-TOKEN", "«xsrf@login»")
	du := ghep(ghep(bearer, csrf), ct)
	// login: tài khoản «email» của cặp (actor: sp2-admin, USER xoay vòng ở
	// user-403, sp2-seller ở seller-403) — login dựng sẵn perms:<role>.
	login := buocLogin("login")
	// loginNanNhan: lap phiên của nạn nhân (zset user_sessions:<id>), mỗi lần
	// một sid, cùng XFF (RateLimit login 5/60 s: actor + ≤ 3 nạn nhân).
	loginNanNhan := func(lap int) Buoc {
		return Buoc{Ten: "login-nan-nhan", TienDongHo: 1000, Lap: lap, SoUUID: 1, SoHex32: 1, YeuCau: YeuCau{
			Method: http.MethodPost, Path: pathLogin, Header: ct,
			Than: []byte(`{"email":"«email-nan-nhan»","password":"` + DauMatKhau + `"}`)}}
	}
	dich := func(tien int64, path string, h map[string][]string, than []byte) Buoc {
		return Buoc{Ten: "dich", Dich: true, TienDongHo: tien, YeuCau: YeuCau{Method: http.MethodPost, Path: path,
			Header: h, Than: than}}
	}
	// ghi: biến thể ghi DB (201, hay 500 sau khi xong): nạn nhân theo cặp,
	// một dòng audit.
	ghi := func(ten string, status int, buoc ...Buoc) KichBan {
		return KichBan{BienThe: ten, MuonStatus: status, Email: emailAdmin, NanNhan: NanNhanTheoCap, SoAuditAnDanh: 1,
			Buoc: buoc}
	}
	// khong: biến thể không ghi: không dòng audit nào.
	khong := func(ten string, status int, email, nanNhan string, buoc ...Buoc) KichBan {
		return KichBan{BienThe: ten, MuonStatus: status, Email: email, NanNhan: nanNhan, Buoc: buoc}
	}
	ok := func(than string) Buoc { return dich(1000, pathAnDanh, du, []byte(than)) }
	return []KichBan{
		// Hai phiên nạn nhân bị huỷ (DEL session + refresh_token, SETEX
		// blocklist 900 anonymized, DEL zset); perms:ADMIN ấm (login dựng).
		ghi("ok", 201, login, loginNanNhan(2), ok(`{"reason":"GDPR request"}`)),
		// perms:ADMIN vắng ⇒ Policies dựng lại 62 quyền (Go MULTI, ID-029).
		ghi("ok-perms-lanh", 201, login, Buoc{Ten: "xoa-perms", RedisDel: "perms:ADMIN"}, ok(`{"reason":"x"}`)),
		// zset vắng ⇒ vẫn DEL user_sessions:<id>.
		ghi("ok-khong-phien", 201, login, ok(`{"reason":"không còn phiên"}`)),
		ghi("ok-ba-phien", 201, login, loginNanNhan(3), ok(`{}`)),
		// new_value không key reason.
		ghi("ok-reason-vang", 201, login, ok(`{}`)),
		ghi("ok-reason-null", 201, login, ok(`{"reason":null}`)),
		ghi("ok-reason-object", 201, login, ok(`{"reason":{"b":1,"a":[1,2],"aa":"x"}}`)),
		// Số double in như Number.toString: 0.1, 12345678901234567000, null
		// (1e400 = Infinity), 0, 1e+21, 5e-324.
		ghi("ok-reason-so-js", 201, login, ok(`{"reason":[0.1000000000000000055511151231257827,12345678901234567890,`+
			`1e400,-0,1e21,5e-324]}`)),
		// Byte FF (U+FFFD), U+2028, "<", "&", emoji.
		ghi("ok-reason-chuoi-la", 201, login, ok(`{"reason":"GDPR yêu cầu <x> & `+escLS+` `+escFF+` `+escEmoji+`"}`)),
		// __proto__ object ngoài cây Raw: bị bỏ ⇒ {"a":1}.
		ghi("ok-reason-proto", 201, login, ok(`{"reason":{"__proto__":{"y":1},"a":1}}`)),
		// $type truthy: Raw, giữ __proto__ (z01).
		ghi("ok-reason-type-proto", 201, login, ok(`{"reason":{"$type":"x","__proto__":{"y":1},"a":1}}`)),
		// __prismaRawParameters__ + values mảng (z16).
		ghi("ok-reason-raw-params", 201, login, ok(`{"reason":{"__prismaRawParameters__":true,"values":[1,2]}}`)),
		// Thân mảng ⇒ reason vắng.
		ghi("ok-than-mang", 201, login, ok(`[]`)),
		// userId hoa / {…}: PG khớp ⇒ scrub; key Redis theo chuỗi thô ⇒ phiên
		// nạn nhân KHÔNG bị huỷ (NB-053); entity_id thô.
		ghi("ok-userid-hoa", 201, login, loginNanNhan(1),
			dich(1000, "/api/v1/auth/«nan-nhan-hoa»/anonymize", du, []byte(`{}`))),
		ghi("ok-userid-ngoac", 201, login, loginNanNhan(1),
			dich(1000, "/api/v1/auth/%7B«nan-nhan»%7D/anonymize", du, []byte(`{}`))),
		// String(reason) ném ở dòng log :76 SAU mọi tác dụng phụ (scrub, audit,
		// huỷ phiên) ⇒ 500.
		ghi("xong-500-tostring", 500, login, loginNanNhan(1), ok(`{"reason":{"toString":1}}`)),

		// deleted = 1 ⇒ 201 chỉ SELECT: không UPDATE, không audit, không huỷ
		// phiên (phiên của nạn nhân còn nguyên).
		khong("da-xoa", 201, emailAdmin, NanNhanSeed, login, loginNanNhan(1),
			Buoc{Ten: "sua-user", SuaUser: &SuaUser{ID: "«nan-nhan»", Deleted: soNguyen(1)}}, ok(`{}`)),
		khong("khong-ton-tai", 404, emailAdmin, NanNhanKhongCo, login, ok(`{}`)),
		// SELECT … ::uuid lỗi 22P02 ⇒ 500.
		khong("userid-khong-uuid", 500, emailAdmin, NanNhanDuTru, login,
			dich(1000, "/api/v1/auth/khong-phai-uuid/anonymize", du, []byte(`{}`))),
		// Thân Undefined (dto.reason ném) ⇒ 500 sau mọi guard, không SQL.
		khong("than-text-plain", 500, emailAdmin, NanNhanDuTru, login,
			dich(1000, pathAnDanh, ghep(ghep(bearer, csrf), hdr("Content-Type", "text/plain")), []byte(`{}`))),
		// UPDATE 23505 (NB-057) ⇒ ROLLBACK, phiên nạn nhân còn.
		khong("trung-email", 500, emailAdmin, NanNhanTrungEmail, login, loginNanNhan(1), ok(`{}`)),
		// USER, SELLER ⇒ 403 Policies, mỗi lần dựng lại perms:<role> (NB-049).
		khong("user-403", 403, "", NanNhanDuTru, login, ok(`{}`)),
		khong("seller-403", 403, emailSeller, NanNhanDuTru, login, ok(`{}`)),
		khong("thieu-csrf", 403, emailAdmin, NanNhanDuTru, login, dich(1000, pathAnDanh, ghep(bearer, ct), []byte(`{}`))),
		khong("khong-token", 401, emailAdmin, NanNhanDuTru, login, dich(1000, pathAnDanh, ghep(csrf, ct), []byte(`{}`))),
		khong("token-rac", 401, emailAdmin, NanNhanDuTru, login,
			dich(1000, pathAnDanh, ghep(ghep(hdr("Authorization", "Bearer rac.khong-phai.jwt"), csrf), ct), []byte(`{}`))),
		khong("sau-logout", 401, emailAdmin, NanNhanDuTru, login,
			Buoc{Ten: "logout", TienDongHo: 1000, YeuCau: YeuCau{Method: http.MethodPost, Path: pathLogout,
				Header: ghep(bearer, csrf)}}, ok(`{}`)),
		// body-parser: 400 trước mọi guard.
		khong("than-ngoac", 400, emailAdmin, NanNhanDuTru, login, ok(`{`)),
		// 100 anonymize thiếu CSRF (qua JWT, ZADD rate_limit:<adminId>:<path>,
		// rồi 403) ⇒ lượt 101 đủ CSRF ⇒ 429 (RateLimit mặc định 100/60 s).
		khong("429", 429, emailAdmin, NanNhanDuTru, login,
			Buoc{Ten: "anonymize-x100", TienDongHo: 1000, Lap: 100, YeuCau: YeuCau{Method: http.MethodPost,
				Path: pathAnDanh, Header: ghep(bearer, ct), Than: []byte(`{}`)}},
			dich(0, pathAnDanh, du, []byte(`{}`))),
	}
}
