package golden

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Chốt thư mục fixture (spec SP1 §12.5), chạy ở -short trên repo thật: chỉ mục
// fixtures/chi-muc.yaml khớp thư mục (file được tham chiếu tồn tại, không file
// mồ côi, hash khớp nội dung) và khớp tập golden kèm fixture theo cả hai chiều.
func TestFixture_ChiMucKhopFileVaGolden(t *testing.T) {
	ids, err := IDs()
	if err != nil {
		t.Fatal(err)
	}
	var coFixture []string
	for _, id := range ids {
		rec, err := Load(id)
		if err != nil {
			t.Fatal(err)
		}
		if len(rec.Request.Fixture) > 0 {
			coFixture = append(coFixture, id)
		}
	}
	if len(coFixture) == 0 {
		t.Fatal("không golden nào kèm fixture — chốt này sẽ xanh rỗng")
	}
	for _, v := range KiemThuMucFixture(FixturesDir(), coFixture) {
		t.Error(v)
	}
	chiMuc, err := ChiMucFixture()
	if err != nil {
		t.Fatal(err)
	}
	file := map[string]bool{}
	for _, f := range chiMuc {
		file[f] = true
	}
	t.Logf("%d golden kèm fixture dùng %d file fixture", len(coFixture), len(file))
}

// taoThuMucFixture dựng một thư mục fixtures tổng hợp: noiDung là tên file →
// nội dung; chiMuc là nguyên văn fixtures/chi-muc.yaml ("" ⇒ không có file chỉ
// mục).
func taoThuMucFixture(t *testing.T, chiMuc string, noiDung map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for ten, nd := range noiDung {
		if err := os.WriteFile(filepath.Join(dir, ten), []byte(nd), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if chiMuc != "" {
		if err := os.WriteFile(filepath.Join(dir, TenChiMucFixture), []byte(chiMuc), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// Luật trên phải có răng — chạy trên thư mục TỔNG HỢP. Mỗi ca một vi phạm (hoặc
// không), đúng thứ tự: chỉ mục trước, rồi tới file trong thư mục.
func TestKiemThuMucFixture_BatDuocViPham(t *testing.T) {
	const a, b = "INSERT INTO a VALUES (1);\n", "INSERT INTO b VALUES (2);\n"
	fa, fb := TenFixtureTheoNoiDung([]byte(a)), TenFixtureTheoNoiDung([]byte(b))
	if !mauFileFixture.MatchString(fa) || fa == fb {
		t.Fatalf("tên theo hash sai dạng: %q, %q", fa, fb)
	}
	tests := []struct {
		name      string
		chiMuc    string
		file      map[string]string
		coFixture []string
		want      []string // chuỗi con, mỗi vi phạm một chuỗi, đúng thứ tự
	}{
		{
			name:      "hai golden dùng chung một file, một golden file riêng: không vi phạm",
			chiMuc:    "g1: " + fa + "\ng2: " + fa + "\ng3: " + fb + "\n",
			file:      map[string]string{fa: a, fb: b},
			coFixture: []string{"g1", "g2", "g3"},
		},
		{
			name:      "không golden nào kèm fixture và không có chỉ mục: không vi phạm",
			coFixture: nil,
		},
		{
			name:      "có golden kèm fixture mà thiếu chỉ mục",
			coFixture: []string{"g1"},
			want:      []string{"chi-muc.yaml"},
		},
		{
			name:      "chỉ mục không phải map YAML",
			chiMuc:    "- g1\n",
			coFixture: []string{"g1"},
			want:      []string{"chi-muc.yaml hỏng"},
		},
		{
			name:      "chỉ mục khai trùng id",
			chiMuc:    "g1: " + fa + "\ng1: " + fa + "\n",
			file:      map[string]string{fa: a},
			coFixture: []string{"g1"},
			want:      []string{"chi-muc.yaml hỏng"},
		},
		{
			name:      "chỉ mục trỏ tới tên sai dạng",
			chiMuc:    "g1: g1.sql\n",
			coFixture: []string{"g1"},
			want:      []string{`golden "g1" trỏ tới "g1.sql"`},
		},
		{
			name:      "golden kèm fixture không có mục trong chỉ mục",
			chiMuc:    "g1: " + fa + "\n",
			file:      map[string]string{fa: a},
			coFixture: []string{"g1", "g2"},
			want:      []string{`golden "g2" kèm fixture nhưng chi-muc.yaml không có mục`},
		},
		{
			name:      "chỉ mục có id không phải golden kèm fixture",
			chiMuc:    "g1: " + fa + "\ng9: " + fa + "\n",
			file:      map[string]string{fa: a},
			coFixture: []string{"g1"},
			want:      []string{`chi-muc.yaml có mục "g9" nhưng không có golden "g9" kèm fixture`},
		},
		{
			name:      "file được tham chiếu không tồn tại",
			chiMuc:    "g1: " + fa + "\ng2: " + fb + "\n",
			file:      map[string]string{fa: a},
			coFixture: []string{"g1", "g2"},
			want:      []string{`golden "g2" trỏ tới fixtures/` + fb},
		},
		{
			name:      "file mồ côi",
			chiMuc:    "g1: " + fa + "\n",
			file:      map[string]string{fa: a, fb: b},
			coFixture: []string{"g1"},
			want:      []string{"fixtures/" + fb + " mồ côi"},
		},
		{
			name:      "nội dung bị sửa sau khi chụp: hash không khớp tên",
			chiMuc:    "g1: " + fa + "\n",
			file:      map[string]string{fa: a + "-- sửa tay\n"},
			coFixture: []string{"g1"},
			want:      []string{"fixtures/" + fa + ": sha256 nội dung là "},
		},
		{
			name:      "file tên cũ <id>.sql (trước khi gộp) là file lạ",
			chiMuc:    "g1: " + fa + "\n",
			file:      map[string]string{fa: a, "g1.sql": a},
			coFixture: []string{"g1"},
			want:      []string{"fixtures/g1.sql: tên không đúng dạng"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := taoThuMucFixture(t, tc.chiMuc, tc.file)
			got := KiemThuMucFixture(dir, tc.coFixture)
			if len(got) != len(tc.want) {
				t.Fatalf("số vi phạm = %d, muốn %d\n got: %q\nwant: %q", len(got), len(tc.want), got, tc.want)
			}
			for i := range tc.want {
				if !strings.Contains(got[i], tc.want[i]) {
					t.Errorf("vi phạm [%d] = %q\nmuốn chứa %q", i, got[i], tc.want[i])
				}
			}
		})
	}
}

// FixtureSQL đọc qua chỉ mục: hai golden trỏ cùng file ra cùng nội dung; id
// không có trong chỉ mục là lỗi nêu tên id, không phải chuỗi rỗng.
func TestFixtureSQL_DocQuaChiMuc(t *testing.T) {
	chiMuc, err := ChiMucFixture()
	if err != nil {
		t.Fatal(err)
	}
	theoFile := map[string][]string{}
	for id, f := range chiMuc {
		theoFile[f] = append(theoFile[f], id)
	}
	dem := 0
	for f, ids := range theoFile {
		raw, err := os.ReadFile(filepath.Join(FixturesDir(), f))
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range ids {
			sql, err := FixtureSQL(id)
			if err != nil {
				t.Fatal(err)
			}
			if sql != string(raw) {
				t.Errorf("FixtureSQL(%q) khác nội dung fixtures/%s", id, f)
			}
			dem++
		}
	}
	if dem == 0 {
		t.Fatal("chỉ mục rỗng — test không kiểm được gì")
	}
	if _, err := FixtureSQL("khong-co-golden-nay"); err == nil || !strings.Contains(err.Error(), "khong-co-golden-nay") {
		t.Errorf("id không có trong chỉ mục: err = %v, muốn lỗi nêu id", err)
	}
}
