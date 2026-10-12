package rbac

// Unit test của CoQuyen (= AuthzService.enforcePermission, authz.service.ts:31-42;
// spec SP2 §8.2, §13.1 M2; NB-049, ID-029) trên Redis giả và kho giả của
// rbac_test.go (hook trên client go-redis thật, không mạng). Oracle là
// testdata/coquyen-nest.jsonl: vết lệnh của PoliciesGuard trên perms:<role> do
// app Nest offline thật gửi lên Redis DB 15 (scripts/probe/p-auth-offline.mjs
// --vet-policies, lát 2c Task 2(d)). Bản trên Redis và Postgres thật ở
// coquyen_integration_test.go.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/test/shadow/authdiff"
)

const (
	// duongOracleCoQuyen: oracle vết CoQuyen (hợp đồng 2c §2 Task 2(d)).
	duongOracleCoQuyen = "testdata/coquyen-nest.jsonl"
	// dauOracleCoQuyen: dòng đầu mà p-auth-offline.mjs in cho mọi oracle.
	dauOracleCoQuyen = `{"_dau":{"node":"v24.15.0","script":"scripts/probe/p-auth-offline.mjs","ghiChu":"Sinh từ Node — KHÔNG sửa tay"}}`
	// msg404Dich: ADMIN qua Policies rồi service trả 404 cho uuid đích không
	// tồn tại (hợp đồng 2c §0 "Uuid đích không tồn tại").
	msg404Dich = "User 5b2c0000-0000-7000-8000-00000000dead not found"
)

// thuTuCaCoQuyen: năm ca của hợp đồng 2c §2 Task 2(d), đúng thứ tự, kèm role.
var thuTuCaCoQuyen = [][2]string{
	{"admin-lanh", "ADMIN"}, {"admin-am", "ADMIN"}, {"user-lanh", "USER"}, {"user-am", "USER"}, {"seller-am", "SELLER"},
}

// caCoQuyen là một dòng ca của oracle. sqlQuyen (số câu SQL của Nest) chỉ để
// đọc: Go dựng bằng một câu JOIN mỗi role, số câu không phải hợp đồng.
// ttlSau: TTL perms:<role> (giây) sau request, không tất định ±3 s.
type caCoQuyen struct {
	Ca       string     `json:"ca"`
	Role     string     `json:"role"`
	Perm     string     `json:"perm"`
	Status   int        `json:"status"`
	Msg      string     `json:"msg"`
	Vet      [][]string `json:"vet"`
	SQLQuyen int        `json:"sqlQuyen"`
	TTLSau   int64      `json:"ttlSau"`
	PhanTu   int64      `json:"phanTu"`
}

// am: request đích gửi khi perms:<role> đã có (login dựng sẵn); ca "-lanh":
// login rồi DEL perms:<role>.
func (c caCoQuyen) am() bool { return !strings.HasSuffix(c.Ca, "-lanh") }

// co: kết quả CoQuyen mà ca đòi. 403 là của Policies ⇒ false; status khác
// (404 của service) nghĩa là đã qua Policies ⇒ true.
func (c caCoQuyen) co() bool { return c.Status != 403 }

// dungLai: lượt CoQuyen của ca có dựng lại perms:<role> — key vắng, hay role
// thiếu quyền (Nest không cache âm: mỗi 403 dựng lại, NB-049).
func (c caCoQuyen) dungLai() bool { return !c.am() || !c.co() }

// docOracleCoQuyen đọc oracle strict: file kết thúc bằng xuống dòng, dòng đầu
// đúng byte dauOracleCoQuyen, mỗi dòng sau là một ca, không trường lạ.
func docOracleCoQuyen(t *testing.T) []caCoQuyen {
	t.Helper()
	b, err := os.ReadFile(duongOracleCoQuyen)
	if err != nil {
		t.Fatalf("đọc oracle: %v", err)
	}
	if !bytes.HasSuffix(b, []byte("\n")) {
		t.Fatalf("%s không kết thúc bằng xuống dòng", duongOracleCoQuyen)
	}
	dong := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	if dong[0] != dauOracleCoQuyen {
		t.Fatalf("%s: dòng đầu = %s, muốn %s", duongOracleCoQuyen, dong[0], dauOracleCoQuyen)
	}
	var ds []caCoQuyen
	for i, d := range dong[1:] {
		dec := json.NewDecoder(strings.NewReader(d))
		dec.DisallowUnknownFields()
		var c caCoQuyen
		if err := dec.Decode(&c); err != nil {
			t.Fatalf("%s dòng %d: %v", duongOracleCoQuyen, i+2, err)
		}
		ds = append(ds, c)
	}
	return ds
}

// caOracle trả ca tên ten của oracle.
func caOracle(t *testing.T, ten string) caCoQuyen {
	t.Helper()
	for _, c := range docOracleCoQuyen(t) {
		if c.Ca == ten {
			return c
		}
	}
	t.Fatalf("oracle không có ca %s", ten)
	return caCoQuyen{}
}

// vetNest: vết Nest của một lượt enforcePermission (sau ChuanVet): SISMEMBER;
// dựng lại thì DEL, SADD (đủ quyền hiệu lực của role, đúng thứ tự quyenNest),
// EXPIRE 3600, SISMEMBER lần hai.
func vetNest(role, p string, dungLai bool) [][]string {
	khoa := "perms:" + role
	v := [][]string{{"SISMEMBER", khoa, p}}
	if dungLai {
		v = append(v, []string{"DEL", khoa}, append([]string{"SADD", khoa}, quyenNest[role]...),
			[]string{"EXPIRE", khoa, "3600"}, []string{"SISMEMBER", khoa, p})
	}
	return v
}

// vetGo: vết thô mà CoQuyen của Go phải gửi cho vết Nest v của một ca: giống
// hệt, chỉ bọc MULTI trước DEL và EXEC sau EXPIRE (dungLai nguyên tử, ID-029).
// hoa: tên lệnh viết HOA như testredis.GhiVet; không thì chữ thường như
// redisGia ghi.
func vetGo(v [][]string, hoa bool) [][]string {
	var ra [][]string
	for _, l := range v {
		switch l[0] {
		case "DEL":
			ra = append(ra, []string{"MULTI"}, slices.Clone(l))
		case "EXPIRE":
			ra = append(ra, slices.Clone(l), []string{"EXEC"})
		default:
			ra = append(ra, slices.Clone(l))
		}
	}
	if !hoa {
		for _, l := range ra {
			l[0] = strings.ToLower(l[0])
		}
	}
	return ra
}

// quyenTrucTiepNest: khoá quyền trực tiếp của từng role như KhoaQuyenCuaRole
// trả trên fixture (theo rp.id) = soQuyenTrucTiep[r] khoá đầu của quyenNest[r].
func quyenTrucTiepNest() map[string][]string {
	kq := map[string][]string{}
	for r, n := range soQuyenTrucTiep {
		kq[r] = slices.Clone(quyenNest[r][:n])
	}
	return kq
}

// TestOracleCoQuyenNest_DauVaNamCa: oracle có dòng _dau đúng byte và đủ năm
// ca đúng thứ tự; mỗi ca mang đúng hành vi đã đo ở Node offline (d01, d03,
// d04): perm user:anonymize; ADMIN qua Policies (404 của uuid đích), USER và
// SELLER 403 đúng chữ authz.MsgThieuQuyen; vết = vetNest (ADMIN ấm một
// SISMEMBER; ADMIN lạnh và mọi 403 dựng lại với SADD đúng quyenNest, EXPIRE
// 3600); SCARD sau = số quyền hiệu lực 62/22/34; TTL sau trong [3597, 3600].
func TestOracleCoQuyenNest_DauVaNamCa(t *testing.T) {
	ds := docOracleCoQuyen(t)
	if len(ds) != len(thuTuCaCoQuyen) {
		t.Fatalf("oracle có %d ca, muốn %d", len(ds), len(thuTuCaCoQuyen))
	}
	for i, c := range ds {
		if c.Ca != thuTuCaCoQuyen[i][0] || c.Role != thuTuCaCoQuyen[i][1] {
			t.Errorf("ca %d = %s (%s), muốn %s (%s)", i, c.Ca, c.Role, thuTuCaCoQuyen[i][0], thuTuCaCoQuyen[i][1])
			continue
		}
		if c.Perm != string(authz.UserAnonymize) {
			t.Errorf("%s: perm = %q, muốn %q", c.Ca, c.Perm, authz.UserAnonymize)
		}
		muonStatus, muonMsg := 403, authz.MsgThieuQuyen(c.Role, authz.UserAnonymize)
		if c.Role == "ADMIN" {
			muonStatus, muonMsg = 404, msg404Dich
		}
		if c.Status != muonStatus || c.Msg != muonMsg {
			t.Errorf("%s: %d %q, muốn %d %q", c.Ca, c.Status, c.Msg, muonStatus, muonMsg)
		}
		soVet(t, c.Vet, vetNest(c.Role, c.Perm, c.dungLai()))
		if c.PhanTu != int64(len(quyenNest[c.Role])) {
			t.Errorf("%s: phanTu = %d, muốn %d", c.Ca, c.PhanTu, len(quyenNest[c.Role]))
		}
		if c.TTLSau < 3597 || c.TTLSau > 3600 {
			t.Errorf("%s: ttlSau = %d, muốn trong [3597, 3600]", c.Ca, c.TTLSau)
		}
	}
}

// TestCoQuyen_RedisGia_KhopVetNest: mỗi ca của oracle trên Redis giả, trạng
// thái đầu như ca (ấm: perms:<role> có đủ quyền hiệu lực; lạnh: vắng): kết quả
// đúng ca; vết sau ChuanVet trùng vet của oracle; vết thô có MULTI…EXEC bọc
// DEL, SADD, EXPIRE (ID-029); hỏi DB đúng chuỗi kế thừa khi dựng lại, không hỏi
// khi trúng cache; set sau có đúng phanTu phần tử.
func TestCoQuyen_RedisGia_KhopVetNest(t *testing.T) {
	for _, c := range docOracleCoQuyen(t) {
		t.Run(c.Ca, func(t *testing.T) {
			rdb, g := moiRedisGia(t)
			khoa := "perms:" + c.Role
			if c.am() {
				g.set[khoa] = slices.Clone(quyenNest[c.Role])
			}
			kho := &khoGia{theoRole: quyenTrucTiepNest()}
			co, err := moduleGia(rdb, kho).CoQuyen(context.Background(), c.Role, authz.Permission(c.Perm))
			if err != nil || co != c.co() {
				t.Fatalf("CoQuyen(%s, %s) = %v, %v; muốn %v, nil", c.Role, c.Perm, co, err, c.co())
			}
			tho := g.vet()
			soVet(t, authdiff.ChuanVet(tho), c.Vet)
			soVet(t, tho, vetGo(c.Vet, false))
			var muonGoi []string
			if c.dungLai() {
				muonGoi = chuoiKeThua(c.Role)
			}
			if !slices.Equal(kho.goi, muonGoi) {
				t.Errorf("hỏi DB theo %v, muốn %v", kho.goi, muonGoi)
			}
			if n := int64(len(g.set[khoa])); n != c.PhanTu {
				t.Errorf("%s có %d phần tử, muốn %d", khoa, n, c.PhanTu)
			}
		})
	}
}

// TestCoQuyen_LoiRedis_500: lỗi Redis ở SISMEMBER lần một (không hỏi DB, không
// ghi), ở EXEC của khối dựng lại (khối không áp gì, không SISMEMBER lần hai),
// ở SISMEMBER lần hai ⇒ trả (false, lỗi nguyên) — guard.Perm biến lỗi thành
// 500 (Nest: await ném lên filter). Không bao giờ nuốt lỗi thành false (sẽ là
// 403 sai).
func TestCoQuyen_LoiRedis_500(t *testing.T) {
	loiRedis := errors.New("redis sập")
	khoa := "perms:USER"
	day := vetGo(vetNest("USER", string(authz.UserAnonymize), true), false)
	for _, tc := range []struct {
		ten     string
		lenhLoi int
		muonVet [][]string
		muonGoi []string
		conKey  bool
	}{
		{"sismember-mot", 0, day[:1], nil, false},
		{"exec", 5, day[:6], []string{"USER"}, false},
		{"sismember-hai", 6, day, []string{"USER"}, true},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			rdb, g := moiRedisGia(t)
			g.loi = func(_ *redisGia, i int, _ []string) error {
				if i == tc.lenhLoi {
					return loiRedis
				}
				return nil
			}
			kho := &khoGia{theoRole: quyenTrucTiepNest()}
			co, err := moduleGia(rdb, kho).CoQuyen(context.Background(), "USER", authz.UserAnonymize)
			if co || !errors.Is(err, loiRedis) {
				t.Errorf("CoQuyen = %v, %v; muốn false, lỗi Redis", co, err)
			}
			soVet(t, g.vet(), tc.muonVet)
			if !slices.Equal(kho.goi, tc.muonGoi) {
				t.Errorf("hỏi DB theo %v, muốn %v", kho.goi, tc.muonGoi)
			}
			if _, co := g.set[khoa]; co != tc.conKey {
				t.Errorf("sau lỗi, %s tồn tại = %v; muốn %v", khoa, co, tc.conKey)
			}
		})
	}
}

// TestCoQuyen_LoiKho_KhongHoiLai: lỗi SQL ở role thứ hai của chuỗi kế thừa ⇒
// (false, lỗi nguyên), không hỏi role sau, không ghi Redis, không SISMEMBER
// lần hai.
func TestCoQuyen_LoiKho_KhongHoiLai(t *testing.T) {
	rdb, g := moiRedisGia(t)
	loiDB := errors.New("db sập")
	kho := &khoGia{theoRole: quyenTrucTiepNest(), loi: map[string]error{"SELLER": loiDB}}
	co, err := moduleGia(rdb, kho).CoQuyen(context.Background(), "ADMIN", authz.UserAnonymize)
	if co || !errors.Is(err, loiDB) {
		t.Errorf("CoQuyen = %v, %v; muốn false, lỗi DB", co, err)
	}
	if !slices.Equal(kho.goi, []string{"ADMIN", "SELLER"}) {
		t.Errorf("hỏi DB theo %v, muốn [ADMIN SELLER]", kho.goi)
	}
	soVet(t, g.vet(), [][]string{{"sismember", "perms:ADMIN", "user:anonymize"}})
}

// TestCoQuyen_DanhSachRong_KhongGhi: role không có dòng role_permissions nào
// trong chuỗi ⇒ không ghi Redis (Nest không cache âm), vẫn SISMEMBER lần hai
// như Nest, trả (false, nil) ⇒ 403.
func TestCoQuyen_DanhSachRong_KhongGhi(t *testing.T) {
	rdb, g := moiRedisGia(t)
	kho := &khoGia{}
	co, err := moduleGia(rdb, kho).CoQuyen(context.Background(), "USER", authz.ProductRead)
	if co || err != nil {
		t.Errorf("CoQuyen = %v, %v; muốn false, nil", co, err)
	}
	if !slices.Equal(kho.goi, []string{"USER"}) {
		t.Errorf("hỏi DB theo %v, muốn [USER]", kho.goi)
	}
	soVet(t, g.vet(), [][]string{{"sismember", "perms:USER", "product:read"}, {"sismember", "perms:USER", "product:read"}})
	if _, co := g.set["perms:USER"]; co {
		t.Error("perms:USER bị ghi dù danh sách quyền rỗng")
	}
}

// TestCoQuyen_BiDELGiuaEXECVaSISMEMBER_KetQuaLanHai: key bị xoá (Nest DEL
// trong khe DEL→SADD của nó, NB-049) giữa EXEC và SISMEMBER lần hai ⇒ trả kết
// quả SISMEMBER lần hai (false ⇒ 403 giả như Nest), không dựng lại lần ba,
// không lỗi.
func TestCoQuyen_BiDELGiuaEXECVaSISMEMBER_KetQuaLanHai(t *testing.T) {
	rdb, g := moiRedisGia(t)
	g.loi = func(g *redisGia, i int, l []string) error {
		if i == 6 && l[0] == "sismember" {
			delete(g.set, "perms:ADMIN")
		}
		return nil
	}
	kho := &khoGia{theoRole: quyenTrucTiepNest()}
	co, err := moduleGia(rdb, kho).CoQuyen(context.Background(), "ADMIN", authz.UserAnonymize)
	if co || err != nil {
		t.Errorf("CoQuyen = %v, %v; muốn false, nil", co, err)
	}
	soVet(t, g.vet(), vetGo(vetNest("ADMIN", string(authz.UserAnonymize), true), false))
}
