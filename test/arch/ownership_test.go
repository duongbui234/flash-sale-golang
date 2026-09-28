// test/arch/ownership_test.go
package arch

// Luật SỞ HỮU BẢNG (ADR-004 §3 ý 8, §5, §6): mỗi bảng trong db/schema.sql có
// đúng một module chủ, khai trong db/ownership.yaml. Chạy trong
// `go test ./... -short` (không cần DB, không cần mạng). Ép ba luật:
//
//	(a) Mọi CREATE TABLE trong db/schema.sql có chủ, và mọi mục trong yaml là
//	    bảng có thật. Partition con KẾ THỪA chủ của bảng cha và KHÔNG được khai
//	    riêng. Lý do: module search tự tạo/xoá partition search_log_YYYY_MM mỗi
//	    tháng lúc chạy (NestJS search-log-partition.service.ts:45,79). Danh sách
//	    partition trong schema.sql vì thế chỉ là ảnh chụp; nếu bắt khai từng
//	    partition thì mỗi lần snapshot lại test sẽ đỏ, dù không có quyết định
//	    sở hữu nào mới. Ghi vào partition con được tính là ghi vào bảng gốc.
//	(b) Mọi tham chiếu module (owner, writers, readers) trỏ tới context hợp lệ
//	    ở ADR-004 §4, đúng dạng <ctx>/<module>, hoặc <ctx> nếu là context một
//	    module, VÀ có trong danh sách module đóng moduleADR004 (ADR-004 §8.4).
//	    Mỗi ngoại lệ ghi phải có lý do, và các cột trong update phải có thật.
//	(c) Mọi INSERT/UPDATE/DELETE/TRUNCATE/MERGE trong
//	    db/query/<ctx>/<module>[_<chủ đề>].sql chỉ được nhắm bảng do module đó
//	    sở hữu, hoặc bảng có module đó trong writers: đúng thao tác, và nếu là
//	    UPDATE thì đúng cột. Và module chỉ được gọi method sqlc sinh từ file
//	    query của chính nó (kiemGoiMethodSinh, ADR-004 §8.2).
//
// Cộng luật so-huu-dong (spec SP1 §12.2) cho SQL ĐỘNG trong store_dynamic.go:
// cả phía ghi lẫn phía đọc (owner/readers + comment `// cross-read:`), xem
// kiemSoHuuDong.
//
// Phía ĐỌC của file .sql tĩnh không ép ở đây. ADR-004 §6: đọc chéo giữ trật
// tự bằng header `-- cross-read:` và `readers`.
//
// Mỗi luật có hai loại test:
//   - test "tổng hợp": dữ liệu viết ngay trong file, gồm ca ĐỎ và ca XANH, để
//     chứng minh luật biết đỏ;
//   - test chạy trên file thật của repo.

import (
	"bytes"
	"cmp"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const (
	duongSchema    = "../../db/schema.sql"
	duongOwnership = "../../db/ownership.yaml"
	thuMucQuery    = "../../db/query"
	thuMucInternal = "../../internal"
)

var (
	contextNhieuModule, contextMotModule = contextSoHuu(contextADR004)
	// Tên module = tên package Go (ADR-004 §5): chữ thường, không gạch ngang, không gạch dưới.
	reTenModule = regexp.MustCompile(`^[a-z][a-z0-9]*$`)
)

// contextSoHuu tách context theo số module cho luật sở hữu, DẪN XUẤT từ
// contextADR004 (policy_test.go, ADR-004 §4) chứ không chép tay: bỏ một
// context khỏi policy thì owner/writers/readers nhắc tới nó cũng bị từ chối.
// Cộng thêm "platform" (nhiều module): platform không phải context nghiệp vụ
// nhưng các cơ chế dùng chung (platform/storage, platform/audit,
// platform/inbox) là chủ bảng hạ tầng (ADR-004 §4, db/ownership.yaml).
func contextSoHuu(ctx map[string]bool) (nhieu, mot map[string]bool) {
	nhieu, mot = map[string]bool{"platform": true}, map[string]bool{}
	for c, nhieuModule := range ctx {
		if nhieuModule {
			nhieu[c] = true
		} else {
			mot[c] = true
		}
	}
	return nhieu, mot
}

// ─── db/ownership.yaml ──────────────────────────────────────────────────────

type fileSoHuu struct {
	Tables map[string]soHuuBang `yaml:"tables"`
}

type soHuuBang struct {
	Owner   string       `yaml:"owner"`
	Writers []ngoaiLeGhi `yaml:"writers"`
	Readers []string     `yaml:"readers"`
}

// ngoaiLeGhi: một module KHÁC chủ được ghi bảng. INSERT và DELETE cấp theo
// dòng. UPDATE cấp theo cột; danh sách rỗng nghĩa là không được UPDATE.
type ngoaiLeGhi struct {
	Module string   `yaml:"module"`
	Insert bool     `yaml:"insert"`
	Delete bool     `yaml:"delete"`
	Update []string `yaml:"update"`
	Why    string   `yaml:"why"`
}

func napSoHuu(data []byte) (*fileSoHuu, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	// Gõ sai khoá (vd "writer:") phải báo lỗi, không được bỏ qua êm: bỏ qua
	// êm nghĩa là một ngoại lệ tưởng đã khai hoá ra không có hiệu lực.
	dec.KnownFields(true)
	var f fileSoHuu
	if err := dec.Decode(&f); err != nil {
		return nil, err
	}
	if len(f.Tables) == 0 {
		return nil, fmt.Errorf("không có mục nào dưới 'tables'")
	}
	return &f, nil
}

// ─── db/schema.sql ──────────────────────────────────────────────────────────

type bangSchema struct {
	dong int
	cot  map[string]bool
	cha  string // chỉ partition con mới có: tên bảng cha trực tiếp
}

type schemaDB struct {
	bang map[string]*bangSchema // khoá "<schema>.<bảng>" đã chuẩn hoá
}

const tenSQL = `(?:"(?:[^"]|"")+"|[\w$]+)(?:\s*\.\s*(?:"(?:[^"]|"")+"|[\w$]+))?`

var (
	reCreateTable = regexp.MustCompile(`(?i)^\s*CREATE\s+(?:(?:GLOBAL|LOCAL)\s+)?(?:(?:TEMP|TEMPORARY|UNLOGGED)\s+)?TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?(` + tenSQL + `)(.*)$`)
	rePartitionOf = regexp.MustCompile(`(?i)^\s*PARTITION\s+OF\s+(` + tenSQL + `)`)
	reAttach      = regexp.MustCompile(`(?i)^\s*ALTER\s+TABLE\s+(?:IF\s+EXISTS\s+)?(?:ONLY\s+)?(` + tenSQL + `)\s+ATTACH\s+PARTITION\s+(` + tenSQL + `)`)
	reRangBuoc    = regexp.MustCompile(`(?i)^(CONSTRAINT|PRIMARY|UNIQUE|CHECK|FOREIGN|EXCLUDE|LIKE)\b`)
	// pg_dump ghi đúng một header như thế này cho mỗi bảng. Đây là nguồn đếm
	// độc lập với reCreateTable, dùng để chặn trường hợp parser lặng lẽ bỏ sót
	// một dạng CREATE TABLE.
	reHeaderPgDump = regexp.MustCompile(`(?m)^-- Name: [^;]+; Type: TABLE; Schema: `)
)

// chuanHoaTen: `"Catalog".Products` → `Catalog.products`. Tên không có ngoặc
// kép được hạ về chữ thường, tên có ngoặc kép giữ nguyên, như Postgres.
func chuanHoaTen(raw string) string {
	var phan []string
	var cur strings.Builder
	trongNhay, coNhay := false, false
	chot := func() {
		s := cur.String()
		if !coNhay {
			s = strings.ToLower(s)
		}
		phan = append(phan, s)
		cur.Reset()
		coNhay = false
	}
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		switch {
		case c == '"' && trongNhay && i+1 < len(raw) && raw[i+1] == '"':
			cur.WriteByte('"')
			i++
		case c == '"':
			trongNhay = !trongNhay
			coNhay = true
		case c == '.' && !trongNhay:
			chot()
		case (c == ' ' || c == '\t') && !trongNhay:
		default:
			cur.WriteByte(c)
		}
	}
	chot()
	return strings.Join(phan, ".")
}

func docSchema(src string) (*schemaDB, error) {
	s := &schemaDB{bang: map[string]*bangSchema{}}
	dongs := strings.Split(src, "\n")
	type ganPartition struct {
		cha, con string
		dong     int
	}
	var gan []ganPartition
	for i := 0; i < len(dongs); i++ {
		if m := reAttach.FindStringSubmatch(dongs[i]); m != nil {
			gan = append(gan, ganPartition{chuanHoaTen(m[1]), chuanHoaTen(m[2]), i + 1})
			continue
		}
		m := reCreateTable.FindStringSubmatch(dongs[i])
		if m == nil {
			continue
		}
		ten := chuanHoaTen(m[1])
		if _, lap := s.bang[ten]; lap {
			return nil, fmt.Errorf("db/schema.sql:%d: CREATE TABLE %s lặp", i+1, ten)
		}
		b := &bangSchema{dong: i + 1, cot: map[string]bool{}}
		s.bang[ten] = b
		if p := rePartitionOf.FindStringSubmatch(m[2]); p != nil {
			// PARTITION OF không liệt kê cột: cột lấy từ bảng cha ở dưới.
			gan = append(gan, ganPartition{chuanHoaTen(p[1]), ten, i + 1})
			continue
		}
		if !strings.Contains(m[2], "(") {
			return nil, fmt.Errorf("db/schema.sql:%d: không hiểu dạng CREATE TABLE %s", i+1, ten)
		}
		// pg_dump ghi mỗi cột một dòng; ràng buộc thì nằm ở ALTER TABLE hoặc
		// ở dòng CONSTRAINT.
		for i++; i < len(dongs); i++ {
			d := strings.TrimSpace(dongs[i])
			if strings.HasPrefix(d, ")") {
				break
			}
			if d == "" || strings.HasPrefix(d, "--") || reRangBuoc.MatchString(d) {
				continue
			}
			b.cot[tenCotDau(d)] = true
		}
	}
	for _, g := range gan {
		con, cha := s.bang[g.con], s.bang[g.cha]
		if con == nil || cha == nil {
			return nil, fmt.Errorf("db/schema.sql:%d: partition %s → %s trỏ tới bảng không có", g.dong, g.con, g.cha)
		}
		con.cha = g.cha
	}
	for ten, b := range s.bang {
		if b.cha != "" && len(b.cot) == 0 {
			b.cot = s.bang[s.goc(ten)].cot
		}
	}
	if len(s.bang) == 0 {
		return nil, fmt.Errorf("db/schema.sql: không đọc được CREATE TABLE nào")
	}
	return s, nil
}

func tenCotDau(dong string) string {
	if strings.HasPrefix(dong, `"`) {
		if j := strings.Index(dong[1:], `"`); j >= 0 {
			return dong[1 : 1+j]
		}
	}
	return strings.ToLower(strings.TrimSuffix(strings.Fields(dong)[0], ","))
}

// goc: bảng gốc của một chuỗi partition. Partition lồng nhiều tầng thì đi
// ngược lên tới tận gốc.
func (s *schemaDB) goc(ten string) string {
	daQua := map[string]bool{}
	for {
		b := s.bang[ten]
		if b == nil || b.cha == "" || daQua[ten] {
			return ten
		}
		daQua[ten] = true
		ten = b.cha
	}
}

// ─── Luật (a): mọi bảng có chủ ──────────────────────────────────────────────

func kiemMoiBangCoChu(s *schemaDB, f *fileSoHuu) []string {
	var loi []string
	for _, ten := range slices.Sorted(maps.Keys(s.bang)) {
		b := s.bang[ten]
		_, daKhai := f.Tables[ten]
		if b.cha != "" {
			goc := s.goc(ten)
			switch {
			case daKhai:
				loi = append(loi, fmt.Sprintf("%s là partition của %s: partition con kế thừa chủ bảng cha, xoá mục %s khỏi db/ownership.yaml", ten, b.cha, ten))
			case strings.TrimSpace(f.Tables[goc].Owner) == "":
				loi = append(loi, fmt.Sprintf("%s (partition của %s) không có chủ vì bảng gốc %s chưa có chủ", ten, b.cha, goc))
			}
			continue
		}
		switch {
		case !daKhai:
			loi = append(loi, fmt.Sprintf("db/schema.sql:%d: bảng %s chưa có chủ trong db/ownership.yaml", b.dong, ten))
		case strings.TrimSpace(f.Tables[ten].Owner) == "":
			loi = append(loi, fmt.Sprintf("bảng %s có mục trong db/ownership.yaml nhưng owner rỗng", ten))
		}
	}
	for _, ten := range slices.Sorted(maps.Keys(f.Tables)) {
		if s.bang[ten] == nil {
			loi = append(loi, fmt.Sprintf("db/ownership.yaml khai %s nhưng db/schema.sql không có bảng này (đã xoá hay đổi tên?)", ten))
		}
	}
	return loi
}

// ─── Luật (b): tham chiếu module hợp lệ ─────────────────────────────────────

func danhSachContext() string {
	return strings.Join(slices.Sorted(maps.Keys(contextNhieuModule)), ", ") + " (nhiều module); " +
		strings.Join(slices.Sorted(maps.Keys(contextMotModule)), ", ") + " (một module)"
}

// moduleDong: tập của moduleADR004 (policy_test.go), danh sách module đóng.
var moduleDong = tapChuoi(moduleADR004)

func tapChuoi(ds []string) map[string]bool {
	m := map[string]bool{}
	for _, s := range ds {
		m[s] = true
	}
	return m
}

// loiModuleID trả "" nếu id hợp lệ — đúng dạng VÀ có trong danh sách module
// đóng (ADR-004 §8.4) — ngược lại trả mô tả lỗi.
func loiModuleID(id string) string {
	if e := loiDangModuleID(id); e != "" {
		return e
	}
	if !moduleDong[id] {
		return fmt.Sprintf("%q: không có trong danh sách module đóng moduleADR004 (policy_test.go) — gõ nhầm? "+
			"Module mới phải khai ở ADR-004 §4 và moduleADR004 trước (ADR-004 §8.4)", id)
	}
	return ""
}

// kiemDanhSachModule: chính danh sách module đóng phải đúng dạng, không lặp,
// và mọi context (kể cả platform) có ít nhất một module — bỏ một context
// khỏi policy thì các mục của nó đỏ ở đây.
func kiemDanhSachModule(ds []string) []string {
	var loi []string
	daThay, coModule := map[string]bool{}, map[string]bool{}
	for _, id := range ds {
		if e := loiDangModuleID(id); e != "" {
			loi = append(loi, "moduleADR004: "+e)
			continue
		}
		if daThay[id] {
			loi = append(loi, fmt.Sprintf("moduleADR004: %q khai lặp", id))
		}
		daThay[id] = true
		coModule[ctxCua(id)] = true
	}
	for _, ctx := range slices.Sorted(maps.Keys(contextNhieuModule)) {
		if !coModule[ctx] {
			loi = append(loi, "moduleADR004: context "+ctx+" không có module nào — khai module của nó (ADR-004 §4)")
		}
	}
	for _, ctx := range slices.Sorted(maps.Keys(contextMotModule)) {
		if !coModule[ctx] {
			loi = append(loi, "moduleADR004: context "+ctx+" không có module nào — context một module ghi đúng tên context")
		}
	}
	return loi
}

// loiDangModuleID trả "" nếu id đúng dạng <ctx>/<module> hoặc <ctx> với
// context có thật (chưa xét danh sách đóng), ngược lại trả mô tả lỗi.
func loiDangModuleID(id string) string {
	p := strings.Split(id, "/")
	switch {
	case len(p) > 2:
		return fmt.Sprintf("%q sai dạng: phải là <ctx>/<module> hoặc <ctx>", id)
	case contextMotModule[p[0]] && len(p) == 1:
		return ""
	case contextMotModule[p[0]]:
		return fmt.Sprintf("%q: %s là context một module, ghi %s, không có /<module>", id, p[0], p[0])
	case contextNhieuModule[p[0]] && len(p) == 1:
		return fmt.Sprintf("%q: context %s có nhiều module, ghi %s/<module>", id, p[0], p[0])
	case contextNhieuModule[p[0]] && !reTenModule.MatchString(p[1]):
		return fmt.Sprintf("%q: tên module phải là tên package Go, chữ thường, không gạch (ADR-004 §5)", id)
	case contextNhieuModule[p[0]]:
		return ""
	default:
		return fmt.Sprintf("%q: context %q không có trong ADR-004 §4 [%s]", id, p[0], danhSachContext())
	}
}

func kiemThamChieuModule(s *schemaDB, f *fileSoHuu) []string {
	var loi []string
	for _, ten := range slices.Sorted(maps.Keys(f.Tables)) {
		m := f.Tables[ten]
		// owner rỗng đã do luật (a) báo, không báo lặp ở đây.
		if m.Owner != "" {
			if e := loiModuleID(m.Owner); e != "" {
				loi = append(loi, ten+": owner "+e)
			}
		}
		daGhi := map[string]bool{}
		for _, w := range m.Writers {
			tag := fmt.Sprintf("%s: writers[%s]", ten, w.Module)
			if e := loiModuleID(w.Module); e != "" {
				loi = append(loi, tag+": "+e)
			}
			if w.Module == m.Owner {
				loi = append(loi, tag+": trùng owner, chủ không cần khai ngoại lệ")
			}
			if daGhi[w.Module] {
				loi = append(loi, tag+": khai lặp, hãy gộp thành một mục")
			}
			daGhi[w.Module] = true
			if !w.Insert && !w.Delete && len(w.Update) == 0 {
				loi = append(loi, tag+": không cấp thao tác nào (insert/delete/update)")
			}
			if strings.TrimSpace(w.Why) == "" {
				loi = append(loi, tag+": thiếu why, mọi ngoại lệ ghi phải có lý do và bằng chứng")
			}
			if b := s.bang[ten]; b != nil {
				for _, c := range w.Update {
					if !b.cot[c] {
						loi = append(loi, fmt.Sprintf("%s: update cột %q không có trong bảng", tag, c))
					}
				}
			}
		}
		daDoc := map[string]bool{}
		for _, r := range m.Readers {
			tag := fmt.Sprintf("%s: readers[%s]", ten, r)
			if e := loiModuleID(r); e != "" {
				loi = append(loi, tag+": "+e)
			}
			if r == m.Owner {
				loi = append(loi, tag+": trùng owner, chủ không cần khai là reader")
			}
			if daDoc[r] {
				loi = append(loi, tag+": khai lặp")
			}
			daDoc[r] = true
		}
	}
	return loi
}

// ─── Luật (c): query chỉ ghi bảng được phép ─────────────────────────────────
//
// Luật (c) ép quy tắc ghi: trích xuất INSERT/UPDATE/DELETE từ các file *.sql
// trong db/query/<ctx>/<module>* và kiểm rằng module chỉ được ghi bảng do module
// đó sở hữu hoặc bảng có tên module đó trong writers (cột đúng nếu UPDATE).
//
// ĐƯỢC ĐẢM BẢO (giữa các context, do compiler bảo chứng):
//   Luật (c) kiểm quyền ghi xuyên ranh giới context. Package sqlc `<ctx>db`
//   nằm ở internal/<ctx>/internal/<ctx>db nên code ngoài context KHÔNG import
//   được (luật internal/ của compiler). Vì vậy một context chỉ ghi bảng qua
//   file query ở db/query/<ctx>/ của chính nó, và luật (c) đối chiếu từng file
//   đó với db/ownership.yaml (chủ bảng + writers).
//
// GIỚI HẠN:
//   - TRONG MỘT CONTEXT: module của câu ghi được suy ra từ TÊN FILE. Mọi
//     module trong context đều import được package `<ctx>db` chung; việc
//     module X chỉ gọi method sinh từ file query tên X do kiemGoiMethodSinh
//     ép (bên dưới), theo tên method trên AST.
//   - CHỈ ĐỌC db/query/**/*.sql: SQL viết tay trong file .go KHÔNG bị quét
//     (ADR-004 §5); SQL động trong store_dynamic.go do luật so-huu-dong quét.
//   - Thân `DO $$…$$` là MỘT token chuỗi với tachToken, nên câu ghi bên trong
//     không được đếm; `TRUNCATE … CASCADE` chỉ tính các bảng được liệt kê,
//     không tính bảng của chủ khác bị CASCADE xoá theo.
//   - PHÍA ĐỌC (SELECT): không bị ép, xem ADR-004 §6.

// moduleCuaFileQuery suy ra module từ đường dẫn tính từ db/query, vd
// "catalog/product_detail.sql" → "catalog/product", "search/search_log.sql" →
// "search". Trả (id, "") nếu hợp lệ, hoặc ("", lỗi).
func moduleCuaFileQuery(duong string) (string, string) {
	p := strings.Split(duong, "/")
	if len(p) != 2 {
		return "", "sai vị trí: file query phải nằm ở db/query/<ctx>/<module>[_<chủ đề>].sql (ADR-004 §5)"
	}
	ctx := p[0]
	mod, chuDe, coChuDe := strings.Cut(strings.TrimSuffix(p[1], ".sql"), "_")
	switch {
	case coChuDe && chuDe == "":
		return "", fmt.Sprintf("tên file %q có '_' nhưng chủ đề rỗng", p[1])
	case contextMotModule[ctx] && mod != ctx:
		return "", fmt.Sprintf("%s là context một module, tên file phải là %s[_<chủ đề>].sql", ctx, ctx)
	case contextMotModule[ctx]:
		return ctx, ""
	case contextNhieuModule[ctx] && !reTenModule.MatchString(mod):
		return "", fmt.Sprintf("tên module %q phải là tên package Go, chữ thường, không gạch (ADR-004 §5)", mod)
	case contextNhieuModule[ctx]:
		return ctx + "/" + mod, ""
	default:
		return "", fmt.Sprintf("context %q không có trong ADR-004 §4 [%s]", ctx, danhSachContext())
	}
}

func kiemQueryGhi(s *schemaDB, f *fileSoHuu, files map[string]string) []string {
	var loi []string
	for _, duong := range slices.Sorted(maps.Keys(files)) {
		mod, e := moduleCuaFileQuery(duong)
		if e != "" {
			loi = append(loi, "db/query/"+duong+": "+e)
			continue
		}
		for _, g := range timThaoTacGhi(files[duong]) {
			if e := kiemMotThaoTac(s, f, mod, g); e != "" {
				loi = append(loi, fmt.Sprintf("db/query/%s:%d: %s", duong, g.dong, e))
			}
		}
	}
	return loi
}

func kiemMotThaoTac(s *schemaDB, f *fileSoHuu, mod string, g thaoTacGhi) string {
	OP := strings.ToUpper(g.op)
	switch {
	case g.bang == "":
		return OP + ": không đọc được bảng đích"
	case !g.coSchema:
		return fmt.Sprintf("%s %s: phải ghi đủ <schema>.<bảng>, không dựa vào search_path", OP, g.bang)
	case s.bang[g.bang] == nil:
		return fmt.Sprintf("%s %s: bảng không có trong db/schema.sql", OP, g.bang)
	}
	goc := s.goc(g.bang)
	tenHien := g.bang
	if goc != g.bang {
		tenHien = fmt.Sprintf("%s (partition của %s)", g.bang, goc)
	}
	m := f.Tables[goc]
	if m.Owner == "" {
		return fmt.Sprintf("%s %s: bảng chưa có chủ trong db/ownership.yaml", OP, tenHien)
	}
	if m.Owner == mod {
		return ""
	}
	i := slices.IndexFunc(m.Writers, func(w ngoaiLeGhi) bool { return w.Module == mod })
	if i < 0 {
		return fmt.Sprintf("module %s %s %s: chủ là %s, và %s không có trong writers", mod, OP, tenHien, m.Owner, mod)
	}
	w := m.Writers[i]
	switch g.op {
	case "insert":
		if w.Insert {
			return ""
		}
	case "delete":
		if w.Delete {
			return ""
		}
	case "merge":
		return fmt.Sprintf("module %s MERGE %s: MERGE gộp insert/update/delete nên chỉ chủ (%s) được dùng", mod, tenHien, m.Owner)
	case "update":
		if len(w.Update) == 0 {
			break
		}
		if len(g.cot) == 0 {
			return fmt.Sprintf("module %s UPDATE %s: không đọc được cột trong SET, writers chỉ cấp cột %s", mod, tenHien, strings.Join(w.Update, ", "))
		}
		var la []string
		for _, c := range g.cot {
			if !slices.Contains(w.Update, c) {
				la = append(la, c)
			}
		}
		if len(la) == 0 {
			return ""
		}
		return fmt.Sprintf("module %s UPDATE %s cột %s: writers chỉ cấp cột %s", mod, tenHien, strings.Join(la, ", "), strings.Join(w.Update, ", "))
	}
	return fmt.Sprintf("module %s %s %s: writers của %s không cấp thao tác %s (chủ là %s)", mod, OP, tenHien, mod, g.op, m.Owner)
}

// ─── Luật (c) theo method sinh ──────────────────────────────────────────────
//
// Luật (c) ở trên suy module từ TÊN FILE .sql, trong khi mọi module của một
// context đều import được <ctx>db chung — module A vẫn gọi được method sinh
// từ file query của module B. Luật này đóng lỗ đó (ADR-004 §8.2, spec SP1 §8):
//
//  1. Lập map method → file query nguồn từ code sqlc sinh (file có dòng đầu
//     headerSqlc): package sqlc ở internal/<ctx>/internal/<ctx>db/ (query ở
//     db/query/<ctx>/) và internal/platform/platformdb/ (query ở
//     db/query/platform/). sqlc sinh <nguồn>.sql thành <nguồn>.sql.go, nên
//     mỗi method trên *Queries trong file đó sinh từ đúng file query ấy.
//  2. Mọi file .go (cả _test.go) import được package sqlc đó — cây
//     internal/<ctx>/ với <ctx>db, platformDBDuocImport với platformdb — có
//     selector x.M (gọi, method value, gọi qua interface nhỏ của bên dùng)
//     trùng tên một method sinh M: module của file phải là module của file
//     query sinh ra M.
//
// Chỉ AST, không go/types: tên method sqlc là duy nhất trong một package, và
// service gọi query qua interface nhỏ không export (ADR-004 §5) nên lời gọi
// không lộ kiểu *Queries nào — go/types sẽ bỏ sót đúng đường chính. Giá phải
// trả: method viết tay trùng tên một method sinh của module khác cùng context
// cũng bị tính; đặt tên query khác đi.

type methodSinh struct {
	fileQuery string // tính từ db/query, vd "catalog/category.sql"
	module    string
}

// kiemGoiMethodSinh nhận nội dung file .go (khoá: đường dẫn từ gốc repo, dạng
// "internal/..."), trả vi phạm, số method sinh đã lập map và số selector đã
// khớp một method sinh (để test trên repo thật chặn xanh rỗng).
func kiemGoiMethodSinh(files map[string]string) (loi []string, soMethod, soGoi int) {
	fset := token.NewFileSet()
	sinh := map[string]map[string]methodSinh{} // thư mục package sqlc → method → nguồn
	for _, rel := range slices.Sorted(maps.Keys(files)) {
		d := path.Dir(rel)
		ctx, laSqlc := ctxCuaThuMucSqlc(d)
		dongDau, _, _ := strings.Cut(files[rel], "\n")
		if !laSqlc || dongDau != headerSqlc || !strings.HasSuffix(rel, ".sql.go") {
			continue
		}
		fileQuery := ctx + "/" + strings.TrimSuffix(path.Base(rel), ".go")
		mod, e := moduleCuaFileQuery(fileQuery)
		if e != "" {
			loi = append(loi, fmt.Sprintf("%s: sinh từ db/query/%s: %s", rel, fileQuery, e))
			continue
		}
		f, err := parser.ParseFile(fset, rel, files[rel], parser.SkipObjectResolution)
		if err != nil {
			loi = append(loi, err.Error())
			continue
		}
		for _, decl := range f.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Recv == nil || len(fd.Recv.List) != 1 || !laQueries(fd.Recv.List[0].Type) {
				continue
			}
			if sinh[d] == nil {
				sinh[d] = map[string]methodSinh{}
			}
			sinh[d][fd.Name.Name] = methodSinh{fileQuery, mod}
			soMethod++
		}
	}

	for _, rel := range slices.Sorted(maps.Keys(files)) {
		d := path.Dir(rel)
		if _, laSqlc := ctxCuaThuMucSqlc(d); laSqlc {
			continue // chính package sqlc
		}
		var toi []map[string]methodSinh
		for _, dSinh := range slices.Sorted(maps.Keys(sinh)) {
			if coTheImportSqlc(d, dSinh) {
				toi = append(toi, sinh[dSinh])
			}
		}
		if len(toi) == 0 {
			continue
		}
		f, err := parser.ParseFile(fset, rel, files[rel], parser.SkipObjectResolution)
		if err != nil {
			loi = append(loi, err.Error())
			continue
		}
		modGoi := moduleCuaPkgGo(d)
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			for _, ms := range toi {
				m, co := ms[sel.Sel.Name]
				if !co {
					continue
				}
				soGoi++
				dong := fset.Position(sel.Sel.Pos()).Line
				switch {
				case modGoi == "":
					loi = append(loi, fmt.Sprintf("%s:%d: gọi %s (sinh từ db/query/%s) nhưng không suy được module "+
						"của bên gọi — code gọi query phải nằm trong một module (ADR-004 §5)", rel, dong, sel.Sel.Name, m.fileQuery))
				case modGoi != m.module:
					loi = append(loi, fmt.Sprintf("%s:%d: module %s gọi %s — method sinh từ db/query/%s (module %s); "+
						"module chỉ được gọi method sinh từ file query của chính nó (ADR-004 §8.2)",
						rel, dong, modGoi, sel.Sel.Name, m.fileQuery, m.module))
				}
			}
			return true
		})
	}
	return loi, soMethod, soGoi
}

// ctxCuaThuMucSqlc: d là package sqlc — internal/platform/platformdb (query ở
// db/query/platform) hoặc internal/<ctx đã khai>/internal/<ctx>db (query ở
// db/query/<ctx>). Trả tên thư mục query.
func ctxCuaThuMucSqlc(d string) (string, bool) {
	if d == relPlatformDB {
		return "platform", true
	}
	p := strings.Split(d, "/")
	if len(p) == 4 && p[0] == "internal" && p[2] == "internal" && p[3] == p[1]+"db" {
		_, co := contextADR004[p[1]]
		return p[1], co
	}
	return "", false
}

// coTheImportSqlc: package ở dGoi import được package sqlc ở dSinh — <ctx>db
// chỉ trong cây internal/<ctx>/ (luật internal/ của compiler), platformdb chỉ
// trong platformDBDuocImport (ADR-004 §5 luật 8).
func coTheImportSqlc(dGoi, dSinh string) bool {
	if dSinh == relPlatformDB {
		return duoiMot(dGoi, platformDBDuocImport)
	}
	ctx, _ := ctxCuaThuMucSqlc(dSinh)
	return duoi(dGoi, "internal/"+ctx)
}

// moduleCuaPkgGo: module của package Go ở thư mục d, cùng dạng id với
// moduleCuaFileQuery — "<ctx>/<module>", "<ctx một module>", "platform/<x>",
// hoặc theo moduleGoiNgoaiCay. "" nếu không suy được (vd file đặt thẳng ở
// thư mục gom nhóm internal/<ctx>/).
func moduleCuaPkgGo(d string) string {
	for goc, m := range moduleGoiNgoaiCay {
		if duoi(d, goc) {
			return m
		}
	}
	p := strings.Split(d, "/")
	switch {
	case len(p) < 2 || p[0] != "internal":
		return ""
	case contextMotModule[p[1]]:
		return p[1]
	case contextNhieuModule[p[1]] && len(p) >= 3 && p[2] != "internal":
		return p[1] + "/" + p[2] // cả platform/<x>: contextSoHuu coi platform là nhiều module
	}
	return ""
}

// laQueries: kiểu receiver là Queries hoặc *Queries.
func laQueries(e ast.Expr) bool {
	if s, ok := e.(*ast.StarExpr); ok {
		e = s.X
	}
	id, ok := e.(*ast.Ident)
	return ok && id.Name == "Queries"
}

// ─── Test trên file thật của repo ───────────────────────────────────────────

func docFile(t *testing.T, duong string) string {
	t.Helper()
	b, err := os.ReadFile(duong)
	if err != nil {
		t.Fatalf("đọc %s: %v", duong, err)
	}
	return string(b)
}

func napThat(t *testing.T) (*schemaDB, *fileSoHuu, string) {
	t.Helper()
	src := docFile(t, duongSchema)
	s, err := docSchema(src)
	if err != nil {
		t.Fatal(err)
	}
	f, err := napSoHuu([]byte(docFile(t, duongOwnership)))
	if err != nil {
		t.Fatalf("db/ownership.yaml: %v", err)
	}
	return s, f, src
}

func baoLoi(t *testing.T, luat string, loi []string) {
	t.Helper()
	if len(loi) > 0 {
		t.Errorf("%s: %d vi phạm\n  %s", luat, len(loi), strings.Join(loi, "\n  "))
	}
}

func TestOwnership_MoiBangCoChu(t *testing.T) {
	s, f, src := napThat(t)
	if n := len(reHeaderPgDump.FindAllString(src, -1)); n != len(s.bang) {
		t.Fatalf("parser đọc được %d CREATE TABLE nhưng pg_dump có %d header TABLE: sửa docSchema trước", len(s.bang), n)
	}
	baoLoi(t, "(a) mọi bảng có chủ", kiemMoiBangCoChu(s, f))
	con := 0
	for _, b := range s.bang {
		if b.cha != "" {
			con++
		}
	}
	t.Logf("đã kiểm %d CREATE TABLE: %d bảng khai chủ + %d partition con kế thừa", len(s.bang), len(f.Tables), con)
}

func TestOwnership_ThamChieuModuleHopLe(t *testing.T) {
	s, f, _ := napThat(t)
	baoLoi(t, "(b) tham chiếu module hợp lệ", kiemThamChieuModule(s, f))
}

func TestOwnership_QueryChiGhiBangDuocPhep(t *testing.T) {
	s, f, _ := napThat(t)
	files := map[string]string{}
	err := filepath.WalkDir(thuMucQuery, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".sql") {
			return err
		}
		rel, err := filepath.Rel(thuMucQuery, p)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(p)
		files[filepath.ToSlash(rel)] = string(b)
		return err
	})
	if err != nil {
		t.Fatalf("duyệt %s: %v", thuMucQuery, err)
	}
	// Chặn xanh rỗng: repo luôn có ít nhất db/query/platform/health.sql. Không
	// thấy file nào nghĩa là đường dẫn hay cây đã đổi, và luật (c) không kiểm gì.
	if len(files) == 0 {
		t.Fatalf("không thấy file .sql nào dưới %s — đường dẫn/cây đã đổi? Luật (c) đang xanh vì không kiểm gì", thuMucQuery)
	}
	baoLoi(t, "(c) query chỉ ghi bảng được phép", kiemQueryGhi(s, f, files))
	soCau := 0
	for _, noiDung := range files {
		soCau += len(timThaoTacGhi(noiDung))
	}
	t.Logf("đã kiểm %d file query, %d câu ghi", len(files), soCau)
}

// ─── Test tổng hợp: mỗi luật có ca ĐỎ và ca XANH ────────────────────────────

const schemaTongHop = `
CREATE TABLE catalog.products (
    id uuid NOT NULL,
    name text NOT NULL,
    sold_count integer DEFAULT 0 NOT NULL,
    "position" integer,
    updated_at timestamp NOT NULL
);
CREATE TABLE catalog.inventories (
    id uuid NOT NULL,
    total_stock integer NOT NULL,
    flash_sale_sold integer NOT NULL,
    CONSTRAINT inventories_chk CHECK ((total_stock >= 0))
);
CREATE TABLE search.search_log (
    id uuid NOT NULL,
    created_at timestamp NOT NULL
)
PARTITION BY RANGE (created_at);
CREATE TABLE search.search_log_2026_05 (
    id uuid NOT NULL,
    created_at timestamp NOT NULL
);
CREATE TABLE search.search_log_2026_07 PARTITION OF search.search_log FOR VALUES FROM ('2026-07-01') TO ('2026-08-01');
ALTER TABLE ONLY search.search_log ATTACH PARTITION search.search_log_2026_05 FOR VALUES FROM ('2026-05-01') TO ('2026-06-01');
`

const yamlTongHop = `
tables:
  catalog.products:
    owner: catalog/product
    writers:
      - module: catalog/stock
        update: [sold_count, updated_at]
        why: confirmSold
    readers: [trading/cart]
  catalog.inventories:
    owner: catalog/stock
    writers:
      - module: catalog/product
        insert: true
        why: tạo dòng tồn kho khi tạo SKU
      - module: flashsale
        update: [flash_sale_sold]
        why: bán flash sale
  search.search_log:
    owner: search
`

func napTongHop(t *testing.T) (*schemaDB, *fileSoHuu) {
	t.Helper()
	s, err := docSchema(schemaTongHop)
	if err != nil {
		t.Fatal(err)
	}
	f, err := napSoHuu([]byte(yamlTongHop))
	if err != nil {
		t.Fatal(err)
	}
	return s, f
}

// khopLoi: muon rỗng nghĩa là phải XANH (không có lỗi nào). Nếu không rỗng,
// số lỗi phải bằng len(muon), và mỗi phần tử của muon (một nhóm chuỗi con)
// phải khớp CÙNG MỘT lỗi.
func khopLoi(t *testing.T, loi []string, muon [][]string) {
	t.Helper()
	if len(loi) != len(muon) {
		t.Errorf("mong %d lỗi, có %d:\n  %s", len(muon), len(loi), strings.Join(loi, "\n  "))
		return
	}
	for _, can := range muon {
		if !slices.ContainsFunc(loi, func(l string) bool {
			for _, c := range can {
				if !strings.Contains(l, c) {
					return false
				}
			}
			return true
		}) {
			t.Errorf("không có lỗi nào chứa đủ %q; lỗi thực tế:\n  %s", can, strings.Join(loi, "\n  "))
		}
	}
}

// Context của luật sở hữu phải là ĐÚNG contextADR004 (+ platform): bỏ một
// context khỏi policy thì ownership.yaml cũng không được nhắc tới nó nữa.
func TestOwnership_ContextDanXuatTuPolicy(t *testing.T) {
	p := maps.Clone(contextADR004)
	delete(p, "upload")
	p["kho"] = true
	nhieu, mot := contextSoHuu(p)
	if nhieu["upload"] || mot["upload"] {
		t.Errorf("đã bỏ upload khỏi policy mà luật sở hữu vẫn nhận nó: nhiều=%v một=%v", nhieu, mot)
	}
	if !nhieu["kho"] {
		t.Errorf("policy thêm context nhiều module kho mà luật sở hữu không thấy: nhiều=%v", nhieu)
	}
	if !nhieu["platform"] || mot["platform"] {
		t.Errorf("platform phải luôn là chủ nhiều module (platform/storage, platform/audit, ...): nhiều=%v một=%v", nhieu, mot)
	}
	if len(nhieu)+len(mot) != len(p)+1 {
		t.Errorf("luật sở hữu có %d context, muốn đúng %d của policy + platform", len(nhieu)+len(mot), len(p))
	}
}

func TestOwnership_TongHop_A_MoiBangCoChu(t *testing.T) {
	cases := []struct {
		ten  string
		sua  func(f *fileSoHuu)
		muon [][]string
	}{
		{"XANH/du-chu-partition-ke-thua", func(f *fileSoHuu) {}, nil},
		{"DO/thieu-bang", func(f *fileSoHuu) { delete(f.Tables, "catalog.inventories") },
			[][]string{{"catalog.inventories", "chưa có chủ"}}},
		{"DO/owner-rong", func(f *fileSoHuu) { f.Tables["catalog.products"] = soHuuBang{} },
			[][]string{{"catalog.products", "owner rỗng"}}},
		{"DO/khai-rieng-partition-con", func(f *fileSoHuu) {
			f.Tables["search.search_log_2026_05"] = soHuuBang{Owner: "search"}
		}, [][]string{{"search.search_log_2026_05", "partition", "kế thừa"}}},
		{"DO/bang-cha-mat-chu-keo-theo-partition", func(f *fileSoHuu) { delete(f.Tables, "search.search_log") },
			[][]string{
				{"db/schema.sql:", "bảng search.search_log chưa có chủ"},
				{"search.search_log_2026_05", "bảng gốc search.search_log chưa có chủ"},
				{"search.search_log_2026_07", "bảng gốc search.search_log chưa có chủ"},
			}},
		{"DO/muc-yaml-khong-co-trong-schema", func(f *fileSoHuu) {
			f.Tables["catalog.da_xoa"] = soHuuBang{Owner: "catalog/product"}
		}, [][]string{{"catalog.da_xoa", "không có bảng này"}}},
	}
	for _, c := range cases {
		t.Run(c.ten, func(t *testing.T) {
			s, f := napTongHop(t)
			c.sua(f)
			khopLoi(t, kiemMoiBangCoChu(s, f), c.muon)
		})
	}
}

func TestOwnership_TongHop_B_ThamChieuModuleHopLe(t *testing.T) {
	datOwner := func(ten, owner string) func(*fileSoHuu) {
		return func(f *fileSoHuu) {
			m := f.Tables[ten]
			m.Owner = owner
			f.Tables[ten] = m
		}
	}
	suaWriter := func(sua func(w *ngoaiLeGhi)) func(*fileSoHuu) {
		return func(f *fileSoHuu) {
			m := f.Tables["catalog.products"]
			m.Writers = slices.Clone(m.Writers)
			sua(&m.Writers[0])
			f.Tables["catalog.products"] = m
		}
	}
	cases := []struct {
		ten  string
		sua  func(f *fileSoHuu)
		muon [][]string
	}{
		{"XANH/hop-le", func(f *fileSoHuu) {}, nil},
		{"DO/owner-context-khong-co-trong-ADR", datOwner("catalog.products", "inventory/stock"),
			[][]string{{"catalog.products: owner", `"inventory"`, "ADR-004 §4"}}},
		{"DO/owner-context-nhieu-module-thieu-module", datOwner("catalog.products", "catalog"),
			[][]string{{"catalog.products: owner", "nhiều module"}}},
		{"DO/owner-context-mot-module-co-module-con", datOwner("search.search_log", "search/log"),
			[][]string{{"search.search_log: owner", "một module"}}},
		{"DO/owner-ten-module-sai-quy-uoc-package", datOwner("catalog.products", "catalog/product-view"),
			[][]string{{"catalog.products: owner", "tên package Go"}}},
		{"DO/owner-sai-dang", datOwner("catalog.products", "catalog/product/x"),
			[][]string{{"catalog.products: owner", "sai dạng"}}},
		{"DO/writer-module-sai", suaWriter(func(w *ngoaiLeGhi) { w.Module = "kho/stock" }),
			[][]string{{"writers[kho/stock]", "ADR-004 §4"}}},
		{"DO/writer-trung-owner", suaWriter(func(w *ngoaiLeGhi) { w.Module = "catalog/product" }),
			[][]string{{"writers[catalog/product]", "trùng owner"}}},
		{"DO/writer-khong-cap-thao-tac", suaWriter(func(w *ngoaiLeGhi) { w.Update = nil }),
			[][]string{{"writers[catalog/stock]", "không cấp thao tác"}}},
		{"DO/writer-thieu-why", suaWriter(func(w *ngoaiLeGhi) { w.Why = "  " }),
			[][]string{{"writers[catalog/stock]", "thiếu why"}}},
		{"DO/writer-update-cot-khong-co", suaWriter(func(w *ngoaiLeGhi) { w.Update = []string{"sold_count", "so_luong_ban"} }),
			[][]string{{"writers[catalog/stock]", `"so_luong_ban"`, "không có trong bảng"}}},
		{"DO/writer-khai-lap", func(f *fileSoHuu) {
			m := f.Tables["catalog.products"]
			m.Writers = append(slices.Clone(m.Writers), m.Writers[0])
			f.Tables["catalog.products"] = m
		}, [][]string{{"writers[catalog/stock]", "khai lặp"}}},
		{"DO/reader-sai-trung-owner-lap", func(f *fileSoHuu) {
			m := f.Tables["catalog.products"]
			m.Readers = []string{"trading/cart", "trading/cart", "catalog/product", "gio/cart"}
			f.Tables["catalog.products"] = m
		}, [][]string{
			{"readers[trading/cart]", "khai lặp"},
			{"readers[catalog/product]", "trùng owner"},
			{"readers[gio/cart]", "ADR-004 §4"},
		}},
		// Danh sách module đóng (ADR-004 §8.4): đúng dạng, context có thật,
		// nhưng module không có trong moduleADR004 — gõ nhầm.
		{"DO/owner-module-khong-co-trong-danh-sach", datOwner("catalog.products", "catalog/prodcut"),
			[][]string{{"catalog.products: owner", `"catalog/prodcut"`, "moduleADR004"}}},
		{"DO/writer-module-khong-co-trong-danh-sach", suaWriter(func(w *ngoaiLeGhi) { w.Module = "catalog/stok" }),
			[][]string{{"writers[catalog/stok]", "moduleADR004"}}},
		{"DO/reader-module-khong-co-trong-danh-sach", func(f *fileSoHuu) {
			m := f.Tables["catalog.products"]
			m.Readers = []string{"trading/kart", "platform/storage"}
			f.Tables["catalog.products"] = m
		}, [][]string{{"readers[trading/kart]", "moduleADR004"}}},
		{"XANH/module-platform-trong-danh-sach", datOwner("search.search_log", "platform/audit"), nil},
	}
	for _, c := range cases {
		t.Run(c.ten, func(t *testing.T) {
			s, f := napTongHop(t)
			c.sua(f)
			khopLoi(t, kiemThamChieuModule(s, f), c.muon)
		})
	}
}

func TestOwnership_TongHop_C_QueryChiGhiBangDuocPhep(t *testing.T) {
	cases := []struct {
		ten   string
		files map[string]string
		muon  [][]string
	}{
		{"XANH/chu-ghi-bang-cua-minh", map[string]string{
			"catalog/product.sql": "-- name: DoiTen :exec\nUPDATE catalog.products SET name = $1 WHERE id = $2;\n" +
				"-- name: Xoa :exec\nDELETE FROM catalog.products WHERE id = $1;",
			"catalog/stock_reserve.sql": "UPDATE ONLY catalog.inventories SET total_stock = total_stock - @qty WHERE id = @id;",
		}, nil},
		{"XANH/writer-dung-thao-tac-dung-cot", map[string]string{
			"catalog/stock_sold.sql":        "UPDATE catalog.products SET sold_count = sold_count + sqlc.arg(qty), updated_at = now() WHERE id = sqlc.arg(id);",
			"catalog/product_inventory.sql": "INSERT INTO catalog.inventories (id, total_stock) VALUES ($1, $2) ON CONFLICT (id) DO NOTHING;",
			"flashsale/flashsale_order.sql": "UPDATE catalog.inventories AS i SET flash_sale_sold = i.flash_sale_sold + 1 WHERE i.id = $1 RETURNING i.id;",
		}, nil},
		{"XANH/ghi-partition-con-tinh-la-bang-goc", map[string]string{
			"search/search_log.sql": "INSERT INTO search.search_log_2026_05 (id, created_at) VALUES ($1, $2);\nDELETE FROM search.search_log_2026_07;",
		}, nil},
		{"XANH/doc-co-khoa-dong-khong-phai-ghi", map[string]string{
			"catalog/review.sql": "-- cross-read: catalog.products (chủ: catalog/product)\n" +
				"SELECT id FROM catalog.products WHERE id = $1 FOR UPDATE;\n" +
				"SELECT id FROM catalog.products FOR NO KEY UPDATE SKIP LOCKED;\n" +
				"SELECT id FROM catalog.products FOR UPDATE OF products NOWAIT;",
		}, nil},
		{"XANH/tu-khoa-trong-comment-va-chuoi-khong-tinh", map[string]string{
			"trading/order.sql": "-- UPDATE catalog.products SET name = 'x'\n" +
				"/* DELETE FROM catalog.products /* lồng */ INSERT INTO catalog.inventories */\n" +
				"SELECT 'DELETE FROM catalog.products' AS a, E'it\\'s UPDATE catalog.products SET x' AS b,\n" +
				"       $$UPDATE catalog.products SET name = 1$$ AS c, $tag$TRUNCATE catalog.inventories$tag$ AS d,\n" +
				"       \"update\" FROM catalog.products;",
			"platform/health.sql": "-- name: HealthPing :one\nSELECT 1::int AS ok;",
		}, nil},
		{"DO/khong-phai-chu-cung-khong-phai-writer", map[string]string{
			"trading/order.sql": "UPDATE catalog.products SET name = $1 WHERE id = $2;",
		}, [][]string{{"db/query/trading/order.sql:1", "trading/order", "UPDATE catalog.products", "chủ là catalog/product", "không có trong writers"}}},
		{"DO/writer-update-cot-khong-duoc-cap", map[string]string{
			"catalog/stock.sql": "UPDATE catalog.products\n   SET sold_count = 1,\n       name = 'x'\n WHERE id = $1;",
		}, [][]string{{"db/query/catalog/stock.sql:1", "cột name", "chỉ cấp cột sold_count, updated_at"}}},
		{"DO/writer-sai-thao-tac", map[string]string{
			"catalog/stock.sql": "DELETE FROM catalog.products WHERE id = $1;",
		}, [][]string{{"catalog/stock", "DELETE catalog.products", "không cấp thao tác delete"}}},
		{"DO/writer-chi-insert-ma-update", map[string]string{
			"catalog/product.sql": "UPDATE catalog.inventories SET total_stock = 0;",
		}, [][]string{{"catalog/product", "UPDATE catalog.inventories", "không cấp thao tác update"}}},
		{"DO/on-conflict-do-update-la-update", map[string]string{
			"catalog/product.sql": "INSERT INTO catalog.inventories (id, total_stock) VALUES ($1, $2)\nON CONFLICT (id) DO UPDATE SET total_stock = EXCLUDED.total_stock;",
		}, [][]string{{"db/query/catalog/product.sql:2", "UPDATE catalog.inventories", "không cấp thao tác update"}}},
		{"DO/delete-giau-trong-CTE", map[string]string{
			"catalog/review.sql": "WITH d AS (\n  DELETE FROM catalog.products WHERE id = $1 RETURNING id\n)\nSELECT count(*) FROM d;",
		}, [][]string{{"db/query/catalog/review.sql:2", "catalog/review", "DELETE catalog.products"}}},
		{"DO/ten-co-ngoac-kep", map[string]string{
			"trading/order.sql": `UPDATE "catalog"."products" SET "position" = 1;`,
		}, [][]string{{"trading/order", "UPDATE catalog.products"}}},
		{"DO/truncate-nhieu-bang", map[string]string{
			"trading/order.sql": "TRUNCATE TABLE ONLY catalog.inventories, catalog.products RESTART IDENTITY;",
		}, [][]string{{"DELETE catalog.inventories", "chủ là catalog/stock"}, {"DELETE catalog.products", "chủ là catalog/product"}}},
		{"DO/merge-chi-chu-duoc-dung", map[string]string{
			"flashsale/flashsale.sql": "MERGE INTO catalog.inventories i USING (SELECT $1::uuid AS id) s ON i.id = s.id\n" +
				"WHEN MATCHED THEN UPDATE SET flash_sale_sold = 1\nWHEN NOT MATCHED THEN INSERT (id) VALUES (s.id);",
		}, [][]string{{"flashsale", "MERGE catalog.inventories", "chỉ chủ"}}},
		{"DO/ghi-partition-con-cua-bang-nguoi-khac", map[string]string{
			"catalog/product.sql": "DELETE FROM search.search_log_2026_07;",
		}, [][]string{{"search.search_log_2026_07 (partition của search.search_log)", "chủ là search"}}},
		{"DO/thieu-schema", map[string]string{
			"catalog/product.sql": "UPDATE products SET name = $1;",
		}, [][]string{{"UPDATE products", "<schema>.<bảng>"}}},
		{"DO/bang-khong-co-trong-schema", map[string]string{
			"catalog/product.sql": "INSERT INTO catalog.khong_ton_tai (id) VALUES (1);",
		}, [][]string{{"catalog.khong_ton_tai", "không có trong db/schema.sql"}}},
		{"DO/vi-tri-file-sai", map[string]string{
			"health.sql":           "SELECT 1;",
			"catalog/sub/x.sql":    "SELECT 1;",
			"kho/stock.sql":        "SELECT 1;",
			"search/log.sql":       "SELECT 1;",
			"catalog/Product.sql":  "SELECT 1;",
			"catalog/product_.sql": "SELECT 1;",
		}, [][]string{
			{"db/query/health.sql", "sai vị trí"},
			{"db/query/catalog/sub/x.sql", "sai vị trí"},
			{"db/query/kho/stock.sql", `"kho"`, "ADR-004 §4"},
			{"db/query/search/log.sql", "search[_<chủ đề>].sql"},
			{"db/query/catalog/Product.sql", "tên package Go"},
			{"db/query/catalog/product_.sql", "chủ đề rỗng"},
		}},
		{"DO/is-distinct-from-dung-SET-stop", map[string]string{
			"catalog/stock.sql": "UPDATE catalog.products SET sold_count = CASE WHEN $1::int IS DISTINCT FROM sold_count THEN 1 ELSE 0 END, name = 'x' WHERE id = $2;",
		}, [][]string{{"catalog/stock", "UPDATE catalog.products cột name", "chỉ cấp cột sold_count, updated_at"}}},
		{"XANH/is-distinct-from-chi-cap-cot-duoc", map[string]string{
			"catalog/stock.sql": "UPDATE catalog.products SET sold_count = CASE WHEN $1::int IS DISTINCT FROM sold_count THEN 1 ELSE 0 END WHERE id = $2;",
		}, nil},
	}
	for _, c := range cases {
		t.Run(c.ten, func(t *testing.T) {
			s, f := napTongHop(t)
			khopLoi(t, kiemQueryGhi(s, f, c.files), c.muon)
		})
	}
}

// Chính danh sách module đóng cũng là dữ liệu policy: mỗi mục đúng dạng,
// context có thật, không lặp, và mọi context đều có ít nhất một module.
func TestOwnership_TongHop_DanhSachModule(t *testing.T) {
	bo := func(ctx string) []string {
		return slices.DeleteFunc(slices.Clone(moduleADR004), func(id string) bool { return ctxCua(id) == ctx })
	}
	cases := []struct {
		ten  string
		ds   []string
		muon [][]string
	}{
		{"XANH/danh-sach-that", slices.Clone(moduleADR004), nil},
		{"DO/khai-lap", append(slices.Clone(moduleADR004), "catalog/shop"),
			[][]string{{`"catalog/shop"`, "khai lặp"}}},
		{"DO/context-khong-co", append(slices.Clone(moduleADR004), "kho/stock"),
			[][]string{{`"kho/stock"`, "ADR-004 §4"}}},
		{"DO/context-nhieu-module-thieu-module", append(slices.Clone(moduleADR004), "catalog"),
			[][]string{{`"catalog"`, "nhiều module"}}},
		{"DO/context-mot-module-co-module-con", append(slices.Clone(moduleADR004), "search/log"),
			[][]string{{`"search/log"`, "một module"}}},
		{"DO/context-khong-con-module-nao", bo("trading"),
			[][]string{{"context trading", "không có module nào"}}},
	}
	for _, c := range cases {
		t.Run(c.ten, func(t *testing.T) {
			khopLoi(t, kiemDanhSachModule(c.ds), c.muon)
		})
	}
}

func TestOwnership_DanhSachModuleHopLe(t *testing.T) {
	baoLoi(t, "danh sách module đóng moduleADR004", kiemDanhSachModule(moduleADR004))
}

// ─── Luật (c) theo method sinh (ADR-004 §8.2, spec SP1 §8) ──────────────────

// Mã nguồn tổng hợp: một file sqlc sinh (dòng đầu là headerSqlc) chứa các
// method trên *Queries, sinh từ db/query/<ctx>/<nguon>.
func fileSinhTongHop(nguon string, methods ...string) string {
	s := headerSqlc + "\n// versions:\n//   sqlc v1.31.1\n// source: " + nguon + "\n\npackage db\n\nimport \"context\"\n"
	for _, m := range methods {
		s += "\nfunc (q *Queries) " + m + "(ctx context.Context) error { return nil }\n"
	}
	return s
}

func TestOwnership_TongHop_C_GoiMethodSinh(t *testing.T) {
	coBan := map[string]string{
		// WithTx ở db.go (không phải *.sql.go): không phải method sinh từ query.
		"internal/catalog/internal/catalogdb/db.go": headerSqlc + "\n\npackage catalogdb\n\ntype Queries struct{}\n\n" +
			"func (q *Queries) WithTx() *Queries { return q }\n",
		"internal/catalog/internal/catalogdb/category.sql.go":   fileSinhTongHop("category.sql", "ListCategoriesForTree"),
		"internal/catalog/internal/catalogdb/shop_admin.sql.go": fileSinhTongHop("shop_admin.sql", "ListShopsForAdmin"),
		"internal/platform/platformdb/health.sql.go":            fileSinhTongHop("health.sql", "HealthPing"),
		// Gọi qua interface nhỏ không export (ADR-004 §5) vẫn là selector cùng tên.
		"internal/catalog/category/service.go": "package category\n\nfunc (s *Service) Tree(ctx context.Context) {\n" +
			"\ts.q.ListCategoriesForTree(ctx)\n}\n",
		"internal/catalog/shop/module.go": "package shop\n\nfunc New(q *catalogdb.Queries) {\n\tq.WithTx().ListShopsForAdmin(nil)\n}\n",
		"internal/health/checks.go":       "package health\n\nfunc ping() {\n\tplatformdb.New(nil).HealthPing(nil)\n}\n",
	}
	cases := []struct {
		ten  string
		them map[string]string
		muon [][]string
	}{
		{"XANH/moi-module-goi-method-cua-file-minh", nil, nil},
		{"XANH/cung-ten-o-context-khac-khong-lien-quan", map[string]string{
			// search không import được catalogdb (compiler): trùng tên là chuyện khác.
			"internal/search/service.go": "package search\n\nfunc f(x t) { x.ListCategoriesForTree(nil) }\n",
		}, nil},
		{"XANH/file-khong-header-sqlc-khong-phai-file-sinh", map[string]string{
			"internal/catalog/internal/catalogdb/tay.sql.go": "package catalogdb\n\nfunc (q *Queries) Tay() {}\n",
			"internal/catalog/product/service.go":            "package product\n\nfunc f(q *catalogdb.Queries) { q.Tay() }\n",
		}, nil},
		{"DO/module-khac-cung-context-goi-qua-interface", map[string]string{
			"internal/catalog/product/service.go": "package product\n\nfunc f(q querier) {\n\tq.ListCategoriesForTree(nil)\n}\n",
		}, [][]string{{"internal/catalog/product/service.go:4", "module catalog/product gọi ListCategoriesForTree",
			"db/query/catalog/category.sql (module catalog/category)"}}},
		{"DO/method-value-khong-goi-van-tinh", map[string]string{
			"internal/catalog/review/service.go": "package review\n\nvar f = (*catalogdb.Queries).ListShopsForAdmin\n",
		}, [][]string{{"internal/catalog/review/service.go:3", "module catalog/review", "shop_admin.sql (module catalog/shop)"}}},
		{"DO/goi-trong-file-test", map[string]string{
			"internal/catalog/shop/store_integration_test.go": "package shop\n\nfunc T() {\n\tq.ListCategoriesForTree(nil)\n}\n",
		}, [][]string{{"internal/catalog/shop/store_integration_test.go:4", "module catalog/shop"}}},
		{"DO/platform-module-khac-goi-method-cua-health", map[string]string{
			"internal/platform/audit/audit.go": "package audit\n\nfunc f() {\n\tplatformdb.New(nil).HealthPing(nil)\n}\n",
		}, [][]string{{"internal/platform/audit/audit.go:4", "module platform/audit gọi HealthPing",
			"db/query/platform/health.sql (module platform/health)"}}},
		{"DO/khong-suy-duoc-module-ben-goi", map[string]string{
			"internal/catalog/x.go": "package catalog\n\nfunc f() {\n\tq.ListShopsForAdmin(nil)\n}\n",
		}, [][]string{{"internal/catalog/x.go:4", "không suy được module"}}},
		{"DO/file-sinh-sai-quy-uoc-ten", map[string]string{
			"internal/catalog/internal/catalogdb/Category.sql.go": fileSinhTongHop("Category.sql", "ListX"),
		}, [][]string{{"internal/catalog/internal/catalogdb/Category.sql.go", "db/query/catalog/Category.sql", "tên package Go"}}},
	}
	for _, c := range cases {
		t.Run(c.ten, func(t *testing.T) {
			files := maps.Clone(coBan)
			maps.Copy(files, c.them)
			loi, _, _ := kiemGoiMethodSinh(files)
			khopLoi(t, loi, c.muon)
		})
	}
}

func TestOwnership_GoiMethodSinhDungModule(t *testing.T) {
	files := map[string]string{}
	err := filepath.WalkDir(thuMucInternal, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") {
			return err
		}
		rel, err := filepath.Rel(thuMucInternal, p)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(p)
		files["internal/"+filepath.ToSlash(rel)] = string(b)
		return err
	})
	if err != nil {
		t.Fatalf("duyệt %s: %v", thuMucInternal, err)
	}
	loi, soMethod, soGoi := kiemGoiMethodSinh(files)
	// Chặn xanh rỗng: repo luôn có HealthPing (platformdb) và lời gọi của nó ở
	// internal/health/checks.go.
	if soMethod == 0 || soGoi == 0 {
		t.Fatalf("thấy %d method sinh, %d lời gọi — header sqlc, đường dẫn hay cây đã đổi? Luật đang xanh vì không kiểm gì",
			soMethod, soGoi)
	}
	baoLoi(t, "(c) module chỉ gọi method sinh từ file query của mình", loi)
	t.Logf("đã kiểm %d method sinh, %d lời gọi", soMethod, soGoi)
}

func TestOwnership_NapYAML_TuChoiSaiDang(t *testing.T) {
	cases := map[string]string{
		"khoa-go-sai":       "tables:\n  catalog.products:\n    owner: catalog/product\n    writer:\n      - module: catalog/stock\n",
		"bang-khai-hai-lan": "tables:\n  catalog.products:\n    owner: catalog/product\n  catalog.products:\n    owner: catalog/stock\n",
		"rong":              "tables: {}\n",
	}
	for _, ten := range slices.Sorted(maps.Keys(cases)) {
		t.Run("DO/"+ten, func(t *testing.T) {
			if _, err := napSoHuu([]byte(cases[ten])); err == nil {
				t.Errorf("mong lỗi khi nạp yaml %q, nhưng nạp thành công", ten)
			} else {
				t.Logf("lỗi đúng như mong: %v", err)
			}
		})
	}
}

// ─── Luật so-huu-dong: SQL động chỉ chạm bảng được phép ─────────────────────
//
// Luật (c) chỉ đọc file .sql tĩnh. Với SQL động (store_dynamic.go, spec SP1
// §12.2) máy biết file chạm bảng nào bằng cách quét MỌI hằng chuỗi của file —
// File.HangSQL do go/types gom (sql_test.go, hangChuoi): biểu thức GẬP được
// lớn nhất ở chỗ dùng (hằng, phép +, pg.IdentQuote và pgx.Identifier{…} của
// toàn hằng, biến cục bộ và hàm không export trong file mà mọi nguồn là hằng —
// mỗi giá trị có thể một HangSQL), các đoạn hằng của pg.IdentQuote/
// pgx.Identifier có phần không phải hằng; bỏ hằng ở vị trí bind (giá trị, không
// phải chữ SQL) — bằng chính tachToken ở dưới, tìm <schema>.<bảng> (cả dạng
// "s"."t") có trong db/schema.sql. Văn phạm L6-sql chỉ nhận hàm khai TRONG
// store_dynamic.go, nên mọi mảnh chữ SQL mà file dùng đều nằm trong tầm quét:
//
//  1. ĐỌC: module của file (moduleCuaPkgGo) phải là owner hoặc có tên trong
//     readers của bảng; đọc chéo phải có comment đầu file
//     `// cross-read: <schema.bảng> (chủ: <owner>)`, đúng chủ. Comment
//     cross-read cho bảng file không đọc, hay cho bảng của chính module, là
//     thừa ⇒ đỏ (như cạnh allowlist thừa). Mỗi bảng báo một lần, ở dòng đọc
//     đầu tiên.
//  2. GHI: câu ghi trong hằng (timThaoTacGhi; DELETE/INSERT/MERGE đứng cuối
//     hằng thiếu bảng đích cũng tính) và lời gọi đặt bảng đích — squirrel
//     Insert/Update/Delete/Replace, DeleteBuilder.From, InsertBuilder.Into,
//     UpdateBuilder.Table, và CopyFrom của pgx (File.GoiGhi) — qua đúng
//     kiemMotThaoTac của luật (c). UPDATE của squirrel không đọc được cột ⇒
//     chỉ owner qua. Bảng chỉ xuất hiện làm đích ghi — hằng đích là ĐÚNG một
//     tên bảng — thì không tính là đọc; hằng đích mang thêm đuôi hay câu thứ
//     hai thì quét như mọi hằng.
//  3. Tên bảng không đọc được thì đỏ (tenKhongDocDuoc): định danh U&"…", hằng
//     kết thúc bằng `<schema>.` hay bằng tên schema, hằng bắt đầu bằng
//     `.<bảng>` hay chỉ là một tên bảng (mảnh tên ghép lúc chạy mà phép gập
//     không nối lại được).
//  4. SQL động chỉ đọc/ghi dữ liệu (timLenhCam): DDL, COPY, quyền, khoá bảng,
//     bảo trì, thủ tục, khối DO ở đầu hằng, hay câu sau ";" không phải
//     SELECT/WITH/INSERT/UPDATE/DELETE/MERGE/VALUES/TABLE ⇒ đỏ.
//  5. Chốt không xanh rỗng: file có sink DB phải nhận ra ≥ 1 bảng. File không
//     có sink (helper dựng mảnh SQL, như platform/pagination) nhận tên bảng
//     từ bên gọi; bảng đó được quét ở store_dynamic.go của bên gọi.
//  6. Câu ĐỌC cũng phải ghi <schema>.<bảng> (S32, lát 1c.2; tenDocThieuSchema):
//     tên sau FROM (cả danh sách sau dấu phẩy), mọi dạng JOIN, USING của
//     DELETE/MERGE, câu TABLE — kể cả hằng mà squirrel in ngay sau FROM/JOIN
//     (From, Join, LeftJoin…: File.ViTriBang) — thiếu schema thì bảng thật do
//     search_path quyết định, luật không gán được chủ ⇒ đỏ; trừ tên CTE mà một
//     hằng của CHÍNH file khai (tenCTE: WITH <tên> AS [NOT] [MATERIALIZED] (,
//     hay , <tên> AS (), hàm (tên theo sau là "(") và subquery (FROM (…)).
//     Hằng đã đỏ vì 3 hay 4 thì không xét thêm luật này.
//
// GIỚI HẠN: tên bảng truyền qua tham số mà KHÔNG để lại mảnh nào trong file —
// vd helper nhận CẢ schema lẫn bảng qua tham số, gọi từ file khác —, hay ghép
// qua đường phép gập không đi (ghi phần tử, append, field, biến quá 16 giá
// trị) mà mảnh nào cũng không phải tên schema/tên bảng trọn vẹn (tách giữa
// chữ) thì không được thấy: viết tên bảng bằng MỘT hằng đủ schema. Tên CTE
// khai ở một hằng được nhận ở MỌI hằng của file, kể cả câu không có WITH đó.
// Hằng khai báo (const x = …) chỉ được tính ở chỗ DÙNG. Hằng không phải SQL
// (thông báo lỗi) mà trông như câu ghi hay DDL, hay có tên schema/tên bảng
// đứng riêng, hay "FROM x" không schema, sẽ bị báo nhầm — viết lại câu chữ.

var reCrossReadGo = regexp.MustCompile(`^(\S+)\s+\(chủ:\s*([^()\s]+)\)$`)

// kiemSoHuuDong trả vi phạm và số file store_dynamic.go (không _test.go, dưới
// internal/ hay cmd/) đã xét.
func kiemSoHuuDong(s *schemaDB, f *fileSoHuu, files []File) (loi []string, soFile int) {
	for _, fi := range files {
		if path.Base(fi.Rel) != fileDynamic || !laFileXetSQL(fi.Rel) {
			continue
		}
		soFile++
		mod := moduleCuaPkgGo(path.Dir(fi.Rel))
		if mod == "" {
			loi = append(loi, fi.Rel+": không suy được module — "+fileDynamic+" phải nằm trong một module (ADR-004 §5)")
			continue
		}
		loi = append(loi, kiemMotFileDong(s, f, mod, fi)...)
	}
	return loi, soFile
}

var opGhiSquirrel = map[string]string{"Insert": "insert", "Replace": "insert", "Update": "update", "Delete": "delete",
	"InsertBuilder.Into": "insert", "UpdateBuilder.Table": "update", "DeleteBuilder.From": "delete", "CopyFrom": "insert"}

func kiemMotFileDong(s *schemaDB, f *fileSoHuu, mod string, fi File) []string {
	var loi []string
	bao := func(dong int, msg string) { loi = append(loi, fmt.Sprintf("%s:%d: %s", fi.Rel, dong, msg)) }
	cham := map[string]bool{} // bảng gốc file chạm, đọc hay ghi
	doc := map[string]int{}   // bảng gốc file đọc → dòng đầu tiên

	// Câu ĐỌC phải có schema (S32): tên không schema sau FROM/JOIN… chỉ hợp lệ
	// khi là tên CTE mà một hằng của CHÍNH file này khai; hằng ở vị trí mà
	// squirrel in ngay sau FROM/JOIN (File.ViTriBang) mở đầu bằng tên bảng.
	cte := map[string]bool{}
	for _, h := range fi.HangSQL {
		ten, _ := tenCTE(tachToken(h.GiaTri))
		for _, t := range ten {
			cte[t] = true
		}
	}
	dauBang := map[HangSQL]int{}
	for _, h := range fi.ViTriBang {
		dauBang[h]++
	}
	docThieuSchema := func(h HangSQL, ts []tokenSQL, batDau bool) {
		for _, e := range tenDocThieuSchema(ts, cte, batDau) {
			bao(h.Dong+e.dong-1, e.msg)
		}
	}

	// Ghi qua squirrel: tên bảng là hằng ở đối số đầu. Hằng đó chỉ được bỏ qua
	// ở lượt quét dưới khi nó là ĐÚNG một tên bảng: hằng mang thêm câu thứ hai
	// hay đuôi (" WHERE false; DELETE FROM …", " USING catalog.x") được quét như
	// mọi hằng, không thành chỗ khuất (phá luật góc 3).
	dichSq := map[string]int{} // giá trị hằng → số lời gọi ghi nhận nó làm tên bảng
	for _, g := range fi.GoiGhi {
		ts := tachToken(g.Bang)
		ten, coSchema, sau := docTenBang(ts, 0)
		if e := kiemMotThaoTac(s, f, mod, thaoTacGhi{op: opGhiSquirrel[g.Ham], bang: ten, coSchema: coSchema}); e != "" {
			thuVien := "squirrel "
			if g.Ham == "CopyFrom" {
				thuVien = "pgx "
			}
			bao(g.Dong, e+" ("+thuVien+g.Ham+")")
		}
		if s.bang[ten] != nil {
			cham[s.goc(ten)] = true
		}
		if g.Bang != "" && sau == len(ts) {
			dichSq[g.Bang]++
		}
	}
	for _, h := range fi.HangSQL {
		if dichSq[h.GiaTri] > 0 { // chính là tên bảng của một lời gọi ghi ở trên
			dichSq[h.GiaTri]--
			continue
		}
		ts := tachToken(h.GiaTri)
		khongDoc, cam := tenKhongDocDuoc(s, ts), timLenhCam(ts)
		for _, e := range append(khongDoc, cam...) {
			bao(h.Dong+e.dong-1, e.msg)
		}
		batDau := dauBang[h] > 0
		if batDau {
			dauBang[h]--
		}
		if len(khongDoc)+len(cam) == 0 { // hằng đã đỏ thì không xét thêm
			docThieuSchema(h, ts, batDau)
		}
		lan := map[string]int{} // bảng gốc → số lần xuất hiện trong hằng, trừ lần làm đích ghi
		for j := range ts {
			if ten, coSchema, _ := docTenBang(ts, j); coSchema && s.bang[ten] != nil {
				lan[s.goc(ten)]++
			}
		}
		for _, g := range timThaoTacGhi(h.GiaTri) {
			if e := kiemMotThaoTac(s, f, mod, g); e != "" {
				bao(h.Dong+g.dong-1, e)
			}
			if s.bang[g.bang] != nil {
				lan[s.goc(g.bang)]--
				cham[s.goc(g.bang)] = true
			}
		}
		for bang, n := range lan {
			cham[bang] = true
			if _, co := doc[bang]; !co && n > 0 {
				doc[bang] = h.Dong
			}
		}
	}
	// ViTriBang không trùng HangSQL nào (dữ kiện lệch) vẫn được xét, không bỏ qua.
	for _, h := range slices.SortedFunc(maps.Keys(dauBang), func(a, b HangSQL) int {
		return cmp.Or(a.Dong-b.Dong, strings.Compare(a.GiaTri, b.GiaTri))
	}) {
		for range dauBang[h] {
			docThieuSchema(h, tachToken(h.GiaTri), true)
		}
	}

	khai := map[string]string{} // bảng → chủ ghi trong comment cross-read
	for _, c := range fi.CrossRead {
		m := reCrossReadGo.FindStringSubmatch(c)
		if m == nil {
			loi = append(loi, fmt.Sprintf("%s: comment cross-read sai dạng %q — viết `// cross-read: <schema.bảng> (chủ: <module chủ>)`", fi.Rel, c))
			continue
		}
		khai[chuanHoaTen(m[1])] = m[2]
	}
	for _, bang := range slices.Sorted(maps.Keys(doc)) {
		m := f.Tables[bang]
		chu, coKhai := khai[bang]
		delete(khai, bang)
		laReader := slices.Contains(m.Readers, mod)
		switch {
		case m.Owner == mod && coKhai:
			bao(doc[bang], fmt.Sprintf("cross-read %s thừa: %s là chủ bảng", bang, mod))
		case m.Owner == mod:
		case laReader && !coKhai:
			bao(doc[bang], fmt.Sprintf("module %s đọc chéo %s — thêm comment đầu file `// cross-read: %s (chủ: %s)`", mod, bang, bang, m.Owner))
		case laReader && chu != m.Owner:
			bao(doc[bang], fmt.Sprintf("cross-read %s ghi chủ %s, db/ownership.yaml ghi %s", bang, chu, m.Owner))
		case laReader:
		default:
			bao(doc[bang], fmt.Sprintf("module %s đọc %s: chủ là %s, và %s không có trong readers (db/ownership.yaml)", mod, bang, m.Owner, mod))
		}
	}
	for _, bang := range slices.Sorted(maps.Keys(khai)) {
		loi = append(loi, fmt.Sprintf("%s: cross-read %s thừa: file không đọc bảng này", fi.Rel, bang))
	}
	if len(cham) == 0 && slices.ContainsFunc(fi.SQL, func(c ChoSQL) bool { return c.Loai == LoaiSink }) {
		loi = append(loi, fmt.Sprintf("%s: có sink DB nhưng không nhận ra bảng nào trong hằng chuỗi — viết tên bảng bằng hằng đủ schema (<schema>.<bảng>)", fi.Rel))
	}
	return loi
}

// tenKhongDocDuoc: chỗ trong một hằng mà so-huu-dong không đọc được tên bảng
// (review cuối 1c.1 M2):
//   - định danh U&"…" (escape unicode): U&"\0063atalog" là catalog;
//   - hằng KẾT THÚC bằng `<schema>.` — tên bảng sau schema ghép lúc chạy
//     (pg.IdentQuote("catalog", t), "catalog." + t);
//   - hằng BẮT ĐẦU bằng `.<bảng>` — schema trước tên bảng ghép lúc chạy.
//
// Báo nhầm có thể: u & "x" (toán tử & với định danh trong nháy kép) — viết lại.
func tenKhongDocDuoc(s *schemaDB, ts []tokenSQL) []struct {
	dong int
	msg  string
} {
	var out []struct {
		dong int
		msg  string
	}
	schema, bang := map[string]bool{}, map[string]bool{}
	for ten := range s.bang {
		sc, b, _ := strings.Cut(ten, ".")
		schema[sc], bang[b] = true, true
	}
	laTen := func(k int) bool { return k >= 0 && k < len(ts) && (ts[k].loai == 'i' || ts[k].loai == 'q') }
	for j := range ts {
		if ts[j].loai == 'i' && strings.EqualFold(ts[j].s, "U") && laDau(ts, j+1, "&") && j+2 < len(ts) && ts[j+2].loai == 'q' {
			out = append(out, struct {
				dong int
				msg  string
			}{ts[j].dong, `định danh U&"…" (escape unicode): so-huu-dong không đọc được tên — viết tên thường hay dùng pg.IdentQuote`})
			break // một lỗi cho mỗi hằng
		}
	}
	if n := len(ts); n >= 2 && laDau(ts, n-1, ".") && laTen(n-2) && !laDau(ts, n-3, ".") && schema[chuanToken(ts[n-2])] {
		out = append(out, struct {
			dong int
			msg  string
		}{ts[n-1].dong, fmt.Sprintf("tên bảng ghép lúc chạy sau %s. — so-huu-dong không thấy bảng; viết tên bảng bằng hằng đủ schema (<schema>.<bảng>)", chuanToken(ts[n-2]))})
	}
	if len(ts) >= 2 && laDau(ts, 0, ".") && laTen(1) && bang[chuanToken(ts[1])] {
		out = append(out, struct {
			dong int
			msg  string
		}{ts[0].dong, fmt.Sprintf("schema ghép lúc chạy trước .%s — so-huu-dong không thấy bảng; viết tên bảng bằng hằng đủ schema (<schema>.<bảng>)", chuanToken(ts[1]))})
	}
	// Mảnh tên bảng tách rời mà phép gập không nối lại được (phá luật góc 3):
	// tên schema đứng cuối hằng (không có "." trước) — pg.IdentQuote("catalog"),
	// phần tử []string{"catalog", …}, "… FROM catalog" —, hay cả hằng chỉ là
	// một tên bảng.
	if n := len(ts); n >= 1 && laTen(n-1) && !laDau(ts, n-2, ".") && schema[chuanToken(ts[n-1])] {
		out = append(out, struct {
			dong int
			msg  string
		}{ts[n-1].dong, fmt.Sprintf("tên schema %s đứng cuối hằng: tên bảng ghép lúc chạy — so-huu-dong không thấy bảng; viết tên bảng bằng MỘT hằng đủ schema (<schema>.<bảng>)", chuanToken(ts[n-1]))})
	}
	if len(ts) == 1 && laTen(0) && bang[chuanToken(ts[0])] {
		out = append(out, struct {
			dong int
			msg  string
		}{ts[0].dong, fmt.Sprintf("tên bảng %s đứng riêng: schema ghép lúc chạy — so-huu-dong không thấy bảng; viết tên bảng bằng MỘT hằng đủ schema (<schema>.<bảng>)", chuanToken(ts[0]))})
	}
	return out
}

// tenCTE (so-huu-dong, S32): tên CTE mà hằng ts khai — `WITH [RECURSIVE]
// <tên> [(<cột>, …)] AS [NOT] [MATERIALIZED] (`, và cho CTE thứ hai trở đi
// `, <tên> [(<cột>, …)] AS [NOT] [MATERIALIZED] (` — trừ dấu phẩy của mệnh
// đề WINDOW cùng mức ngoặc (`WINDOW w AS (…), w2 AS (…)`: w2 là tên cửa sổ,
// không phải bảng). Tên chuẩn hoá như chuanToken (không ngoặc kép ⇒ chữ
// thường) để so với tên sau FROM/JOIN. viTriMo: vị trí (chỉ số trong ts) của
// "(" mở THÂN CTE đó — fix round 2 (review Task 1): tenDocThieuSchema dùng nó
// để biết ")" nào thật sự đóng một thân CTE (chỗ DELETE đứng ngay sau đó mới
// là mở đầu câu), khác với ")" đóng subquery hay lời gọi hàm bất kỳ
// (`(SELECT 1) delete FROM …`, `count(*) delete FROM …`).
func tenCTE(ts []tokenSQL) ([]string, map[int]bool) {
	var out []string
	viTriMo := map[int]bool{}
	khai := func(k int) {
		if k >= len(ts) || ts[k].loai != 'i' && ts[k].loai != 'q' {
			return
		}
		q := k + 1
		if laDau(ts, q, "(") { // danh sách cột
			for q++; q < len(ts) && !laDau(ts, q, ")"); q++ {
			}
			q++
		}
		if kwAt(ts, q) != "AS" {
			return
		}
		if q++; kwAt(ts, q) == "NOT" {
			q++
		}
		if kwAt(ts, q) == "MATERIALIZED" {
			q++
		}
		if laDau(ts, q, "(") {
			out = append(out, chuanToken(ts[k]))
			viTriMo[q] = true
		}
	}
	menhDe := []string{""} // mệnh đề WITH/WINDOW gần nhất ở từng mức ngoặc
	for j := range ts {
		cuoi := len(menhDe) - 1
		switch {
		case laDau(ts, j, "("):
			menhDe = append(menhDe, "")
		case laDau(ts, j, ")"):
			if cuoi > 0 {
				menhDe = menhDe[:cuoi]
			} else {
				menhDe[0] = ""
			}
		case laDau(ts, j, ";"):
			menhDe = []string{""}
		case kwAt(ts, j) == "WITH":
			menhDe[cuoi] = "WITH"
			k := j + 1
			if kwAt(ts, k) == "RECURSIVE" {
				k++
			}
			khai(k)
		case kwAt(ts, j) == "WINDOW":
			menhDe[cuoi] = "WINDOW"
		case laDau(ts, j, ",") && menhDe[cuoi] != "WINDOW":
			khai(j + 1)
		}
	}
	return out, viTriMo
}

// hamCoFrom: hàm mà cú pháp có FROM trong ngoặc — EXTRACT(f FROM x),
// SUBSTRING(s FROM a FOR b), TRIM(… FROM s), OVERLAY(s PLACING t FROM a): sau
// FROM là biểu thức, không phải bảng.
var hamCoFrom = map[string]bool{"EXTRACT": true, "SUBSTRING": true, "TRIM": true, "OVERLAY": true}

// ketThucFrom: từ khoá kết thúc danh sách FROM (hay USING của DELETE/MERGE)
// ở cùng mức ngoặc — sau đó dấu phẩy không còn ngăn các bảng (SET a = 1,
// b = 2 sau ON CONFLICT … DO UPDATE hay MERGE … WHEN … THEN UPDATE). Chỉ từ
// khoá DÀNH RIÊNG của Postgres: từ không dành riêng (SET, CONFLICT, VALUES…)
// làm được alias trần của bảng (`FROM catalog.a set, inventories`), nên không
// được cắt danh sách. WHEN không nằm trong map này (fix round 1, phần (b)):
// nó chỉ kết thúc danh sách FROM khi KHÔNG lồng trong CASE…END — CASE WHEN …
// END trong điều kiện JOIN…ON (không mở ngoặc mới) từng bị WHEN cắt danh
// sách FROM giữa chừng, giấu bảng đứng sau dấu phẩy; xử lý riêng ở vòng quét
// chính của tenDocThieuSchema cùng biến đếm caseDepth.
var ketThucFrom = map[string]bool{"WHERE": true, "GROUP": true, "HAVING": true, "WINDOW": true, "ORDER": true,
	"LIMIT": true, "OFFSET": true, "FETCH": true, "FOR": true, "UNION": true, "INTERSECT": true, "EXCEPT": true,
	"RETURNING": true, "DO": true, "SELECT": true}

// laMoDauCau (fix round 1, phần (a); ")" sửa lại ở fix round 2): vị trí k
// trong ts có phải đầu một câu — đầu hằng, ngay sau ";", "(", hay một ")" mà
// dongCTE xác nhận là đóng THÂN MỘT CTE (`WITH d AS [NOT] [MATERIALIZED]
// (…)`, dạng `WITH d AS (DELETE … RETURNING …) DELETE FROM …` / `… SELECT
// …`). Dùng để nhận DELETE FROM là câu ghi mở đầu, không phải một danh xưng
// cột trùng chữ DELETE: Postgres nhận DISTINCT, DELETE làm ColLabel ở BẤT KỲ
// đâu (AS distinct, AS delete, hay delete trần không cần AS) — "FROM" đứng
// ngay sau các token đó không tự nhiên là IS [NOT] DISTINCT FROM hay DELETE
// FROM, phải xét đúng ngữ cảnh. Round 2: KHÔNG phải mọi ")" là mở đầu câu —
// ")" đóng subquery hay lời gọi hàm bất kỳ trong SELECT list
// (`(SELECT 1) delete FROM …`, `count(*) delete FROM …`) từng bị nhận nhầm,
// giấu bảng đọc sau FROM; chỉ ")" đóng thân CTE mới hợp lệ, vì chỉ sau đó cú
// pháp WITH mới cho một câu DML/SELECT chính bắt đầu.
func laMoDauCau(ts []tokenSQL, k int, dongCTE map[int]bool) bool {
	return k == 0 || laDau(ts, k-1, ";") || laDau(ts, k-1, "(") || laDau(ts, k-1, ")") && dongCTE[k-1]
}

// moDauCauCon: từ mở đầu câu con trong ngoặc — FROM (SELECT …) là subquery,
// không phải ngoặc bọc phép JOIN.
var moDauCauCon = map[string]bool{"SELECT": true, "WITH": true, "VALUES": true, "TABLE": true}

// tenDocThieuSchema (so-huu-dong, S32; khoảng trống (i) của ADR-004 §5): tên
// bảng ĐỌC không ghi schema trong hằng ts — bảng thật của nó do search_path
// quyết định, nên luật không gán được chủ. Chỗ đặt tên bảng đọc: sau FROM và
// sau từng dấu phẩy của danh sách FROM cùng mức ngoặc; sau mọi dạng JOIN (đều
// kết thúc bằng từ khoá JOIN); sau USING <tên> của DELETE/MERGE; sau TABLE
// (câu TABLE x); phần tử đầu trong ngoặc bọc phép JOIN — bỏ qua LATERAL,
// ONLY. batDau: token đầu của hằng là một chỗ như vậy (squirrel in "FROM "
// hay "JOIN " ngay trước hằng: File.ViTriBang). Hợp lệ: có schema (`a.b`,
// `"a"."b"`; `a.` là mảnh ghép, tenKhongDocDuoc xét); tên CTE trong cte;
// theo sau là "(" (hàm: unnest(…), ROWS FROM (…)); chính là "(" (subquery).
// Không phải chỗ đọc: FROM của IS [NOT] DISTINCT FROM, của EXTRACT/
// SUBSTRING/TRIM/OVERLAY(… FROM …), của DELETE FROM (đích ghi: luật ghi đòi
// schema); USING (…) của JOIN, USING <toán tử> của ORDER BY; TRUNCATE TABLE.
// Fix round 1 (review Task 1): (a) IS [NOT] DISTINCT FROM và DELETE FROM chỉ
// được nhận ĐÚNG NGỮ CẢNH — DISTINCT phải có IS (hay IS NOT) ngay trước
// (laMoDauCau không liên quan); DELETE phải đứng ở vị trí MỞ ĐẦU CÂU
// (laMoDauCau: đầu hằng, ngay sau ";", "(" hay ")") — trước đó so khớp CHỮ
// "DISTINCT"/"DELETE" bất kể ngữ cảnh nên `SELECT 1 AS distinct FROM x`,
// `SELECT 1 AS delete FROM x`, `SELECT 1 delete FROM x` (delete/distinct làm
// ColLabel) lọt qua, không báo bảng x thiếu schema. (b) WHEN chỉ kết thúc
// danh sách FROM khi KHÔNG lồng trong CASE…END (caseDepth) — CASE WHEN … END
// trong điều kiện JOIN…ON từng bị WHEN cắt danh sách FROM giữa chừng.
// Fix round 2 (review Task 1): laMoDauCau round 1 coi MỌI ")" là mở đầu câu,
// nên `SELECT count(*) delete FROM x`, `SELECT (SELECT 1) delete FROM x`
// (")" đóng lời gọi hàm/subquery trong SELECT list, không liên quan DELETE)
// cũng lọt qua. moCTE (từ tenCTE trên CHÍNH ts) đánh dấu "(" nào mở thân một
// CTE; mucNgoac.cte theo dõi mức ngoặc đó; dongCTE ghi lại ")" nào ĐÓNG đúng
// thân CTE ấy — chỉ ")" trong dongCTE mới là mở đầu câu cho DELETE.
func tenDocThieuSchema(ts []tokenSQL, cte map[string]bool, batDau bool) []struct {
	dong int
	msg  string
} {
	var out []struct {
		dong int
		msg  string
	}
	type mucNgoac struct {
		ham  string // từ khoá ngay trước "(" của mức này
		vung bool   // đang trong danh sách FROM/USING: dấu phẩy mở một chỗ tên bảng
		cte  bool   // mức này là thân một CTE — "(" mở nó có trong moCTE (fix round 2)
	}
	_, moCTE := tenCTE(ts)    // vị trí "(" mở thân CTE trong CHÍNH ts (fix round 2)
	dongCTE := map[int]bool{} // vị trí ")" đóng đúng thân CTE đó (fix round 2)
	ngan := []mucNgoac{{vung: batDau}}
	choBang := map[int]bool{0: batDau} // token mở một chỗ tên bảng đọc
	ngoacJoin := map[int]bool{}        // "(" bọc phép JOIN: mức trong là danh sách FROM
	caseDepth := 0                     // số CASE chưa gặp END tương ứng (fix round 1, phần (b))
	laTenTok := func(k int) bool { return k < len(ts) && (ts[k].loai == 'i' || ts[k].loai == 'q') }
	xet := func(k int) {
		for kwAt(ts, k) == "LATERAL" || kwAt(ts, k) == "ONLY" {
			k++
		}
		switch {
		case laDau(ts, k, "("):
			if !moDauCauCon[kwAt(ts, k+1)] {
				ngoacJoin[k], choBang[k+1] = true, true
			}
		case !laTenTok(k):
		case kwAt(ts, k) == "ROWS" && kwAt(ts, k+1) == "FROM":
		case laDau(ts, k+1, "."), laDau(ts, k+1, "("), cte[chuanToken(ts[k])]:
		default:
			ten := chuanToken(ts[k])
			out = append(out, struct {
				dong int
				msg  string
			}{ts[k].dong, fmt.Sprintf("đọc %s không ghi schema: bảng thật do search_path quyết định, so-huu-dong "+
				"không gán được chủ — viết <schema>.<bảng>, hay khai %s là CTE trong một hằng của file "+
				"(WITH %s AS (…))", ten, ten, ten)})
		}
	}
	for j := range ts {
		if choBang[j] {
			xet(j)
		}
		cuoi := len(ngan) - 1
		switch kw := kwAt(ts, j); {
		case laDau(ts, j, "("), laDau(ts, j, "["):
			ngan = append(ngan, mucNgoac{ham: kwAt(ts, j-1), vung: ngoacJoin[j], cte: moCTE[j]})
		case laDau(ts, j, ")"), laDau(ts, j, "]"):
			if ngan[cuoi].cte {
				dongCTE[j] = true
			}
			if cuoi > 0 {
				ngan = ngan[:cuoi]
			} else {
				ngan[0].vung = false
			}
		case laDau(ts, j, ";"):
			ngan, caseDepth = []mucNgoac{{}}, 0
		case laDau(ts, j, ","):
			if ngan[cuoi].vung {
				choBang[j+1] = true
			}
		case kw == "FROM":
			// (a) IS [NOT] DISTINCT FROM: DISTINCT phải có IS (hay IS NOT) ngay
			// trước, không chỉ trùng chữ (ColLabel). DELETE FROM: DELETE phải ở
			// vị trí mở đầu câu, không chỉ trùng chữ (ColLabel không cần AS).
			truoc1, truoc2, truoc3 := kwAt(ts, j-1), kwAt(ts, j-2), kwAt(ts, j-3)
			laDistinctFrom := truoc1 == "DISTINCT" && (truoc2 == "IS" || truoc2 == "NOT" && truoc3 == "IS")
			laDeleteFrom := truoc1 == "DELETE" && laMoDauCau(ts, j-1, dongCTE)
			if !laDistinctFrom && !laDeleteFrom && !hamCoFrom[ngan[cuoi].ham] {
				ngan[cuoi].vung, choBang[j+1] = true, true
			}
		case kw == "JOIN", kw == "USING" && laTenTok(j+1):
			ngan[cuoi].vung, choBang[j+1] = true, true
		case kw == "TABLE" && kwAt(ts, j-1) != "TRUNCATE":
			choBang[j+1] = true
		case kw == "CASE":
			caseDepth++
		case kw == "END":
			if caseDepth > 0 {
				caseDepth--
			}
		case kw == "WHEN":
			// (b) WHEN chỉ kết thúc danh sách FROM ngoài CASE…END (MERGE … WHEN
			// MATCHED … vẫn cắt như cũ, caseDepth == 0 ở đó).
			if caseDepth == 0 {
				ngan[cuoi].vung = false
			}
		case ketThucFrom[kw]:
			ngan[cuoi].vung = false
		}
	}
	return out
}

func TestOwnership_TongHop_SoHuuDong(t *testing.T) {
	sink := []ChoSQL{{Dong: 40, Loai: LoaiSink, Nhan: "pool.Query", Ma: "cau", XuatXu: XuatXuToSql}}
	fileDong := func(rel string, hang ...HangSQL) File { return File{Rel: rel, SQL: sink, HangSQL: hang} }
	voi := func(fi File, sua func(*File)) File { sua(&fi); return fi }
	const (
		product = "internal/catalog/product/store_dynamic.go"
		cart    = "internal/trading/cart/store_dynamic.go"
		review  = "internal/catalog/review/store_dynamic.go"
		stock   = "internal/catalog/stock/store_dynamic.go"
	)
	docChu := fileDong(product, HangSQL{12, `"catalog"."products"`}, HangSQL{13, `"catalog"."products"."name"`})
	docCheo := fileDong(cart, HangSQL{12, "catalog.products"})
	khaiCrossRead := func(c ...string) func(*File) { return func(f *File) { f.CrossRead = c } }
	cases := []struct {
		ten   string
		files []File
		muon  [][]string
	}{
		{"XANH/chu-doc-bang-cua-minh", []File{docChu}, nil},
		{"XANH/reader-co-cross-read-dung-chu", []File{voi(docCheo, khaiCrossRead("catalog.products (chủ: catalog/product)"))}, nil},
		{"XANH/helper-khong-sink-khong-bang", []File{{Rel: "internal/platform/pagination/store_dynamic.go",
			HangSQL: []HangSQL{{5, " = "}, {6, "(SELECT "}}}}, nil},
		{"XANH/writer-ghi-dung-cot-khong-tinh-la-doc", []File{fileDong(stock,
			HangSQL{20, "UPDATE catalog.products SET sold_count = sold_count + $1 WHERE id = $2"})}, nil},
		{"XANH/squirrel-insert-writer", []File{voi(fileDong(product, HangSQL{12, `"catalog"."products"`}, HangSQL{21, "catalog.inventories"}),
			func(f *File) { f.GoiGhi = []GoiGhi{{21, "Insert", "catalog.inventories"}} })}, nil},
		{"XANH/partition-con-tinh-bang-goc", []File{fileDong("internal/search/store_dynamic.go",
			HangSQL{9, "SELECT id FROM search.search_log_2026_05"})}, nil},
		{"XANH/khong-phai-store_dynamic-bo-qua", []File{fileDong("internal/catalog/review/store.go", HangSQL{9, "catalog.inventories"})}, nil},
		{"XANH/file-test-bo-qua", []File{fileDong("internal/catalog/review/store_dynamic_test.go", HangSQL{9, "catalog.inventories"})}, nil},
		{"DO/reader-thieu-cross-read", []File{docCheo},
			[][]string{{cart + ":12", "module trading/cart đọc chéo catalog.products", "// cross-read: catalog.products (chủ: catalog/product)"}}},
		{"DO/cross-read-sai-chu", []File{voi(docCheo, khaiCrossRead("catalog.products (chủ: catalog/stock)"))},
			[][]string{{cart + ":12", "ghi chủ catalog/stock", "db/ownership.yaml ghi catalog/product"}}},
		{"DO/cross-read-sai-dang", []File{voi(docCheo, khaiCrossRead("catalog.products"))},
			[][]string{{cart, "sai dạng"}, {cart + ":12", "đọc chéo catalog.products"}}},
		{"DO/cross-read-bang-khong-doc", []File{voi(docChu, khaiCrossRead("catalog.inventories (chủ: catalog/stock)"))},
			[][]string{{product, "cross-read catalog.inventories thừa: file không đọc bảng này"}}},
		{"DO/cross-read-bang-cua-chinh-minh", []File{voi(docChu, khaiCrossRead("catalog.products (chủ: catalog/product)"))},
			[][]string{{product + ":12", "cross-read catalog.products thừa: catalog/product là chủ bảng"}}},
		{"DO/khong-chu-khong-reader", []File{fileDong(review, HangSQL{15, `SELECT 1 FROM "catalog"."inventories"`})},
			[][]string{{review + ":15", "module catalog/review đọc catalog.inventories: chủ là catalog/stock"}}},
		{"DO/partition-cua-bang-nguoi-khac", []File{fileDong(review, HangSQL{15, "search.search_log_2026_07"})},
			[][]string{{review + ":15", "đọc search.search_log: chủ là search"}}},
		{"DO/ghi-trong-hang", []File{fileDong(review, HangSQL{15, "DELETE FROM catalog.products\nWHERE id = $1"})},
			[][]string{{review + ":15", "module catalog/review DELETE catalog.products"}}},
		{"DO/ghi-sai-cot", []File{fileDong(stock, HangSQL{20, "\nUPDATE catalog.products SET name = $1"})},
			[][]string{{stock + ":21", "cột name"}}},
		{"DO/manh-ghi-khong-doc-duoc-bang", []File{fileDong(product, HangSQL{12, `"catalog"."products"`}, HangSQL{30, "DELETE FROM "})},
			[][]string{{product + ":30", "DELETE: không đọc được bảng đích"}}},
		{"DO/squirrel-delete-khong-duoc-cap", []File{voi(fileDong(product, HangSQL{12, `"catalog"."products"`}, HangSQL{21, "catalog.inventories"}),
			func(f *File) { f.GoiGhi = []GoiGhi{{21, "Delete", "catalog.inventories"}} })},
			[][]string{{product + ":21", "không cấp thao tác delete", "(squirrel Delete)"}}},
		{"DO/squirrel-update-khong-doc-duoc-cot", []File{voi(fileDong(stock, HangSQL{21, "catalog.products"}),
			func(f *File) { f.GoiGhi = []GoiGhi{{21, "Update", "catalog.products"}} })},
			[][]string{{stock + ":21", "không đọc được cột trong SET"}}},
		{"DO/squirrel-ten-bang-khong-phai-hang", []File{voi(docChu,
			func(f *File) { f.GoiGhi = []GoiGhi{{22, "Update", ""}} })},
			[][]string{{product + ":22", "UPDATE: không đọc được bảng đích"}}},
		// Đích ghi đổi qua DeleteBuilder.From, InsertBuilder.Into,
		// UpdateBuilder.Table (kể cả builder rỗng sq.InsertBuilder{}) là ghi
		// (review cuối 1c.1 M1), không phải đọc.
		{"DO/squirrel-delete-from-khong-duoc-cap", []File{voi(fileDong(product, HangSQL{12, `"catalog"."products"`}, HangSQL{21, "catalog.inventories"}),
			func(f *File) { f.GoiGhi = []GoiGhi{{21, "DeleteBuilder.From", "catalog.inventories"}} })},
			[][]string{{product + ":21", "không cấp thao tác delete", "(squirrel DeleteBuilder.From)"}}},
		{"XANH/squirrel-into-writer", []File{voi(fileDong(product, HangSQL{12, `"catalog"."products"`}, HangSQL{21, "catalog.inventories"}),
			func(f *File) { f.GoiGhi = []GoiGhi{{21, "InsertBuilder.Into", "catalog.inventories"}} })}, nil},
		// Hằng đích ghi của squirrel chỉ được bỏ qua khi nó là ĐÚNG một tên bảng
		// (phá luật góc 3): hằng mang thêm câu thứ hai hay đuôi bất kỳ được quét
		// như mọi hằng — câu ghi, bảng đọc — không thành chỗ khuất.
		{"DO/dich-ghi-squirrel-mang-them-cau", []File{voi(fileDong(product,
			HangSQL{21, "catalog.products WHERE false; DELETE FROM catalog.inventories"}),
			func(f *File) {
				f.GoiGhi = []GoiGhi{{21, "Delete", "catalog.products WHERE false; DELETE FROM catalog.inventories"}}
			})},
			[][]string{{product + ":21", "module catalog/product DELETE catalog.inventories", "không cấp thao tác delete"}}},
		{"DO/dich-ghi-squirrel-duoi-doc-bang-khac", []File{voi(fileDong(product,
			HangSQL{21, "catalog.products USING catalog.inventories i"}),
			func(f *File) { f.GoiGhi = []GoiGhi{{21, "Delete", "catalog.products USING catalog.inventories i"}} })},
			[][]string{{product + ":21", "module catalog/product đọc catalog.inventories"}}},
		{"DO/squirrel-into-khong-duoc-cap", []File{voi(fileDong(stock, HangSQL{21, "catalog.products"}),
			func(f *File) { f.GoiGhi = []GoiGhi{{21, "InsertBuilder.Into", "catalog.products"}} })},
			[][]string{{stock + ":21", "không cấp thao tác insert", "(squirrel InsertBuilder.Into)"}}},
		{"DO/squirrel-table-update-khong-doc-duoc-cot", []File{voi(fileDong(stock, HangSQL{21, "catalog.products"}),
			func(f *File) { f.GoiGhi = []GoiGhi{{21, "UpdateBuilder.Table", "catalog.products"}} })},
			[][]string{{stock + ":21", "không đọc được cột trong SET", "(squirrel UpdateBuilder.Table)"}}},
		// Tên bảng so-huu-dong không đọc được (review cuối 1c.1 M2): định danh
		// U&"…" (escape unicode), tên bảng ghép lúc chạy sau "<schema>." hay
		// trước ".<bảng>" — pg.IdentQuote(schema, t) cho ra mảnh `"schema".`.
		{"DO/dinh-danh-unicode", []File{fileDong(product, HangSQL{12, `"catalog"."products"`},
			HangSQL{15, `SELECT 1 FROM U&"catalog".U&"inventories"`})},
			[][]string{{product + ":15", `U&"…"`}}},
		{"DO/ten-bang-ghep-sau-schema", []File{fileDong(product, HangSQL{12, `"catalog"."products"`},
			HangSQL{16, "SELECT 1 FROM catalog."}, HangSQL{17, `"search".`})},
			[][]string{{product + ":16", "sau catalog."}, {product + ":17", "sau search."}}},
		{"DO/ten-schema-ghep-truoc-bang", []File{fileDong(product, HangSQL{12, `"catalog"."products"`},
			HangSQL{18, `."inventories"`})},
			[][]string{{product + ":18", "trước .inventories"}}},
		{"XANH/cot-sau-bang-va-dau-cham-le", []File{fileDong(product, HangSQL{12, `"catalog"."products".`},
			HangSQL{13, "."}, HangSQL{14, ".id"}, HangSQL{15, "x.catalog."})}, nil},
		// Mảnh tên bảng tách rời (phá luật góc 3): tên schema đứng cuối hằng —
		// pg.IdentQuote("catalog"), phần tử []string{"catalog", …}, "… FROM
		// catalog" — hay cả hằng chỉ là một tên bảng thiếu schema: bảng ghép
		// lúc chạy, so-huu-dong không thấy.
		{"DO/ten-schema-cuoi-hang", []File{fileDong(product, HangSQL{12, `"catalog"."products"`},
			HangSQL{16, "catalog"}, HangSQL{17, `"catalog"`}, HangSQL{18, "SELECT 1 FROM search"})},
			[][]string{{product + ":16", "tên schema catalog đứng cuối hằng"}, {product + ":17", "tên schema catalog đứng cuối hằng"},
				{product + ":18", "tên schema search đứng cuối hằng"}}},
		{"DO/ten-bang-dung-rieng", []File{fileDong(product, HangSQL{12, `"catalog"."products"`},
			HangSQL{19, "inventories"}, HangSQL{20, `"search_log"`})},
			[][]string{{product + ":19", "tên bảng inventories đứng riêng"}, {product + ":20", "tên bảng search_log đứng riêng"}}},
		// SQL động chỉ đọc/ghi dữ liệu (phá luật góc 3): DDL, COPY, quyền, khoá
		// bảng, bảo trì, thủ tục, khối DO ở đầu hằng hay đầu câu sau ";" ⇒ đỏ —
		// trước đây ALTER/DROP/COPY … FROM trên bảng module chỉ được ĐỌC bị tính
		// là một lần đọc. Sau ";" chỉ nhận câu SELECT/WITH/INSERT/UPDATE/DELETE/
		// MERGE/VALUES/TABLE.
		{"DO/ddl-tien-ich-trong-hang", []File{fileDong(product, HangSQL{12, `"catalog"."products"`},
			HangSQL{20, "ALTER TABLE catalog.products DROP COLUMN name"}, HangSQL{21, "DROP TABLE catalog.products CASCADE"},
			HangSQL{22, "COPY catalog.products (id) FROM STDIN"}, HangSQL{23, "SELECT 1; SET ROLE admin"},
			HangSQL{24, " DROP COLUMN name"}, HangSQL{25, "DO $$ BEGIN DELETE FROM catalog.products; END $$"},
			HangSQL{26, "COMMENT ON TABLE catalog.products IS 'x'"}, HangSQL{27, "LOCK TABLE catalog.products"},
			HangSQL{28, "CALL catalog.lam_moi()"}, HangSQL{29, "/* x */ TRUNCATE catalog.products; VACUUM catalog.products"})},
			[][]string{{product + ":20", "ALTER"}, {product + ":21", "DROP"}, {product + ":22", "COPY"}, {product + ":23", "SET"},
				{product + ":24", "DROP"}, {product + ":25", "DO"}, {product + ":26", "COMMENT"}, {product + ":27", "LOCK"},
				{product + ":28", "CALL"}, {product + ":29", "VACUUM"}}},
		{"XANH/dml-va-manh-trong-hang", []File{fileDong(product, HangSQL{12, `"catalog"."products"`},
			HangSQL{13, "comment"}, HangSQL{14, "SELECT id FROM catalog.products FOR UPDATE"}, HangSQL{15, "SELECT 1;"},
			HangSQL{16, "WITH x AS (SELECT 1) SELECT * FROM x; SELECT 2"}, HangSQL{17, "CASE WHEN a THEN 1 END"},
			HangSQL{18, "INSERT INTO catalog.products (id) VALUES ($1) ON CONFLICT (id) DO UPDATE SET name = $2"},
			HangSQL{19, " SET name = ?"}, HangSQL{20, "x ON DELETE"})}, nil},
		// Từ khoá ghi đứng cuối hằng, thiếu bảng đích (DELETE, INSERT, MERGE
		// không kèm FROM/INTO): bảng đích ghép lúc chạy.
		{"DO/tu-khoa-ghi-cuoi-hang", []File{fileDong(product, HangSQL{12, `"catalog"."products"`},
			HangSQL{30, "DELETE"}, HangSQL{31, "WITH x AS (INSERT"}, HangSQL{32, "MERGE"})},
			[][]string{{product + ":30", "DELETE: không đọc được bảng đích"}, {product + ":31", "INSERT: không đọc được bảng đích"},
				{product + ":32", "MERGE: không đọc được bảng đích"}}},
		{"XANH/manh-giong-schema-bang-nhung-khong-phai", []File{fileDong(product, HangSQL{12, `"catalog"."products"`},
			HangSQL{13, "x.catalog"}, HangSQL{14, "catalogue"}, HangSQL{15, "inventories i"}, HangSQL{16, `"catalog"."products"."id"`})}, nil},
		{"DO/co-sink-khong-nhan-ra-bang", []File{fileDong(product, HangSQL{12, "SELECT 1"}, HangSQL{13, "products"})},
			[][]string{{product + ":13", "tên bảng products đứng riêng"}, {product, "có sink DB nhưng không nhận ra bảng nào"}}},
		{"DO/khong-suy-duoc-module", []File{fileDong("internal/catalog/store_dynamic.go", HangSQL{12, "catalog.products"})},
			[][]string{{"internal/catalog/store_dynamic.go", "không suy được module"}}},
		// Lượt vá hẹp sau re-review (R4–R6) và rà tachToken theo scan.l của
		// Postgres 16 (TestTachToken_KhopScanL): khoảng trắng [ \t\n\r\f\v];
		// comment -- kết thúc ở \n hay \r; lệnh cấm là token ĐẦU TIÊN không phải
		// khoảng trắng/comment của câu; chuỗi E'…' nối qua xuống dòng giữ chế độ
		// E; thẻ dollar so theo byte; E'…', U&'…' là một token chuỗi.
		{"DO/khoang-trang-f-giua-schema-va-cham", []File{fileDong(review, HangSQL{15, "SELECT count(*) FROM catalog\f.inventories"})},
			[][]string{{review + ":15", "module catalog/review đọc catalog.inventories"}}},
		{"DO/khoang-trang-v-quanh-cham", []File{fileDong(review, HangSQL{15, "catalog\v.\vinventories"})},
			[][]string{{review + ":15", "module catalog/review đọc catalog.inventories"}}},
		{"DO/comment-ket-thuc-o-CR", []File{fileDong(review,
			HangSQL{15, "count(*) -- tổng\r, (SELECT sum(i.quantity) FROM catalog.inventories i)"})},
			[][]string{{review + ":15", "module catalog/review đọc catalog.inventories"}}},
		{"DO/lenh-cam-sau-khoang-trang-va-comment", []File{fileDong(product, HangSQL{12, `"catalog"."products"`},
			HangSQL{20, "\fDROP TABLE catalog.products"}, HangSQL{21, "\vALTER TABLE catalog.products DROP COLUMN name"},
			HangSQL{22, "-- x\rGRANT SELECT ON catalog.products TO u"}, HangSQL{23, "/* a */\f\v\r\tCOPY catalog.products (id) FROM STDIN"},
			HangSQL{24, "SELECT 1;\fVACUUM catalog.products"})},
			[][]string{{product + ":20", "DROP"}, {product + ":21", "ALTER"}, {product + ":22", "GRANT"}, {product + ":23", "COPY"},
				{product + ":24", "VACUUM"}}},
		{"DO/chuoi-E-noi-qua-xuong-dong", []File{fileDong(review,
			HangSQL{15, "E'x'\n'a\\'' , (SELECT 1 FROM catalog.inventories) , 'z'"})},
			[][]string{{review + ":15", "module catalog/review đọc catalog.inventories"}}},
		{"DO/the-dollar-ngoai-latin1", []File{fileDong(review,
			HangSQL{15, "SELECT $ư$'$ư$ , (SELECT 1 FROM catalog.inventories) AS x , '1'"})},
			[][]string{{review + ":15", "module catalog/review đọc catalog.inventories"}}},
		{"DO/khoi-DO-va-LOAD-chuoi-E-U", []File{fileDong(product, HangSQL{12, `"catalog"."products"`},
			HangSQL{20, "DO E'BEGIN DELETE FROM catalog.products; END'"}, HangSQL{21, "DO U&'BEGIN NULL; END'"},
			HangSQL{22, "LOAD E'x'"})},
			[][]string{{product + ":20", "DO"}, {product + ":21", "DO"}, {product + ":22", "LOAD"}}},
		{"XANH/khoang-trang-la-o-cho-vo-hai", []File{fileDong(product, HangSQL{12, "\f\"catalog\".\"products\"\v"},
			HangSQL{13, "SELECT 1\f"}, HangSQL{14, "\vTRUE AND ? <> '\f\r'\r"}, HangSQL{15, "E'a\\'b'\n'c'"},
			HangSQL{16, "$ư$DROP TABLE x$ư$"}, HangSQL{17, "x -- DROP\n y"}, HangSQL{18, "'a'\n'b'"}, HangSQL{19, " DO NOTHING"})}, nil},
		// S32 (lát 1c.2; khoảng trống (i) của ADR-004 §5): câu ĐỌC cũng phải ghi
		// <schema>.<bảng> — sau FROM (cả danh sách sau dấu phẩy), mọi dạng JOIN,
		// USING của DELETE/MERGE, câu TABLE, phần tử đầu trong ngoặc bọc JOIN;
		// LATERAL/ONLY bỏ qua. TRUNCATE TABLE, DELETE FROM là ghi: luật ghi báo,
		// một lần.
		// Alias trần là từ khoá không dành riêng (set) không cắt danh sách FROM.
		{"DO/doc-khong-schema", []File{fileDong(product, HangSQL{12, `"catalog"."products"`},
			HangSQL{20, "SELECT 1 FROM inventories i"},
			HangSQL{21, "SELECT 1 FROM catalog.products p LEFT OUTER JOIN products q ON q.id = p.id"},
			HangSQL{22, `SELECT 1 FROM catalog.products p, inventories i, "catalog"."products" r`},
			HangSQL{23, "DELETE FROM catalog.products USING inventories i WHERE i.id = id"},
			HangSQL{24, "TABLE ONLY products"},
			HangSQL{25, "SELECT 1 FROM (inventories i JOIN ONLY catalog.products p ON true)"},
			HangSQL{26, "SELECT 1 FROM catalog.products WHERE id IN (SELECT id FROM\n  x)"},
			HangSQL{28, "TRUNCATE TABLE products"},
			HangSQL{29, "SELECT 1 FROM catalog.products set, inventories i"},
			HangSQL{30, "DELETE FROM products WHERE id = $1"},
			// Fix round 1 (review Task 1, phần (a)): DELETE FROM vẫn được nhận
			// đúng ở vị trí MỞ ĐẦU CÂU sau ";" và sau "(" (không chỉ ở đầu hằng
			// như dòng 30) — laMoDauCau lỏng quá sẽ để lọt thêm một violation
			// "đọc products không ghi schema" thừa, cạnh thông báo ghi thiếu
			// schema đã có từ trước (luật ghi, không đổi).
			HangSQL{31, "SELECT 1; DELETE FROM products WHERE id = $1"},
			HangSQL{32, "WITH tmp_del AS (DELETE FROM products WHERE id = $1) SELECT 1"})},
			[][]string{{product + ":20", "đọc inventories không ghi schema", "search_path"}, {product + ":21", "đọc products"},
				{product + ":22", "đọc inventories"}, {product + ":23", "đọc inventories"}, {product + ":24", "đọc products"},
				{product + ":25", "đọc inventories"}, {product + ":27", "đọc x"},
				{product + ":28", "DELETE products: phải ghi đủ <schema>.<bảng>"}, {product + ":29", "đọc inventories"},
				{product + ":30", "DELETE products: phải ghi đủ <schema>.<bảng>"},
				{product + ":31", "DELETE products: phải ghi đủ <schema>.<bảng>"},
				{product + ":32", "DELETE products: phải ghi đủ <schema>.<bảng>"}}},
		// Hợp lệ: tên CTE mà một hằng của CÙNG file khai (WITH [RECURSIVE] <tên>
		// [(cột)] AS [NOT] [MATERIALIZED] (, hay , <tên> AS (), kể cả ở hằng
		// khác; hàm (tên theo sau là "("); subquery FROM (…); FROM của EXTRACT/
		// SUBSTRING/TRIM, IS [NOT] DISTINCT FROM; USING (cột) của JOIN; danh sách
		// SET sau ON CONFLICT DO UPDATE hay MERGE … THEN UPDATE; mảnh " FROM ";
		// mảnh bắt đầu giữa ngoặc: ")" đóng danh sách FROM bên trong.
		{"XANH/doc-cte-ham-subquery", []File{fileDong(product, HangSQL{12, `"catalog"."products"`},
			HangSQL{20, "WITH o AS MATERIALIZED (SELECT id FROM catalog.products) SELECT * FROM o JOIN catalog.products p " +
				"ON p.id = o.id WHERE o.id > (SELECT id FROM o LIMIT 1)"},
			HangSQL{21, `WITH RECURSIVE a(x) AS NOT MATERIALIZED (SELECT 1), "B" AS (SELECT 2) SELECT * FROM a, "B"`},
			HangSQL{22, "SELECT * FROM unnest($1::text[]) u, LATERAL generate_series(1, 2) g, ROWS FROM (unnest($2)) r"},
			HangSQL{23, "SELECT 1 FROM (SELECT 1) x, (VALUES (1), (2)) v(n) JOIN catalog.products p USING (id)"},
			HangSQL{24, "SELECT EXTRACT(EPOCH FROM updated_at), substring(name from 1 for 2), TRIM(BOTH ' ' FROM name) " +
				"FROM catalog.products WHERE name IS NOT DISTINCT FROM id ORDER BY name USING <, id"},
			HangSQL{25, "INSERT INTO catalog.products (id) SELECT id FROM catalog.products ON CONFLICT (id) DO UPDATE " +
				"SET name = $1, updated_at = $2"},
			HangSQL{26, "MERGE INTO catalog.products t USING catalog.products s ON t.id = s.id WHEN MATCHED THEN " +
				"UPDATE SET name = s.name, updated_at = s.updated_at"},
			HangSQL{27, " FROM "}, HangSQL{28, "(SELECT "}, HangSQL{29, "WITH q AS NOT MATERIALIZED ("},
			HangSQL{30, ") SELECT 1 FROM q"}, HangSQL{31, "TRUNCATE TABLE catalog.products"},
			HangSQL{32, "SELECT max(id) FROM catalog.products), name)"})}, nil},
		{"DO/cte-khai-o-file-khac", []File{
			fileDong(product, HangSQL{12, "WITH o AS (SELECT id FROM catalog.products) SELECT * FROM o"}),
			fileDong(stock, HangSQL{12, `SELECT 1 FROM "catalog"."inventories" i JOIN o ON o.id = i.id`})},
			[][]string{{stock + ":12", "đọc o không ghi schema"}}},
		{"DO/ten-cua-so-khong-phai-cte", []File{fileDong(product,
			HangSQL{12, "SELECT 1 FROM catalog.products WINDOW w AS (ORDER BY id), w2 AS (ORDER BY name)"},
			HangSQL{13, "SELECT 1 FROM w2"})},
			[][]string{{product + ":13", "đọc w2 không ghi schema"}}},
		// Hằng mà squirrel in ngay sau "FROM "/"JOIN " (File.ViTriBang, cùng dòng
		// và giá trị với một HangSQL): token đầu, và phần tử sau dấu phẩy, là tên
		// bảng đọc. "inventories i" ở chỗ khác (không phải ViTriBang) thì không.
		// Mỗi hằng quét MỘT lần: FROM bên trong hằng ở vị trí bảng báo một lỗi.
		{"DO/vi-tri-from-join-squirrel", []File{voi(fileDong(product, HangSQL{12, `"catalog"."products" p`},
			HangSQL{13, "inventories i"}, HangSQL{14, "catalog.products q ON q.id = p.id, inventories j"},
			HangSQL{15, "o"}, HangSQL{16, "(SELECT 1 FROM catalog.products) s"}, HangSQL{17, "inventories i"},
			HangSQL{18, "catalog.products r WHERE r.id IN (SELECT id FROM x)"}),
			func(f *File) {
				f.ViTriBang = []HangSQL{{12, `"catalog"."products" p`}, {13, "inventories i"},
					{14, "catalog.products q ON q.id = p.id, inventories j"}, {15, "o"}, {16, "(SELECT 1 FROM catalog.products) s"},
					{18, "catalog.products r WHERE r.id IN (SELECT id FROM x)"}}
			})},
			[][]string{{product + ":13", "đọc inventories"}, {product + ":14", "đọc inventories"}, {product + ":15", "đọc o"},
				{product + ":18", "đọc x"}}},
		{"XANH/vi-tri-from-cte-cung-file", []File{voi(fileDong(product,
			HangSQL{12, "WITH o AS MATERIALIZED (SELECT id FROM catalog.products)"}, HangSQL{13, "o"}, HangSQL{14, "o"},
			HangSQL{15, "catalog.products p ON p.id = o.id"}),
			func(f *File) { f.ViTriBang = []HangSQL{{13, "o"}, {15, "catalog.products p ON p.id = o.id"}} })}, nil},
		{"DO/vi-tri-bang-khong-trung-hang", []File{voi(fileDong(product, HangSQL{12, `"catalog"."products"`}),
			func(f *File) { f.ViTriBang = []HangSQL{{20, "inventories"}} })},
			[][]string{{product + ":20", "đọc inventories"}}},
		// Fix round 1 (review Task 1, phần (a)): Postgres nhận DISTINCT, DELETE
		// làm ColLabel ở bất kỳ đâu (AS distinct, AS delete, hay delete trần
		// không cần AS) — FROM đứng ngay sau chữ đó không tự nhiên là IS [NOT]
		// DISTINCT FROM hay DELETE FROM mở đầu câu; so khớp CHỮ không xét ngữ
		// cảnh từng để lọt cả bốn câu dưới, không báo inventories thiếu schema.
		// Dòng 41, 42 còn tự kích thêm MỘT lỗi ghi độc lập ("DELETE inventories:
		// phải ghi đủ …"): quetCauLenh (luật ghi, có từ trước Task 1) cũng so
		// khớp CHỮ "delete" + "FROM" bất kể ngữ cảnh — cùng lớp lỗi nhưng ở luật
		// ghi, KHÔNG thuộc phạm vi fix round 1 này (không sửa quetCauLenh); giữ
		// nguyên, chỉ khẳng định lỗi ĐỌC thiếu schema (chủ đề của fix này) nay
		// có mặt cạnh nó.
		{"DO/gia-distinct-delete-lam-collabel", []File{fileDong(product,
			HangSQL{40, "SELECT 1 AS distinct FROM inventories i"},
			HangSQL{41, "SELECT 1 AS delete FROM inventories i"},
			HangSQL{42, "SELECT 1 delete FROM inventories i"},
			HangSQL{43, "SELECT 1 FROM catalog.products a JOIN catalog.products b ON CASE WHEN true THEN true END, inventories i"})},
			[][]string{{product + ":40", "đọc inventories không ghi schema"},
				{product + ":41", "đọc inventories không ghi schema"}, {product + ":41", "DELETE inventories: phải ghi đủ"},
				{product + ":42", "đọc inventories không ghi schema"}, {product + ":42", "DELETE inventories: phải ghi đủ"},
				{product + ":43", "đọc inventories không ghi schema"}}},
		// Giữ nguyên hành vi (fix round 1, phần (a)): IS DISTINCT FROM/IS NOT
		// DISTINCT FROM thật (có IS ngay trước DISTINCT) không phải vị trí bảng,
		// dùng "inventories" (không schema) làm vế phải để lộ ngay nếu luật xét
		// nhầm — không phải trùng chữ "distinct" vô hại như case trên.
		{"XANH/is-distinct-from-khong-phai-vi-tri-bang", []File{fileDong(product,
			HangSQL{44, "SELECT 1 FROM catalog.products WHERE name IS DISTINCT FROM inventories"},
			HangSQL{45, "SELECT 1 FROM catalog.products WHERE name IS NOT DISTINCT FROM inventories"})}, nil},
		// Giữ nguyên hành vi (fix round 1, phần (b)): MERGE … WHEN MATCHED …
		// ngoài CASE (caseDepth == 0) vẫn cắt danh sách FROM/USING như cũ — "y"
		// ngay sau dấu phẩy của SET không bị coi là vị trí bảng.
		{"XANH/merge-when-ngoai-case-van-cat-danh-sach", []File{fileDong(product,
			HangSQL{53, "MERGE INTO catalog.products t USING catalog.products s ON t.id = s.id WHEN MATCHED THEN " +
				"UPDATE SET x = 1, y = 2"})}, nil},
		// Fix round 2 (review Task 1): laMoDauCau round 1 coi MỌI ")" là mở đầu
		// câu cho DELETE — ")" đóng lời gọi hàm hay subquery bất kỳ trong SELECT
		// list (không liên quan CTE) cũng lọt, giấu bảng đọc sau FROM. delete vẫn
		// tự kích thêm cảnh báo độc lập của quetCauLenh (như round 1, ngoài phạm
		// vi fix này — xem case gia-distinct-delete-lam-collabel).
		{"DO/delete-sau-ngoac-khong-phai-cte-fix-round-2", []File{fileDong(product, HangSQL{12, `"catalog"."products"`},
			HangSQL{60, "SELECT count(*) delete FROM inventories i"},
			HangSQL{61, "SELECT (SELECT 1) delete FROM inventories i"})},
			[][]string{{product + ":60", "đọc inventories không ghi schema"}, {product + ":60", "DELETE inventories: phải ghi đủ"},
				{product + ":61", "đọc inventories không ghi schema"}, {product + ":61", "DELETE inventories: phải ghi đủ"}}},
		// Giữ nguyên hành vi (fix round 2): ")" đóng ĐÚNG thân CTE vẫn là mở đầu
		// câu cho DELETE — WITH d AS (DELETE … RETURNING …) DELETE FROM … và
		// WITH d AS MATERIALIZED (SELECT …) DELETE FROM … không bị báo đọc thừa
		// (bảng có schema nên luật ghi cũng không báo gì — cả hai câu DELETE hợp
		// lệ, catalog/product là chủ catalog.products).
		{"XANH/delete-sau-ngoac-dong-cte-van-la-mo-dau-cau", []File{fileDong(product,
			HangSQL{62, "WITH d AS (DELETE FROM catalog.products RETURNING id) DELETE FROM catalog.products WHERE id = $1"},
			HangSQL{63, "WITH d AS MATERIALIZED (SELECT 1) DELETE FROM catalog.products WHERE id = $1"})}, nil},
	}
	for _, c := range cases {
		t.Run(c.ten, func(t *testing.T) {
			s, f := napTongHop(t)
			loi, _ := kiemSoHuuDong(s, f, c.files)
			khopLoi(t, loi, c.muon)
		})
	}
}

// TestTachToken_KhopScanL khoá tachToken theo quy tắc từ vựng của Postgres 16
// (src/backend/parser/scan.l) ở mọi chỗ mà lệch có thể GIẤU chữ SQL khỏi
// so-huu-dong/timLenhCam — token ghi dạng `ident`, `"tên trong ngoặc kép"`, dấu
// câu, hai nháy đơn (mọi loại chuỗi), `$$` (chuỗi dollar):
//   - space [ \t\n\r\f\v]; comment "--" non_newline* với non_newline [^\n\r];
//     comment khối lồng nhau;
//   - xestart [eE]{quote} (\ thoát ký tự sau, kể cả ' và xuống dòng);
//     xusstart [uU]&{quote}, xbstart, xhstart là MỘT token chuỗi — chỉ ở đầu
//     token (xE'…' là định danh xE rồi chuỗi thường); U&"…" giữ ba token cho
//     tenKhongDocDuoc;
//   - chuỗi nối qua xuống dòng (xqs, quotecontinue): sau nháy đóng, khoảng
//     trắng có ít nhất một \n hay \r (xen comment --) rồi nháy nữa thì chuỗi
//     tiếp tục CÙNG chế độ; trước xuống dòng đầu tiên chỉ [ \t\f] và comment
//     (horiz_whitespace: \v ở đó cắt sự nối — khoảng trống (f), S32), sau nó
//     mọi space; comment khối cắt sự nối;
//   - dolqdelim \$({dolq_start}{dolq_cont}*)?\$ so theo BYTE (dolq_start
//     [A-Za-z\200-\377_]); '$' trong định danh (ident_cont có $).
func TestTachToken_KhopScanL(t *testing.T) {
	hien := func(ts []tokenSQL) string {
		var ds []string
		for _, x := range ts {
			if x.loai == 'q' {
				ds = append(ds, `"`+x.s+`"`)
			} else {
				ds = append(ds, x.s)
			}
		}
		return strings.Join(ds, " ")
	}
	for _, c := range []struct{ vao, muon string }{
		{"catalog\f.\vinventories", "catalog . inventories"},
		{" \t\n\r\f\vx", "x"},
		{"a -- b\rc", "a c"},
		{"a -- b\nc", "a c"},
		{"a -- b\f\vc", "a"},
		{"a /* b /* c */ d */ e", "a e"},
		{"a /*/ b */ c", "a c"},
		{"a /**/ b", "a b"},
		{"E'x\\'y' a", "'' a"},
		{"e'\\\\' a", "'' a"},
		{"xE'a\\'' , b", "xE ''"},
		{"1E'x\\'y' z", "1 '' z"},
		{"E'a'\n'b\\' , c' , d", "'' , d"},
		{"E'a' -- c\n  'b\\'' , d", "'' , d"},
		{"E'a'\r'b\\'' , d", "'' , d"},
		{"'a'\n'b' c", "'' c"},
		{"E'x'\v\n'a\\' , b", "'' '' , b"},
		{"'a'\v\n'b' c", "'' '' c"},
		{"E'a'\n\v'b\\' , c", "''"},
		{"'a' \t\f\n'b' c", "'' c"},
		{"'a' -- x\v\n'b' c", "'' c"},
		{"E'a' 'b\\' , c'", "'' '' , c ''"},
		{"E'a'\n/* x */'b\\' , c'", "'' '' , c ''"},
		{"U&'a\\' , b", "'' , b"},
		{"u&\"x\" y", "u & \"x\" y"},
		{"B'01' X'1f' N'x' b'1' x'2'", "'' '' N '' '' ''"},
		{"$$a$$ b", "$$ b"},
		{"$ư$'$ư$ , b", "$$ , b"},
		{"$é$ x $é$ b", "$$ b"},
		{"x$a$ b", "x$a$ b"},
		{"$1 b", "$ 1 b"},
		{"$a b", "$ a b"},
		{"$a$ b $ab$ c $a$ d", "$$ d"},
		{"a$b.c$", "a$b . c$"},
		{"\"a\"\"b\" c", "\"a\"b\" c"},
	} {
		if got := hien(tachToken(c.vao)); got != c.muon {
			t.Errorf("tachToken(%q) = %q, muốn %q", c.vao, got, c.muon)
		}
	}
	// Số dòng: \n tính một dòng (kể cả \n thoát trong E'…' và \n trong phần
	// nối), \r thì không — báo lỗi theo dòng của mã Go.
	var dongs []int
	for _, x := range tachToken("a\nb\r\nc\rd E'x\\\ny'\n'z'\ne") {
		dongs = append(dongs, x.dong)
	}
	if muon := []int{1, 2, 3, 3, 3, 6}; !slices.Equal(dongs, muon) {
		t.Errorf("dòng của token = %v, muốn %v", dongs, muon)
	}
}

// ─── Quét câu ghi trong SQL ─────────────────────────────────────────────────
//
// Đây là lexer tối thiểu, không phải parser SQL đầy đủ. Nó bỏ khoảng trắng,
// comment (kể cả /* */ lồng nhau), chuỗi '...', E'...', U&'...', B'...',
// X'...', $tag$...$tag$ và tên trong ngoặc kép, để từ khoá nằm trong đó không
// bị tính — theo đúng quy tắc từ vựng của Postgres 16 (src/backend/parser/
// scan.l) ở mọi chỗ mà lệch có thể giấu chữ SQL (lượt vá hẹp sau re-review
// 1c.1; TestTachToken_KhopScanL). Sau đó nó tìm đích của
// INSERT INTO / UPDATE / DELETE FROM / TRUNCATE / MERGE INTO ở MỌI vị trí
// trong câu, nên câu ghi giấu trong CTE vẫn bị bắt.

type thaoTacGhi struct {
	op       string // insert | update | delete | merge
	bang     string // tên đã chuẩn hoá; rỗng nếu không đọc được
	coSchema bool
	cot      []string // chỉ với update: các cột trong SET
	dong     int
}

type tokenSQL struct {
	s    string // ident: nguyên văn; tên trong ngoặc kép: đã bỏ ngoặc
	loai byte   // 'i' ident, 'q' tên trong ngoặc kép, 'p' dấu câu/khác
	dong int
}

func laDauTen(c byte) bool {
	return c == '_' || c >= 0x80 || ('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z')
}
func laTen(c byte) bool { return laDauTen(c) || ('0' <= c && c <= '9') || c == '$' }

// laKhoangTrang: {space} của scan.l (Postgres 16): [ \t\n\r\f\v].
func laKhoangTrang(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v'
}

// cuoiComment: vị trí kết thúc comment "--" bắt đầu ở i — ký tự \n hay \r đầu
// tiên (scan.l: comment ("--"{non_newline}*), non_newline [^\n\r]; ký tự xuống
// dòng không thuộc comment), hay cuối chuỗi.
func cuoiComment(sql string, i int) int {
	for i < len(sql) && sql[i] != '\n' && sql[i] != '\r' {
		i++
	}
	return i
}

// theDollar: thẻ mở/đóng chuỗi dollar ở đầu s theo scan.l (dolqdelim
// \$({dolq_start}{dolq_cont}*)?\$, dolq_start [A-Za-z\200-\377_], dolq_cont
// thêm [0-9]) — so từng BYTE, như flex; "" nếu không phải. (regexp của Go so
// theo rune: [\x80-\xff] chỉ khớp U+0080–U+00FF, nên thẻ như $ư$ từng lọt.)
func theDollar(s string) string {
	if len(s) < 2 || s[0] != '$' {
		return ""
	}
	j := 1
	if laDauTen(s[j]) {
		for j < len(s) && (laDauTen(s[j]) || '0' <= s[j] && s[j] <= '9') {
			j++
		}
	}
	if j < len(s) && s[j] == '$' {
		return s[:j+1]
	}
	return ""
}

// docChuoi đọc chuỗi mà dấu nháy mở ở sql[i] (gach: chuỗi E'…', \ thoát ký tự
// sau nó — kể cả dấu nháy và xuống dòng; khác: '…', U&'…', B'…', X'…', chỉ hai
// nháy đơn liền nhau là thoát), tới dấu nháy đóng, kể cả phần NỐI TIẾP: scan.l
// (xqs, quotecontinue) cho chuỗi tiếp tục CÙNG chế độ khi sau dấu nháy đóng là
// khoảng trắng có ít nhất một xuống dòng (\n hay \r; trước nó chỉ [ \t\f] và
// comment "--", xem noiTiep) rồi một dấu nháy — E'…' nối tiếp vẫn là E'…'.
// Trả vị trí ngay sau chuỗi và số dòng mới (\n trong chuỗi và phần nối).
// B'…'/X'…' của Postgres không nhận hai nháy liền nhau là thoát (chuỗi dừng ở
// nháy đầu tiên); đọc như '…' chỉ lệch khi có hai nháy liền nhau — lúc đó
// Postgres gặp hai hằng liền nhau, lỗi cú pháp, không có câu nào chạy được mà
// bị giấu.
func docChuoi(sql string, i int, gach bool, dong int) (int, int) {
	n := len(sql)
	for i++; i < n; i++ {
		switch c := sql[i]; {
		case c == '\n':
			dong++
		case gach && c == '\\':
			i++
			if i < n && sql[i] == '\n' {
				dong++
			}
		case c == '\'':
			if i+1 < n && sql[i+1] == '\'' {
				i++
				continue
			}
			k, d, noi := noiTiep(sql, i+1, dong)
			if !noi {
				return i + 1, dong
			}
			i, dong = k, d
		}
	}
	return n, dong
}

// noiTiep: từ j (ngay sau dấu nháy đóng), phần khoảng trắng và comment "--"
// có ít nhất một xuống dòng rồi tới dấu nháy không — nếu có, trả vị trí dấu
// nháy đó và số dòng sau phần đã bỏ. Đúng quotecontinue của scan.l
// ({horiz_whitespace}*{newline}{special_whitespace}*{quote}): TRƯỚC xuống dòng
// đầu tiên chỉ nhận [ \t\f] (horiz_space) và comment; \v ở đó làm chuỗi kết
// thúc (quotecontinuefail) — sau xuống dòng thì mọi space [ \t\n\r\f\v]
// (khoảng trống (f) của ADR-004 §5, re-review sau lượt vá hẹp 1c.1).
func noiTiep(sql string, j, dong int) (int, int, bool) {
	coXuongDong := false
	for j < len(sql) {
		switch c := sql[j]; {
		case c == '\n' || c == '\r':
			if c == '\n' {
				dong++
			}
			coXuongDong = true
			j++
			continue
		case c == ' ' || c == '\t' || c == '\f' || coXuongDong && c == '\v':
			j++
			continue
		case strings.HasPrefix(sql[j:], "--"):
			j = cuoiComment(sql, j)
			continue
		}
		break
	}
	return j, dong, coXuongDong && j < len(sql) && sql[j] == '\''
}

func tachToken(sql string) []tokenSQL {
	var ts []tokenSQL
	dong, n := 1, len(sql)
	for i := 0; i < n; {
		c := sql[i]
		switch {
		case laKhoangTrang(c):
			if c == '\n' {
				dong++
			}
			i++
		case c == '-' && i+1 < n && sql[i+1] == '-':
			i = cuoiComment(sql, i)
		case c == '/' && i+1 < n && sql[i+1] == '*':
			sau := 1
			for i += 2; i < n && sau > 0; {
				switch {
				case strings.HasPrefix(sql[i:], "/*"):
					sau++
					i += 2
				case strings.HasPrefix(sql[i:], "*/"):
					sau--
					i += 2
				default:
					if sql[i] == '\n' {
						dong++
					}
					i++
				}
			}
		// Tiền tố chuỗi chỉ ở ĐẦU token (định danh đọc liền một mạch ở dưới,
		// nên xE'…' là định danh xE rồi chuỗi thường — như flex chọn khớp dài
		// nhất): xestart [eE]{quote}, xusstart [uU]&{quote}, xbstart, xhstart —
		// mỗi loại là MỘT token chuỗi (DO E'…' là khối DO). U&"…" giữ ba token
		// U & "…" cho tenKhongDocDuoc; N'…' là NCHAR rồi chuỗi thường.
		case (c == 'E' || c == 'e') && i+1 < n && sql[i+1] == '\'':
			batDau := dong
			i, dong = docChuoi(sql, i+1, true, dong)
			ts = append(ts, tokenSQL{"''", 'p', batDau})
		case (c == 'U' || c == 'u') && i+2 < n && sql[i+1] == '&' && sql[i+2] == '\'',
			(c == 'B' || c == 'b' || c == 'X' || c == 'x') && i+1 < n && sql[i+1] == '\'':
			batDau := dong
			i, dong = docChuoi(sql, strings.IndexByte(sql[i:], '\'')+i, false, dong)
			ts = append(ts, tokenSQL{"''", 'p', batDau})
		case c == '\'':
			batDau := dong
			i, dong = docChuoi(sql, i, false, dong)
			ts = append(ts, tokenSQL{"''", 'p', batDau})
		case c == '"':
			var b strings.Builder
			batDau := dong
			for i++; i < n; i++ {
				if sql[i] == '"' {
					if i+1 < n && sql[i+1] == '"' {
						b.WriteByte('"')
						i++
						continue
					}
					break
				}
				if sql[i] == '\n' {
					dong++
				}
				b.WriteByte(sql[i])
			}
			i++
			ts = append(ts, tokenSQL{b.String(), 'q', batDau})
		case c == '$' && theDollar(sql[i:]) != "":
			tag := theDollar(sql[i:])
			than := sql[i+len(tag):]
			ket := strings.Index(than, tag)
			if ket < 0 {
				ket = len(than)
			}
			ts = append(ts, tokenSQL{"$$", 'p', dong})
			dong += strings.Count(than[:ket], "\n")
			i += len(tag) + ket + len(tag)
		case laDauTen(c):
			j := i
			for j < n && laTen(sql[j]) {
				j++
			}
			ts = append(ts, tokenSQL{sql[i:j], 'i', dong})
			i = j
		default:
			ts = append(ts, tokenSQL{string(c), 'p', dong})
			i++
		}
	}
	return ts
}

// kwAt: từ khoá viết hoa tại vị trí j (chỉ với ident không trong ngoặc kép), "" nếu không phải.
func kwAt(ts []tokenSQL, j int) string {
	if j < 0 || j >= len(ts) || ts[j].loai != 'i' {
		return ""
	}
	return strings.ToUpper(ts[j].s)
}

func laDau(ts []tokenSQL, j int, s string) bool {
	return j >= 0 && j < len(ts) && ts[j].loai == 'p' && ts[j].s == s
}

func chuanToken(t tokenSQL) string {
	if t.loai == 'q' {
		return t.s
	}
	return strings.ToLower(t.s)
}

// docTenBang đọc tên bảng tại j: `a` hoặc `a.b` (từng phần có thể trong ngoặc kép).
func docTenBang(ts []tokenSQL, j int) (ten string, coSchema bool, sau int) {
	laTenTok := func(k int) bool { return k < len(ts) && (ts[k].loai == 'i' || ts[k].loai == 'q') }
	if !laTenTok(j) {
		return "", false, j
	}
	if laDau(ts, j+1, ".") && laTenTok(j+2) {
		return chuanToken(ts[j]) + "." + chuanToken(ts[j+2]), true, j + 3
	}
	return chuanToken(ts[j]), false, j + 1
}

// docCotSet đọc tên cột trong `SET a = ..., (b, c) = ...` bắt đầu tại token
// SET ở vị trí k. Dừng ở FROM/WHERE/RETURNING cùng cấp ngoặc, hoặc ở ngoặc
// đóng của câu con (CTE). Không dừng ở FROM nếu trước là DISTINCT (IS [NOT] DISTINCT FROM).
func docCotSet(ts []tokenSQL, k int) []string {
	if kwAt(ts, k) != "SET" {
		return nil
	}
	var cot []string
	sau, choCot := 0, true
	for q := k + 1; q < len(ts); q++ {
		t := ts[q]
		if t.loai == 'p' {
			switch t.s {
			case "(":
				if sau == 0 && choCot { // (a, b) = (...)
					for q++; q < len(ts) && !laDau(ts, q, ")"); q++ {
						if ts[q].loai != 'p' {
							cot = append(cot, chuanToken(ts[q]))
						}
					}
					choCot = false
					continue
				}
				sau++
			case "[":
				sau++
			case ")", "]":
				if sau == 0 {
					return cot
				}
				sau--
			case ",":
				if sau == 0 {
					choCot = true
				}
			}
			continue
		}
		if sau > 0 {
			continue
		}
		switch kwAt(ts, q) {
		case "FROM":
			// Không dừng nếu trước là DISTINCT (IS [NOT] DISTINCT FROM)
			if kwAt(ts, q-1) != "DISTINCT" {
				return cot
			}
		case "WHERE", "RETURNING":
			return cot
		}
		if choCot {
			cot = append(cot, chuanToken(t))
			choCot = false
		}
	}
	return cot
}

// lenhCam: từ khoá mở câu lệnh không đọc/ghi dữ liệu — DDL, COPY, quyền, khoá
// bảng, bảo trì, thủ tục — mà hằng của store_dynamic.go không được mở đầu
// bằng (ở đầu hằng; sau ";" thì chỉ cauDuocPhep). "" : luôn cấm; khác "": chỉ
// cấm khi token ngay sau khớp (COMMENT ON, REFRESH MATERIALIZED, SECURITY
// LABEL, IMPORT FOREIGN; DO và LOAD xét riêng).
var lenhCam = map[string]string{"ALTER": "", "DROP": "", "CREATE": "", "GRANT": "", "REVOKE": "", "COPY": "",
	"LOCK": "", "CALL": "", "VACUUM": "", "ANALYZE": "", "REINDEX": "", "CLUSTER": "", "CHECKPOINT": "",
	"REASSIGN": "", "COMMENT": "ON", "REFRESH": "MATERIALIZED", "SECURITY": "LABEL", "IMPORT": "FOREIGN"}

// cauDuocPhep: câu sau ";" trong cùng hằng chỉ được mở bằng các từ này.
var cauDuocPhep = map[string]bool{"SELECT": true, "WITH": true, "INSERT": true, "UPDATE": true, "DELETE": true,
	"MERGE": true, "VALUES": true, "TABLE": true}

// timLenhCam (so-huu-dong, phá luật sau đợt sửa review cuối 1c.1, góc 3): SQL
// động chỉ đọc/ghi dữ liệu. Hằng mở đầu (sau comment, khoảng trắng) bằng một
// lệnh lenhCam — kể cả mảnh giữa câu như " DROP COLUMN x" —, khối DO $$…$$,
// LOAD '…', hay có câu sau ";" không mở bằng cauDuocPhep (SET ROLE, LISTEN,
// COMMIT…) ⇒ đỏ. Trước đây ALTER/DROP/COPY … FROM trên bảng module chỉ được
// ĐỌC bị tính là một lần đọc. Từ khoá giữa hằng không xét: DDL chỉ đứng đầu
// câu, và mảnh đầu câu là đầu một hằng (hay ngay sau ";").
func timLenhCam(ts []tokenSQL) []struct {
	dong int
	msg  string
} {
	var out []struct {
		dong int
		msg  string
	}
	bao := func(j int, kw, ly string) {
		out = append(out, struct {
			dong int
			msg  string
		}{ts[j].dong, fmt.Sprintf("%s: %s — SQL động chỉ đọc/ghi dữ liệu (SELECT/INSERT/UPDATE/DELETE/MERGE); DDL, COPY, "+
			"quyền, khoá bảng, bảo trì, thủ tục đi bằng migration hay code riêng", kw, ly)})
	}
	for batDau, i := 0, 0; i <= len(ts); i++ {
		if i < len(ts) && !laDau(ts, i, ";") {
			continue
		}
		j := batDau
		batDau = i + 1
		if j >= i {
			continue // câu rỗng: ";" cuối hay ";;"
		}
		kw := kwAt(ts, j)
		sau, laCam := lenhCam[kw]
		switch {
		case laCam && (sau == "" || kwAt(ts, j+1) == sau):
			bao(j, kw, "câu "+kw+" trong hằng của "+fileDynamic)
		case kw == "DO" && (laDau(ts, j+1, "$$") || laDau(ts, j+1, "''") || kwAt(ts, j+1) == "LANGUAGE"):
			bao(j, kw, "khối DO chạy mã tuỳ ý trong hằng của "+fileDynamic)
		case kw == "LOAD" && laDau(ts, j+1, "''"):
			bao(j, kw, "LOAD nạp thư viện vào server")
		case j > 0 && !cauDuocPhep[kw] && !laDau(ts, j, "("):
			ten := kw
			if ten == "" {
				ten = ts[j].s
			}
			bao(j, ten, "câu sau \";\" trong cùng hằng không phải câu đọc/ghi dữ liệu")
		}
	}
	return out
}

// Từ đứng ngay trước UPDATE/DELETE mà không phải câu ghi:
// SELECT ... FOR [NO KEY] UPDATE, ON CONFLICT DO UPDATE (xử lý riêng),
// ON UPDATE/DELETE, trigger BEFORE/AFTER/INSTEAD OF, OR, và nhánh THEN của
// MERGE (MERGE đã bị tính riêng).
var khongPhaiGhi = map[string]bool{"FOR": true, "KEY": true, "DO": true, "ON": true, "BEFORE": true, "AFTER": true, "OR": true, "OF": true, "THEN": true}

func timThaoTacGhi(sql string) []thaoTacGhi {
	ts := tachToken(sql)
	var kq []thaoTacGhi
	batDau := 0
	for i := 0; i <= len(ts); i++ {
		if i == len(ts) || laDau(ts, i, ";") {
			kq = append(kq, quetCauLenh(ts[batDau:i])...)
			batDau = i + 1
		}
	}
	return kq
}

func quetCauLenh(ts []tokenSQL) []thaoTacGhi {
	var kq []thaoTacGhi
	insertCuoi := -1
	them := func(op string, j, dong int) int {
		ten, coSchema, sau := docTenBang(ts, j)
		kq = append(kq, thaoTacGhi{op: op, bang: ten, coSchema: coSchema, dong: dong})
		return sau
	}
	for i := range ts {
		truoc := kwAt(ts, i-1)
		cuoi := i == len(ts)-1 && !khongPhaiGhi[truoc] // từ khoá ghi đứng cuối: bảng đích ghép lúc chạy
		switch kwAt(ts, i) {
		case "INSERT":
			if kwAt(ts, i+1) == "INTO" && truoc != "THEN" {
				them("insert", i+2, ts[i].dong)
				insertCuoi = len(kq) - 1
			} else if cuoi {
				them("insert", i+1, ts[i].dong)
			}
		case "UPDATE":
			if truoc == "DO" && insertCuoi >= 0 { // INSERT ... ON CONFLICT ... DO UPDATE SET
				g := kq[insertCuoi]
				kq = append(kq, thaoTacGhi{op: "update", bang: g.bang, coSchema: g.coSchema, cot: docCotSet(ts, i+1), dong: ts[i].dong})
				continue
			}
			if khongPhaiGhi[truoc] {
				continue
			}
			j := i + 1
			if kwAt(ts, j) == "ONLY" {
				j++
			}
			sau := them("update", j, ts[i].dong)
			// SET nằm sau tên bảng, có thể cách bởi `*`, `AS`, alias.
			for q := sau; q < len(ts) && q <= sau+3; q++ {
				if kwAt(ts, q) == "SET" {
					kq[len(kq)-1].cot = docCotSet(ts, q)
					break
				}
			}
		case "DELETE":
			if kwAt(ts, i+1) == "FROM" && !khongPhaiGhi[truoc] {
				j := i + 2
				if kwAt(ts, j) == "ONLY" {
					j++
				}
				them("delete", j, ts[i].dong)
			} else if cuoi {
				them("delete", i+1, ts[i].dong)
			}
		case "TRUNCATE":
			j := i + 1
			if kwAt(ts, j) == "TABLE" {
				j++
			}
			for {
				if kwAt(ts, j) == "ONLY" {
					j++
				}
				sau := them("delete", j, ts[i].dong)
				if laDau(ts, sau, "*") {
					sau++
				}
				if !laDau(ts, sau, ",") {
					break
				}
				j = sau + 1
			}
		case "MERGE":
			if kwAt(ts, i+1) == "INTO" {
				them("merge", i+2, ts[i].dong)
			} else if cuoi {
				them("merge", i+1, ts[i].dong)
			}
		}
	}
	return kq
}
