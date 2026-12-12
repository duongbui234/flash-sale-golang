package product

import (
	"bufio"
	"encoding/json"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
)

// Corpus testdata/slug.jsonl của scripts/probe/p-slug.mjs (generateProductSlug
// của dist với slug@11 thật), không sửa tay.
func TestSlugSanPham_KhopCorpusNode(t *testing.T) {
	f, err := os.Open("testdata/slug.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	n := 0
	for sc.Scan() {
		n++
		var d struct {
			ID   string
			Slug string
			Nem  bool
		}
		if err := json.Unmarshal(sc.Bytes(), &d); err != nil {
			t.Fatal(err)
		}
		// Tên đọc qua jsbody để giữ surrogate lẻ (WTF-8) như chuỗi JS.
		var tho struct{ Ten json.RawMessage }
		_ = json.Unmarshal(sc.Bytes(), &tho)
		v, err := jsbody.Parse(tho.Ten)
		if err != nil {
			t.Fatal(err)
		}
		got, err := slugSanPham(v.ChuoiWTF8(), uuid.MustParse(d.ID))
		if d.Nem {
			if err == nil {
				t.Errorf("dòng %d %s: Nest ném, Go %q", n, tho.Ten, got)
			}
			continue
		}
		if err != nil || got != d.Slug {
			t.Errorf("dòng %d %s: Go %q %v, Nest %q", n, tho.Ten, got, err, d.Slug)
		}
	}
	if n < 3000 {
		t.Fatalf("corpus chỉ %d dòng", n)
	}
}
