// Command kiemphien kiểm định dạng state phiên mà hai backend dùng chung trên
// Redis, sau khi cắt một route auth sang Go (spec SP2 §11.6 bước 2, A47; KS2
// M5 §4.3 (ii)). Chạy ngay sau cắt, trong 24 giờ quan sát và trước PR cắt kế:
//
//	set -a && . ./.env && set +a && go run ./test/shadow/kiemphien
//
// Mặc định CHỈ ĐỌC Redis theo .env (REDIS_HOST, REDIS_PORT, REDIS_PASSWORD, DB
// REDIS_DB — cùng DB với Nest): SCAN, TYPE, GET, PTTL, ZRANGE … WITHSCORES.
// Kiểm (spec §4.3; lát 2c thêm blocklist, §13.5 bước 3):
//   - session:<sid>: string; JSON object đúng 5 key theo thứ tự userId, role,
//     createdAt, lastAuthAt, lastSeenAt, đúng byte JSON.stringify (không
//     khoảng trắng); userId là UUID chữ thường; role ∈ {ADMIN, SELLER, USER};
//     ba mốc là số nguyên ms (13 chữ số: ghi giây hay chuỗi làm
//     RequireRecentAuth của Nest ra NaN và cho qua, KS2 R9); có TTL.
//   - refresh_token:<sid>: string; 64 hex thường (sha256); có TTL.
//   - user_sessions:<uid>: zset; mọi điểm là số nguyên ms ≥ 10^12 (điểm giây
//     làm phiên Go tạo luôn bị coi là cũ nhất và bị đuổi trước).
//   - blocklist:sid:<sid> (lát 2c): string; giá trị đúng chữ "1" (logout, thu
//     hồi, đuổi phiên) hay "anonymized" (SETEX của anonymize,
//     user-anonymization.service.ts:62-74); có TTL, ≤ 900 s (logout ghi exp −
//     now của access token 900 s; thu hồi, đuổi phiên, anonymize ghi 900).
//   - login_attempts:email:<email>, login_attempts:ip:<ip> (lát 2b, spec §6.2,
//     §12.6 bước 2; auth.service.ts:130-137): string; số nguyên ≥ 1 đúng dạng
//     INCR ghi (thập phân, không dấu, không số 0 đầu, vừa int64); có TTL, ≤ 900
//     s với email, ≤ 3600 s với ip (EXPIRE chỉ chạy khi INCR = 1: EXPIRE lỗi để
//     lại key không TTL, NB-042).
//
// In số key và từng vi phạm (key và lý do, KHÔNG in giá trị). Exit 0: sạch;
// 1: có vi phạm; 2: dùng sai cờ, thiếu env hay Redis lỗi.
//
// -thu-hoi <sid,…> -uid <uid> -xac-nhan-db <n>: thu hồi các sid đó, từng sid
// một, đúng chuỗi lệnh revokeSession của Nest (authn.BoPhien.ThuHoi: DEL
// session:<sid> refresh_token:<sid>; ZREM user_sessions:<uid> <sid>; SET
// blocklist:sid:<sid> 1 EX 900) — runbook rollback khi Go từng ghi state hỏng,
// danh sách sid lấy từ log auth.phat_phien (§11.6 bước 4). Đây là lệnh GHI:
// trên Redis dev chỉ chạy khi chủ dự án duyệt lúc sự cố (spec §0 luật dừng
// 2); test chỉ chạy trên Redis DB 15. -xac-nhan-db phải bằng DB đang nối.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
)

func main() {
	os.Exit(chay(context.Background(), os.Args[1:], os.Getenv, os.Stdout, os.Stderr))
}

// moRedis mở client Redis; test thay để gắn hook ghi vết.
var moRedis = func(o *goredis.Options) *goredis.Client { return goredis.NewClient(o) }

// chay parse cờ, nối Redis rồi kiểm (mặc định) hay thu hồi; trả exit code.
func chay(ctx context.Context, args []string, getenv func(string) string, out, loi io.Writer) int {
	fs := flag.NewFlagSet("kiemphien", flag.ContinueOnError)
	fs.SetOutput(loi)
	thuHoi := fs.String("thu-hoi", "", "GHI: danh sách sid (ngăn bằng dấu phẩy) cần thu hồi như revokeSession")
	uid := fs.String("uid", "", "user id của các sid trong -thu-hoi")
	xacNhan := fs.Int("xac-nhan-db", -1, "bắt buộc với -thu-hoi: số DB Redis đang nối (REDIS_DB)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(loi, "đối số thừa: %q\n", fs.Args())
		return 2
	}
	o, err := tuyChonRedis(getenv)
	if err != nil {
		fmt.Fprintln(loi, err)
		return 2
	}
	ghi := *thuHoi != "" || *uid != "" || *xacNhan >= 0
	var sids []string
	if ghi {
		if sids, err = kiemCoThuHoi(*thuHoi, *uid, *xacNhan, o.DB); err != nil {
			fmt.Fprintln(loi, err)
			return 2
		}
	}
	rdb := moRedis(o)
	defer func() { _ = rdb.Close() }()
	if ghi {
		return thuHoiPhien(ctx, rdb, sids, *uid, out, loi)
	}
	return kiemPhien(ctx, rdb, o, out, loi)
}

// tuyChonRedis đọc REDIS_HOST (bắt buộc), REDIS_PORT (6379), REDIS_PASSWORD,
// REDIS_DB (0) như config.Load — không cần các biến khác của api.
func tuyChonRedis(getenv func(string) string) (*goredis.Options, error) {
	host := getenv("REDIS_HOST")
	if host == "" {
		return nil, errors.New("thiếu REDIS_HOST — chạy: set -a && . ./.env && set +a")
	}
	so := func(ten string, macDinh int) (int, error) {
		v := getenv(ten)
		if v == "" {
			return macDinh, nil
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return 0, fmt.Errorf("%s=%q không phải số nguyên không âm", ten, v)
		}
		return n, nil
	}
	port, err := so("REDIS_PORT", 6379)
	if err != nil {
		return nil, err
	}
	db, err := so("REDIS_DB", 0)
	if err != nil {
		return nil, err
	}
	return &goredis.Options{Addr: fmt.Sprintf("%s:%d", host, port), Password: getenv("REDIS_PASSWORD"), DB: db}, nil
}

var (
	mauSIDv4  = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	mauUUID   = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	mauHex64  = regexp.MustCompile(`^[0-9a-f]{64}$`)
	mauMocMs  = regexp.MustCompile(`^[1-9][0-9]{12}$`)
	khoaPhien = []string{"userId", "role", "createdAt", "lastAuthAt", "lastSeenAt"}
)

// kiemCoThuHoi: -thu-hoi cần -uid và -xac-nhan-db bằng DB đang nối; sid là
// UUID v4 (randomUUID của Nest, authn.SIDNgauNhien), uid là UUID chữ thường.
func kiemCoThuHoi(dsSid, uid string, xacNhan, db int) ([]string, error) {
	if dsSid == "" || uid == "" {
		return nil, errors.New("-thu-hoi và -uid phải đi cùng nhau")
	}
	if xacNhan != db {
		return nil, fmt.Errorf("-thu-hoi GHI Redis: -xac-nhan-db phải bằng DB đang nối (REDIS_DB = %d), nhận %d", db, xacNhan)
	}
	if !mauUUID.MatchString(uid) {
		return nil, fmt.Errorf("-uid %q không phải UUID chữ thường", uid)
	}
	var sids []string
	for s := range strings.SplitSeq(dsSid, ",") {
		if !mauSIDv4.MatchString(s) {
			return nil, fmt.Errorf("sid %q không phải UUID v4 chữ thường", s)
		}
		sids = append(sids, s)
	}
	return sids, nil
}

// thuHoiPhien: authn.BoPhien.ThuHoi cho từng sid, tuần tự; dừng ở lỗi đầu.
func thuHoiPhien(ctx context.Context, rdb *goredis.Client, sids []string, uid string, out, loi io.Writer) int {
	bo := authn.NewBoPhien(rdb, &config.Config{}, nil, nil) // ThuHoi không ký token: không cần secret
	for _, sid := range sids {
		if err := bo.ThuHoi(ctx, sid, uid); err != nil {
			fmt.Fprintf(loi, "thu hồi sid %s: %v\n", sid, err)
			return 2
		}
		fmt.Fprintf(out, "đã thu hồi sid %s của user %s (DEL session refresh_token; ZREM user_sessions; SET blocklist 1 EX 900)\n", sid, uid)
	}
	return 0
}

// nhomKhoa: một mẫu key và cách kiểm một key của mẫu.
type nhomKhoa struct {
	mau  string
	kieu string
	kiem func(ctx context.Context, rdb *goredis.Client, key string) ([]string, error)
}

var nhomPhien = []nhomKhoa{
	{"session:*", "string", kiemKhoaChuoi(kiemGiaTriPhien)},
	{"refresh_token:*", "string", kiemKhoaChuoi(kiemRefreshToken)},
	{"user_sessions:*", "zset", kiemZset},
	{"blocklist:sid:*", "string", kiemCoTran(kiemGiaTriBlocklist, time.Duration(authn.HanBlocklistGiay)*time.Second,
		"không có TTL (Nest luôn ghi kèm hạn ≤ 900 s)")},
	{"login_attempts:email:*", "string", kiemDem(900 * time.Second)},
	{"login_attempts:ip:*", "string", kiemDem(3600 * time.Second)},
}

// kiemPhien: SCAN từng mẫu, kiểm từng key, in tóm tắt và vi phạm.
func kiemPhien(ctx context.Context, rdb *goredis.Client, o *goredis.Options, out, loi io.Writer) int {
	fmt.Fprintf(out, "kiemphien: Redis %s DB %d, chỉ đọc\n", o.Addr, o.DB)
	var viPham []string
	for _, n := range nhomPhien {
		keys, err := quet(ctx, rdb, n.mau)
		if err != nil {
			fmt.Fprintf(loi, "SCAN %s: %v\n", n.mau, err)
			return 2
		}
		dem := 0
		var vp []string
		for _, k := range keys {
			kieu, err := rdb.Type(ctx, k).Result()
			if err != nil {
				fmt.Fprintf(loi, "TYPE %s: %v\n", k, err)
				return 2
			}
			if kieu == "none" { // hết hạn giữa SCAN và TYPE
				continue
			}
			dem++
			if kieu != n.kieu {
				vp = append(vp, fmt.Sprintf("%s: kiểu %s, muốn %s", k, kieu, n.kieu))
				continue
			}
			lyDo, err := n.kiem(ctx, rdb, k)
			if err != nil {
				fmt.Fprintf(loi, "đọc %s: %v\n", k, err)
				return 2
			}
			for _, l := range lyDo {
				vp = append(vp, k+": "+l)
			}
		}
		fmt.Fprintf(out, "%s: %d key, %d vi phạm\n", n.mau, dem, len(vp))
		viPham = append(viPham, vp...)
	}
	for _, v := range viPham {
		fmt.Fprintln(out, "VI PHẠM "+v)
	}
	if len(viPham) > 0 {
		fmt.Fprintf(out, "CÓ %d VI PHẠM\n", len(viPham))
		return 1
	}
	fmt.Fprintln(out, "SẠCH")
	return 0
}

// quet: mọi key khớp mẫu (SCAN MATCH, COUNT 1000), sắp xếp.
func quet(ctx context.Context, rdb *goredis.Client, mau string) ([]string, error) {
	var ra []string
	it := rdb.Scan(ctx, 0, mau, 1000).Iterator()
	for it.Next(ctx) {
		ra = append(ra, it.Val())
	}
	if err := it.Err(); err != nil {
		return nil, err
	}
	slices.Sort(ra)
	return slices.Compact(ra), nil
}

// kiemKhoaChuoi: GET rồi kiểm giá trị; PTTL phải > 0 (Nest luôn ghi EX 604800).
func kiemKhoaChuoi(kiemGT func(string) []string) func(context.Context, *goredis.Client, string) ([]string, error) {
	return func(ctx context.Context, rdb *goredis.Client, key string) ([]string, error) {
		v, err := rdb.Get(ctx, key).Result()
		if errors.Is(err, goredis.Nil) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		lyDo := kiemGT(v)
		ttl, err := rdb.PTTL(ctx, key).Result()
		if err != nil {
			return nil, err
		}
		if ttl == -1 { // go-redis trả -1 nguyên văn khi key không hạn
			lyDo = append(lyDo, "không có TTL (Nest luôn ghi EX 604800)")
		}
		return lyDo, nil
	}
}

// kiemDem: bộ đếm login_attempts (auth.service.ts:130-137): GET rồi kiểm giá
// trị; PTTL phải có và không quá tran (EXPIRE 900/3600 một lần lúc INCR = 1,
// INCR sau không gia hạn). Lý do vi phạm không chứa giá trị hay TTL.
func kiemDem(tran time.Duration) func(context.Context, *goredis.Client, string) ([]string, error) {
	return kiemCoTran(kiemGiaTriDem, tran, "không có TTL (EXPIRE chỉ chạy khi INCR = 1; NB-042)")
}

// kiemCoTran: key string có hạn trần — GET rồi kiemGT; PTTL phải có (vắng ⇒
// lyDoKhongTTL) và không quá tran. Lý do vi phạm không chứa giá trị hay TTL.
func kiemCoTran(kiemGT func(string) []string, tran time.Duration, lyDoKhongTTL string) func(context.Context, *goredis.Client, string) ([]string, error) {
	return func(ctx context.Context, rdb *goredis.Client, key string) ([]string, error) {
		v, err := rdb.Get(ctx, key).Result()
		if errors.Is(err, goredis.Nil) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		lyDo := kiemGT(v)
		ttl, err := rdb.PTTL(ctx, key).Result()
		if err != nil {
			return nil, err
		}
		switch {
		case ttl == -1: // go-redis trả -1 nguyên văn khi key không hạn
			lyDo = append(lyDo, lyDoKhongTTL)
		case ttl > tran:
			lyDo = append(lyDo, fmt.Sprintf("TTL vượt %d s", int64(tran/time.Second)))
		}
		return lyDo, nil
	}
}

// giaTriBlocklist: giá trị Nest ghi vào blocklist:sid:<sid> — "1" (logout,
// revokeSession, đuổi phiên) hay "anonymized" (anonymize). Verifier chỉ xét
// key có hay không; giá trị khác là state không do Nest (hay Go port nguyên)
// ghi.
var giaTriBlocklist = []string{"1", "anonymized"}

// kiemGiaTriBlocklist: giá trị blocklist:sid:<sid> phải đúng chữ "1" hay
// "anonymized" (spec §4.3, §13.5 bước 3). Lý do vi phạm không chứa giá trị.
func kiemGiaTriBlocklist(v string) []string {
	if !slices.Contains(giaTriBlocklist, v) {
		return []string{`giá trị không phải "1" hay "anonymized"`}
	}
	return nil
}

// mauDem: dạng INCR ghi — thập phân, không dấu, không số 0 đầu, ≥ 1.
var mauDem = regexp.MustCompile(`^[1-9][0-9]*$`)

// kiemGiaTriDem: giá trị bộ đếm login_attempts phải là số nguyên ≥ 1 đúng dạng
// INCR ghi và vừa int64 (giá trị khác làm INCR của lượt sai sau lỗi, login 500;
// "0x14", "5abc" thì parseInt của Nest vẫn đọc ra số — state không do INCR ghi).
func kiemGiaTriDem(v string) []string {
	if !mauDem.MatchString(v) {
		return []string{"không phải số nguyên ≥ 1 dạng INCR ghi"}
	}
	if _, err := strconv.ParseInt(v, 10, 64); err != nil {
		return []string{"vượt int64 (INCR sẽ lỗi)"}
	}
	return nil
}

func kiemZset(ctx context.Context, rdb *goredis.Client, key string) ([]string, error) {
	zs, err := rdb.ZRangeWithScores(ctx, key, 0, -1).Result()
	if err != nil {
		return nil, err
	}
	var lyDo []string
	for _, z := range zs {
		if l := kiemDiem(z.Score); l != "" {
			lyDo = append(lyDo, fmt.Sprintf("thành viên %v: %s", z.Member, l))
		}
	}
	return lyDo, nil
}

// kiemDiem: điểm zset là ms của Date.now(): số nguyên, 10^12 ≤ điểm < 10^13.
func kiemDiem(d float64) string {
	if d != math.Trunc(d) || d < 1e12 || d >= 1e13 {
		return "điểm không phải số nguyên ms (13 chữ số)"
	}
	return ""
}

// kiemRefreshToken: sha256 hex thường của refresh token (64 ký tự).
func kiemRefreshToken(v string) []string {
	if !mauHex64.MatchString(v) {
		return []string{fmt.Sprintf("không phải 64 hex thường (%d ký tự)", len(v))}
	}
	return nil
}

// kiemGiaTriPhien: giá trị session:<sid> đúng dạng Nest ghi (spec §4.3,
// auth.service.ts:211-226). Trả các lý do vi phạm; không lý do nào chứa giá trị.
func kiemGiaTriPhien(v string) []string {
	dec := json.NewDecoder(strings.NewReader(v))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return []string{"không phải object JSON"}
	}
	var keys []string
	gt := map[string]json.RawMessage{}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return []string{"JSON hỏng"}
		}
		k, _ := t.(string)
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return []string{"JSON hỏng"}
		}
		keys = append(keys, k)
		gt[k] = raw
	}
	if t, err := dec.Token(); err != nil || t != json.Delim('}') {
		return []string{"JSON hỏng"}
	}
	if strings.TrimSpace(v[dec.InputOffset():]) != "" {
		return []string{"có dữ liệu thừa sau JSON"}
	}
	if !slices.Equal(keys, khoaPhien) {
		return []string{fmt.Sprintf("khoá %q, muốn đúng %q theo thứ tự", keys, khoaPhien)}
	}
	var lyDo []string
	var userID, role string
	if json.Unmarshal(gt["userId"], &userID) != nil || !mauUUID.MatchString(userID) {
		lyDo = append(lyDo, "userId không phải chuỗi UUID chữ thường")
	}
	if json.Unmarshal(gt["role"], &role) != nil || !slices.Contains([]string{"ADMIN", "SELLER", "USER"}, role) {
		lyDo = append(lyDo, "role không thuộc ADMIN, SELLER, USER")
	}
	for _, k := range khoaPhien[2:] {
		if !mauMocMs.Match(gt[k]) {
			lyDo = append(lyDo, k+" không phải số nguyên ms (13 chữ số)")
		}
	}
	// userId, role đã khớp mẫu ASCII nên %q in đúng như JSON.stringify.
	if len(lyDo) == 0 && v != fmt.Sprintf(`{"userId":%q,"role":%q,"createdAt":%s,"lastAuthAt":%s,"lastSeenAt":%s}`,
		userID, role, gt["createdAt"], gt["lastAuthAt"], gt["lastSeenAt"]) {
		lyDo = append(lyDo, "khác byte JSON.stringify (khoảng trắng hay escape)")
	}
	return lyDo
}
