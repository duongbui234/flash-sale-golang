package main

import (
	"bytes"
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/test/shadow/authdiff"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

const (
	uidThu  = "5b2c0000-0000-7000-8000-000000049941"
	sidA    = "8f0e5a3c-2b1d-4c6e-9a7b-0d1e2f3a4b5c"
	sidB    = "1a2b3c4d-5e6f-4a7b-8c9d-0e1f2a3b4c5d"
	sidC    = "0f1e2d3c-4b5a-4968-b7a6-958473625140"
	phienOK = `{"userId":"` + uidThu + `","role":"USER","createdAt":1791170430250,"lastAuthAt":1791170430250,"lastSeenAt":1791170431999}`
	hexOK   = "9b74c9897bac770ffc029102a200c5de4f1b5a3c3b0f8e6d2a1c0b9e8d7f6a5b"
)

// Giá trị session:<sid> theo spec SP2 §4.3: đúng 5 key đúng thứ tự, đúng byte
// JSON.stringify, userId UUID, role trong enum, ba mốc số nguyên ms. Lý do vi
// phạm không chứa giá trị.
func TestKiemGiaTriPhien(t *testing.T) {
	thay := func(cu, moi string) string { return strings.Replace(phienOK, cu, moi, 1) }
	escape := "\\" + "u0030" // escape unicode dạng văn bản của "0", dựng bằng nối chuỗi
	for _, tc := range []struct {
		ten, v string
		muon   []string
	}{
		{"đúng dạng Nest", phienOK, nil},
		{"rỗng", "", []string{"không phải object JSON"}},
		{"số", "5", []string{"không phải object JSON"}},
		{"chuỗi", `"x"`, []string{"không phải object JSON"}},
		{"mảng", `[]`, []string{"không phải object JSON"}},
		{"JSON hỏng", `{"userId":`, []string{"JSON hỏng"}},
		{"rác sau JSON", phienOK + " x", []string{"có dữ liệu thừa sau JSON"}},
		{"đổi thứ tự key", thay(`"createdAt":1791170430250,"lastAuthAt":1791170430250`, `"lastAuthAt":1791170430250,"createdAt":1791170430250`),
			[]string{`khoá ["userId" "role" "lastAuthAt" "createdAt" "lastSeenAt"], muốn đúng ["userId" "role" "createdAt" "lastAuthAt" "lastSeenAt"] theo thứ tự`}},
		{"thiếu lastSeenAt", thay(`,"lastSeenAt":1791170431999`, ``),
			[]string{`khoá ["userId" "role" "createdAt" "lastAuthAt"], muốn đúng ["userId" "role" "createdAt" "lastAuthAt" "lastSeenAt"] theo thứ tự`}},
		{"createdAt là chuỗi", thay(`"createdAt":1791170430250`, `"createdAt":"1791170430250"`), []string{"createdAt không phải số nguyên ms (13 chữ số)"}},
		{"createdAt theo giây", thay(`"createdAt":1791170430250`, `"createdAt":1791170430`), []string{"createdAt không phải số nguyên ms (13 chữ số)"}},
		{"lastAuthAt lẻ", thay(`"lastAuthAt":1791170430250`, `"lastAuthAt":1791170430250.5`), []string{"lastAuthAt không phải số nguyên ms (13 chữ số)"}},
		{"lastSeenAt dạng mũ", thay(`"lastSeenAt":1791170431999`, `"lastSeenAt":1.791170431999e12`), []string{"lastSeenAt không phải số nguyên ms (13 chữ số)"}},
		{"createdAt null", thay(`"createdAt":1791170430250`, `"createdAt":null`), []string{"createdAt không phải số nguyên ms (13 chữ số)"}},
		{"role lạ", thay(`"USER"`, `"GUEST"`), []string{"role không thuộc ADMIN, SELLER, USER"}},
		{"userId không phải UUID", thay(uidThu, "abc"), []string{"userId không phải chuỗi UUID chữ thường"}},
		{"userId chữ hoa", thay(uidThu, strings.ToUpper(uidThu)), []string{"userId không phải chuỗi UUID chữ thường"}},
		{"có khoảng trắng", thay(`"role":"USER"`, `"role": "USER"`), []string{"khác byte JSON.stringify (khoảng trắng hay escape)"}},
		{"escape trong userId", thay(`"`+uidThu, `"`+escape+uidThu[1:]), []string{"khác byte JSON.stringify (khoảng trắng hay escape)"}},
	} {
		if got := kiemGiaTriPhien(tc.v); !slices.Equal(got, tc.muon) {
			t.Errorf("%s: %q, muốn %q", tc.ten, got, tc.muon)
		}
	}
}

func TestKiemRefreshTokenVaDiem(t *testing.T) {
	for _, tc := range []struct {
		v    string
		muon bool
	}{{hexOK, true}, {strings.ToUpper(hexOK), false}, {hexOK[:63], false}, {hexOK[:63] + "g", false}, {"", false}} {
		if ok := kiemRefreshToken(tc.v) == nil; ok != tc.muon {
			t.Errorf("kiemRefreshToken(%d ký tự) hợp lệ = %v, muốn %v", len(tc.v), ok, tc.muon)
		}
	}
	for _, tc := range []struct {
		d    float64
		muon bool
	}{{1791170430250, true}, {1e12, true}, {1791170430, false}, {1791170430250.5, false}, {1e13, false}, {-1, false}} {
		if ok := kiemDiem(tc.d) == ""; ok != tc.muon {
			t.Errorf("kiemDiem(%v) hợp lệ = %v, muốn %v", tc.d, ok, tc.muon)
		}
	}
}

// Giá trị bộ đếm login_attempts (lát 2b): đúng dạng INCR ghi — thập phân, ≥ 1,
// không dấu, không số 0 đầu, vừa int64. Lý do vi phạm không chứa giá trị.
func TestKiemGiaTriDem(t *testing.T) {
	for _, tc := range []struct {
		v    string
		muon []string
	}{
		{"1", nil}, {"5", nil}, {"20", nil}, {"9223372036854775807", nil},
		{"0", []string{"không phải số nguyên ≥ 1 dạng INCR ghi"}},
		{"-1", []string{"không phải số nguyên ≥ 1 dạng INCR ghi"}},
		{"+1", []string{"không phải số nguyên ≥ 1 dạng INCR ghi"}},
		{"01", []string{"không phải số nguyên ≥ 1 dạng INCR ghi"}},
		{" 1", []string{"không phải số nguyên ≥ 1 dạng INCR ghi"}},
		{"1 ", []string{"không phải số nguyên ≥ 1 dạng INCR ghi"}},
		{"0x14", []string{"không phải số nguyên ≥ 1 dạng INCR ghi"}},
		{"5abc", []string{"không phải số nguyên ≥ 1 dạng INCR ghi"}},
		{"abc", []string{"không phải số nguyên ≥ 1 dạng INCR ghi"}},
		{"1.0", []string{"không phải số nguyên ≥ 1 dạng INCR ghi"}},
		{"1e3", []string{"không phải số nguyên ≥ 1 dạng INCR ghi"}},
		{"", []string{"không phải số nguyên ≥ 1 dạng INCR ghi"}},
		{"9223372036854775808", []string{"vượt int64 (INCR sẽ lỗi)"}},
	} {
		if got := kiemGiaTriDem(tc.v); !slices.Equal(got, tc.muon) {
			t.Errorf("kiemGiaTriDem(%q) = %q, muốn %q", tc.v, got, tc.muon)
		}
	}
}

// Giá trị blocklist:sid:<sid> (lát 2c, spec §4.3, §13.5 bước 3): đúng chữ "1"
// (logout, thu hồi, đuổi phiên) hay "anonymized" (anonymize). Lý do vi phạm
// không chứa giá trị.
func TestKiemGiaTriBlocklist(t *testing.T) {
	sai := []string{`giá trị không phải "1" hay "anonymized"`}
	for _, tc := range []struct {
		v    string
		muon []string
	}{
		{"1", nil}, {"anonymized", nil},
		{"", sai}, {"0", sai}, {"2", sai}, {"01", sai}, {"1 ", sai}, {" 1", sai}, {"1.0", sai}, {"true", sai},
		{"Anonymized", sai}, {"ANONYMIZED", sai}, {"anonymised", sai}, {"anonymized ", sai}, {`"anonymized"`, sai},
		{"anonymized\n", sai}, {"revoked", sai}, {"1anonymized", sai},
	} {
		if got := kiemGiaTriBlocklist(tc.v); !slices.Equal(got, tc.muon) {
			t.Errorf("kiemGiaTriBlocklist(%q) = %q, muốn %q", tc.v, got, tc.muon)
		}
	}
}

// Cờ hay env sai ⇒ exit 2 trước khi mở client Redis; -thu-hoi đòi -uid và
// -xac-nhan-db bằng đúng DB đang nối.
func TestChay_CoSai_Exit2KhongMoRedis(t *testing.T) {
	daMo := false
	cu := moRedis
	moRedis = func(o *goredis.Options) *goredis.Client { daMo = true; return goredis.NewClient(o) }
	t.Cleanup(func() { moRedis = cu })
	env := map[string]string{"REDIS_HOST": "127.0.0.1", "REDIS_PORT": "9", "REDIS_DB": "15"}
	for _, tc := range []struct {
		ten  string
		args []string
		sua  map[string]string
		loi  string
	}{
		{"đối số thừa", []string{"x"}, nil, "đối số thừa"},
		{"cờ lạ", []string{"-ghi"}, nil, "flag provided but not defined"},
		{"thiếu REDIS_HOST", nil, map[string]string{"REDIS_HOST": ""}, "thiếu REDIS_HOST"},
		{"REDIS_DB sai", nil, map[string]string{"REDIS_DB": "x"}, `REDIS_DB="x"`},
		{"REDIS_PORT âm", nil, map[string]string{"REDIS_PORT": "-1"}, `REDIS_PORT="-1"`},
		{"thu-hoi thiếu uid", []string{"-thu-hoi", sidA, "-xac-nhan-db", "15"}, nil, "phải đi cùng nhau"},
		{"uid thiếu thu-hoi", []string{"-uid", uidThu, "-xac-nhan-db", "15"}, nil, "phải đi cùng nhau"},
		{"thiếu xác nhận DB", []string{"-thu-hoi", sidA, "-uid", uidThu}, nil, "-xac-nhan-db phải bằng DB đang nối (REDIS_DB = 15), nhận -1"},
		{"xác nhận nhầm DB", []string{"-thu-hoi", sidA, "-uid", uidThu, "-xac-nhan-db", "0"}, nil, "nhận 0"},
		{"sid không phải v4", []string{"-thu-hoi", uidThu, "-uid", uidThu, "-xac-nhan-db", "15"}, nil, "không phải UUID v4"},
		{"sid rỗng trong danh sách", []string{"-thu-hoi", sidA + ",", "-uid", uidThu, "-xac-nhan-db", "15"}, nil, `sid ""`},
		{"uid chữ hoa", []string{"-thu-hoi", sidA, "-uid", strings.ToUpper(uidThu), "-xac-nhan-db", "15"}, nil, "không phải UUID chữ thường"},
	} {
		getenv := func(k string) string {
			if v, ok := tc.sua[k]; ok {
				return v
			}
			return env[k]
		}
		var out, loi bytes.Buffer
		if code := chay(context.Background(), tc.args, getenv, &out, &loi); code != 2 || !strings.Contains(loi.String(), tc.loi) {
			t.Errorf("%s: exit %d, stderr %q; muốn 2 và chứa %q", tc.ten, code, loi.String(), tc.loi)
		}
		if daMo {
			t.Errorf("%s: đã mở client Redis dù cờ hay env sai", tc.ten)
			daMo = false
		}
	}
}

// moTrenDB15: client của test vào Redis DB 15 (khoá file chung, FLUSHDB đầu
// cuối), getenv trỏ công cụ vào DB 15, và vết lệnh của client công cụ mở.
func moTrenDB15(t *testing.T) (*goredis.Client, func(string) string, func() [][]string) {
	t.Helper()
	rdb := testredis.DB15(t)
	var vet []*testredis.Vet
	cu := moRedis
	moRedis = func(o *goredis.Options) *goredis.Client {
		c := goredis.NewClient(o)
		vet = append(vet, testredis.GhiVet(c))
		return c
	}
	t.Cleanup(func() { moRedis = cu })
	getenv := func(k string) string {
		if k == "REDIS_DB" {
			return "15"
		}
		return os.Getenv(k)
	}
	lay := func() [][]string {
		var ra [][]string
		for _, v := range vet {
			ra = append(ra, authdiff.ChuanVet(v.Lay())...)
		}
		vet = nil
		return ra
	}
	return rdb, getenv, lay
}

func datChuoi(t *testing.T, rdb *goredis.Client, key, v string, ttl time.Duration) {
	t.Helper()
	if err := rdb.Set(context.Background(), key, v, ttl).Err(); err != nil {
		t.Fatal(err)
	}
}

// Trên Redis DB 15: state đúng dạng Nest ⇒ SẠCH, exit 0; state hỏng ⇒ từng
// vi phạm (kiểu sai, mốc chuỗi, không TTL, hex hoa, điểm giây), exit 1; output
// không chứa giá trị; công cụ chỉ gửi lệnh đọc.
func TestKiemPhien_RedisThat_SachVaViPham(t *testing.T) {
	rdb, getenv, layVet := moTrenDB15(t)
	ctx := context.Background()
	datChuoi(t, rdb, "session:"+sidA, phienOK, 7*24*time.Hour)
	datChuoi(t, rdb, "refresh_token:"+sidA, hexOK, 7*24*time.Hour)
	if err := rdb.ZAdd(ctx, "user_sessions:"+uidThu, goredis.Z{Score: 1791170431999, Member: sidA}).Err(); err != nil {
		t.Fatal(err)
	}
	var out, loi bytes.Buffer
	if code := chay(ctx, nil, getenv, &out, &loi); code != 0 {
		t.Fatalf("state sạch: exit %d\n%s%s", code, out.String(), loi.String())
	}
	muon := "session:*: 1 key, 0 vi phạm\nrefresh_token:*: 1 key, 0 vi phạm\nuser_sessions:*: 1 key, 0 vi phạm\n" +
		"blocklist:sid:*: 0 key, 0 vi phạm\nlogin_attempts:email:*: 0 key, 0 vi phạm\nlogin_attempts:ip:*: 0 key, 0 vi phạm\nSẠCH\n"
	if !strings.HasSuffix(out.String(), muon) || !strings.HasPrefix(out.String(), "kiemphien: Redis ") || !strings.Contains(out.String(), " DB 15, chỉ đọc\n") {
		t.Errorf("output state sạch:\n%s\nmuốn kết thúc bằng:\n%s", out.String(), muon)
	}

	hexHoa := strings.ToUpper(hexOK)
	moc := strings.Replace(phienOK, `"createdAt":1791170430250`, `"createdAt":"1791170430250"`, 1)
	datChuoi(t, rdb, "session:"+sidB, moc, 0)
	datChuoi(t, rdb, "refresh_token:"+sidB, hexHoa, time.Hour)
	if err := rdb.ZAdd(ctx, "session:"+sidC, goredis.Z{Score: 1, Member: "x"}).Err(); err != nil {
		t.Fatal(err)
	}
	if err := rdb.ZAdd(ctx, "user_sessions:"+uidThu, goredis.Z{Score: 1791170431, Member: sidB}).Err(); err != nil {
		t.Fatal(err)
	}
	layVet()
	out.Reset()
	loi.Reset()
	if code := chay(ctx, nil, getenv, &out, &loi); code != 1 {
		t.Fatalf("state hỏng: exit %d, muốn 1\n%s%s", code, out.String(), loi.String())
	}
	for _, d := range []string{
		"session:*: 3 key, 3 vi phạm",
		"refresh_token:*: 2 key, 1 vi phạm",
		"user_sessions:*: 1 key, 1 vi phạm",
		"VI PHẠM session:" + sidB + ": createdAt không phải số nguyên ms (13 chữ số)",
		"VI PHẠM session:" + sidB + ": không có TTL (Nest luôn ghi EX 604800)",
		"VI PHẠM session:" + sidC + ": kiểu zset, muốn string",
		"VI PHẠM refresh_token:" + sidB + ": không phải 64 hex thường (64 ký tự)",
		"VI PHẠM user_sessions:" + uidThu + ": thành viên " + sidB + ": điểm không phải số nguyên ms (13 chữ số)",
		"CÓ 5 VI PHẠM",
	} {
		if !strings.Contains(out.String(), d+"\n") {
			t.Errorf("output thiếu dòng %q:\n%s", d, out.String())
		}
	}
	if strings.Contains(out.String(), hexHoa) || strings.Contains(out.String(), "1791170430250") {
		t.Errorf("output lộ giá trị key:\n%s", out.String())
	}
	docDuoc := map[string]bool{"SCAN": true, "TYPE": true, "GET": true, "PTTL": true, "ZRANGE": true}
	for _, l := range layVet() {
		if !docDuoc[l[0]] {
			t.Errorf("chế độ kiểm gửi lệnh không phải đọc: %q", l)
		}
	}
}

// login_attempts trên Redis DB 15 (lát 2b, spec §12.6 bước 2): bộ đếm đúng
// dạng ⇒ SẠCH; giá trị không do INCR ghi, không TTL (NB-042), TTL quá trần
// (900 s email, 3600 s ip), sai kiểu ⇒ từng vi phạm, exit 1; output không chứa
// giá trị; công cụ chỉ gửi lệnh đọc.
func TestKiemPhien_RedisThat_LoginAttempts(t *testing.T) {
	rdb, getenv, layVet := moTrenDB15(t)
	ctx := context.Background()
	const e, ip = "login_attempts:email:", "login_attempts:ip:"
	datChuoi(t, rdb, e+"dung@x.test", "5", 900*time.Second)
	datChuoi(t, rdb, ip+"10.120.9.7", "1", time.Hour)
	var out, loi bytes.Buffer
	if code := chay(ctx, nil, getenv, &out, &loi); code != 0 {
		t.Fatalf("bộ đếm sạch: exit %d\n%s%s", code, out.String(), loi.String())
	}
	if muon := "login_attempts:email:*: 1 key, 0 vi phạm\nlogin_attempts:ip:*: 1 key, 0 vi phạm\nSẠCH\n"; !strings.HasSuffix(out.String(), muon) {
		t.Errorf("output bộ đếm sạch:\n%s\nmuốn kết thúc bằng:\n%s", out.String(), muon)
	}

	datChuoi(t, rdb, e+"chu@x.test", "abc", 900*time.Second)
	datChuoi(t, rdb, e+"hex@x.test", "0x14", time.Minute)
	datChuoi(t, rdb, e+"khong-ttl@x.test", "3", 0)
	datChuoi(t, rdb, e+"ttl-dai@x.test", "2", 901*time.Second)
	datChuoi(t, rdb, ip+"10.0.0.2", "0", time.Minute)
	datChuoi(t, rdb, ip+"10.0.0.3", "99999999999999999999", time.Minute)
	datChuoi(t, rdb, ip+"10.0.0.4", "1", 3601*time.Second)
	if err := rdb.HSet(ctx, ip+"10.0.0.5", "tokens", "1").Err(); err != nil {
		t.Fatal(err)
	}
	layVet()
	out.Reset()
	loi.Reset()
	if code := chay(ctx, nil, getenv, &out, &loi); code != 1 {
		t.Fatalf("bộ đếm hỏng: exit %d, muốn 1\n%s%s", code, out.String(), loi.String())
	}
	for _, d := range []string{
		"login_attempts:email:*: 5 key, 4 vi phạm",
		"login_attempts:ip:*: 5 key, 4 vi phạm",
		"VI PHẠM " + e + "chu@x.test: không phải số nguyên ≥ 1 dạng INCR ghi",
		"VI PHẠM " + e + "hex@x.test: không phải số nguyên ≥ 1 dạng INCR ghi",
		"VI PHẠM " + e + "khong-ttl@x.test: không có TTL (EXPIRE chỉ chạy khi INCR = 1; NB-042)",
		"VI PHẠM " + e + "ttl-dai@x.test: TTL vượt 900 s",
		"VI PHẠM " + ip + "10.0.0.2: không phải số nguyên ≥ 1 dạng INCR ghi",
		"VI PHẠM " + ip + "10.0.0.3: vượt int64 (INCR sẽ lỗi)",
		"VI PHẠM " + ip + "10.0.0.4: TTL vượt 3600 s",
		"VI PHẠM " + ip + "10.0.0.5: kiểu hash, muốn string",
		"CÓ 8 VI PHẠM",
	} {
		if !strings.Contains(out.String(), d+"\n") {
			t.Errorf("output thiếu dòng %q:\n%s", d, out.String())
		}
	}
	for _, gt := range []string{"abc", "0x14", "99999999999999999999"} {
		if strings.Contains(out.String(), gt) {
			t.Errorf("output lộ giá trị %q:\n%s", gt, out.String())
		}
	}
	docDuoc := map[string]bool{"SCAN": true, "TYPE": true, "GET": true, "PTTL": true, "ZRANGE": true}
	for _, l := range layVet() {
		if !docDuoc[l[0]] {
			t.Errorf("chế độ kiểm gửi lệnh không phải đọc: %q", l)
		}
	}
}

// blocklist:sid:* trên Redis DB 15 (lát 2c, spec §4.3, §13.5 bước 3): "1" EX
// 900 (thu hồi, đuổi phiên), "anonymized" bằng SETEX 900 (anonymize), "1" EX
// ngắn (logout ghi exp − now của access token) ⇒ SẠCH; giá trị lạ, không TTL,
// TTL quá 900 s, sai kiểu ⇒ từng vi phạm, exit 1; output không chứa giá trị;
// công cụ chỉ gửi lệnh đọc.
func TestKiemPhien_RedisThat_Blocklist(t *testing.T) {
	rdb, getenv, layVet := moTrenDB15(t)
	ctx := context.Background()
	const b = "blocklist:sid:"
	datChuoi(t, rdb, b+sidA, "1", 900*time.Second)
	if err := rdb.SetEx(ctx, b+sidB, "anonymized", 900*time.Second).Err(); err != nil {
		t.Fatal(err)
	}
	datChuoi(t, rdb, b+sidC, "1", 37*time.Second)
	var out, loi bytes.Buffer
	if code := chay(ctx, nil, getenv, &out, &loi); code != 0 {
		t.Fatalf("blocklist sạch: exit %d\n%s%s", code, out.String(), loi.String())
	}
	if muon := "user_sessions:*: 0 key, 0 vi phạm\nblocklist:sid:*: 3 key, 0 vi phạm\nlogin_attempts:email:*: 0 key, 0 vi phạm\n"; !strings.Contains(out.String(), muon) ||
		!strings.HasSuffix(out.String(), "\nSẠCH\n") {
		t.Errorf("output blocklist sạch:\n%s\nmuốn có:\n%s", out.String(), muon)
	}

	datChuoi(t, rdb, b+"sid-gia-tri-la", "da-thu-hoi", time.Minute)
	datChuoi(t, rdb, b+"sid-hoa", "ANONYMIZED", time.Minute)
	datChuoi(t, rdb, b+"sid-khong-ttl", "1", 0)
	datChuoi(t, rdb, b+"sid-ttl-dai", "anonymized", 901*time.Second)
	if err := rdb.HSet(ctx, b+"sid-hash", "gia-tri-hash", "1").Err(); err != nil {
		t.Fatal(err)
	}
	layVet()
	out.Reset()
	loi.Reset()
	if code := chay(ctx, nil, getenv, &out, &loi); code != 1 {
		t.Fatalf("blocklist hỏng: exit %d, muốn 1\n%s%s", code, out.String(), loi.String())
	}
	for _, d := range []string{
		"blocklist:sid:*: 8 key, 5 vi phạm",
		"VI PHẠM " + b + "sid-gia-tri-la: giá trị không phải \"1\" hay \"anonymized\"",
		"VI PHẠM " + b + "sid-hoa: giá trị không phải \"1\" hay \"anonymized\"",
		"VI PHẠM " + b + "sid-khong-ttl: không có TTL (Nest luôn ghi kèm hạn ≤ 900 s)",
		"VI PHẠM " + b + "sid-ttl-dai: TTL vượt 900 s",
		"VI PHẠM " + b + "sid-hash: kiểu hash, muốn string",
		"CÓ 5 VI PHẠM",
	} {
		if !strings.Contains(out.String(), d+"\n") {
			t.Errorf("output thiếu dòng %q:\n%s", d, out.String())
		}
	}
	for _, gt := range []string{"da-thu-hoi", "ANONYMIZED", "gia-tri-hash"} {
		if strings.Contains(out.String(), gt) {
			t.Errorf("output lộ giá trị %q:\n%s", gt, out.String())
		}
	}
	docDuoc := map[string]bool{"SCAN": true, "TYPE": true, "GET": true, "PTTL": true, "ZRANGE": true}
	for _, l := range layVet() {
		if !docDuoc[l[0]] {
			t.Errorf("chế độ kiểm gửi lệnh không phải đọc: %q", l)
		}
	}
}

// -thu-hoi trên Redis DB 15: mỗi sid đúng chuỗi lệnh revokeSession (DEL
// session refresh_token; ZREM; SET blocklist 1 EX 900), tuần tự; sid khác giữ
// nguyên.
func TestThuHoi_RedisThat_ChuoiRevokeSession(t *testing.T) {
	rdb, getenv, layVet := moTrenDB15(t)
	ctx := context.Background()
	for _, s := range []string{sidA, sidB, sidC} {
		datChuoi(t, rdb, "session:"+s, phienOK, 7*24*time.Hour)
		datChuoi(t, rdb, "refresh_token:"+s, hexOK, 7*24*time.Hour)
		if err := rdb.ZAdd(ctx, "user_sessions:"+uidThu, goredis.Z{Score: 1791170431999, Member: s}).Err(); err != nil {
			t.Fatal(err)
		}
	}
	var out, loi bytes.Buffer
	args := []string{"-thu-hoi", sidA + "," + sidB, "-uid", uidThu, "-xac-nhan-db", "15"}
	if code := chay(ctx, args, getenv, &out, &loi); code != 0 {
		t.Fatalf("exit %d\n%s%s", code, out.String(), loi.String())
	}
	var muon [][]string
	for _, s := range []string{sidA, sidB} {
		muon = append(muon, []string{"DEL", "session:" + s, "refresh_token:" + s}, []string{"ZREM", "user_sessions:" + uidThu, s},
			[]string{"SET", "blocklist:sid:" + s, "1", "EX", "900"})
	}
	if got := layVet(); !slices.EqualFunc(got, muon, slices.Equal[[]string]) {
		t.Errorf("vết -thu-hoi:\n  %q\nmuốn:\n  %q", got, muon)
	}
	if !strings.Contains(out.String(), "đã thu hồi sid "+sidA+" ") || !strings.Contains(out.String(), "đã thu hồi sid "+sidB+" ") {
		t.Errorf("output:\n%s", out.String())
	}
	for _, s := range []string{sidA, sidB} {
		if n := rdb.Exists(ctx, "session:"+s, "refresh_token:"+s).Val(); n != 0 {
			t.Errorf("sid %s còn %d key phiên", s, n)
		}
		if ttl := rdb.TTL(ctx, "blocklist:sid:"+s).Val(); ttl < 899*time.Second || ttl > 900*time.Second || rdb.Get(ctx, "blocklist:sid:"+s).Val() != "1" {
			t.Errorf("blocklist:sid:%s TTL %v, muốn \"1\" EX 900", s, ttl)
		}
	}
	if ds := rdb.ZRange(ctx, "user_sessions:"+uidThu, 0, -1).Val(); !slices.Equal(ds, []string{sidC}) {
		t.Errorf("user_sessions sau thu hồi %q, muốn chỉ %s", ds, sidC)
	}
	if n := rdb.Exists(ctx, "session:"+sidC, "refresh_token:"+sidC, "blocklist:sid:"+sidC).Val(); n != 2 {
		t.Errorf("sid %s không thu hồi mà EXISTS = %d, muốn 2 (phiên còn, không blocklist)", sidC, n)
	}
}
