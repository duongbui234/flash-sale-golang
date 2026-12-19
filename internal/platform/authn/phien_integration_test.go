package authn

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

// lenhKetNoi: lệnh mức kết nối mà go-redis gửi khi mở kết nối mới (spec SP2
// §10.3 bỏ chúng khi so vết).
var lenhKetNoi = map[string]bool{"HELLO": true, "AUTH": true, "SELECT": true, "CLIENT": true, "PING": true}

func vetLenh(v *testredis.Vet) [][]string {
	var ra [][]string
	for _, l := range v.Lay() {
		if !lenhKetNoi[l[0]] {
			ra = append(ra, l)
		}
	}
	return ra
}

// ngatThat nhớ vị trí (số lệnh Redis đã gửi) mỗi lần NgatPhien được gọi, để
// chèn dòng ["NGAT", sid] của corpus (p-phien.mjs) vào vết Redis thật.
type ngatThat struct {
	v  *testredis.Vet
	at []int
	id []string
}

func (n *ngatThat) NgatPhien(_ context.Context, sid string) {
	n.at = append(n.at, len(vetLenh(n.v)))
	n.id = append(n.id, sid)
}

func (n *ngatThat) chen(vet [][]string) [][]string {
	var ra [][]string
	j := 0
	for i := 0; i <= len(vet); i++ {
		for j < len(n.at) && n.at[j] == i {
			ra = append(ra, []string{"NGAT", n.id[j]})
			j++
		}
		if i < len(vet) {
			ra = append(ra, vet[i])
		}
	}
	return ra
}

// napThat ghi trạng thái "truoc" của một dòng corpus vào Redis thật.
func napThat(t *testing.T, rdb *goredis.Client, truoc []truocPhien) {
	t.Helper()
	ctx := context.Background()
	for _, tr := range truoc {
		switch tr.Kieu {
		case "string":
			var han time.Duration
			if tr.TTL > 0 {
				han = time.Duration(tr.TTL) * time.Second
			}
			if err := rdb.Set(ctx, tr.Khoa, tr.giaTriTho(t), han).Err(); err != nil {
				t.Fatal(err)
			}
		case "zset":
			for _, p := range tr.ThanhVien {
				if err := rdb.ZAdd(ctx, tr.Khoa, goredis.Z{Score: p[1].(float64), Member: p[0].(string)}).Err(); err != nil {
					t.Fatal(err)
				}
			}
		default:
			t.Fatalf("truoc kiểu lạ %q", tr.Kieu)
		}
	}
}

// dumpThat đọc mọi key của DB 15 theo dạng "sau" của corpus: chuỗi đọc như
// ioredis (UTF-8 của Node), zset theo thứ tự ZRANGE, TTL giây (-1: không có).
func dumpThat(t *testing.T, rdb *goredis.Client) []khoaSau {
	t.Helper()
	ctx := context.Background()
	khoa, err := rdb.Keys(ctx, "*").Result()
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(khoa)
	var ra []khoaSau
	for _, k := range khoa {
		ttl, err := rdb.Do(ctx, "TTL", k).Int64()
		if err != nil {
			t.Fatal(err)
		}
		kieu, err := rdb.Type(ctx, k).Result()
		if err != nil {
			t.Fatal(err)
		}
		var v []byte
		switch kieu {
		case "string":
			s, err := rdb.Get(ctx, k).Result()
			if err != nil {
				t.Fatal(err)
			}
			v, _ = json.Marshal(chuoiUTF8Node([]byte(s)))
		case "zset":
			zs, err := rdb.ZRangeWithScores(ctx, k, 0, -1).Result()
			if err != nil {
				t.Fatal(err)
			}
			tv := [][2]string{}
			for _, z := range zs {
				tv = append(tv, [2]string{z.Member.(string), strconv.FormatFloat(z.Score, 'f', -1, 64)})
			}
			v, _ = json.Marshal(tv)
		default:
			t.Fatalf("key %s kiểu %s", k, kieu)
		}
		ra = append(ra, khoaSau{Khoa: k, Kieu: kieu, GiaTri: v, TTL: ttl})
	}
	return ra
}

// Spec SP2 §4.3, A18, A43: trên Redis 7 thật (DB 15), mọi primitive gửi ĐÚNG
// vết lệnh AuthService THẬT gửi (testredis.GhiVet ghi đúng chuỗi trên dây),
// trả đúng kết quả — kể cả lỗi của chính Redis khi logout gửi TTL lẻ giây hay
// vượt hạn — và để lại đúng key, kiểu, giá trị, TTL (±2 s: Redis đếm lùi).
// Kiểm cả Redis giả của probe: nó phải cùng ngữ nghĩa với Redis thật.
func TestBoPhien_RedisThat_KhopCorpusNode(t *testing.T) {
	for _, d := range docCorpusPhien(t) {
		t.Run(d.Ten, func(t *testing.T) {
			rdb := testredis.DB15(t)
			napThat(t, rdb, d.Truoc)
			v := testredis.GhiVet(rdb)
			dh := &dongHoHang{t: t, hang: d.DongHo}
			ng := &ngatThat{v: v}
			kq, err := chayDong(t, NewBoPhien(rdb, cfgCI, dh.now, hangSID(t, d.UUID)).VoiNgat(ng), d)
			if vet := ng.chen(vetLenh(v)); !slices.EqualFunc(vet, d.Vet, slices.Equal[[]string]) {
				t.Fatalf("vết:\n  %v\nNode:\n  %v", vet, d.Vet)
			}
			if dh.da != len(d.DongHo) {
				t.Fatalf("đọc đồng hồ %d lần, Nest %d lần", dh.da, len(d.DongHo))
			}
			soKetQua(t, d, kq, err)
			soSau(t, dumpThat(t, rdb), d.Sau, 2)
		})
	}
}

var reHex64 = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Bất biến state (spec SP2 §4.3 "Mốc phải là số ms", §10.1 "bất biến state";
// KS2 R9): session đúng 5 key đúng thứ tự, ba mốc là số nguyên ms; score zset
// là ms và bằng lastSeenAt; refresh_token là sha256 hex thường (64) của
// Refresh; TTL 604800 cho session, refresh_token; zset không TTL; Verifier
// thấy phiên hợp lệ.
func TestBoPhien_RedisThat_BatBien(t *testing.T) {
	rdb := testredis.DB15(t)
	ctx := context.Background()
	moc := time.Date(2026, 10, 5, 7, 8, 9, 456_000_000, time.UTC)
	b := NewBoPhien(rdb, cfgCI, func() time.Time { return moc }, func() string { return "4f1d2c3b-0a9e-4d8c-b7a6-5f4e3d2c1b0a" })
	u := NguoiDung{ID: "019ea7e7-2222-7000-8000-000000000003", Role: "SELLER"}
	for _, sidCu := range []string{"", "4f1d2c3b-0a9e-4d8c-b7a6-5f4e3d2c1b0a"} {
		tok, err := b.PhatHanh(ctx, u, sidCu)
		if err != nil {
			t.Fatal(err)
		}
		s, err := rdb.Get(ctx, appredis.Keys.Session(tok.SID)).Result()
		if err != nil {
			t.Fatal(err)
		}
		d := json.NewDecoder(strings.NewReader(s))
		d.UseNumber()
		var keys []string
		var m map[string]any
		if err := json.Unmarshal([]byte(s), &m); err != nil {
			t.Fatal(err)
		}
		tok0, _ := d.Token()
		for d.More() {
			k, _ := d.Token()
			keys = append(keys, k.(string))
			var x any
			_ = d.Decode(&x)
		}
		if tok0 != json.Delim('{') || !slices.Equal(keys, []string{"userId", "role", "createdAt", "lastAuthAt", "lastSeenAt"}) {
			t.Fatalf("session = %s: key %v", s, keys)
		}
		for _, k := range []string{"createdAt", "lastAuthAt", "lastSeenAt"} {
			if !regexp.MustCompile(`"` + k + `":[0-9]{13}[,}]`).MatchString(s) {
				t.Errorf("%s không phải số nguyên ms: %s", k, s)
			}
		}
		if m["userId"] != u.ID || m["role"] != u.Role {
			t.Errorf("userId/role = %v/%v", m["userId"], m["role"])
		}
		diem, err := rdb.ZScore(ctx, appredis.Keys.UserSessions(u.ID), tok.SID).Result()
		if err != nil {
			t.Fatal(err)
		}
		if int64(diem) != moc.UnixMilli() || !strings.Contains(s, `"lastSeenAt":`+strconv.FormatInt(int64(diem), 10)+`}`) {
			t.Errorf("score %v khác lastSeenAt của %s", diem, s)
		}
		h, err := rdb.Get(ctx, appredis.Keys.RefreshToken(tok.SID)).Result()
		if err != nil {
			t.Fatal(err)
		}
		if !reHex64.MatchString(h) || h != sha256Hex(tok.Refresh) {
			t.Errorf("refresh_token = %q, muốn sha256 hex thường của Refresh", h)
		}
		for k, muon := range map[string]time.Duration{
			appredis.Keys.Session(tok.SID):      604800 * time.Second,
			appredis.Keys.RefreshToken(tok.SID): 604800 * time.Second,
			appredis.Keys.UserSessions(u.ID):    -1,
		} {
			got, err := rdb.TTL(ctx, k).Result()
			if err != nil {
				t.Fatal(err)
			}
			if got != muon && got != muon-time.Second {
				t.Errorf("TTL %s = %v, muốn %v", k, got, muon)
			}
		}
		if st, err := (&Verifier{rdb: rdb}).checkSession(ctx, tok.SID); err != nil || st != sessionOK {
			t.Errorf("Verifier: %v, %v; muốn sessionOK", st, err)
		}
	}
}

// NB-032: hai lượt phát cùng sid trong cùng giây iat ra token TRÙNG BYTE và
// SET lại đúng hash cũ, nên refresh token "cũ" vẫn qua GETDEL.
func TestBoPhien_RedisThat_CungGiayTrungByte(t *testing.T) {
	rdb := testredis.DB15(t)
	ctx := context.Background()
	giay := int64(1790812802)
	moc := []int64{giay*1000 + 1, giay*1000 + 1, giay*1000 + 1, giay*1000 + 998, giay*1000 + 998, giay*1000 + 999}
	i := 0
	b := NewBoPhien(rdb, cfgCI, func() time.Time { i++; return time.UnixMilli(moc[i-1]) }, nil)
	u := NguoiDung{ID: "u-nb032", Role: "USER"}
	const sid = "0199f000-0000-4000-8000-0000000000c1"
	t1, err := b.PhatHanh(ctx, u, sid)
	if err != nil {
		t.Fatal(err)
	}
	t2, err := b.PhatHanh(ctx, u, sid)
	if err != nil {
		t.Fatal(err)
	}
	if t1 != t2 {
		t.Fatal("hai lượt cùng giây phải ra token trùng byte (NB-032)")
	}
	if khop, err := b.LayVaXoaRefresh(ctx, sid, t1.Refresh); err != nil || !khop {
		t.Fatalf("refresh token của lượt đầu sau lượt hai: %v, %v; muốn khớp", khop, err)
	}
}

// NB-034: refresh sau logout thu hồi lại và đặt TTL blocklist về 900, ghi đè
// TTL ngắn hơn của logout; phiên đã mất nên Verifier báo thiếu phiên.
func TestBoPhien_RedisThat_ThuHoiSauDangXuat(t *testing.T) {
	rdb := testredis.DB15(t)
	ctx := context.Background()
	moc := time.UnixMilli(1790812800123)
	b := NewBoPhien(rdb, cfgCI, func() time.Time { return moc }, func() string { return "sid-nb034" })
	u := NguoiDung{ID: "u-nb034", Role: "USER"}
	tok, err := b.PhatHanh(ctx, u, "")
	if err != nil {
		t.Fatal(err)
	}
	exp := float64(moc.Unix() + 840)
	if err := b.DangXuat(ctx, tok.SID, u.ID, &exp); err != nil {
		t.Fatal(err)
	}
	if ttl, _ := rdb.TTL(ctx, appredis.Keys.BlocklistSID(tok.SID)).Result(); ttl > 840*time.Second || ttl < 838*time.Second {
		t.Fatalf("TTL blocklist sau logout = %v, muốn 840 s", ttl)
	}
	if co, err := b.CoPhien(ctx, tok.SID); err != nil || co {
		t.Fatalf("CoPhien sau logout = %v, %v", co, err)
	}
	if err := b.ThuHoi(ctx, tok.SID, u.ID); err != nil {
		t.Fatal(err)
	}
	if ttl, _ := rdb.TTL(ctx, appredis.Keys.BlocklistSID(tok.SID)).Result(); ttl > 900*time.Second || ttl < 898*time.Second {
		t.Fatalf("TTL blocklist sau thu hồi = %v, muốn 900 s (NB-034)", ttl)
	}
	if st, _ := (&Verifier{rdb: rdb}).checkSession(ctx, tok.SID); st != sessionMissing {
		t.Fatalf("Verifier = %v, muốn sessionMissing", st)
	}
}

// hookChen chạy chen MỘT lần ngay trước lệnh thứ truoc (đếm từ 0) mà client
// gửi kể từ lúc gắn — dựng chỗ lệnh của luồng thua rơi vào giữa chuỗi lệnh
// của luồng thắng.
type hookChen struct {
	mu    sync.Mutex
	dem   int
	truoc int
	chen  func()
}

func (h *hookChen) DialHook(next goredis.DialHook) goredis.DialHook { return next }
func (h *hookChen) ProcessPipelineHook(next goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return next
}
func (h *hookChen) ProcessHook(next goredis.ProcessHook) goredis.ProcessHook {
	return func(ctx context.Context, cmd goredis.Cmder) error {
		if lenhKetNoi[strings.ToUpper(cmd.Name())] {
			return next(ctx, cmd)
		}
		h.mu.Lock()
		i := h.dem
		h.dem++
		chen := h.chen
		h.mu.Unlock()
		if i == h.truoc && chen != nil {
			chen()
		}
		return next(ctx, cmd)
	}
}

// NB-031, PT-C3 ở mức primitive: hai refresh cùng cookie R0 — W (thắng) và L
// (thua: GETDEL ra nil hay ra hash mới của W) — xen nhau ở các chỗ của KS2
// phien-token/phan-bien-C3/xen-ke-offline.out. Trạng thái sau đúng bốn nhánh:
//
//	(a)  L thu hồi trước GET session của W          ⇒ phiên ma, createdAt bị đặt lại;
//	(b)  giữa GET và SET session của W              ⇒ phiên ma, createdAt giữ;
//	(c)  giữa SET session và SET refresh_token      ⇒ mất phiên, refresh_token còn;
//	(c2) sau SET refresh_token của W (L đã GETDEL nil) ⇒ thu hồi sạch;
//	(d)  L GETDEL sau khi W phát xong (lấy hash mới) ⇒ thu hồi sạch.
//
// Phiên ma (phiên + blocklist): Verifier ra sessionBlocklisted (401 "Token /
// Phiên đăng nhập đã bị thu hồi"), refresh bằng token của W vẫn phát được.
func TestBoPhien_RedisThat_XenKeHaiLuotLamMoi(t *testing.T) {
	const (
		uid = "u-1"
		sid = "0199f000-0000-4000-8000-0000000000c3"
		t0  = int64(1790812798000) // login 2 s trước, như xen-ke-offline.cjs
		tW  = int64(1790812800000)
	)
	for _, ca := range []struct {
		ten         string
		chenTruoc   int // chỉ số lệnh của W.PhatHanh (GET, SET session, ZADD, SET refresh_token, ZCARD); -1: trước PhatHanh; 99: sau
		phien       bool
		createdGiu  bool
		refresh     bool
		trangThaiVf sessionState
	}{
		{"a-truoc-GET", -1, true, false, true, sessionBlocklisted},
		{"b-giua-GET-va-SET", 1, true, true, true, sessionBlocklisted},
		{"c-giua-SET-session-va-SET-refresh", 3, false, false, true, sessionMissing},
		{"c2-sau-SET-refresh", 4, false, false, false, sessionMissing},
		{"d-L-GETDEL-sau-W", 99, false, false, false, sessionMissing},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			ctx := context.Background()
			rdbW := testredis.DB15(t)
			tuyChon := *rdbW.Options() // bản sao: client thứ hai không dùng chung struct Options
			rdbL := goredis.NewClient(&tuyChon)
			t.Cleanup(func() { _ = rdbL.Close() })
			gio := func() time.Time { return time.UnixMilli(tW) }
			bW := NewBoPhien(rdbW, cfgCI, gio, nil)
			bL := NewBoPhien(rdbL, cfgCI, gio, nil)
			r0 := KyRefresh(cfgCI.JWTRefreshSecret, uid, sid, time.UnixMilli(t0))
			napThat(t, rdbW, []truocPhien{
				{Kieu: "string", Khoa: "session:" + sid, GiaTri: ptrChuoi(`{"userId":"u-1","role":"USER","createdAt":1790812798000,"lastAuthAt":1790812798000,"lastSeenAt":1790812798000}`), TTL: 604800},
				{Kieu: "string", Khoa: "refresh_token:" + sid, GiaTri: ptrChuoi(sha256Hex(r0)), TTL: 604800},
				{Kieu: "zset", Khoa: "user_sessions:" + uid, ThanhVien: [][]any{{sid, float64(t0)}}},
			})
			// Luồng service (iam/auth): CoPhien, LayVaXoaRefresh; thua ⇒ ThuHoi(sid, sub).
			luotL := func(muonKhop bool) {
				if co, err := bL.CoPhien(ctx, sid); err != nil || !co {
					t.Fatalf("L: CoPhien = %v, %v", co, err)
				}
				if khop, err := bL.LayVaXoaRefresh(ctx, sid, r0); err != nil || khop != muonKhop {
					t.Fatalf("L: LayVaXoaRefresh = %v, %v", khop, err)
				}
				if err := bL.ThuHoi(ctx, sid, uid); err != nil {
					t.Fatal(err)
				}
			}
			if co, err := bW.CoPhien(ctx, sid); err != nil || !co {
				t.Fatalf("W: CoPhien = %v, %v", co, err)
			}
			if khop, err := bW.LayVaXoaRefresh(ctx, sid, r0); err != nil || !khop {
				t.Fatalf("W: LayVaXoaRefresh = %v, %v", khop, err)
			}
			var tokW BoToken
			var err error
			switch ca.chenTruoc {
			case -1:
				luotL(false)
				tokW, err = bW.PhatHanh(ctx, NguoiDung{ID: uid, Role: "USER"}, sid)
			case 99:
				tokW, err = bW.PhatHanh(ctx, NguoiDung{ID: uid, Role: "USER"}, sid)
				luotL(false) // GETDEL lấy hash MỚI của W: lệch R0 ⇒ thua
			default:
				if co, e := bL.CoPhien(ctx, sid); e != nil || !co {
					t.Fatalf("L: CoPhien = %v, %v", co, e)
				}
				if khop, e := bL.LayVaXoaRefresh(ctx, sid, r0); e != nil || khop {
					t.Fatalf("L: LayVaXoaRefresh = %v, %v; muốn nil (W đã GETDEL)", khop, e)
				}
				rdbW.AddHook(&hookChen{truoc: ca.chenTruoc, chen: func() {
					if e := bL.ThuHoi(ctx, sid, uid); e != nil {
						t.Error(e)
					}
				}})
				tokW, err = bW.PhatHanh(ctx, NguoiDung{ID: uid, Role: "USER"}, sid)
			}
			if err != nil {
				t.Fatalf("W: PhatHanh: %v (W luôn 201)", err)
			}
			s, errS := rdbW.Get(ctx, "session:"+sid).Result()
			if (errS == nil) != ca.phien {
				t.Fatalf("session còn = %v, muốn %v", errS == nil, ca.phien)
			}
			if ca.phien && strings.Contains(s, `"createdAt":1790812798000,`) != ca.createdGiu {
				t.Errorf("session = %s; createdAt giữ muốn %v", s, ca.createdGiu)
			}
			h, errR := rdbW.Get(ctx, "refresh_token:"+sid).Result()
			if (errR == nil) != ca.refresh || (errR == nil && h != sha256Hex(tokW.Refresh)) {
				t.Errorf("refresh_token = %q, %v; muốn còn = %v (hash của W)", h, errR, ca.refresh)
			}
			if bl, errB := rdbW.Get(ctx, "blocklist:sid:"+sid).Result(); errB != nil || bl != "1" {
				t.Errorf("blocklist = %q, %v; muốn \"1\"", bl, errB)
			}
			if st, e := (&Verifier{rdb: rdbW}).checkSession(ctx, sid); e != nil || st != ca.trangThaiVf {
				t.Errorf("Verifier = %v, %v; muốn %v", st, e, ca.trangThaiVf)
			}
			// Refresh lại bằng token của W (KS2 PT-C3 "sau đó"): phiên ma vẫn phát
			// được (blocklist không được đọc), nhánh khác 401 "Phiên…".
			co, e := bW.CoPhien(ctx, sid)
			if e != nil || co != ca.phien {
				t.Fatalf("CoPhien lần hai = %v, %v; muốn %v", co, e, ca.phien)
			}
			if co {
				if khop, e := bW.LayVaXoaRefresh(ctx, sid, tokW.Refresh); e != nil || !khop {
					t.Fatalf("phiên ma: LayVaXoaRefresh(token W) = %v, %v; muốn khớp", khop, e)
				}
			}
		})
	}
}

// Vết của refresh thành công ở mức primitive, nối đúng §4.3 (phần Redis của
// BoPhien; SQL, audit, perms ở iam/auth): GET session; GETDEL refresh_token;
// GET session; SET session EX; ZADD; SET refresh_token EX; ZCARD. Hash mới là
// sha256 của Refresh, viết thường.
func TestBoPhien_RedisThat_VetLamMoiTheoSpec(t *testing.T) {
	rdb := testredis.DB15(t)
	ctx := context.Background()
	const sid = "0199f000-0000-4000-8000-0000000000d1"
	r0 := KyRefresh(cfgCI.JWTRefreshSecret, "u-2", sid, time.UnixMilli(1790812700000))
	napThat(t, rdb, []truocPhien{
		{Kieu: "string", Khoa: "session:" + sid, GiaTri: ptrChuoi(`{"userId":"u-2","role":"USER","createdAt":1790812700000,"lastAuthAt":1790812700000,"lastSeenAt":1790812700000}`), TTL: 604800},
		{Kieu: "string", Khoa: "refresh_token:" + sid, GiaTri: ptrChuoi(sha256Hex(r0)), TTL: 604800},
	})
	v := testredis.GhiVet(rdb)
	b := NewBoPhien(rdb, cfgCI, func() time.Time { return time.UnixMilli(1790812800500) }, nil)
	if co, err := b.CoPhien(ctx, sid); err != nil || !co {
		t.Fatal(co, err)
	}
	if khop, err := b.LayVaXoaRefresh(ctx, sid, r0); err != nil || !khop {
		t.Fatal(khop, err)
	}
	tok, err := b.PhatHanh(ctx, NguoiDung{ID: "u-2", Role: "USER"}, sid)
	if err != nil {
		t.Fatal(err)
	}
	bam := sha256Hex(tok.Refresh)
	muon := [][]string{
		{"GET", "session:" + sid},
		{"GETDEL", "refresh_token:" + sid},
		{"GET", "session:" + sid},
		{"SET", "session:" + sid, `{"userId":"u-2","role":"USER","createdAt":1790812700000,"lastAuthAt":1790812700000,"lastSeenAt":1790812800500}`, "EX", "604800"},
		{"ZADD", "user_sessions:u-2", "1790812800500", sid},
		{"SET", "refresh_token:" + sid, bam, "EX", "604800"},
		{"ZCARD", "user_sessions:u-2"},
	}
	if got := vetLenh(v); !slices.EqualFunc(got, muon, slices.Equal[[]string]) {
		t.Fatalf("vết:\n  %v\nmuốn:\n  %v", got, muon)
	}
}
