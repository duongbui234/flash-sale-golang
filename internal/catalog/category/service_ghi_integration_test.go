package category

// Integration của service ghi (plan sp3a Task 6) trên cây seed KS3, so với
// hành vi Nest đã đo: testdata/ks3-hop-dong.jsonl (p-cat.mjs trên dist thật).
// Ca guard (không ADMIN, CSRF) và thân không phải JSON thuộc router (Task 7);
// ca 400 của ValidationPipe thuộc schema (Task 2) — ở đây chỉ so ca đi tới
// service.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

type yeuCauKS3 struct {
	M    string  `json:"m"`
	P    string  `json:"p"`
	Auth *string `json:"auth"`
	Csrf string  `json:"csrf"`
	Ct   *string `json:"ct"`
	Body *string `json:"body"`
}

type dumpKS3 struct {
	Cat []map[string]any `json:"cat"`
	Clo []string         `json:"clo"`
}

type caKS3 struct {
	Ca     string          `json:"ca"`
	Req    yeuCauKS3       `json:"req"`
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body"`
	DB     dumpKS3         `json:"db"`
}

func (c caKS3) msg() string {
	var b struct {
		Msg string `json:"msg"`
	}
	_ = json.Unmarshal(c.Body, &b)
	return b.Msg
}

func docKS3(t *testing.T) []caKS3 {
	t.Helper()
	raw, err := os.ReadFile("testdata/ks3-hop-dong.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	var ra []caKS3
	for n := 1; sc.Scan(); n++ {
		if n == 1 {
			continue
		}
		var c caKS3
		if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
			t.Fatalf("dòng %d: %v", n, err)
		}
		ra = append(ra, c)
	}
	return ra
}

// svcKS3: service đọc + ghi trên database KS3, đồng hồ cố định.
func svcKS3(t *testing.T, luc time.Time) (*service, *pgxpool.Pool) {
	t.Helper()
	s, pool, _ := svcKS3DB(t, luc)
	return s, pool
}

func svcKS3DB(t *testing.T, luc time.Time) (*service, *pgxpool.Pool, *testdb.DB) {
	t.Helper()
	pool, db := poolKS3(t)
	s := newService(catalogdb.New(pool))
	s.ghi = &cauHinhGhi{pool: pool, now: func() time.Time { return luc }, han: pg.HanTxTheoEnv("development"), log: slog.Default()}
	return s, pool, db
}

var reIDTrongPath = regexp.MustCompile(`^/categories(?:/([^/]+))?(/move)?$`)

// chayCaKS3 gọi service như handler sẽ gọi (schema rồi chuyển thân), trả lỗi
// và data thành công.
func chayCaKS3(ctx context.Context, s *service, r yeuCauKS3) (any, error) {
	m := reIDTrongPath.FindStringSubmatch(r.P)
	if m == nil {
		return nil, fmt.Errorf("path lạ %s", r.P)
	}
	v := jsbody.Undefined
	if r.Body != nil {
		var err error
		if v, err = jsbody.Parse([]byte(*r.Body)); err != nil {
			return nil, err
		}
	}
	chay := func(sc jsquery.SchemaThan) (jsquery.Than, error) { return sc.Validate(v) }
	switch {
	case r.M == "POST":
		th, err := chay(schemaTao)
		if err != nil {
			return nil, err
		}
		return s.Create(ctx, taoTuThan(th))
	case r.M == "PATCH" && m[2] == "":
		th, err := chay(schemaSua)
		if err != nil {
			return nil, err
		}
		return s.Update(ctx, m[1], suaTuThan(th))
	case r.M == "PATCH":
		th, err := chay(schemaChuyen)
		if err != nil {
			return nil, err
		}
		return s.Move(ctx, m[1], chuyenTuThan(th))
	case r.M == "DELETE":
		id, err := s.Delete(ctx, m[1])
		return map[string]string{"id": id}, err
	}
	return nil, fmt.Errorf("method lạ %s", r.M)
}

const seedTS = "2026-01-01T00:00:00.000"

// dumpThat: dump như p-cat.mjs (id seed ⇒ nhãn, id mới ⇒ new:<slug>).
func dumpThat(t *testing.T, pool *pgxpool.Pool) dumpKS3 {
	t.Helper()
	ctx := context.Background()
	rows, err := pool.Query(ctx, `SELECT id::text, name, slug, icon_url, level, "position", parent_id::text, is_active,
		to_char(created_at,'YYYY-MM-DD"T"HH24:MI:SS.MS'), to_char(updated_at,'YYYY-MM-DD"T"HH24:MI:SS.MS')
		FROM catalog.categories ORDER BY slug`)
	if err != nil {
		t.Fatal(err)
	}
	type dong struct {
		id, name, slug       string
		icon, parent         *string
		level, pos           int
		active               bool
		createdAt, updatedAt string
	}
	var ds []dong
	for rows.Next() {
		var d dong
		if err := rows.Scan(&d.id, &d.name, &d.slug, &d.icon, &d.level, &d.pos, &d.parent, &d.active, &d.createdAt, &d.updatedAt); err != nil {
			t.Fatal(err)
		}
		ds = append(ds, d)
	}
	rows.Close()
	nhan := map[string]string{}
	for _, d := range ds {
		if n := nhanKS3(d.id); n != d.id {
			nhan[d.id] = n
		} else {
			nhan[d.id] = "new:" + d.slug
		}
	}
	n := func(s string) string {
		if x, ok := nhan[s]; ok {
			return x
		}
		return nhanKS3(s)
	}
	var out dumpKS3
	for _, d := range ds {
		var parent any
		if d.parent != nil {
			parent = n(*d.parent)
		}
		var icon any
		if d.icon != nil {
			icon = *d.icon
		}
		out.Cat = append(out.Cat, map[string]any{"id": n(d.id), "name": d.name, "slug": d.slug, "icon_url": icon,
			"level": float64(d.level), "position": float64(d.pos), "parent_id": parent, "is_active": d.active,
			"created_at": d.createdAt, "updated_at": d.updatedAt})
	}
	cr, err := pool.Query(ctx, `SELECT ancestor_id::text, descendant_id::text, depth FROM catalog.category_closures`)
	if err != nil {
		t.Fatal(err)
	}
	for cr.Next() {
		var a, d string
		var k int
		if err := cr.Scan(&a, &d, &k); err != nil {
			t.Fatal(err)
		}
		out.Clo = append(out.Clo, fmt.Sprintf("%s>%s:%d", n(a), n(d), k))
	}
	cr.Close()
	slices.Sort(out.Clo)
	return out
}

// soDump: closure trùng; mọi cột trùng trừ thời gian — thời gian seed phải giữ
// seed, thời gian khác seed phải khác seed (đồng hồ hai lượt khác nhau), và
// created_at = updated_at ở bên này thì bên kia cũng vậy.
func soDump(muon, got dumpKS3) string {
	if strings.Join(muon.Clo, " ") != strings.Join(got.Clo, " ") {
		return fmt.Sprintf("closure\n got %v\nmuốn %v", got.Clo, muon.Clo)
	}
	if len(muon.Cat) != len(got.Cat) {
		return fmt.Sprintf("số category %d, muốn %d", len(got.Cat), len(muon.Cat))
	}
	for i := range muon.Cat {
		m, g := muon.Cat[i], got.Cat[i]
		for k, mv := range m {
			gv := g[k]
			if k == "created_at" || k == "updated_at" {
				if (mv == seedTS) != (gv == seedTS) {
					return fmt.Sprintf("%v.%s = %v, muốn %v", m["id"], k, gv, mv)
				}
				continue
			}
			if fmt.Sprint(mv) != fmt.Sprint(gv) {
				return fmt.Sprintf("%v.%s = %v, muốn %v", m["id"], k, gv, mv)
			}
		}
		if (m["created_at"] == m["updated_at"]) != (g["created_at"] == g["updated_at"]) {
			return fmt.Sprintf("%v: created_at = updated_at lệch Nest", m["id"])
		}
	}
	return ""
}

var msgNghiepVu400 = map[string]bool{
	"Không thể chuyển category thành parent của chính nó": true,
	"New parent nằm trong subtree của category này":       true,
}

func TestService_GhiKhopKS3(t *testing.T) {
	soCa := 0
	for _, c := range docKS3(t) {
		r := c.Req
		if r.Auth == nil || *r.Auth != "ADMIN" || r.Csrf != "co" || (r.Ct != nil && *r.Ct != "application/json") {
			continue
		}
		if c.Status == 400 && !msgNghiepVu400[c.msg()] {
			continue
		}
		soCa++
		t.Run(c.Ca, func(t *testing.T) {
			luc := time.Date(2026, 11, 14, 3, 4, 5, 678_000_000, time.UTC)
			s, pool := svcKS3(t, luc)
			_, err := chayCaKS3(context.Background(), s, r)
			muonStatus := c.Status
			gotStatus := map[string]int{"POST": 201}[r.M]
			if gotStatus == 0 {
				gotStatus = 200
			}
			gotMsg := ""
			if err != nil {
				gotStatus, gotMsg = httpx.StatusFor(err)
			}
			if gotStatus != muonStatus {
				t.Fatalf("status %d (%v), muốn %d %q", gotStatus, err, muonStatus, c.msg())
			}
			if err != nil && gotMsg != c.msg() {
				t.Errorf("msg %q, muốn %q", gotMsg, c.msg())
			}
			if d := soDump(c.DB, dumpThat(t, pool)); d != "" {
				t.Error(d)
			}
		})
	}
	if soCa < 35 {
		t.Fatalf("chỉ %d ca tới service, muốn ≥ 35", soCa)
	}
}

func layKS3(t *testing.T, ten string) caKS3 {
	t.Helper()
	for _, c := range docKS3(t) {
		if c.Ca == ten {
			return c
		}
	}
	t.Fatalf("không có ca %s", ten)
	return caKS3{}
}

func idCua(t *testing.T, pool *pgxpool.Pool, nhan string) (parent *string, updatedAt time.Time) {
	t.Helper()
	if err := pool.QueryRow(context.Background(), `SELECT parent_id::text, updated_at FROM catalog.categories WHERE id = $1::uuid`,
		idKS3[nhan]).Scan(&parent, &updatedAt); err != nil {
		t.Fatal(err)
	}
	return
}

func TestMove_ChinhNoVietHoa_500KhongDoi(t *testing.T) {
	s, pool := svcKS3(t, time.Now().UTC())
	truoc := dumpThat(t, pool)
	_, err := s.Move(context.Background(), idKS3["A1"], Truong[string]{Co: true, V: strings.ToUpper(idKS3["A1"])})
	if st, msg := httpx.StatusFor(err); st != 500 || msg != "Internal server error" {
		t.Fatalf("lỗi %v ⇒ %d %q, muốn 500", err, st, msg)
	}
	if d := soDump(truoc, dumpThat(t, pool)); d != "" {
		t.Error("DB đổi:", d)
	}
}

func TestMove_ThanRong_ThanhRoot(t *testing.T) {
	s, pool := svcKS3(t, time.Now().UTC())
	c, err := s.Move(context.Background(), idKS3["A1"], Truong[string]{})
	if err != nil || c.ParentID != nil || c.Level != 0 {
		t.Fatalf("Move rỗng = %+v, %v", c, err)
	}
	if p, _ := idCua(t, pool, "A1"); p != nil {
		t.Errorf("parent_id = %v", *p)
	}
}

func TestMove_ChaRong_500(t *testing.T) {
	s, pool := svcKS3(t, time.Now().UTC())
	truoc := dumpThat(t, pool)
	_, err := s.Move(context.Background(), idKS3["A1"], Truong[string]{Co: true, V: ""})
	if st, _ := httpx.StatusFor(err); st != 500 {
		t.Fatalf("newParentId \"\" ⇒ %v, muốn 500 (Prisma parentId \"\" lỗi uuid)", err)
	}
	if d := soDump(truoc, dumpThat(t, pool)); d != "" {
		t.Error("DB đổi:", d)
	}
}

func TestUpdate_ThanRong_KhongGhi(t *testing.T) {
	s, pool := svcKS3(t, time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC))
	c, err := s.Update(context.Background(), idKS3["A2"], SuaCategory{})
	if err != nil || c.Name != "A2" {
		t.Fatalf("%+v %v", c, err)
	}
	if _, u := idCua(t, pool, "A2"); !u.Equal(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("updated_at = %v, muốn giữ seed", u)
	}
}

func TestDelete_ProductDaXoa_500(t *testing.T) {
	s, _ := svcKS3(t, time.Now().UTC())
	_, err := s.Delete(context.Background(), idKS3["D"])
	if st, _ := httpx.StatusFor(err); st != 500 {
		t.Fatalf("%v, muốn 500", err)
	}
}

func TestDelete_IDVietHoa_TraIDTho(t *testing.T) {
	s, _ := svcKS3(t, time.Now().UTC())
	hoa := strings.ToUpper(idKS3["A1a"])
	id, err := s.Delete(context.Background(), hoa)
	if err != nil || id != hoa {
		t.Fatalf("Delete = %q, %v; muốn %q", id, err, hoa)
	}
}

func TestMove_ChaHienTai_GhiUpdatedAtCayCon(t *testing.T) {
	luc := time.Date(2026, 11, 14, 3, 0, 0, 0, time.UTC)
	s, pool := svcKS3(t, luc)
	if _, err := s.Move(context.Background(), idKS3["A1"], Truong[string]{Co: true, V: idKS3["A"]}); err != nil {
		t.Fatal(err)
	}
	if _, u := idCua(t, pool, "A1"); !u.Equal(luc) {
		t.Errorf("A1.updated_at = %v, muốn đồng hồ client %v", u, luc)
	}
	if _, u := idCua(t, pool, "A1a"); u.Year() == 2026 && u.Month() == 1 {
		t.Errorf("A1a.updated_at giữ seed, muốn NOW() server")
	}
	if c := layKS3(t, "m-cha-hien-tai"); c.Status != 200 {
		t.Fatal("ca Nest đổi")
	}
}

// Hai create cùng slug song song: đúng một dòng; bên thua 409 hay 500 (race
// ngoài transaction như Nest — NB ứng viên d).
func TestCreate_DuaSlug_Mot201MotLoi(t *testing.T) {
	s, pool := svcKS3(t, time.Now().UTC())
	ctx := context.Background()
	for lan := range 20 {
		if _, err := pool.Exec(ctx, `DELETE FROM catalog.categories WHERE slug = 'dua'`); err != nil {
			t.Fatal(err)
		}
		loi := make(chan error, 2)
		for i := range 2 {
			go func() {
				_, err := s.Create(ctx, TaoCategory{Name: fmt.Sprint("x", i), Slug: "dua"})
				loi <- err
			}()
		}
		var ok, xd, l500 int
		for range 2 {
			err := <-loi
			st, _ := httpx.StatusFor(err)
			switch {
			case err == nil:
				ok++
			case st == 409:
				xd++
			case st == 500:
				l500++
			default:
				t.Fatalf("lượt %d: lỗi lạ %v", lan, err)
			}
		}
		var n int
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM catalog.categories WHERE slug = 'dua'`).Scan(&n)
		if ok != 1 || n != 1 {
			t.Fatalf("lượt %d: %d thành công, %d dòng", lan, ok, n)
		}
	}
}

// ID-038: A→B song song B→A2 (A2 thuộc cây A) không bao giờ ra vòng; đúng một
// bên nhận 400 subtree.
func TestMove_DuaCheo_KhongVong(t *testing.T) {
	ctx := context.Background()
	s, pool, db := svcKS3DB(t, time.Now().UTC())
	for lan := range 50 {
		testdb.NapSeed(t, db, "category-ks3.sql")
		loi := make(chan error, 2)
		go func() { _, err := s.Move(ctx, idKS3["A"], Truong[string]{Co: true, V: idKS3["B"]}); loi <- err }()
		go func() { _, err := s.Move(ctx, idKS3["B"], Truong[string]{Co: true, V: idKS3["A2"]}); loi <- err }()
		var so400 int
		for range 2 {
			if err := <-loi; err != nil {
				var um httpx.UserMessager
				if st, _ := httpx.StatusFor(err); st != 400 || !errors.As(err, &um) || um.UserMessage() != "New parent nằm trong subtree của category này" {
					t.Fatalf("lượt %d: lỗi %v", lan, err)
				}
				so400++
			}
		}
		clo := strings.Join(dumpThat(t, pool).Clo, " ")
		if strings.Contains(clo, "A>B:") && strings.Contains(clo, "B>A:") {
			t.Fatalf("lượt %d: vòng cha–con: %s", lan, clo)
		}
		if so400 != 1 {
			t.Fatalf("lượt %d: %d lỗi 400, muốn 1", lan, so400)
		}
	}
}

// ID-038: create con dưới A1 song song move A1 → B: closure của con luôn bằng
// closure của A1 cộng một tầng.
func TestCreate_DuaMove_ClosureDung(t *testing.T) {
	ctx := context.Background()
	s, pool, db := svcKS3DB(t, time.Now().UTC())
	for lan := range 50 {
		testdb.NapSeed(t, db, "category-ks3.sql")
		xong := make(chan error, 2)
		go func() {
			_, err := s.Create(ctx, TaoCategory{Name: "Con", Slug: "con", ParentID: Truong[string]{Co: true, V: idKS3["A1"]}})
			xong <- err
		}()
		go func() { _, err := s.Move(ctx, idKS3["A1"], Truong[string]{Co: true, V: idKS3["B"]}); xong <- err }()
		for range 2 {
			if err := <-xong; err != nil {
				t.Fatalf("lượt %d: %v", lan, err)
			}
		}
		d := dumpThat(t, pool)
		var cuaA1, cuaCon []string
		for _, x := range d.Clo {
			ad := strings.SplitN(x, ">", 2)
			i := strings.LastIndex(ad[1], ":")
			den := []string{ad[1][:i], ad[1][i+1:]}
			if den[0] == "A1" && ad[0] != "A1" {
				cuaA1 = append(cuaA1, ad[0]+":"+den[1])
			}
			if den[0] == "new:con" && ad[0] != "new:con" && ad[0] != "A1" {
				var k int
				fmt.Sscan(den[1], &k)
				cuaCon = append(cuaCon, fmt.Sprintf("%s:%d", ad[0], k-1))
			}
		}
		slices.Sort(cuaA1)
		slices.Sort(cuaCon)
		if strings.Join(cuaA1, ",") != strings.Join(cuaCon, ",") {
			t.Fatalf("lượt %d: tổ tiên A1 %v, của con (−1) %v", lan, cuaA1, cuaCon)
		}
	}
}

// R1 (Nest 475ac71, commit ab2a4b5): move dựng lại product_view.category_path
// cho cả cây con (A1 và A1a) và ghi đúng một event outbox SearchSync /
// category.moved {categoryId: id thô từ path, cursor: null} trong cùng tx.
// Sản phẩm ngoài cây con giữ nguyên category_path.
func TestMove_DungLaiCategoryPathVaGhiOutbox(t *testing.T) {
	luc := time.Date(2026, 12, 19, 3, 0, 0, 0, time.UTC)
	s, pool := svcKS3(t, luc)
	ctx := context.Background()
	them := func(id, cat string) {
		t.Helper()
		if _, err := pool.Exec(ctx, `INSERT INTO catalog.product_view (id, name, status, shop_id, shop_name, category_id, created_at, updated_at, category_path)
			VALUES ($1::uuid, 'sp', 1, $2::uuid, 'shop', $3::uuid, '2026-01-01', '2026-01-01', ARRAY[$4::uuid])`,
			id, "01900000-0000-7000-8000-0000000000ff", cat, idKS3["A"]); err != nil {
			t.Fatal(err)
		}
	}
	them("01900000-0000-7000-8000-000000000101", idKS3["A1"])
	them("01900000-0000-7000-8000-000000000102", idKS3["A1a"])
	them("01900000-0000-7000-8000-000000000103", idKS3["A2"])

	hoa := strings.ToUpper(idKS3["A1"])
	if _, err := s.Move(ctx, hoa, Truong[string]{Co: true, V: idKS3["B"]}); err != nil {
		t.Fatal(err)
	}
	path := func(id string) (string, time.Time) {
		t.Helper()
		var p string
		var u time.Time
		if err := pool.QueryRow(ctx, `SELECT category_path::text, updated_at FROM catalog.product_view WHERE id = $1::uuid`, id).Scan(&p, &u); err != nil {
			t.Fatal(err)
		}
		return p, u
	}
	if p, u := path("01900000-0000-7000-8000-000000000101"); p != "{"+idKS3["B"]+","+idKS3["A1"]+"}" || u.Equal(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("A1: path %s updated_at %v, muốn {B,A1} và NOW() server", p, u)
	}
	if p, _ := path("01900000-0000-7000-8000-000000000102"); p != "{"+idKS3["B"]+","+idKS3["A1"]+","+idKS3["A1a"]+"}" {
		t.Errorf("A1a: path %s, muốn {B,A1,A1a}", p)
	}
	if p, u := path("01900000-0000-7000-8000-000000000103"); p != "{"+idKS3["A"]+"}" || u.Year() != 2026 || u.Month() != 1 {
		t.Errorf("A2 ngoài cây con bị sửa: %s %v", p, u)
	}

	rows, err := pool.Query(ctx, `SELECT aggregate_type, aggregate_id, event_type, payload::text, trace_context IS NULL OR trace_context = 'null'::jsonb, max_retries, created_at FROM platform.outbox_events`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		n++
		var at, aid, et, pl string
		var trNull bool
		var mr int32
		var ca time.Time
		if err := rows.Scan(&at, &aid, &et, &pl, &trNull, &mr, &ca); err != nil {
			t.Fatal(err)
		}
		muonPL := `{"cursor": null, "categoryId": "` + hoa + `"}`
		if at != "SearchSync" || aid != hoa || et != "category.moved" || pl != muonPL || !trNull || mr != 5 || !ca.Equal(luc) {
			t.Errorf("outbox = %s %s %s %s %v %d %v", at, aid, et, pl, trNull, mr, ca)
		}
	}
	if n != 1 {
		t.Errorf("%d event outbox, muốn 1", n)
	}
}
