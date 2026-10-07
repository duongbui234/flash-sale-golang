package auth

// Chốt "không đổi trạng thái" của golden sống login, register — lớp 1, TRƯỚC
// khi chụp (hợp đồng 2b §2 Task 9; spec SP2 §12.5.2, §10.7): golden sống chụp
// từ Nest :8100 dùng chung với dev, nên không mục nào được tới bước đổi trạng
// thái của route (login: login_attempts, audit, phiên; register: dòng
// iam.users). Test dựng lại request của từng mục requests.yaml như
// scripts/capture-golden.sh gửi, cho qua body-parser (jsbody.Doc) rồi DTO thật
// (schemaDangNhap, schemaDangKy): mọi mục phải LỖI ở một trong hai bước (400
// hay 500 — kể cả isEmail ném, NB-046); riêng auth-register-409 phải qua DTO
// với email đúng của tài khoản golden (đã có trên dev ⇒ 409 trước bcrypt, không
// tạo user). Lớp 2 (sau từng request sống) ở scripts/capture-golden.sh
// (hau_kiem_trang_thai).

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/test/golden"
)

// goldenSongLoginRegister: id golden sống của POST /api/v1/auth/login,
// /auth/register (hợp đồng 2b §2 Task 9, chốt ở hợp đồng): mục thứ i khai
// X-Forwarded-For 10.120.5.<40+i>. Ba mục validation-* của SP0 đứng ở đầu
// requests.yaml (chụp lại với XFF riêng), nên thứ tự trong file khác thứ tự
// n — test so theo id.
var goldenSongLoginRegister = []string{
	"auth-login-than-object-rong", "auth-login-than-mang-rong", "auth-login-khong-than", "auth-login-text-plain",
	"auth-login-thieu-password", "auth-login-email-so", "auth-login-email-khoang-trang", "auth-login-password-7",
	"auth-login-password-unicode", "auth-login-key-foo", "auth-login-key-name", "auth-login-key-so",
	"auth-login-proto", "auth-login-email-surrogate", "auth-login-urlencoded", "auth-login-than-ngoac",
	"auth-login-than-null", "auth-login-110kb", "auth-login-charset-latin1", "auth-login-gzip-object-rong",
	"auth-register-than-object-rong", "auth-register-thieu-name", "auth-register-name-so", "auth-register-name-rong",
	"auth-register-email-sai", "auth-register-key-role", "auth-register-password-khong-so",
	"auth-register-email-surrogate", "auth-register-409", "auth-register-urlencoded", "auth-register-than-ngoac",
	"auth-register-110kb",
	"validation-key-la", "validation-missing-required", "validation-bad-format",
}

const (
	idDangKy409    = "auth-register-409"
	emailGolden409 = "user_049900@flashsale.com" // tài khoản golden (spec SP2 §10.7): có trên dev và trong auth-seed.sql
)

// mauRouteGhiAuth: path (bỏ query) mà Express của Nest khớp vào route login
// hay register — không phân biệt hoa thường, nhận "/" cuối (router của
// Express 5: caseSensitive và strict đều tắt). Cùng luật với
// MAU_ROUTE_GHI_AUTH của scripts/capture-golden.sh.
var mauRouteGhiAuth = regexp.MustCompile(`(?i)^/api/v1/auth/(login|register)/*$`)

// routeGhiAuth: "login" | "register" khi r là POST tới route đó, "" còn lại.
func routeGhiAuth(r golden.Request) string {
	if !strings.EqualFold(r.Method, http.MethodPost) {
		return ""
	}
	m := mauRouteGhiAuth.FindStringSubmatch(strings.SplitN(r.Path, "?", 2)[0])
	if m == nil {
		return ""
	}
	return strings.ToLower(m[1])
}

// nhomGoldenSong: route mà tiền tố id của golden sống nhận ("login" cho
// auth-login-* và validation-*, "register" cho auth-register-*), "" còn lại.
func nhomGoldenSong(id string) string {
	switch {
	case strings.HasPrefix(id, "auth-login-"), strings.HasPrefix(id, "validation-"):
		return "login"
	case strings.HasPrefix(id, "auth-register-"):
		return "register"
	}
	return ""
}

// requestGoldenSong dựng request như scripts/capture-golden.sh gửi: thân
// golden.Request.ThanByte; có thân thì Content-Type mặc định application/json,
// header của mục ghi đè.
func requestGoldenSong(t *testing.T, r golden.Request) *http.Request {
	t.Helper()
	than, err := r.ThanByte()
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(r.Method, r.Path, nil)
	if than != nil {
		req = httptest.NewRequest(r.Method, r.Path, bytes.NewReader(than))
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range r.Headers {
		req.Header.Set(k, v)
	}
	return req
}

func TestYeuCauGoldenSong_KhongDoiTrangThai(t *testing.T) {
	reqs, err := golden.YeuCauChup()
	if err != nil {
		t.Fatal(err)
	}
	var gap []string
	xff := map[string]string{}
	for _, r := range reqs {
		route, nhom := routeGhiAuth(r), nhomGoldenSong(r.ID)
		if r.Probe != "" || (route == "" && nhom == "") {
			continue // golden offline (app Nest offline, database test) hay mục không tới hai route này
		}
		gap = append(gap, r.ID)
		for k, v := range r.Headers {
			if strings.EqualFold(k, "X-Forwarded-For") {
				xff[r.ID] = v
			}
		}
		t.Run(r.ID, func(t *testing.T) {
			if route != nhom {
				t.Fatalf("%s %s tới route %q, tiền tố id nhận route %q: mỗi mục Nest sống tới login/register phải "+
					"thuộc đúng nhóm auth-login-*/validation-* hay auth-register-*", r.Method, r.Path, route, nhom)
			}
			schema := schemaDangNhap
			if route == "register" {
				schema = schemaDangKy
			}
			v, err := jsbody.Doc(requestGoldenSong(t, r))
			if err != nil {
				if r.ID == idDangKy409 {
					t.Fatalf("body-parser lỗi (%v): mục 409 phải tới DTO", err)
				}
				return // body-parser lỗi ⇒ 400/500 trước khi khớp route
			}
			than, err := schema.Validate(v)
			if r.ID == idDangKy409 {
				if err != nil {
					t.Fatalf("mục 409 không qua RegisterDto (%v) — golden không còn là ca 409", err)
				}
				if e := than.Lay("email"); e.Kieu() != jsbody.KieuChuoi || e.ChuoiWTF8() != emailGolden409 {
					t.Fatalf("mục 409 gửi email %q, muốn đúng %q (có trên dev ⇒ 409, không tạo user)", e.ChuoiWTF8(), emailGolden409)
				}
				return
			}
			if err == nil {
				t.Fatalf("qua DTO %s — request sống sẽ tới bước đổi trạng thái của Nest dev (login_attempts, audit, phiên, user mới)", route)
			}
		})
	}
	if !slices.Equal(slices.Sorted(slices.Values(gap)), slices.Sorted(slices.Values(goldenSongLoginRegister))) {
		t.Errorf("requests.yaml có golden sống login/register %q, hợp đồng 2b §2 Task 9 chốt %q", gap, goldenSongLoginRegister)
	}
	for i, id := range goldenSongLoginRegister {
		if muon := "10.120.5." + strconv.Itoa(40+i); xff[id] != muon {
			t.Errorf("%s: X-Forwarded-For %q, hợp đồng chốt %q (n từ 40 theo thứ tự id)", id, xff[id], muon)
		}
	}
}
