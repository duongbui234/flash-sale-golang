// Package authdiff là thư viện đối chứng Nest ↔ Go cho route auth (spec SP2
// §10.3, §10.4; A13, A42–A44). Lát 2a Task 11 tạo phần CHUẨN HOÁ (file này):
// golden offline (cmd/api/golden_auth_test.go), authdiff (Task 12) và ma trận
// X (Task 13) dùng chung một định nghĩa "khớp". Kịch bản, so sánh từng bước và
// báo cáo của authdiff ở Task 12.
//
// Chỉ phụ thuộc stdlib, go-redis và pgx (như test/testdb, test/testredis):
// test/golden import package này cho các trường của golden offline, và các
// package internal/platform/*_test import test/golden — nên ở đây không có
// import internal/**.
//
// Bản JS của BieuDienJWT, ChuanSetCookie và dạng KhoaRedis, DongAudit nằm ở
// scripts/probe/p-auth-offline.mjs (bieuDienJWT, chuanSetCookie, dumpRedis,
// docAudit): golden offline ghi bản chuẩn hoá của phía Nest, replay so với bản
// chuẩn hoá của phía Go bằng các hàm dưới đây.
package authdiff

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"math/big"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"
)

// ── Token ───────────────────────────────────────────────────────────────────

// KhoaJWT là khoá của object thay cho một chuỗi JWT (spec SP2 A42).
const KhoaJWT = "$jwt"

// mauPhanJWT: một đoạn base64url không đệm (phần chữ ký được rỗng — alg none).
var mauPhanJWT = regexp.MustCompile(`^[A-Za-z0-9_-]*$`)

// tachJWT: s là một JWT dạng compact — ba đoạn base64url ngăn bằng ".", đoạn
// đầu giải ra một object JSON có "alg" là chuỗi, đoạn giữa giải ra một giá trị
// JSON — thì trả header và payload đã parse.
func tachJWT(s string) (header map[string]any, payload any, ok bool) {
	phan := strings.Split(s, ".")
	if len(phan) != 3 || phan[0] == "" || phan[1] == "" {
		return nil, nil, false
	}
	for _, p := range phan {
		if !mauPhanJWT.MatchString(p) {
			return nil, nil, false
		}
	}
	hb, err1 := base64.RawURLEncoding.DecodeString(phan[0])
	pb, err2 := base64.RawURLEncoding.DecodeString(phan[1])
	if err1 != nil || err2 != nil {
		return nil, nil, false
	}
	if json.Unmarshal(hb, &header) != nil || header == nil {
		return nil, nil, false
	}
	if _, la := header["alg"].(string); !la {
		return nil, nil, false
	}
	if json.Unmarshal(pb, &payload) != nil {
		return nil, nil, false
	}
	return header, payload, true
}

func bam(s string) string {
	b := sha256.Sum256([]byte(s))
	return hex.EncodeToString(b[:])
}

// BieuDienJWT thay mọi chuỗi JWT trong một giá trị JSON đã parse (map[string]any,
// []any, chuỗi, số…) bằng {"$jwt":{"header":{…},"payload":{…},"sha256":"<hex>"}}
// (spec SP2 A42, §10.3 "Token"): golden không mang token nguyên văn, mà sha256
// vẫn khoá đúng từng byte. Giá trị khác giữ nguyên; trả bản mới, không sửa v.
func BieuDienJWT(v any) any {
	switch x := v.(type) {
	case map[string]any:
		m := make(map[string]any, len(x))
		for k, gt := range x {
			m[k] = BieuDienJWT(gt)
		}
		return m
	case []any:
		a := make([]any, len(x))
		for i, gt := range x {
			a[i] = BieuDienJWT(gt)
		}
		return a
	case string:
		if h, p, ok := tachJWT(x); ok {
			return map[string]any{KhoaJWT: map[string]any{"header": h, "payload": p, "sha256": bam(x)}}
		}
	}
	return v
}

// ── Set-Cookie ──────────────────────────────────────────────────────────────

// CookieChuan là một dòng Set-Cookie đã chuẩn hoá (spec SP2 §10.3 "Set-Cookie"):
// tên, dạng giá trị và danh sách thuộc tính ĐÚNG THỨ TỰ cookie@0.7.2 ghi.
type CookieChuan struct {
	Ten string `json:"ten"`
	// GiaTri: "" (xoá cookie); "jwt:<tokenType>:<sha256>" cho JWT (tokenType của
	// payload, "?" khi không phải chuỗi); "hex64:<sha256>" cho 64 hex thường
	// (XSRF-TOKEN); "khac:<sha256>" cho giá trị khác. Không bao giờ giá trị thô.
	GiaTri    string   `json:"giaTri"`
	ThuocTinh []string `json:"thuocTinh"`
}

var mauHex64 = regexp.MustCompile(`^[0-9a-f]{64}$`)

// dangGiaTri: dạng giá trị của CookieChuan (không chứa giá trị thô).
func dangGiaTri(v string) string {
	switch {
	case v == "":
		return ""
	case mauHex64.MatchString(v):
		return "hex64:" + bam(v)
	}
	if _, p, ok := tachJWT(v); ok {
		loai := "?"
		if m, la := p.(map[string]any); la {
			if s, la := m["tokenType"].(string); la {
				loai = s
			}
		}
		return "jwt:" + loai + ":" + bam(v)
	}
	return "khac:" + bam(v)
}

// ChuanSetCookie chuẩn hoá các dòng Set-Cookie theo đúng thứ tự (vd
// resp.Header.Values("Set-Cookie")): mỗi dòng "<tên>=<giá trị>; <thuộc tính>;
// …" thành CookieChuan; thuộc tính giữ nguyên văn và thứ tự ("Max-Age=604800",
// "Path=/", "Expires=…", "HttpOnly", "Secure", "SameSite=Lax"). nil ⇒ nil.
func ChuanSetCookie(dong []string) []CookieChuan {
	var ra []CookieChuan
	for _, d := range dong {
		phan := strings.Split(d, ";")
		ten, gt, _ := strings.Cut(phan[0], "=")
		c := CookieChuan{Ten: strings.TrimSpace(ten), GiaTri: dangGiaTri(strings.TrimSpace(gt)), ThuocTinh: []string{}}
		for _, p := range phan[1:] {
			c.ThuocTinh = append(c.ThuocTinh, strings.TrimSpace(p))
		}
		ra = append(ra, c)
	}
	return ra
}

// SoSetCookie so hai danh sách CookieChuan, trả từng chỗ lệch (rỗng = khớp):
// cùng số dòng, cùng thứ tự; mỗi dòng cùng tên, cùng dạng giá trị, cùng danh
// sách thuộc tính.
//
// cheDoX (ma trận X, spec SP2 §10.5: hai backend phát token ở hai thời điểm
// thật): dạng giá trị chỉ so phần loại ("jwt:refresh", "hex64", rỗng — không so
// sha256); thuộc tính Expires chỉ so tên, và Expires của goC phải bằng date
// (header Date của response Go) cộng Max-Age, dung sai ±1 s. Ngoài chế độ X
// (golden offline, authdiff: đồng hồ ảo) mọi thứ so tuyệt đối.
func SoSetCookie(nest, goC []CookieChuan, cheDoX bool, date time.Time) []string {
	var lech []string
	if len(nest) != len(goC) {
		lech = append(lech, fmt.Sprintf("Set-Cookie: Nest %d dòng, Go %d dòng", len(nest), len(goC)))
	}
	for i := range min(len(nest), len(goC)) {
		n, g := nest[i], goC[i]
		if n.Ten != g.Ten {
			lech = append(lech, fmt.Sprintf("Set-Cookie[%d]: tên Nest %q, Go %q", i, n.Ten, g.Ten))
		}
		gn, gg := n.GiaTri, g.GiaTri
		if cheDoX {
			gn, gg = loaiGiaTri(gn), loaiGiaTri(gg)
		}
		if gn != gg {
			lech = append(lech, fmt.Sprintf("Set-Cookie[%d] %s: giá trị Nest %q, Go %q", i, n.Ten, gn, gg))
		}
		tn, tg := n.ThuocTinh, g.ThuocTinh
		if cheDoX {
			tn, tg = boGiaTriExpires(tn), boGiaTriExpires(tg)
			if v := kiemExpiresX(g.ThuocTinh, date); v != "" {
				lech = append(lech, fmt.Sprintf("Set-Cookie[%d] %s: %s", i, g.Ten, v))
			}
		}
		if !slices.Equal(tn, tg) {
			lech = append(lech, fmt.Sprintf("Set-Cookie[%d] %s: thuộc tính Nest %q, Go %q", i, n.Ten, tn, tg))
		}
	}
	return lech
}

// loaiGiaTri: "jwt:refresh:<sha>" ⇒ "jwt:refresh"; "hex64:<sha>" ⇒ "hex64".
func loaiGiaTri(v string) string {
	if i := strings.LastIndexByte(v, ':'); i >= 0 {
		return v[:i]
	}
	return v
}

func boGiaTriExpires(tt []string) []string {
	ra := make([]string, len(tt))
	for i, t := range tt {
		if strings.HasPrefix(t, "Expires=") {
			t = "Expires"
		}
		ra[i] = t
	}
	return ra
}

// kiemExpiresX: Expires − date = Max-Age (±1 s) khi dòng có cả hai.
func kiemExpiresX(tt []string, date time.Time) string {
	var maxAge, het string
	for _, t := range tt {
		if v, ok := strings.CutPrefix(t, "Max-Age="); ok {
			maxAge = v
		}
		if v, ok := strings.CutPrefix(t, "Expires="); ok {
			het = v
		}
	}
	if maxAge == "" || het == "" {
		return ""
	}
	giay, err1 := strconv.ParseInt(maxAge, 10, 64)
	tHet, err2 := http.ParseTime(het)
	if err1 != nil || err2 != nil {
		return fmt.Sprintf("Max-Age %q hay Expires %q không đọc được", maxAge, het)
	}
	if d := tHet.Sub(date.Add(time.Duration(giay) * time.Second)); d > time.Second || d < -time.Second {
		return fmt.Sprintf("Expires %s − Date %s ≠ Max-Age %d s (lệch %s)", het, date.UTC().Format(http.TimeFormat), giay, d)
	}
	return ""
}

// ── Vết lệnh Redis ──────────────────────────────────────────────────────────

// lenhMucKetNoi: lệnh mức kết nối, không thuộc hợp đồng vết (spec SP2 §10.3).
var lenhMucKetNoi = map[string]bool{"HELLO": true, "CLIENT": true, "SELECT": true, "PING": true, "AUTH": true}

// tuyChonSET: từ khoá tuỳ chọn của SET (go-redis gửi "ex" chữ thường, ioredis
// gửi đúng chữ bên gọi viết).
var tuyChonSET = map[string]bool{"EX": true, "PX": true, "EXAT": true, "PXAT": true, "NX": true, "XX": true,
	"KEEPTTL": true, "GET": true}

// soChuan: tham số số in lại theo giá trị (strconv 'f', -1): "604800",
// "1791170430250", "299.5" giữ nguyên, "1.79117043025e+12" thành
// "1791170430250". Không đọc được thì giữ nguyên.
func soChuan(s string) string {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return s
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// ChuanVet chuẩn hoá vết lệnh Redis của một request (spec SP2 §10.3 "Vết lệnh
// Redis"; testredis.GhiVet ở phía Go, ioredis bọc ở app Nest offline):
//   - bỏ lệnh mức kết nối HELLO, CLIENT, SELECT, PING, AUTH;
//   - tên lệnh viết hoa; từ khoá tuỳ chọn của SET (EX, PX, NX…) viết hoa;
//   - tham số số so theo giá trị (soChuan) ở vị trí số: điểm của ZADD,
//     ZREMRANGEBYSCORE, chỉ số ZRANGE, giây/ms của EXPIRE, PEXPIRE, SET … EX/PX;
//   - bỏ cặp MULTI … EXEC mà mọi lệnh bên trong là của key perms:* (dựng lại
//     cache quyền nguyên tử của Go, ID-029); MULTI khác giữ nguyên;
//   - thành viên ZADD của key rate_limit:* chỉ giữ "<ms>-" (6 ký tự sau là
//     Math.random của RateLimitGuard).
//
// Trả bản mới, không sửa v.
func ChuanVet(v [][]string) [][]string {
	var ra [][]string
	for i := 0; i < len(v); i++ {
		l := v[i]
		if len(l) == 0 {
			continue
		}
		ten := strings.ToUpper(l[0])
		if lenhMucKetNoi[ten] {
			continue
		}
		if ten == "MULTI" {
			if j, ok := cuoiMultiPerms(v, i); ok {
				for _, trong := range v[i+1 : j] {
					ra = append(ra, chuanLenh(trong))
				}
				i = j
				continue
			}
		}
		ra = append(ra, chuanLenh(l))
	}
	return ra
}

// cuoiMultiPerms: v[i] là MULTI; trả chỉ số EXEC đóng nó khi mọi lệnh ở giữa
// (ít nhất một) có key perms:*.
func cuoiMultiPerms(v [][]string, i int) (int, bool) {
	for j := i + 1; j < len(v); j++ {
		if len(v[j]) == 0 {
			return 0, false
		}
		switch strings.ToUpper(v[j][0]) {
		case "EXEC":
			return j, j > i+1
		case "MULTI":
			return 0, false
		}
		if len(v[j]) < 2 || !strings.HasPrefix(v[j][1], "perms:") {
			return 0, false
		}
	}
	return 0, false
}

func chuanLenh(l []string) []string {
	ra := slices.Clone(l)
	ra[0] = strings.ToUpper(ra[0])
	so := func(i int) {
		if i < len(ra) {
			ra[i] = soChuan(ra[i])
		}
	}
	switch ra[0] {
	case "SET":
		for i := 3; i < len(ra); i++ {
			if u := strings.ToUpper(ra[i]); tuyChonSET[u] {
				ra[i] = u
				if u == "EX" || u == "PX" || u == "EXAT" || u == "PXAT" {
					so(i + 1)
					i++
				}
			}
		}
	case "EXPIRE", "PEXPIRE":
		so(2)
	case "ZREMRANGEBYSCORE", "ZRANGE":
		so(2)
		so(3)
	case "ZADD":
		so(2)
		if len(ra) == 4 && strings.HasPrefix(ra[1], "rate_limit:") {
			if i := strings.IndexByte(ra[3], '-'); i >= 0 {
				ra[3] = ra[3][:i+1]
			}
		}
	}
	return ra
}

// ── Dump Redis ──────────────────────────────────────────────────────────────

// KhoaRedis là một key của dump Redis (spec SP2 §10.3 "Dump Redis").
type KhoaRedis struct {
	Key string `json:"key"`
	// Kieu: TYPE của Redis — string, set, zset, hash, list.
	Kieu string `json:"kieu"`
	// GiaTri: string ⇒ chuỗi; set ⇒ mảng thành viên theo thứ tự SMEMBERS; zset
	// ⇒ mảng [thành viên, điểm] theo ZRANGE (điểm rồi thành viên); hash ⇒ mảng
	// [trường, giá trị] theo HGETALL; list ⇒ mảng theo LRANGE. Đọc từ JSON thì
	// là []any.
	GiaTri any `json:"giaTri"`
	// TTLMs: PTTL lúc dump; -1 = không hạn.
	TTLMs int64 `json:"ttlMs"`
}

// DumpRedis đọc mọi key khớp một trong các mẫu (SCAN MATCH; mau rỗng ⇒ mọi
// key) của rdb, sắp theo key. Dùng cho Redis DB 15 đã FLUSHDB đầu mục (golden,
// authdiff) hay key của tài khoản và sid đang thử (X). Lệnh dump đi qua hook
// của rdb: lấy vết TRƯỚC khi dump.
func DumpRedis(ctx context.Context, rdb *goredis.Client, mau ...string) ([]KhoaRedis, error) {
	if len(mau) == 0 {
		mau = []string{"*"}
	}
	co := map[string]bool{}
	for _, m := range mau {
		it := rdb.Scan(ctx, 0, m, 1000).Iterator()
		for it.Next(ctx) {
			co[it.Val()] = true
		}
		if err := it.Err(); err != nil {
			return nil, err
		}
	}
	var ra []KhoaRedis
	for _, k := range slices.Sorted(maps.Keys(co)) {
		kieu, err := rdb.Type(ctx, k).Result()
		if err != nil {
			return nil, err
		}
		if kieu == "none" { // hết hạn giữa SCAN và TYPE
			continue
		}
		var gt any
		switch kieu {
		case "string":
			gt, err = rdb.Get(ctx, k).Result()
		case "set":
			gt, err = rdb.SMembers(ctx, k).Result()
		case "zset":
			var zs []goredis.Z
			zs, err = rdb.ZRangeWithScores(ctx, k, 0, -1).Result()
			doi := make([][]any, len(zs))
			for i, z := range zs {
				doi[i] = []any{z.Member, z.Score}
			}
			gt = doi
		case "hash":
			// HKEYS giữ thứ tự của HGETALL; HGETALL của RESP3 (go-redis v9) là
			// map, mất thứ tự.
			var truong []string
			var gtTruong []any
			truong, err = rdb.HKeys(ctx, k).Result()
			if err == nil && len(truong) > 0 {
				gtTruong, err = rdb.HMGet(ctx, k, truong...).Result()
			}
			doi := make([][]any, len(truong))
			for i, f := range truong {
				if i < len(gtTruong) {
					doi[i] = []any{f, gtTruong[i]}
				}
			}
			gt = doi
		case "list":
			gt, err = rdb.LRange(ctx, k, 0, -1).Result()
		default:
			return nil, fmt.Errorf("key %q kiểu %q: DumpRedis không đọc kiểu này", k, kieu)
		}
		if err != nil {
			return nil, fmt.Errorf("đọc key %q (%s): %w", k, kieu, err)
		}
		ttl, err := rdb.PTTL(ctx, k).Result()
		if err != nil {
			return nil, err
		}
		ms := ttl.Milliseconds()
		if ttl < 0 {
			ms = -1
		}
		ra = append(ra, KhoaRedis{Key: k, Kieu: kieu, GiaTri: gt, TTLMs: ms})
	}
	return ra, nil
}

// NapRedis ghi lại một dump (DumpRedis hay redisTruoc của golden) vào rdb: mỗi
// key một lệnh ghi theo kiểu (SET; một SADD giữ thứ tự thành viên — set
// listpack trả SMEMBERS theo thứ tự chèn; ZADD; HSET theo thứ tự trường;
// RPUSH), rồi PEXPIRE khi TTLMs > 0. Key đã có bị DEL trước.
func NapRedis(ctx context.Context, rdb *goredis.Client, ds []KhoaRedis) error {
	for _, k := range ds {
		if err := rdb.Del(ctx, k.Key).Err(); err != nil {
			return err
		}
		lenh, err := lenhNap(k)
		if err != nil {
			return err
		}
		if err := rdb.Do(ctx, lenh...).Err(); err != nil {
			return fmt.Errorf("nạp key %q: %w", k.Key, err)
		}
		if k.TTLMs > 0 {
			if err := rdb.PExpire(ctx, k.Key, time.Duration(k.TTLMs)*time.Millisecond).Err(); err != nil {
				return err
			}
		}
	}
	return nil
}

// lenhNap: lệnh ghi một KhoaRedis; GiaTri có thể là kiểu Go (DumpRedis) hay
// []any của JSON.
func lenhNap(k KhoaRedis) ([]any, error) {
	if k.Kieu == "string" {
		s, ok := k.GiaTri.(string)
		if !ok {
			return nil, fmt.Errorf("key %q: giá trị string có kiểu %T", k.Key, k.GiaTri)
		}
		return []any{"SET", k.Key, s}, nil
	}
	ds, err := mangJSON(k.GiaTri)
	if err != nil {
		return nil, fmt.Errorf("key %q: %w", k.Key, err)
	}
	if len(ds) == 0 {
		return nil, fmt.Errorf("key %q (%s) rỗng — Redis không giữ key %s rỗng", k.Key, k.Kieu, k.Kieu)
	}
	switch k.Kieu {
	case "set", "list":
		lenh := []any{map[string]string{"set": "SADD", "list": "RPUSH"}[k.Kieu], k.Key}
		for _, x := range ds {
			lenh = append(lenh, fmt.Sprint(x))
		}
		return lenh, nil
	case "zset", "hash":
		lenh := []any{map[string]string{"zset": "ZADD", "hash": "HSET"}[k.Kieu], k.Key}
		for _, x := range ds {
			doi, ok := x.([]any)
			if !ok || len(doi) != 2 {
				return nil, fmt.Errorf("key %q: phần tử %v không phải cặp", k.Key, x)
			}
			if k.Kieu == "zset" {
				lenh = append(lenh, doi[1], fmt.Sprint(doi[0]))
			} else {
				lenh = append(lenh, fmt.Sprint(doi[0]), fmt.Sprint(doi[1]))
			}
		}
		return lenh, nil
	}
	return nil, fmt.Errorf("key %q: kiểu %q không nạp được", k.Key, k.Kieu)
}

// mangJSON đưa []string, [][]any hay []any về []any (cặp [][]any thành []any
// của []any).
func mangJSON(v any) ([]any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var ra []any
	if err := json.Unmarshal(raw, &ra); err != nil {
		return nil, fmt.Errorf("giá trị không phải mảng JSON: %s", raw)
	}
	return ra, nil
}

// SoDump so hai dump, trả từng chỗ lệch (rỗng = khớp): cùng tập key; mỗi key
// cùng kiểu, cùng giá trị (string so từng byte — session so 5 key đúng thứ tự
// và số nguyên ms, refresh_token so sha256; set, list, hash so đúng thứ tự;
// zset so cặp theo thứ tự, thành viên của key rate_limit:* chỉ so "<ms>-"),
// TTL cùng có hay cùng không, có thì lệch ≤ dungSaiTTL (Redis đếm TTL theo đồng
// hồ thật, spec SP2 §10.3: ±3 s).
func SoDump(nest, goD []KhoaRedis, dungSaiTTL time.Duration) []string {
	var lech []string
	n, g := theoKey(nest), theoKey(goD)
	for _, k := range slices.Sorted(maps.Keys(hop(n, g))) {
		kn, coN := n[k]
		kg, coG := g[k]
		switch {
		case !coG:
			lech = append(lech, fmt.Sprintf("key %q: Nest có (%s), Go không", k, kn.Kieu))
			continue
		case !coN:
			lech = append(lech, fmt.Sprintf("key %q: Go có (%s), Nest không", k, kg.Kieu))
			continue
		}
		if kn.Kieu != kg.Kieu {
			lech = append(lech, fmt.Sprintf("key %q: kiểu Nest %s, Go %s", k, kn.Kieu, kg.Kieu))
			continue
		}
		vn, en := giaTriSo(kn)
		vg, eg := giaTriSo(kg)
		if en != nil || eg != nil {
			lech = append(lech, fmt.Sprintf("key %q: giá trị không đọc được (%v, %v)", k, en, eg))
		} else if !reflect.DeepEqual(vn, vg) {
			lech = append(lech, fmt.Sprintf("key %q: giá trị Nest %s, Go %s", k, jsonNgan(vn), jsonNgan(vg)))
		}
		switch {
		case (kn.TTLMs < 0) != (kg.TTLMs < 0):
			lech = append(lech, fmt.Sprintf("key %q: TTL Nest %d ms, Go %d ms", k, kn.TTLMs, kg.TTLMs))
		case kn.TTLMs >= 0:
			if d := time.Duration(kn.TTLMs-kg.TTLMs) * time.Millisecond; d > dungSaiTTL || d < -dungSaiTTL {
				lech = append(lech, fmt.Sprintf("key %q: TTL Nest %d ms, Go %d ms (lệch quá %s)", k, kn.TTLMs, kg.TTLMs, dungSaiTTL))
			}
		}
	}
	return lech
}

func theoKey(ds []KhoaRedis) map[string]KhoaRedis {
	m := make(map[string]KhoaRedis, len(ds))
	for _, k := range ds {
		m[k.Key] = k
	}
	return m
}

func hop(a, b map[string]KhoaRedis) map[string]bool {
	m := map[string]bool{}
	for k := range a {
		m[k] = true
	}
	for k := range b {
		m[k] = true
	}
	return m
}

// giaTriSo: giá trị của một KhoaRedis ở dạng so được (qua JSON: số là float64);
// zset của rate_limit:* bỏ phần ngẫu nhiên sau "<ms>-".
func giaTriSo(k KhoaRedis) (any, error) {
	raw, err := json.Marshal(k.GiaTri)
	if err != nil {
		return nil, err
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	if k.Kieu == "zset" && strings.HasPrefix(k.Key, "rate_limit:") {
		ds, _ := v.([]any)
		for _, x := range ds {
			if doi, ok := x.([]any); ok && len(doi) == 2 {
				if s, ok := doi[0].(string); ok {
					if i := strings.IndexByte(s, '-'); i >= 0 {
						doi[0] = s[:i+1]
					}
				}
			}
		}
	}
	return v, nil
}

func jsonNgan(v any) string {
	raw, _ := json.Marshal(v)
	if len(raw) > 300 {
		return string(raw[:300]) + "…"
	}
	return string(raw)
}

// ── Audit ───────────────────────────────────────────────────────────────────

// DongAudit là một dòng platform.audit_logs (mọi cột trừ id, old_value — auth
// luôn để NULL; spec SP2 §4.5).
type DongAudit struct {
	UserID        *string         `json:"userId"`
	Action        string          `json:"action"`
	EntityType    string          `json:"entityType"`
	EntityID      string          `json:"entityId"`
	NewValue      json.RawMessage `json:"newValue"`
	IPAddress     *string         `json:"ipAddress"`
	UserAgent     *string         `json:"userAgent"`
	CorrelationID *string         `json:"correlationId"`
	CreatedAt     time.Time       `json:"createdAt"`
}

// cauDocAudit: dòng audit của một correlation_id, theo thứ tự ghi (id là uuid
// v7). new_value đọc dạng text của jsonb (Postgres chuẩn hoá thứ tự key, nên
// hai phía cùng một dạng).
const cauDocAudit = `SELECT user_id::text, action, entity_type, entity_id, new_value::text, ip_address, user_agent,
  correlation_id, created_at FROM platform.audit_logs WHERE correlation_id = $1 ORDER BY created_at, id`

// DocAudit đọc các dòng audit có correlation_id (spec SP2 §4.5, §10.3). Audit
// là fire-and-forget ở cả hai phía: chưa có dòng nào thì đọc lại mỗi 50 ms tới
// khi có hoặc hết cho (golden: 0 sau khi đã chờ audit.Bo.Cho; X: 2 s).
func DocAudit(ctx context.Context, pool *pgxpool.Pool, correlationID string, cho time.Duration) ([]DongAudit, error) {
	het := time.After(cho)
	for {
		ra, err := docAuditMotLan(ctx, pool, correlationID)
		if err != nil || len(ra) > 0 || cho <= 0 {
			return ra, err
		}
		select {
		case <-het:
			return ra, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func docAuditMotLan(ctx context.Context, pool *pgxpool.Pool, correlationID string) ([]DongAudit, error) {
	rows, err := pool.Query(ctx, cauDocAudit, correlationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ra []DongAudit
	for rows.Next() {
		var d DongAudit
		var nv *string
		if err := rows.Scan(&d.UserID, &d.Action, &d.EntityType, &d.EntityID, &nv, &d.IPAddress, &d.UserAgent,
			&d.CorrelationID, &d.CreatedAt); err != nil {
			return nil, err
		}
		if nv != nil {
			d.NewValue = json.RawMessage(*nv)
		}
		d.CreatedAt = d.CreatedAt.UTC()
		ra = append(ra, d)
	}
	return ra, rows.Err()
}

// SoAudit so hai danh sách dòng audit theo thứ tự, mọi cột (spec SP2 §10.3
// "Audit"): created_at tuyệt đối (đồng hồ ảo), new_value so có cấu trúc.
func SoAudit(nest, goA []DongAudit) []string {
	var lech []string
	if len(nest) != len(goA) {
		lech = append(lech, fmt.Sprintf("audit: Nest %d dòng, Go %d dòng", len(nest), len(goA)))
	}
	for i := range min(len(nest), len(goA)) {
		n, g := nest[i], goA[i]
		for _, c := range []struct {
			ten  string
			a, b *string
		}{
			{"user_id", n.UserID, g.UserID}, {"action", &n.Action, &g.Action},
			{"entity_type", &n.EntityType, &g.EntityType}, {"entity_id", &n.EntityID, &g.EntityID},
			{"ip_address", n.IPAddress, g.IPAddress}, {"user_agent", n.UserAgent, g.UserAgent},
			{"correlation_id", n.CorrelationID, g.CorrelationID},
		} {
			if (c.a == nil) != (c.b == nil) || (c.a != nil && *c.a != *c.b) {
				lech = append(lech, fmt.Sprintf("audit[%d] %s: Nest %s, Go %s", i, c.ten, chuoiNull(c.a), chuoiNull(c.b)))
			}
		}
		if !jsonBang(n.NewValue, g.NewValue) {
			lech = append(lech, fmt.Sprintf("audit[%d] new_value: Nest %s, Go %s", i, n.NewValue, g.NewValue))
		}
		if !n.CreatedAt.Equal(g.CreatedAt) {
			lech = append(lech, fmt.Sprintf("audit[%d] created_at: Nest %s, Go %s", i,
				n.CreatedAt.UTC().Format(time.RFC3339Nano), g.CreatedAt.UTC().Format(time.RFC3339Nano)))
		}
	}
	return lech
}

func chuoiNull(s *string) string {
	if s == nil {
		return "NULL"
	}
	return strconv.Quote(*s)
}

// jsonBang: hai giá trị JSON bằng nhau theo cấu trúc; rỗng hay "null" là NULL.
// Số so theo GIÁ TRỊ thập phân chính xác (T10-I1, B2-I1 của review lát 2c):
// decode UseNumber rồi big.Rat.SetString — 1e+21 bằng 1000000000000000000000
// (golden ghi số sau JSON.parse/stringify của probe, new_value::text của
// Postgres ghi dạng thập phân thường), còn 0.1 khác
// 0.1000000000000000055511151231257827 (float64 gộp hai số đó). Văn bản hỏng
// hay có thêm giá trị sau giá trị gốc ⇒ false.
func jsonBang(a, b json.RawMessage) bool {
	rongA, rongB := laNull(a), laNull(b)
	if rongA || rongB {
		return rongA == rongB
	}
	va, okA := docJSONSoChinhXac(a)
	vb, okB := docJSONSoChinhXac(b)
	return okA && okB && giaTriJSONBang(va, vb)
}

// docJSONSoChinhXac: một giá trị JSON, số giữ dạng json.Number.
func docJSONSoChinhXac(r json.RawMessage) (any, bool) {
	d := json.NewDecoder(bytes.NewReader(r))
	d.UseNumber()
	var v any
	if d.Decode(&v) != nil {
		return nil, false
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, false // thêm giá trị hay rác sau giá trị gốc
	}
	return v, true
}

// giaTriJSONBang: so đệ quy hai giá trị của docJSONSoChinhXac; json.Number so
// bằng big.Rat (giá trị chính xác, không làm tròn).
func giaTriJSONBang(a, b any) bool {
	switch x := a.(type) {
	case json.Number:
		y, ok := b.(json.Number)
		if !ok {
			return false
		}
		ra, okA := new(big.Rat).SetString(string(x))
		rb, okB := new(big.Rat).SetString(string(y))
		return okA && okB && ra.Cmp(rb) == 0
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for k, v := range x {
			if w, co := y[k]; !co || !giaTriJSONBang(v, w) {
				return false
			}
		}
		return true
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !giaTriJSONBang(x[i], y[i]) {
				return false
			}
		}
		return true
	default: // string, bool, nil
		return a == b
	}
}

func laNull(r json.RawMessage) bool {
	s := strings.TrimSpace(string(r))
	return s == "" || s == "null"
}
