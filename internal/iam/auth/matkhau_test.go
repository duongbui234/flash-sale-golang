package auth

// Test của matkhau.go (-short, không hạ tầng). Giá trị kỳ vọng đọc từ
// testdata/bcrypt-node.jsonl do scripts/probe/p-bcrypt.mjs sinh (bcrypt 6.0.0
// native của repo NestJS, Node v24.15.0, chạy offline), không chép tay. Sinh
// lại (tất định: muối cố định theo id):
//
//	node scripts/probe/p-bcrypt.mjs > internal/iam/auth/testdata/bcrypt-node.jsonl
//
// Quy ước an toàn (spec SP2 §12, hợp đồng 2b §0): file này không chứa chuỗi
// hash bcrypt liền (tiền tố dựng bằng ghép chuỗi) và không in hash nào ra log —
// thông báo lỗi chỉ nêu id ca.

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const fileCorpusBcrypt = "testdata/bcrypt-node.jsonl"

// dauCorpusBcrypt là dòng đầu bắt buộc của corpus (hợp đồng 2b "Cách viết
// phần plan").
const dauCorpusBcrypt = `{"_dau":{"node":"v24.15.0","script":"scripts/probe/p-bcrypt.mjs","ghiChu":"Sinh từ Node — KHÔNG sửa tay"}}`

// mauHashBcrypt: chuỗi hash bcrypt liền ("$2" + chữ phụ + "$" + hai số + "$"),
// dựng bằng ghép để file này không khớp chính nó.
var mauHashBcrypt = regexp.MustCompile(`\$2[aby]` + `\$[0-9]{2}\$`)

// caBcrypt là một dòng corpus: hash Node của MatKhau ở Cost với muối của ID,
// tách trường (hợp đồng 2b §2 Task 5). Ca biến thể thêm BienThe (phép đổi
// chuỗi hash, apBienTheBcrypt) và KhopNode = bcrypt.compare của Node trên
// chuỗi đã đổi. Ca biên (đợt sửa cuối, T5-1) thêm SoKhac: mật khẩu khác và
// bcrypt.compare của Node với hash của ca — MatKhau ngoài lớp của DTO (đa
// byte cắt ở byte 72, NUL giữa chuỗi), khoá luật "cắt theo byte UTF-8" của
// catMatKhau ở hai phía.
type caBcrypt struct {
	ID       string         `json:"id"`
	MatKhau  string         `json:"matKhau"`
	PhienBan string         `json:"phienBan"`
	Cost     int            `json:"cost"`
	Muoi22   string         `json:"muoi22"`
	Bam31    string         `json:"bam31"`
	BienThe  string         `json:"bienThe,omitempty"`
	KhopNode *bool          `json:"khopNode,omitempty"`
	SoKhac   []soKhacBcrypt `json:"soKhac,omitempty"`
}

// soKhacBcrypt: một mật khẩu khác và kết quả bcrypt.compare(MatKhau, hash của
// ca) của Node.
type soKhacBcrypt struct {
	MatKhau string `json:"matKhau"`
	Khop    bool   `json:"khop"`
}

// caBienBcrypt: id các ca biên mà corpus phải có.
var caBienBcrypt = []string{"cost4-bien72-giua-rune", "cost4-nul-giua"}

// hashTuCaBcrypt ghép lại chuỗi hash: "$" + phienBan + "$" + cost hai chữ số +
// "$" + muoi22 + bam31.
func hashTuCaBcrypt(c caBcrypt) string {
	return "$" + c.PhienBan + "$" + fmt.Sprintf("%02d", c.Cost) + "$" + c.Muoi22 + c.Bam31
}

// docCorpusBcrypt kiểm dòng đầu rồi giải từng dòng, từ chối trường lạ (probe
// và test lệch nhau thì đỏ ngay).
func docCorpusBcrypt(t *testing.T) []caBcrypt {
	t.Helper()
	b, err := os.ReadFile(fileCorpusBcrypt)
	if err != nil {
		t.Fatalf("đọc corpus: %v (sinh bằng: node scripts/probe/p-bcrypt.mjs > internal/iam/auth/%s)", err, fileCorpusBcrypt)
	}
	dong := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	if dong[0] != dauCorpusBcrypt {
		t.Fatalf("dòng đầu corpus khác dòng _dau của p-bcrypt.mjs")
	}
	var ca []caBcrypt
	for i, d := range dong[1:] {
		var c caBcrypt
		dec := json.NewDecoder(bytes.NewReader([]byte(d)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&c); err != nil {
			t.Fatalf("dòng %d của corpus: %v", i+2, err)
		}
		ca = append(ca, c)
	}
	return ca
}

// dummyNestBcrypt dựng lại DUMMY_HASH của Nest (auth.service.ts:15; 55 ký tự,
// không phải hash hợp lệ) theo đúng công thức của p-bcrypt.mjs (probe kiểm
// công thức đó trùng hằng trong dist).
func dummyNestBcrypt() string {
	return "$" + "2b" + "$" + "12" + "$" + "invalidhashfortimingprotection" + strings.Repeat("X", 18)
}

// bangMaBcrypt: bảng mã base64 của bcrypt (bcrypt.cc Base64Code).
const bangMaBcrypt = "./ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"

// apBienTheBcrypt là phép đổi chuỗi hash của ca biến thể, y hệt bienThe của
// p-bcrypt.mjs.
func apBienTheBcrypt(t *testing.T, ten, h string) string {
	t.Helper()
	switch ten {
	case "phien-ban-2a":
		return "$2a$" + h[4:]
	case "phien-ban-2y":
		return "$2y$" + h[4:]
	case "them-duoi":
		return h + "x"
	case "cat-cuoi":
		return h[:len(h)-1]
	case "muoi-khong-chuan":
		return h[:28] + string(bangMaBcrypt[strings.IndexByte(bangMaBcrypt, h[28])+1]) + h[29:]
	case "cost-dau-cong":
		return h[:4] + "+" + h[5:]
	case "thay-rong":
		return ""
	case "thay-anonymized":
		return "__anonymized__"
	case "thay-seed-giu-cho":
		return "!seed-s" + strings.Repeat("x", 19)
	case "thay-khong-phai-bcrypt":
		return "khong-phai-bcrypt"
	case "thay-dummy-nest":
		return dummyNestBcrypt()
	}
	t.Fatalf("bienThe lạ %q", ten)
	return ""
}

// catMatKhau71: 71 ký tự đầu; mật khẩu ngắn hơn 72 ký tự thì bỏ ký tự cuối
// (như khop71 của p-bcrypt.mjs).
func catMatKhau71(pw string) string {
	return pw[:min(71, len(pw)-1)]
}

// tienToBcrypt: "$2b$" + cost hai chữ số + "$".
func tienToBcrypt(cost int) string {
	return "$" + "2b" + "$" + fmt.Sprintf("%02d", cost) + "$"
}

var (
	onceDummyThu   sync.Once
	giaTriDummyThu string
	loiDummyThu    error
)

// dummyThu trả hash dummy cost 4 (sinhDummy(4)), sinh một lần mỗi tiến trình
// test: hợp lệ như SinhDummy nhưng nhanh. Test login/register của package
// (Task 7, 8) dùng cho Deps.DummyBcrypt. Không ghi vào repo, không in ra log.
func dummyThu(t testing.TB) string {
	t.Helper()
	onceDummyThu.Do(func() { giaTriDummyThu, loiDummyThu = sinhDummy(4) })
	if loiDummyThu != nil {
		t.Fatalf("sinhDummy(4): %v", loiDummyThu)
	}
	return giaTriDummyThu
}

// TestCorpusBcrypt_DauVaPhuLop: corpus có dòng _dau, đủ mười ca gốc (dài 8,
// 71, 72, 73, 100; cost 4, 10), đủ mười một biến thể, đủ ca biên
// (caBienBcrypt), muối là 16 byte đầu sha256(id) (tất định), mật khẩu ASCII
// trong lớp của RegisterDto (trừ ca biên), và không dòng nào chứa chuỗi hash
// liền.
func TestCorpusBcrypt_DauVaPhuLop(t *testing.T) {
	ca := docCorpusBcrypt(t)
	tho, err := os.ReadFile(fileCorpusBcrypt)
	if err != nil {
		t.Fatal(err)
	}
	if mauHashBcrypt.Match(tho) {
		t.Errorf("corpus chứa chuỗi hash bcrypt liền")
	}
	lopDTO := regexp.MustCompile(`^[A-Za-z0-9@$!%*?&]+$`)
	coChu := regexp.MustCompile(`[A-Za-z]`)
	coSo := regexp.MustCompile(`[0-9]`)
	goc := map[string]caBcrypt{}
	bienThe := map[string]int{}
	bien := map[string]bool{}
	for _, c := range ca {
		tong := sha256.Sum256([]byte(c.ID))
		if c.Muoi22 != maBcrypt.EncodeToString(tong[:16]) {
			t.Errorf("%s: muoi22 không phải 16 byte đầu sha256(id)", c.ID)
		}
		if c.PhienBan != "2b" || len(c.Muoi22) != 22 || len(c.Bam31) != 31 {
			t.Errorf("%s: phienBan/muoi22/bam31 sai dạng", c.ID)
		}
		if (c.BienThe == "") != (c.KhopNode == nil) {
			t.Errorf("%s: bienThe và khopNode phải cùng có hay cùng vắng", c.ID)
		}
		if c.SoKhac != nil {
			if c.BienThe != "" || len(c.SoKhac) == 0 {
				t.Errorf("%s: ca biên phải có soKhac, không bienThe", c.ID)
			}
			bien[c.ID] = true
			continue
		}
		if !lopDTO.MatchString(c.MatKhau) || !coChu.MatchString(c.MatKhau) || !coSo.MatchString(c.MatKhau) {
			t.Errorf("%s: mật khẩu thử không thuộc lớp của RegisterDto", c.ID)
		}
		if c.BienThe == "" {
			goc[c.ID] = c
		} else {
			bienThe[c.BienThe]++
		}
	}
	for _, id := range caBienBcrypt {
		if !bien[id] {
			t.Errorf("thiếu ca biên %s", id)
		}
	}
	if len(bien) != len(caBienBcrypt) {
		t.Errorf("có %d ca biên, muốn %d", len(bien), len(caBienBcrypt))
	}
	for _, cost := range []int{4, 10} {
		for _, n := range []int{8, 71, 72, 73, 100} {
			id := fmt.Sprintf("cost%d-dai%d", cost, n)
			c, co := goc[id]
			if !co || c.Cost != cost || len(c.MatKhau) != n {
				t.Errorf("thiếu ca gốc %s (cost %d, mật khẩu dài %d)", id, cost, n)
			}
		}
	}
	for _, ten := range []string{"phien-ban-2a", "phien-ban-2y", "them-duoi", "cat-cuoi", "muoi-khong-chuan",
		"cost-dau-cong", "thay-rong", "thay-anonymized", "thay-seed-giu-cho", "thay-khong-phai-bcrypt",
		"thay-dummy-nest"} {
		if bienThe[ten] == 0 {
			t.Errorf("thiếu biến thể %s", ten)
		}
	}
	if len(goc) != 10 {
		t.Errorf("có %d ca gốc, muốn 10", len(goc))
	}
}

// TestKhopMatKhau_HashNode: hash do bcrypt của Node băm (chữ phụ 2b, cost 4 và
// 10) khớp mật khẩu của nó; mật khẩu từ 72 ký tự trở lên khớp 72 ký tự đầu
// (kể cả đuôi khác), không khớp 71 ký tự đầu; mật khẩu ngắn hơn không khớp
// khi bỏ ký tự cuối hay thêm ký tự (spec §6.1, Node offline mục 4 đầu §12).
func TestKhopMatKhau_HashNode(t *testing.T) {
	soCa := 0
	for _, c := range docCorpusBcrypt(t) {
		if c.BienThe != "" || c.SoKhac != nil {
			continue
		}
		soCa++
		h := hashTuCaBcrypt(c)
		if !laHashBcryptChuan(h) {
			t.Errorf("%s: hash Node không qua laHashBcryptChuan", c.ID)
		}
		if cost, err := bcrypt.Cost([]byte(h)); err != nil || cost != c.Cost {
			t.Errorf("%s: bcrypt.Cost = %d, %v; muốn %d", c.ID, cost, err, c.Cost)
		}
		if !khopMatKhau(h, c.MatKhau) {
			t.Errorf("%s: không khớp mật khẩu của nó", c.ID)
		}
		if !khopMatKhau(h, c.MatKhau[:min(72, len(c.MatKhau))]) {
			t.Errorf("%s: không khớp 72 ký tự đầu", c.ID)
		}
		if khopMatKhau(h, catMatKhau71(c.MatKhau)) {
			t.Errorf("%s: khớp 71 ký tự đầu (hay mật khẩu bỏ ký tự cuối)", c.ID)
		}
		dai := len(c.MatKhau) >= 72
		if khopMatKhau(h, c.MatKhau+"x") != dai {
			t.Errorf("%s: mật khẩu thêm một ký tự: khớp = %v, muốn %v", c.ID, !dai, dai)
		}
		if dai && !khopMatKhau(h, c.MatKhau[:72]+"Zz9") {
			t.Errorf("%s: 72 ký tự đầu + đuôi khác không khớp", c.ID)
		}
	}
	if soCa != 10 {
		t.Fatalf("so %d ca gốc, muốn 10", soCa)
	}
}

// TestKhopMatKhau_BienTheNhuNode: hash đổi theo mười một phép của corpus cho
// cùng kết quả với bcrypt.compare của Node — chỉ "$2a$" còn khớp; chữ phụ lạ,
// ký tự thừa hay thiếu ở cuối, muối không chuẩn, cost "+4", chuỗi rỗng,
// "__anonymized__", hash giữ chỗ, DUMMY_HASH của Nest đều không khớp.
func TestKhopMatKhau_BienTheNhuNode(t *testing.T) {
	soCa := 0
	for _, c := range docCorpusBcrypt(t) {
		if c.BienThe == "" {
			continue
		}
		soCa++
		h := apBienTheBcrypt(t, c.BienThe, hashTuCaBcrypt(c))
		if got := khopMatKhau(h, c.MatKhau); got != *c.KhopNode {
			t.Errorf("%s: khopMatKhau = %v, Node = %v", c.ID, got, *c.KhopNode)
		}
	}
	if soCa != 17 {
		t.Fatalf("so %d ca biến thể, muốn 17", soCa)
	}
}

// TestKhopMatKhau_CaBienNhuNode (T5-1): mật khẩu ngoài lớp của DTO — đa byte
// vắt qua byte 72, NUL giữa chuỗi. Hash Node khớp mật khẩu của nó, và mọi
// mật khẩu khác cho đúng kết quả bcrypt.compare của Node: cắt ở byte 72 kể cả
// giữa một rune (é và è cùng byte đầu C3 ⇒ khớp; ā bắt đầu bằng C4 ⇒ không),
// NUL không cắt chuỗi (tiền tố trước NUL không khớp). Hash Go (bamMatKhau)
// cho cùng các kết quả đó.
func TestKhopMatKhau_CaBienNhuNode(t *testing.T) {
	soCa := 0
	for _, c := range docCorpusBcrypt(t) {
		if c.SoKhac == nil {
			continue
		}
		soCa++
		h := hashTuCaBcrypt(c)
		if !khopMatKhau(h, c.MatKhau) {
			t.Errorf("%s: hash Node không khớp mật khẩu của nó", c.ID)
		}
		hGo, err := bamMatKhau(c.MatKhau, c.Cost)
		if err != nil {
			t.Fatalf("%s: bamMatKhau: %v", c.ID, err)
		}
		if !khopMatKhau(hGo, c.MatKhau) {
			t.Errorf("%s: hash Go không khớp mật khẩu của nó", c.ID)
		}
		for i, k := range c.SoKhac {
			if got := khopMatKhau(h, k.MatKhau); got != k.Khop {
				t.Errorf("%s soKhac[%d]: khopMatKhau(hash Node) = %v, Node = %v", c.ID, i, got, k.Khop)
			}
			if got := khopMatKhau(hGo, k.MatKhau); got != k.Khop {
				t.Errorf("%s soKhac[%d]: khopMatKhau(hash Go) = %v, Node = %v", c.ID, i, got, k.Khop)
			}
		}
	}
	if soCa != len(caBienBcrypt) {
		t.Fatalf("so %d ca biên, muốn %d", soCa, len(caBienBcrypt))
	}
}

// TestBamMatKhau_TienTo2bVaCat72: hash Go có tiền tố "$2b$" + cost + "$", dài
// 60, muối chuẩn, khớp mật khẩu, khớp 72 ký tự đầu, không khớp 71 ký tự đầu;
// chỉ chữ phụ đổi (bản "$2a$" vẫn đúng với x/crypto). Mật khẩu dài hơn 72 byte:
// x/crypto từ chối thẳng (ErrPasswordTooLong), bamMatKhau cắt như Node.
func TestBamMatKhau_TienTo2bVaCat72(t *testing.T) {
	for _, c := range docCorpusBcrypt(t) {
		if c.BienThe != "" {
			continue
		}
		h, err := bamMatKhau(c.MatKhau, c.Cost)
		if err != nil {
			t.Fatalf("%s: bamMatKhau: %v", c.ID, err)
		}
		if len(h) != 60 || !strings.HasPrefix(h, tienToBcrypt(c.Cost)) || !laHashBcryptChuan(h) {
			t.Errorf("%s: hash Go sai dạng (dài %d)", c.ID, len(h))
		}
		if cost, err := bcrypt.Cost([]byte(h)); err != nil || cost != c.Cost {
			t.Errorf("%s: bcrypt.Cost = %d, %v; muốn %d", c.ID, cost, err, c.Cost)
		}
		if !khopMatKhau(h, c.MatKhau) || !khopMatKhau(h, c.MatKhau[:min(72, len(c.MatKhau))]) {
			t.Errorf("%s: hash Go không khớp mật khẩu hay 72 ký tự đầu", c.ID)
		}
		if khopMatKhau(h, catMatKhau71(c.MatKhau)) {
			t.Errorf("%s: hash Go khớp 71 ký tự đầu (hay mật khẩu bỏ ký tự cuối)", c.ID)
		}
		if err := bcrypt.CompareHashAndPassword([]byte("$2a$"+h[4:]), []byte(catMatKhau(c.MatKhau))); err != nil {
			t.Errorf("%s: bản chữ phụ 2a không khớp: %v", c.ID, err)
		}
		if len(c.MatKhau) > 72 {
			if _, err := bcrypt.GenerateFromPassword([]byte(c.MatKhau), bcrypt.MinCost); !errors.Is(err, bcrypt.ErrPasswordTooLong) {
				t.Errorf("%s: x/crypto với mật khẩu dài %d: %v, muốn ErrPasswordTooLong", c.ID, len(c.MatKhau), err)
			}
		}
	}
}

// TestBamMatKhau_CostNgoaiKhoang_Loi: cost ngoài [4, 31] là lỗi nối dây —
// không để x/crypto tự đổi cost dưới 4 thành 10.
func TestBamMatKhau_CostNgoaiKhoang_Loi(t *testing.T) {
	for _, cost := range []int{-1, 0, 3, 32} {
		var loiCost bcrypt.InvalidCostError
		if h, err := bamMatKhau("Abcdefg1", cost); !errors.As(err, &loiCost) || h != "" {
			t.Errorf("cost %d: err = %v, muốn InvalidCostError và hash rỗng", cost, err)
		}
	}
}

// TestDummy_Cost12HopLe (NB-040): SinhDummy ra hash hợp lệ 60 ký tự, chữ phụ
// 2b, cost 12 (cố định, không theo BCRYPT_ROUNDS), muối chuẩn; so với nó
// chạy đủ cost rồi trả ErrMismatchedHashAndPassword — khác DUMMY_HASH 55 ký tự
// của Nest mà x/crypto trả ErrHashTooShort ngay. Hai lần sinh khác nhau
// (32 byte crypto/rand).
func TestDummy_Cost12HopLe(t *testing.T) {
	d, err := SinhDummy()
	if err != nil {
		t.Fatalf("SinhDummy: %v", err)
	}
	if len(d) != 60 || !strings.HasPrefix(d, tienToBcrypt(12)) || !laHashBcryptChuan(d) {
		t.Fatalf("dummy sai dạng (dài %d)", len(d))
	}
	if cost, err := bcrypt.Cost([]byte(d)); err != nil || cost != 12 {
		t.Errorf("bcrypt.Cost(dummy) = %d, %v; muốn 12", cost, err)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(d), []byte("Abcdefg1")); !errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
		t.Errorf("so với dummy: %v, muốn ErrMismatchedHashAndPassword (đã chạy đủ cost)", err)
	}
	if khopMatKhau(d, "Abcdefg1") {
		t.Errorf("dummy khớp một mật khẩu")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(dummyNestBcrypt()), []byte("Abcdefg1")); !errors.Is(err, bcrypt.ErrHashTooShort) {
		t.Errorf("DUMMY_HASH của Nest với x/crypto: %v, muốn ErrHashTooShort", err)
	}
	d2, err := SinhDummy()
	if err != nil {
		t.Fatalf("SinhDummy lần hai: %v", err)
	}
	if d2 == d {
		t.Errorf("hai lần SinhDummy ra cùng hash")
	}
}

// TestDummyThu_Cost4MotLan: dummyThu sinh một lần (cùng giá trị mọi lần gọi),
// hợp lệ, cost 4, tiền tố "$2b$".
func TestDummyThu_Cost4MotLan(t *testing.T) {
	d := dummyThu(t)
	if dummyThu(t) != d {
		t.Errorf("dummyThu đổi giá trị giữa hai lần gọi")
	}
	if len(d) != 60 || !strings.HasPrefix(d, tienToBcrypt(4)) || !laHashBcryptChuan(d) {
		t.Errorf("dummyThu sai dạng (dài %d)", len(d))
	}
	if khopMatKhau(d, "Abcdefg1") {
		t.Errorf("dummyThu khớp một mật khẩu")
	}
}

// TestKhopMatKhau_HashLaLaSai: hash không phải bcrypt — rỗng, "__anonymized__"
// (user đã anonymize), giữ chỗ "!seed-…" (12 user seed dev), chuỗi
// "khong-phai-bcrypt" (DB thử), DUMMY_HASH 55 ký tự của Nest, tiền tố trần —
// ra false, không panic, dưới 5 ms (lấy lần nhanh nhất của ba lần đo).
func TestKhopMatKhau_HashLaLaSai(t *testing.T) {
	for _, h := range []string{"", "__anonymized__", "!seed-s" + strings.Repeat("x", 19), "khong-phai-bcrypt",
		dummyNestBcrypt(), tienToBcrypt(10), strings.Repeat("a", 60)} {
		nhanh := time.Hour
		for range 3 {
			dau := time.Now()
			if khopMatKhau(h, "Abcdefg1") {
				t.Errorf("hash lạ dài %d khớp", len(h))
			}
			nhanh = min(nhanh, time.Since(dau))
		}
		if nhanh >= 5*time.Millisecond {
			t.Errorf("hash lạ dài %d: so mất %v, muốn dưới 5 ms", len(h), nhanh)
		}
	}
}

// TestBamMatKhau_GhiChoNodeKiem: chiều Go → Node của bcrypt chéo (spec
// §12.5.1). Chỉ chạy khi BCRYPT_GO_RA là đường tuyệt đối: băm mật khẩu của
// mọi ca gốc và ca biên của corpus bằng bamMatKhau (cùng cost) rồi ghi ra file
// đó, mỗi ca một dòng cùng định dạng ca gốc (hash tách trường; soKhac bỏ), để
// `node scripts/probe/p-bcrypt.mjs --kiem <file>` cho bcrypt của Node so. File
// nằm ngoài repo; không in hash.
func TestBamMatKhau_GhiChoNodeKiem(t *testing.T) {
	ra := os.Getenv("BCRYPT_GO_RA")
	if ra == "" {
		t.Skip("BCRYPT_GO_RA vắng: bỏ qua bước ghi hash Go cho p-bcrypt.mjs --kiem")
	}
	if !filepath.IsAbs(ra) {
		t.Fatalf("BCRYPT_GO_RA phải là đường tuyệt đối")
	}
	var b bytes.Buffer
	soCa := 0
	for _, c := range docCorpusBcrypt(t) {
		if c.BienThe != "" {
			continue
		}
		h, err := bamMatKhau(c.MatKhau, c.Cost)
		if err != nil {
			t.Fatalf("%s: bamMatKhau: %v", c.ID, err)
		}
		if !khopMatKhau(h, c.MatKhau) {
			t.Fatalf("%s: hash Go không khớp mật khẩu", c.ID)
		}
		dong, err := json.Marshal(caBcrypt{ID: c.ID, MatKhau: c.MatKhau, PhienBan: h[1:3], Cost: c.Cost,
			Muoi22: h[7:29], Bam31: h[29:]})
		if err != nil {
			t.Fatal(err)
		}
		b.Write(dong)
		b.WriteByte('\n')
		soCa++
	}
	if err := os.WriteFile(ra, b.Bytes(), 0o600); err != nil {
		t.Fatalf("ghi BCRYPT_GO_RA: %v", err)
	}
	t.Logf("ghi %d hash Go (tách trường) cho p-bcrypt.mjs --kiem", soCa)
}
