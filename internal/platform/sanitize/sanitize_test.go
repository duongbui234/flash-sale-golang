package sanitize

import (
	"bufio"
	"encoding/json"
	"os"
	"testing"
)

type ca struct {
	In    string `json:"in"`
	Plain string `json:"plain"`
	Rich  string `json:"rich"`
}

func docCorpus(t *testing.T, path string) []ca {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("mở corpus: %v", err)
	}
	defer f.Close()
	var out []ca
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var c ca
		if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
			t.Fatalf("dòng hỏng: %v", err)
		}
		out = append(out, c)
	}
	return out
}

// Corpus sinh từ sanitize-html thật (scripts/sanitize/sinh-corpus.mjs). Bộ
// lớn hơn có thể chạy bằng SANITIZE_CORPUS=/đường/dẫn.jsonl.
func TestKhopNode(t *testing.T) {
	path := "testdata/corpus.jsonl"
	if p := os.Getenv("SANITIZE_CORPUS"); p != "" {
		path = p
	}
	cs := docCorpus(t, path)
	sai := 0
	for _, c := range cs {
		if g := Plain(c.In); g != c.Plain {
			sai++
			if sai <= 20 {
				t.Errorf("Plain(%q)\n go:   %q\n node: %q", c.In, g, c.Plain)
			}
		}
		if g := Rich(c.In); g != c.Rich {
			sai++
			if sai <= 20 {
				t.Errorf("Rich(%q)\n go:   %q\n node: %q", c.In, g, c.Rich)
			}
		}
	}
	if sai > 0 {
		t.Fatalf("%d/%d lệch", sai, 2*len(cs))
	}
	t.Logf("%d ca khớp", len(cs))
}
