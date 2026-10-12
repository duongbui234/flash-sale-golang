// Package golden đọc các response NestJS đã chụp trong test/golden/responses/
// để test Go dùng chúng làm nguồn chân lý, thay vì CHÉP TAY lại giá trị.
//
// Vì sao package này tồn tại: 10 golden đầu tiên được chụp xong rồi KHÔNG AI
// ĐỌC. Tệ hơn, đúng những chuỗi được chụp để ghim hợp đồng ("Token không tồn
// tại", "Phiên đăng nhập đã bị thu hồi", "property hacker should not exist")
// lại được gõ lại bằng tay trong test — nghĩa là chụp lại golden sau một thay
// đổi bên NestJS sẽ không làm gì đỏ cả, và một golden đã trôi vẫn "khớp" với
// một hằng số Go cũng đã trôi theo cùng hướng. Đọc từ file phá vỡ vòng đó:
// chỉ có MỘT bản sao của sự thật, và nó là bản chụp từ NestJS.
//
// Package này nằm dưới test/ và chỉ được import từ file _test.go — nó không
// bao giờ đi vào binary production.
package golden

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/ddevtk/flash-sale-golang/test/shadow/authdiff"
)

// Request là phần mô tả request đã được ghi kèm vào mỗi bản chụp — đủ để
// REPLAY lại chính request đó sang một backend khác.
//
// Cùng struct đọc được mục của requests.yaml (YeuCauChup): tag yaml khớp tên
// trường trong file đó.
type Request struct {
	ID     string `json:"id" yaml:"id"`
	Method string `json:"method" yaml:"method"`
	Path   string `json:"path" yaml:"path"`
	Body   string `json:"body" yaml:"body"`
	// BodyB64: thân dạng byte (base64 chuẩn) cho thân không biểu diễn được bằng chuỗi YAML (gzip, BOM, UTF-8 hỏng). Loại trừ với Body, BodyLap.
	BodyB64 string `json:"bodyB64" yaml:"bodyB64"`
	// BodyLap: thân = Mau lặp Lan lần (UTF-8), cho thân lớn (110 kB). Loại trừ với Body, BodyB64.
	BodyLap *BodyLap          `json:"bodyLap" yaml:"bodyLap"`
	Headers map[string]string `json:"headers" yaml:"headers"`
	// Special != "" nghĩa là request KHÔNG dựng lại được bằng một lệnh gọi
	// HTTP đơn (xem SPECIAL_CASES trong scripts/capture-golden.sh).
	Special string `json:"special" yaml:"special"`
	Note    string `json:"note" yaml:"note"`
	// Fixture: dữ liệu route đọc (spec SP1 §10.1, §11.6). Mỗi phần tử là
	// "<schema.bảng>" (nguyên bảng), "<schema.bảng> WHERE <điều kiện>" (chỉ
	// các dòng thoả điều kiện, sắp theo khoá chính) hoặc "<schema.bảng> WHERE
	// <điều kiện> ORDER BY <định danh>[, <định danh>…]" (sắp theo danh sách
	// đó, vd "status, ctid", rồi KHOÁ CHÍNH NỐI SAU làm tie-break — xem mục
	// "Dạng ORDER BY" của scripts/dump-fixture.sh) — luật ở kiemFixture. Khác rỗng ⇒
	// capture-golden.sh đã dump đúng dữ liệu này CÙNG LƯỢT chụp, vào file
	// fixtures/<sha256 rút gọn>.sql mà fixtures/chi-muc.yaml ghi cho id này
	// (fixture.go); golden chỉ so được trên DB trắng + fixture đó
	// (cmd/api/golden_fixture_test.go), không trên DB của một Go đang chạy.
	Fixture []string `json:"fixture" yaml:"fixture"`
	// EtagFrom: id của mục chụp TRƯỚC trong cùng lượt; ETag của response đó
	// được gửi làm If-None-Match. capture-golden.sh ghi header thật vào
	// Headers, nên replay không cần đọc trường này.
	EtagFrom string `json:"etagFrom" yaml:"etagFrom"`
	// CursorFrom: id của mục chụp TRƯỚC trong cùng lượt (spec SP1 §12.5).
	// capture-golden.sh thay chuỗi ChoCursor ("{cursor}") trong Path bằng
	// data.nextCursor của response mục đó, và ghi path THẬT vào golden — nên
	// replay chỉ đọc Path. Luật ở kiemCursorFrom (cursor.go).
	CursorFrom string `json:"cursorFrom" yaml:"cursorFrom"`
	// Auth != "": request cần access token. Token KHÔNG BAO GIỜ nằm trong golden:
	// capture gắn Authorization lúc gửi, replay tự ký (spec SP1 §11.6).
	//   "golden"      → Authorization: Bearer <tok>
	//   "golden-thua" → Authorization: Bearer <tok> thua   (ca split(' ') của Nest)
	// Hai giá trị nữa chỉ đi cùng probe authn-blocklist (authnprobe.go): trạng
	// thái phiên mà probe dựng lúc chụp và replay ghi lại; header "Bearer <tok>".
	//   "golden-blocklist"  → phiên còn + blocklist:sid:<sid>
	//   "golden-phien-rong" → session:<sid> = ""
	Auth string `json:"auth" yaml:"auth"`
	// ES (spec SP1 §13.2, S34): route của mục gọi Elasticsearch. Replay
	// (cmd/api/golden_fixture_test.go) dựng client ES của Go theo trường này:
	//   "vcr"  → ES giả phát lại cặp (body Nest gửi, response ES dev) mà
	//            capture ghi ở es/<id>.json (vcr.go);
	//   "chet" → client trỏ vào một cổng đóng cố định (nhánh ES sập). Chỉ đi
	//            cùng Probe: không được làm sập ES dùng chung để chụp Nest sống.
	ES string `json:"es" yaml:"es"`
	// Redis (spec SP1 §13.2): giá trị key Redis mà route đọc lúc chụp; replay
	// SET trước, DEL sau. Chỉ nhận KhoaRedisDuocKhai. Mục chụp từ Nest sống:
	// capture đọc key thật (chỉ đọc) trước và sau request rồi ghi giá trị thấy
	// được vào golden, và requests.yaml có khai thì giá trị thật phải trùng.
	// Mục Probe: giá trị nạp sẵn vào Redis giả của app Nest offline.
	Redis map[string]string `json:"redis" yaml:"redis"`
	// Probe != "": response chụp từ app Nest offline, không từ Nest sống.
	// Golden ghi thêm Record.Nguon = NguonCuaProbe(Probe).
	//   "search-offline"  → scripts/probe/p-search-offline.mjs (spec SP1 §13.2, S40)
	//   "authn-blocklist" → scripts/probe/p-authn-blocklist.mjs (spec SP2 §11.1,
	//                       authnprobe.go)
	//   "auth-offline"    → scripts/probe/p-auth-offline.mjs (spec SP2 §10.2(b),
	//                       authoffline.go)
	Probe string `json:"probe" yaml:"probe"`
	// Bốn trường của golden offline auth — chỉ hợp lệ với probe auth-offline
	// (authoffline.go, kiemTruongAuthOffline):
	//   DongHo: ms của đồng hồ ảo lúc gửi request đích (bắt buộc, > 0);
	//   HangDoi: uuid/hex32 cấp cho request đích (SinhSID, SinhHex32 của Go);
	//   Truoc: các bước dựng chạy trên app Nest offline trước request đích;
	//   Token: token thay cho cookie refreshToken hay Bearer thật.
	DongHo  int64       `json:"dongHo" yaml:"dongHo"`
	HangDoi *HangDoi    `json:"hangDoi" yaml:"hangDoi"`
	Truoc   []BuocTruoc `json:"truoc" yaml:"truoc"`
	Token   *TokenGia   `json:"token" yaml:"token"`
	// Ba trường của golden offline anonymize (lát 2c, probe auth-offline tới
	// /api/v1/auth/<segment>/anonymize; spec SP2 §13.4.3):
	//   NanNhan: uuid chuẩn của nạn nhân — dbSauAnDanh đọc dòng iam.users theo
	//     id này (DocUserTheoID), kể cả khi path dùng dạng hoa hay không parse
	//     được; bắt buộc ở mục anonymize.
	//   KhongContentType: gửi thân không Content-Type (ca than-khong-ct); loại
	//     trừ với header Content-Type khai tay.
	//   SoAuditAnDanh: số dòng audit user.anonymized theo entity_id = userId
	//     thô mà Nest phải có (bắt buộc ở mục anonymize).
	NanNhan          string `json:"nanNhan" yaml:"nanNhan"`
	KhongContentType bool   `json:"khongContentType" yaml:"khongContentType"`
	SoAuditAnDanh    *int   `json:"soAuditAnDanh" yaml:"soAuditAnDanh"`
}

// BodyLap: thân request = Mau lặp Lan lần, mã UTF-8 (Request.BodyLap). Cho thân
// lớn mà chép nguyên văn vào requests.yaml thì vô nghĩa (110 kB của spec SP2
// §11.5).
type BodyLap struct {
	Mau string `json:"mau" yaml:"mau"`
	Lan int    `json:"lan" yaml:"lan"`
}

// ThanLapToiDa: trần byte của thân dựng từ BodyLap (1 MiB), để một lỗi gõ ở
// `lan` không thành một request hàng trăm MB vào Nest dùng chung. Cùng giá trị
// với THAN_LAP_TOI_DA của scripts/capture-golden.sh.
const ThanLapToiDa = 1048576

// ThanByte hợp nhất Body / BodyB64 / BodyLap thành byte của thân request, cho
// replay — scripts/capture-golden.sh (than_byte) dựng thân cùng luật. nil
// nghĩa là không có thân: Body rỗng là không thân (yaml.v3 không phân biệt
// trường vắng với chuỗi rỗng), nên thân rỗng mang Content-Length 0 không khai
// được. Request vi phạm kiemThan thì trả lỗi.
func (r Request) ThanByte() ([]byte, error) {
	if err := kiemThan(r); err != nil {
		return nil, fmt.Errorf("golden %q: %w", r.ID, err)
	}
	switch {
	case r.BodyB64 != "":
		return base64.StdEncoding.DecodeString(r.BodyB64)
	case r.BodyLap != nil:
		return []byte(strings.Repeat(r.BodyLap.Mau, r.BodyLap.Lan)), nil
	case r.Body != "":
		return []byte(r.Body), nil
	}
	return nil, nil
}

// kiemPath: path của mục mở đầu bằng "/" — absolute-form
// ("http://…/api/v1/auth/login") thì Express của Nest vẫn khớp route theo
// pathname, còn mọi luật theo path ở đây và ở script (golden sống auth, route
// ghi login/register) không thấy; mục method ghi (khác GET/HEAD; vắng là GET)
// không có "#": parseurl của Express cắt ở "#". Cùng luật với kiem_muc của
// scripts/capture-golden.sh.
func kiemPath(r Request) error {
	if !strings.HasPrefix(r.Path, "/") {
		return fmt.Errorf("path %q phải mở đầu bằng \"/\" (không absolute-form)", r.Path)
	}
	if m := strings.ToUpper(r.Method); m != "" && m != http.MethodGet && m != http.MethodHead && strings.Contains(r.Path, "#") {
		return fmt.Errorf("path %q của mục %s không được có \"#\"", r.Path, r.Method)
	}
	return nil
}

// kiemThan: luật của body, bodyB64, bodyLap (hợp đồng 2a Task 10) cho MỘT
// request — mục của requests.yaml lẫn request ghi trong golden đã commit. Cùng
// luật với kiem_than của scripts/capture-golden.sh:
//   - nhiều nhất một trong ba trường;
//   - bodyB64 là base64 chuẩn CÓ đệm, viết đúng dạng chuẩn (giải ra rồi mã lại
//     phải trùng chuỗi đã khai), để Go và Python không đọc khác nhau;
//   - bodyLap có mau khác rỗng, lan ≥ 1, và mau lặp lan lần ≤ ThanLapToiDa byte.
func kiemThan(r Request) error {
	var co []string
	if r.Body != "" {
		co = append(co, "body")
	}
	if r.BodyB64 != "" {
		co = append(co, "bodyB64")
	}
	if r.BodyLap != nil {
		co = append(co, "bodyLap")
	}
	if len(co) > 1 {
		return fmt.Errorf("body, bodyB64, bodyLap loại trừ nhau: mục khai %s", strings.Join(co, ", "))
	}
	if r.BodyB64 != "" {
		b, err := base64.StdEncoding.DecodeString(r.BodyB64)
		if err != nil || base64.StdEncoding.EncodeToString(b) != r.BodyB64 {
			return errors.New("bodyB64 không phải base64 chuẩn (bảng chữ +/, có đệm =, đúng dạng chuẩn)")
		}
	}
	if l := r.BodyLap; l != nil {
		if l.Mau == "" || l.Lan < 1 {
			return fmt.Errorf("bodyLap cần mau khác rỗng và lan ≥ 1 (có mau %q, lan %d)", l.Mau, l.Lan)
		}
		if len(l.Mau) > ThanLapToiDa/l.Lan {
			return fmt.Errorf("bodyLap: %d byte × %d lần vượt trần %d byte", len(l.Mau), l.Lan, ThanLapToiDa)
		}
	}
	return nil
}

// Golden sống của route auth (spec SP2 §10.2(a), §11.5 bảng "Golden sống";
// hợp đồng 2a Task 10): id bắt đầu bằng TienToAuthSong và không có probe —
// golden app Nest offline của Task 11 (auth-off-*) có probe riêng. Chụp từ Nest
// sống, chỉ ca không đổi trạng thái nghiệp vụ; replay ở cmd/api trên Redis DB
// 15 (ReplayOCmdAPI), ca không cần hạ tầng còn replay ở -short.
const TienToAuthSong = "auth-"

// mauPathAuthSong: luật path của golden sống auth (SP2 lát 2b; hợp đồng 2b §2
// Task 9): mục Nest sống tới /api/v1/auth/* cũng là golden sống auth dù id
// không có TienToAuthSong — validation-* của SP0 tới /auth/login. Cùng biểu
// thức với MAU_PATH_AUTH_SONG của scripts/capture-golden.sh.
var mauPathAuthSong = regexp.MustCompile(`^/api/v1/auth/`)

// LaGoldenAuthSong: r là golden sống của route auth — không probe, và id có
// TienToAuthSong hay path khớp mauPathAuthSong.
func (r Request) LaGoldenAuthSong() bool {
	return r.Probe == "" && (strings.HasPrefix(r.ID, TienToAuthSong) || mauPathAuthSong.MatchString(r.Path))
}

// mauXFFAuth: X-Forwarded-For của golden sống auth — một IP 10.120.5.<n>, n từ
// 1 tới 254 (spec SP2 §10.7). Cùng biểu thức với MAU_XFF_AUTH của
// scripts/capture-golden.sh.
var mauXFFAuth = regexp.MustCompile(`^10\.120\.5\.([1-9][0-9]?|1[0-9]{2}|2[0-4][0-9]|25[0-4])$`)

// kiemXFF: luật X-Forwarded-For trên CẢ requests.yaml (cùng luật với kiem_xff
// của scripts/capture-golden.sh, chạy trên cả file trước khi lọc CHI_MUC):
//   - golden sống auth (LaGoldenAuthSong: id auth-* hay path /api/v1/auth/*)
//     khai đúng một header X-Forwarded-For (tên mọi hoa/thường) dạng
//     mauXFFAuth: Nest `trust proxy 1` lấy IP đó làm subject RateLimit và
//     TokenBucket login, nên mỗi mục một bucket rate_limit:<ip>:<path> (và
//     tb:login:<ip>) riêng;
//   - dải 10.120.5.0/24 chỉ dành cho golden sống auth;
//   - golden offline auth (probe auth-offline) khai đúng một header
//     X-Forwarded-For dạng mauXFFAuthOff (10.121.0.<n>), và dải 10.121.0.0/24 chỉ
//     dành cho chúng (hợp đồng 2a §0 "XFF"); riêng id hậu tố HauToKhongXFF
//     (KhongXFF) KHÔNG khai X-Forwarded-For nào (ca ID-005, hợp đồng 2b §2
//     Task 10);
//   - không hai mục nào khai cùng một giá trị X-Forwarded-For (mục tb-het của
//     search cũng cần bucket riêng).
func kiemXFF(reqs []Request) error {
	daDung := map[string]string{}
	for _, r := range reqs {
		var xff []string
		for _, k := range slices.Sorted(maps.Keys(r.Headers)) {
			if strings.EqualFold(k, "X-Forwarded-For") {
				xff = append(xff, r.Headers[k])
			}
		}
		if r.LaGoldenAuthSong() && (len(xff) != 1 || !mauXFFAuth.MatchString(xff[0])) {
			return fmt.Errorf("mục %q: golden sống auth cần đúng một header X-Forwarded-For dạng 10.120.5.<n> (n 1–254), có %q", r.ID, xff)
		}
		if r.KhongXFF() && len(xff) != 0 {
			return fmt.Errorf("mục %q: golden offline auth hậu tố %q không được khai X-Forwarded-For, có %q", r.ID, HauToKhongXFF, xff)
		}
		if r.LaGoldenAuthOffline() && !r.KhongXFF() && (len(xff) != 1 || !mauXFFAuthOff.MatchString(xff[0])) {
			return fmt.Errorf("mục %q: golden offline auth cần đúng một header X-Forwarded-For dạng 10.121.0.<n> (n 1–254), có %q", r.ID, xff)
		}
		for _, v := range xff {
			if !r.LaGoldenAuthSong() && strings.HasPrefix(v, "10.120.5.") {
				return fmt.Errorf("mục %q: X-Forwarded-For %q thuộc dải 10.120.5.0/24 của golden sống auth (id %s* hay path %s)",
					r.ID, v, TienToAuthSong, mauPathAuthSong)
			}
			if !r.LaGoldenAuthOffline() && strings.HasPrefix(v, "10.121.0.") {
				return fmt.Errorf("mục %q: X-Forwarded-For %q thuộc dải 10.121.0.0/24 của golden offline auth (probe %s)", r.ID, v, ProbeAuthOffline)
			}
			if truoc, co := daDung[v]; co {
				return fmt.Errorf("mục %q: X-Forwarded-For %q đã dùng ở mục %q — mỗi mục một IP riêng", r.ID, v, truoc)
			}
			daDung[v] = r.ID
		}
	}
	return nil
}

// Giá trị hợp lệ của Request.ES và Request.Probe (ngoài ""; probe thứ hai,
// ProbeAuthnBlocklist, ở authnprobe.go; probe thứ ba, ProbeAuthOffline, ở
// authoffline.go). Cùng giá trị với ES_HOP_LE, PROBE_HOP_LE của
// scripts/capture-golden.sh.
const (
	ESVCR              = "vcr"
	ESChet             = "chet"
	ProbeSearchOffline = "search-offline"
)

// KhoaRedisDuocKhai: key mà trường `redis` được khai. Chỉ key popular v1
// (S33): suggest và popular đọc nó, Nest ghi nó, và trạng thái của nó lúc chụp
// quyết định response. Cùng chuỗi với redis.Keys.SearchPopularV1() và với
// KHOA_V1 của scripts/capture-golden.sh.
var KhoaRedisDuocKhai = []string{"search:popular:v1:top20"}

// NguonCuaProbe: giá trị Record.Nguon của golden chụp bằng probe p.
func NguonCuaProbe(p string) string { return "probe:p-" + p }

// Giá trị hợp lệ của Request.Auth (ngoài "") mà lượt chụp gắn token của phiên
// login thật. scripts/capture-golden.sh khai cùng hai giá trị này
// (AUTH_HOP_LE); hai giá trị của probe authn-blocklist ở authnprobe.go
// (AUTH_PROBE).
const (
	AuthGolden     = "golden"
	AuthGoldenThua = "golden-thua"
)

// Authorization trả giá trị header Authorization phải gửi cho mục có Auth, với
// token do bên gọi cấp (replay: token tự ký). Mục không có Auth, hoặc Auth lạ,
// là lỗi — bên gọi không được gửi thiếu header rồi đem so với một golden 200.
func (r Request) Authorization(token string) (string, error) {
	switch r.Auth {
	case AuthGolden, AuthGoldenBlocklist, AuthGoldenPhienRong:
		return "Bearer " + token, nil
	case AuthGoldenThua:
		return "Bearer " + token + " thua", nil
	default:
		return "", fmt.Errorf("golden %q: auth %q không dựng được header Authorization", r.ID, r.Auth)
	}
}

// Record là một bản chụp response thô từ NestJS.
type Record struct {
	Request Request `json:"request"`
	Status  int     `json:"status"`
	// Headers đã LOẠI sẵn các header volatile lúc chụp.
	Headers map[string]string `json:"headers"`
	// VolatileHeaders là TÊN các header đã bị loại — giữ lại để biết
	// response có set chúng hay không, và để phía so sánh loại đúng cùng
	// một tập thay vì tự bịa danh sách riêng.
	VolatileHeaders []string `json:"volatileHeaders"`
	// Body là JSON đã parse; nil khi response không phải JSON (lúc đó
	// BodyRaw giữ nguyên văn).
	Body    any     `json:"body"`
	BodyRaw *string `json:"bodyRaw"`
	// Nguon: nơi bản chụp được tạo khi không phải Nest sống (spec SP1 §13.2):
	// NguonCuaProbe(Request.Probe). Rỗng = chụp từ Nest sống.
	Nguon string `json:"nguon"`

	// Bảy trường của golden offline auth (probe auth-offline, spec SP2 §10.2(b),
	// A42, A43; authoffline.go) — dạng của test/shadow/authdiff:
	//   RedisTruoc: dump Redis DB 15 sau các bước dựng (replay nạp lại);
	//   RedisSau: dump sau request đích;
	//   DbTruoc: thao tác DB của bước dựng ("xoaUser <uuid>");
	//   VetRedis: lệnh Redis của request đích, thô (replay so sau ChuanVet);
	//   Audit: dòng platform.audit_logs có correlation_id của request đích;
	//   SetCookie: dòng Set-Cookie đã chuẩn hoá (ChuanSetCookie);
	//   ThanSha256: sha256 thân response thô của Nest (token trùng byte nên thân
	//               Go phải trùng từng byte).
	// Lát 2b (hợp đồng 2b §2 Task 10):
	//   BcryptRounds: BCRYPT_ROUNDS của app lúc chụp (PROBE_BCRYPT_ROUNDS);
	//                 replay đặt cfg.BcryptRounds và cost băm mật khẩu seed theo
	//                 nó; bắt buộc > 0 ở golden login/register;
	//   DbSau: dòng iam.users của email trong thân sau request đích, password ở
	//          dạng MatKhauChuan (authdiff.DocUser).
	RedisTruoc   []authdiff.KhoaRedis   `json:"redisTruoc"`
	RedisSau     []authdiff.KhoaRedis   `json:"redisSau"`
	DbTruoc      []string               `json:"dbTruoc"`
	VetRedis     [][]string             `json:"vetRedis"`
	Audit        []authdiff.DongAudit   `json:"audit"`
	SetCookie    []authdiff.CookieChuan `json:"setCookie"`
	ThanSha256   string                 `json:"thanSha256"`
	BcryptRounds int                    `json:"bcryptRounds"`
	DbSau        []authdiff.DongUser    `json:"dbSau"`
	// DbSauAnDanh (lát 2c): dòng iam.users theo NanNhan sau request đích
	// (mục anonymize; authdiff.DocUserTheoID, có phone, avatar). Login/register
	// dùng DbSau (theo email); anonymize dùng DbSauAnDanh (theo id) vì email
	// nạn nhân đổi sau scrub.
	DbSauAnDanh []authdiff.DongUserAD `json:"dbSauAnDanh"`
}

// Msg trả về trường `msg` của envelope. Lỗi nếu body không phải envelope —
// im lặng trả "" sẽ biến một assertion thành `got == ""` luôn đúng với một
// response rỗng.
func (r Record) Msg() (string, error) {
	obj, ok := r.Body.(map[string]any)
	if !ok {
		return "", fmt.Errorf("golden %q: body không phải object JSON (%T)", r.Request.ID, r.Body)
	}
	msg, ok := obj["msg"].(string)
	if !ok {
		return "", fmt.Errorf("golden %q: body không có trường `msg` dạng chuỗi", r.Request.ID)
	}
	return msg, nil
}

// VolatileSet trả về tập header volatile dạng lower-case để tra nhanh.
func (r Record) VolatileSet() map[string]bool {
	m := make(map[string]bool, len(r.VolatileHeaders))
	for _, h := range r.VolatileHeaders {
		m[strings.ToLower(h)] = true
	}
	return m
}

// ResponsesDir trả về đường dẫn tuyệt đối tới test/golden/responses.
//
// Dùng runtime.Caller thay vì đường dẫn tương đối: package này được import
// từ nhiều thư mục khác nhau (internal/platform/httpx, internal/platform/
// authn, test/integration, test/contract), mỗi nơi có working directory
// riêng khi `go test` chạy, nên "../golden/responses" chỉ đúng ở một chỗ.
func ResponsesDir() string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		panic("golden: không xác định được vị trí package")
	}
	return filepath.Join(filepath.Dir(file), "responses")
}

// Load đọc một bản chụp theo id (tên file không đuôi .json).
func Load(id string) (Record, error) {
	var rec Record
	path := filepath.Join(ResponsesDir(), id+".json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return rec, fmt.Errorf("đọc golden %q: %w (chạy ./scripts/capture-golden.sh?)", id, err)
	}
	if err := json.Unmarshal(raw, &rec); err != nil {
		return rec, fmt.Errorf("golden %q hỏng: %w", id, err)
	}
	if rec.Request.ID != id {
		return rec, fmt.Errorf("golden %q: request.id bên trong là %q — tên file và id đã lệch nhau",
			id, rec.Request.ID)
	}
	return rec, nil
}

// Msg là lối tắt cho trường hợp dùng nhiều nhất: lấy nguyên văn chuỗi `msg`
// mà NestJS trả, để test Go so khớp thay vì gõ lại bằng tay.
func Msg(id string) (string, error) {
	rec, err := Load(id)
	if err != nil {
		return "", err
	}
	return rec.Msg()
}

// FixturesDir trả đường dẫn tuyệt đối tới test/golden/fixtures.
func FixturesDir() string {
	return filepath.Join(filepath.Dir(ResponsesDir()), "fixtures")
}

// BodyNest trả thân response NestJS của golden <id> dưới dạng byte để đưa cho
// differ: bodyRaw nguyên văn nếu thân không phải JSON (vd HEAD: chuỗi rỗng),
// còn không thì JSON của trường body GIỮ ĐÚNG literal số như trong file
// (json.RawMessage, không đi qua float64 như Record.Body) — differ so số theo
// literal (R-41).
func BodyNest(id string) ([]byte, error) {
	raw, err := os.ReadFile(filepath.Join(ResponsesDir(), id+".json"))
	if err != nil {
		return nil, fmt.Errorf("đọc golden %q: %w", id, err)
	}
	var f struct {
		Body    json.RawMessage `json:"body"`
		BodyRaw *string         `json:"bodyRaw"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("golden %q hỏng: %w", id, err)
	}
	if f.BodyRaw != nil {
		return []byte(*f.BodyRaw), nil
	}
	return f.Body, nil
}

// RequestsPath trả đường dẫn tuyệt đối tới test/golden/requests.yaml.
func RequestsPath() string {
	return filepath.Join(filepath.Dir(ResponsesDir()), "requests.yaml")
}

// YeuCauChup đọc test/golden/requests.yaml — danh sách request mà
// scripts/capture-golden.sh chụp — ở chế độ strict (docYeuCauChup).
func YeuCauChup() ([]Request, error) {
	p := RequestsPath()
	raw, err := os.ReadFile(p)
	if err != nil {
		return nil, fmt.Errorf("đọc %s: %w", p, err)
	}
	reqs, err := docYeuCauChup(raw)
	if err != nil {
		return nil, fmt.Errorf("%s hỏng: %w", p, err)
	}
	return reqs, nil
}

// docYeuCauChup đọc nội dung requests.yaml ở chế độ STRICT (KnownFields):
// gõ sai tên trường (vd `fixtures:` thay vì `fixture:`) là lỗi, không phải
// một trường bị bỏ qua im lặng làm mục đó thành "không kèm fixture". File
// không có mục nào cũng là lỗi; phần tử `fixture` sai dạng (kiemFixture),
// trường `auth` sai luật (kiemAuth), `cursorFrom` sai luật (kiemCursorFrom),
// trường `es`/`redis`/`probe` sai luật (kiemTruongSearch), thân sai luật
// (kiemThan), X-Forwarded-For sai luật (kiemXFF), trường của golden offline
// auth sai luật (kiemTruongAuthOffline, kiemYAMLAuthOffline) và id khai hơn một
// lần (golden, chỉ mục fixture và cursorFrom đều tra theo id) cũng vậy.
func docYeuCauChup(raw []byte) ([]Request, error) {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	var reqs []Request
	// io.EOF: file rỗng hoặc chỉ có comment — rơi xuống nhánh không có mục.
	if err := dec.Decode(&reqs); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if len(reqs) == 0 {
		return nil, errors.New("không có mục nào")
	}
	if err := kiemRoleJSONNullTran(raw); err != nil {
		return nil, err
	}
	truoc := map[string]bool{}
	for _, r := range reqs {
		if truoc[r.ID] {
			return nil, fmt.Errorf("mục %q khai hơn một lần", r.ID)
		}
		if err := kiemPath(r); err != nil {
			return nil, fmt.Errorf("mục %q: %w", r.ID, err)
		}
		if err := kiemFixture(r.Fixture); err != nil {
			return nil, fmt.Errorf("mục %q: %w", r.ID, err)
		}
		if err := kiemAuth(r); err != nil {
			return nil, fmt.Errorf("mục %q: %w", r.ID, err)
		}
		if err := kiemCursorFrom(r, truoc); err != nil {
			return nil, fmt.Errorf("mục %q: %w", r.ID, err)
		}
		if err := kiemTruongSearch(r); err != nil {
			return nil, fmt.Errorf("mục %q: %w", r.ID, err)
		}
		if err := kiemThan(r); err != nil {
			return nil, fmt.Errorf("mục %q: %w", r.ID, err)
		}
		if err := r.ChotNB058(); err != nil {
			return nil, fmt.Errorf("mục %q: %w", r.ID, err)
		}
		if err := kiemYAMLAuthOffline(r); err != nil {
			return nil, fmt.Errorf("mục %q: %w", r.ID, err)
		}
		truoc[r.ID] = true
	}
	if err := kiemXFF(reqs); err != nil {
		return nil, err
	}
	return reqs, nil
}

// kiemTruongSearch: luật của `es`, `redis`, `probe` (spec SP1 §13.2) cho MỘT
// request — mục của requests.yaml lẫn request ghi trong golden đã commit.
// Cùng luật với kiem_truong_search của scripts/capture-golden.sh, trừ KIỂU giá
// trị của `redis`: Redis là map[string]string, và yaml.v3 giải một scalar
// không phải chuỗi của requests.yaml thành chuỗi (5 ⇒ "5", true ⇒ "true",
// null ⇒ ""), nên Go nhận mà Python từ chối ("phải là chuỗi"); `redis` không
// phải map hay giá trị là list/map thì yaml.v3 báo lỗi giải mã ngay, trước
// hàm này. Golden đã commit (encoding/json) thì từ chối số, bool, mảng và
// object, nhưng nhận null (thành ""). Script chạy trước khi chụp, nên mục sai
// kiểu không thành golden.
//   - es ∈ {"", "vcr", "chet"}; probe ∈ {"", "search-offline", "authn-blocklist",
//     "auth-offline"};
//   - es "chet" chỉ đi cùng probe search-offline (không làm sập ES dùng chung
//     để chụp Nest sống);
//   - mục có es không kèm special (special không đi qua đường gửi thường);
//   - mục probe search-offline không kèm special, auth, etagFrom, cursorFrom
//     (app offline chỉ dựng lại một request GET/HEAD công khai);
//   - mục probe authn-blocklist theo luật của kiemProbeAuthn (authnprobe.go);
//   - dongHo, hangDoi, truoc, token và id tiền tố auth-off- theo luật của
//     kiemTruongAuthOffline (authoffline.go);
//   - redis không rỗng khi đã khai, chỉ có key trong KhoaRedisDuocKhai;
//   - mục special tb-het theo luật của kiemTbHet (tbhet.go).
func kiemTruongSearch(r Request) error {
	switch r.ES {
	case "", ESVCR, ESChet:
	default:
		return fmt.Errorf(`es %q không hợp lệ: muốn %q hoặc %q (hoặc bỏ trống)`, r.ES, ESVCR, ESChet)
	}
	switch r.Probe {
	case "", ProbeSearchOffline, ProbeAuthnBlocklist, ProbeAuthOffline:
	default:
		return fmt.Errorf(`probe %q không hợp lệ: muốn %q, %q hoặc %q (hoặc bỏ trống)`, r.Probe, ProbeSearchOffline,
			ProbeAuthnBlocklist, ProbeAuthOffline)
	}
	if r.ES == ESChet && r.Probe != ProbeSearchOffline {
		return fmt.Errorf(`es %q chỉ đi cùng probe %q: nhánh ES sập chỉ chụp được từ app Nest offline`, ESChet, ProbeSearchOffline)
	}
	if err := kiemTruongAuthOffline(r); err != nil || r.Probe == ProbeAuthOffline {
		return err
	}
	if r.Probe == ProbeAuthnBlocklist {
		return kiemProbeAuthn(r)
	}
	if r.ES != "" && r.Special != "" {
		return fmt.Errorf("es %q: không được kèm special %q", r.ES, r.Special)
	}
	if r.Probe == ProbeSearchOffline {
		for _, c := range []struct{ ten, gt string }{
			{"special", r.Special}, {"auth", r.Auth}, {"etagFrom", r.EtagFrom}, {"cursorFrom", r.CursorFrom},
		} {
			if c.gt != "" {
				return fmt.Errorf("probe %q: không được kèm %s %q", r.Probe, c.ten, c.gt)
			}
		}
	}
	if r.Redis != nil && len(r.Redis) == 0 {
		return errors.New("redis rỗng: bỏ trường đi, hoặc khai giá trị của key")
	}
	for _, k := range slices.Sorted(maps.Keys(r.Redis)) {
		if !slices.Contains(KhoaRedisDuocKhai, k) {
			return fmt.Errorf("redis: key %q không được khai — chỉ nhận %q", k, KhoaRedisDuocKhai)
		}
	}
	if r.Special == SpecialTbHet {
		return kiemTbHet(r)
	}
	return nil
}

// laPathSearch: path (bỏ query) là /api/v1/search hoặc nằm dưới
// /api/v1/search/ — ba route search công khai của lát 1d (so đúng chữ như
// router Go; biến thể viết hoa rơi về Nest, ID-003).
func laPathSearch(p string) bool {
	if i := strings.IndexByte(p, '?'); i >= 0 {
		p = p[:i]
	}
	return p == "/api/v1/search" || strings.HasPrefix(p, "/api/v1/search/")
}

// LaGoldenSearch: golden của route search (spec SP1 §13.2) — replay dọn
// trạng thái Redis của search trước và sau nó, và dựng client ES theo `es`.
func (r Request) LaGoldenSearch() bool {
	return r.ES != "" || len(r.Redis) > 0 || r.Probe == ProbeSearchOffline || laPathSearch(r.Path)
}

// ReplayOCmdAPI: golden được replay ở cmd/api/golden_fixture_test.go (router
// THẬT trên DB trắng + fixture, Redis thật, ES giả) chứ không ở test/contract:
//   - có fixture (spec SP1 §10.1);
//   - có es (S34): dữ liệu route đọc là cặp VCR hoặc ES sập, không phải ES dev;
//   - là golden search không special: route search không đọc bảng PG nào
//     ngoài fixture đã khai (suggest không đọc bảng nào), nên chạy được trên DB
//     trắng; ma trận 400 của suggest không gọi ES nên không có es;
//   - là golden search special tb-het (tbhet.go): replay làm cạn bucket bằng
//     HSET rồi gửi MỘT request — special khác vẫn không replay được;
//   - là golden probe authn-blocklist (authnprobe.go, spec SP2 §11.1): 401 của
//     guard trước mọi truy vấn, replay trên DB trắng với phiên tạm theo `auth`;
//   - là golden sống auth (LaGoldenAuthSong, spec SP2 §10.2(a), §12.5.2): key
//     RateLimit, TokenBucket login theo X-Forwarded-For của golden và phiên tạm
//     của `auth: golden` phải nằm trên Redis DB 15 của replay, không trên Redis
//     mà GO_UPSTREAM dùng chung với Nest; auth-register-409 cần database test
//     có user_049900 (auth-seed.sql).
//
// Golden offline auth (LaGoldenAuthOffline, spec SP2 §10.2(b)) KHÔNG thuộc
// nhóm này: replay riêng ở cmd/api/golden_auth_test.go (database test +
// auth-seed.sql, Redis DB 15 nạp redisTruoc, đồng hồ và hàng đợi của golden),
// test/contract bỏ qua tường minh.
func (r Request) ReplayOCmdAPI() bool {
	if len(r.Fixture) > 0 || r.ES != "" || r.Probe == ProbeAuthnBlocklist || r.LaGoldenAuthSong() {
		return true
	}
	return (r.Special == "" || r.Special == SpecialTbHet) && laPathSearch(r.Path)
}

// kiemAuth: luật của trường `auth` và chốt chống rò token (spec SP1 §11.6), cho
// MỘT request — mục của requests.yaml (docYeuCauChup) lẫn request ghi trong
// golden đã commit (TestGolden_KhongGoldenNaoRoToken):
//   - auth ∈ {"", "golden", "golden-thua", "golden-blocklist", "golden-phien-rong"};
//   - "golden-blocklist", "golden-phien-rong" chỉ đi cùng probe authn-blocklist
//     (trạng thái phiên do probe dựng, không do login thật);
//   - mục có auth thì không kèm special (special tự login theo cách riêng), và
//     headers không có key Authorization (mọi hoa/thường): header đó do
//     capture/replay dựng từ auth, khai tay là hai nguồn cho một header;
//   - mục không có auth vẫn được khai Authorization rác (ca 401), nhưng giá
//     trị khớp `^Bearer eyJ` là dạng của một JWT thật — không được vào git;
//   - header Cookie (mọi hoa/thường) chứa "eyJ" bị từ chối như Authorization
//     (spec SP2 §10.2(a)): golden sống chỉ mang cookie GIẢ (refreshToken=abc…);
//   - header Cookie hay X-XSRF-TOKEN chứa một dãy đúng 64 hex thường (dạng
//     XSRF-TOKEN do server phát, csrf.service.ts:13) bị từ chối: cặp CSRF của
//     golden là cặp giả cố định khai trong requests.yaml (hợp đồng 2a Task 10).
func kiemAuth(r Request) error {
	switch r.Auth {
	case "", AuthGolden, AuthGoldenThua, AuthGoldenBlocklist, AuthGoldenPhienRong:
	default:
		return fmt.Errorf(`auth %q không hợp lệ: muốn một trong %q (hoặc bỏ trống)`, r.Auth,
			[]string{AuthGolden, AuthGoldenThua, AuthGoldenBlocklist, AuthGoldenPhienRong})
	}
	if PhienProbeAuthn(r.Auth) && r.Probe != ProbeAuthnBlocklist {
		return fmt.Errorf("auth %q chỉ đi cùng probe %q: trạng thái phiên đó không dựng được trên Nest sống", r.Auth, ProbeAuthnBlocklist)
	}
	for k, v := range r.Headers {
		if strings.EqualFold(k, "Cookie") && strings.Contains(v, "eyJ") {
			return errors.New("header Cookie có dạng token thật (eyJ) — token không được nằm trong requests.yaml hay golden; cookie của golden sống là cookie giả")
		}
		if (strings.EqualFold(k, "Cookie") || strings.EqualFold(k, "X-XSRF-TOKEN")) && mauXSRFThat.MatchString(v) {
			return fmt.Errorf("header %s có dãy 64 hex thường (dạng XSRF-TOKEN do server phát) — dùng cặp CSRF giả cố định của requests.yaml", k)
		}
		if !strings.EqualFold(k, "Authorization") {
			continue
		}
		if r.Auth != "" {
			return fmt.Errorf("auth %q: không được tự khai header Authorization — capture và replay dựng header đó từ auth", r.Auth)
		}
		if mauBearerThat.MatchString(v) {
			return errors.New("header Authorization có dạng token thật (^Bearer eyJ) — token không được nằm trong requests.yaml hay golden; mục cần token thì khai `auth: golden`")
		}
	}
	if r.Auth != "" && r.Special != "" {
		return fmt.Errorf("auth %q: không được kèm special %q", r.Auth, r.Special)
	}
	return nil
}

// mauBearerThat: header Authorization mang một JWT (mọi JWT bắt đầu bằng
// base64url của `{"`, tức "eyJ").
var mauBearerThat = regexp.MustCompile(`^Bearer eyJ`)

// mauXSRFThat: một dãy đúng 64 hex thường, không dính hex khác ở hai đầu —
// dạng randomBytes(32).toString('hex') của XSRF-TOKEN do Nest phát. Cùng biểu
// thức với MAU_XSRF_THAT của scripts/capture-golden.sh.
var mauXSRFThat = regexp.MustCompile(`(^|[^0-9a-f])[0-9a-f]{64}([^0-9a-f]|$)`)

// mauJWT: một JWT ba phần, ở bất kỳ đâu trong file.
var mauJWT = regexp.MustCompile(`eyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`)

// kiemRoToken kiểm NỘI DUNG THÔ của một file: không được chứa chuỗi dạng JWT
// ở bất kỳ đâu (header request, thân response, cookie, note, comment YAML,
// literal trong .sql). Rộng hơn kiemAuth rất nhiều — kiemAuth chỉ nhìn
// headers.Authorization bằng regex NEO `^Bearer eyJ`, nên chính ba dạng
// header mà lát 1b.2 ghi lại đều lọt: "Bearer␠␠eyJ…" (hai dấu cách), "bearer
// eyJ…", "Bearer\teyJ…"; Cookie, body, note và comment thì không được nhìn
// tới lần nào (M0). Vì vậy nó chạy trên CẢ requests.yaml và fixtures/*.sql,
// không chỉ responses/*.json.
func kiemRoToken(raw []byte) error {
	if m := mauJWT.FindIndex(raw); m != nil {
		return fmt.Errorf("file chứa chuỗi dạng JWT ở byte %d — token thật không được vào git "+
			"(chụp lại bằng scripts/capture-golden.sh; mục cần token thì khai `auth: golden`)", m[0])
	}
	return nil
}

// Ba biểu thức tách một phần tử của Request.Fixture. CÙNG biểu thức với MAU,
// MAU_SAP, MAU_SAP_SAI trong scripts/dump-fixture.sh.
//
// mauFixture: "<schema.bảng>" hoặc "<schema.bảng> WHERE <phần sau>".
//
// mauSapFixture áp lên <phần sau>: "<điều kiện> ORDER BY <định danh>[,
// <định danh>…]". Danh sách định danh không có chữ hoa và chỉ có dấu cách sau
// dấu phẩy, nên cách tách là duy nhất: " ORDER BY " CUỐI CÙNG mà phần còn lại,
// tới hết chuỗi, là một danh sách định danh. ORDER BY trong subquery của điều
// kiện kết thúc bằng ")" nên không bao giờ bị coi là phần sắp.
//
// mauSapSaiFixture áp lên <phần sau> khi mauSapFixture KHÔNG khớp: còn một
// "order by" (mọi hoa/thường) mà sau nó không có ngoặc nào — tức một ORDER BY ở
// đuôi, ngoài mọi subquery, nhưng viết sai dạng (DESC, chữ hoa, thiếu dấu cách
// sau phẩy…). Để lọt thì nó thành một phần của điều kiện WHERE và chỉ vỡ thành
// lỗi cú pháp SQL giữa một lượt chụp. Giới hạn: ORDER BY ở đuôi mà có ngoặc
// (biểu thức như lower(name)) thì biểu thức chính quy không phân biệt được với
// subquery; nó vẫn đi vào điều kiện WHERE và Postgres báo lỗi cú pháp lúc dump.
var (
	mauFixture       = regexp.MustCompile(`^([a-z_][a-z0-9_]*)\.([a-z_][a-z0-9_]*)( WHERE (.+))?$`)
	mauSapFixture    = regexp.MustCompile(`^(.+) ORDER BY ([a-z_][a-z0-9_]*(, [a-z_][a-z0-9_]*)*)$`)
	mauSapSaiFixture = regexp.MustCompile(`(^|[[:space:]])[Oo][Rr][Dd][Ee][Rr][[:space:]]+[Bb][Yy]([[:space:]][^()]*)?$`)
)

// tachFixture tách một phần tử fixture: bang là "<schema.bảng>", dk là điều
// kiện WHERE ("" với dạng nguyên bảng), sap là danh sách định danh của ORDER BY
// (nil khi không khai — dump-fixture.sh khi đó sắp theo khoá chính).
func tachFixture(f string) (bang, dk string, sap []string, err error) {
	m := mauFixture.FindStringSubmatch(f)
	if m == nil || strings.ContainsAny(f, "\r\n") {
		return "", "", nil, fmt.Errorf(`fixture %q sai dạng: muốn "<schema.bảng>", "<schema.bảng> WHERE <điều kiện>" hoặc `+
			`"<schema.bảng> WHERE <điều kiện> ORDER BY <định danh>[, <định danh>…]", một dòng`, f)
	}
	bang = m[1] + "." + m[2]
	if m[3] == "" {
		return bang, "", nil, nil
	}
	dk = m[4]
	if s := mauSapFixture.FindStringSubmatch(dk); s != nil {
		dk, sap = s[1], strings.Split(s[2], ", ")
	} else if mauSapSaiFixture.MatchString(dk) {
		return "", "", nil, fmt.Errorf(`fixture %q: ORDER BY sai dạng: muốn " ORDER BY <định danh>[, <định danh>…]" ở cuối, `+
			`định danh dạng [a-z_][a-z0-9_]*, cách nhau bằng ", " (không ASC/DESC, không biểu thức)`, f)
	}
	if strings.TrimSpace(dk) == "" {
		return "", "", nil, fmt.Errorf("fixture %q: điều kiện WHERE rỗng", f)
	}
	if strings.Contains(dk, ";") {
		return "", "", nil, fmt.Errorf("fixture %q: điều kiện không được chứa ';'", f)
	}
	return bang, dk, sap, nil
}

// kiemFixture kiểm các phần tử fixture của một mục theo đúng luật mà
// scripts/dump-fixture.sh áp khi chụp, để lỗi hiện ngay ở `make test` thay vì
// giữa một lượt chụp golden:
//   - đúng dạng (tachFixture), trên một dòng;
//   - điều kiện WHERE không rỗng và không có ";" (mỗi phần tử một SELECT);
//   - ORDER BY, nếu có, là danh sách định danh ở cuối phần tử;
//   - mỗi bảng khai một lần (hai lần là trùng dòng, nạp vỡ khoá chính).
func kiemFixture(ds []string) error {
	daKhai := map[string]bool{}
	for _, f := range ds {
		bang, _, _, err := tachFixture(f)
		if err != nil {
			return err
		}
		if daKhai[bang] {
			return fmt.Errorf("fixture: bảng %s khai hơn một lần — gộp điều kiện bằng OR", bang)
		}
		daKhai[bang] = true
	}
	return nil
}

// IDs liệt kê mọi golden hiện có, đã sắp xếp.
func IDs() ([]string, error) {
	entries, err := os.ReadDir(ResponsesDir())
	if err != nil {
		return nil, fmt.Errorf("đọc %s: %w", ResponsesDir(), err)
	}
	var ids []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		ids = append(ids, strings.TrimSuffix(e.Name(), ".json"))
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("không có golden nào trong %s", ResponsesDir())
	}
	sort.Strings(ids)
	return ids, nil
}

// ChotNB058: chốt ca treo NB-058 (authdiff.ChotThanNB058) trên thân và header
// của mục — thân nén hay mã hoá được giải như body-parser của Nest trước khi
// quét (T8-1, T9-3 của review lát 2c).
func (r Request) ChotNB058() error {
	than, err := r.ThanByte()
	if err != nil {
		return err
	}
	h := make(map[string][]string, len(r.Headers))
	for k, v := range r.Headers {
		h[k] = append(h[k], v)
	}
	return authdiff.ChotThanNB058(than, h)
}
