package review

import (
	"bufio"
	"encoding/json"
	"os"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
)

// Corpus scripts/probe/p-profanity.mjs (ProfanityService THẬT của dist).
func TestQuet_KhopCorpusNode(t *testing.T) {
	f, err := os.Open("testdata/profanity.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	n := 0
	for sc.Scan() {
		v, err := jsbody.Parse(sc.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		vao, ok := v.Lay("vao")
		if !ok {
			continue
		}
		var muon struct {
			Hits  []trungTu `json:"hits"`
			Score int       `json:"score"`
			Co    bool      `json:"co"`
		}
		if err := json.Unmarshal(sc.Bytes(), &muon); err != nil {
			t.Fatal(err)
		}
		kq := quet(vao.ChuoiWTF8())
		a, _ := json.Marshal(kq.Hits)
		b, _ := json.Marshal(muon.Hits)
		if kq.Hits == nil {
			a = []byte("[]")
		}
		if string(a) != string(b) || kq.Score != muon.Score || kq.CanCo != muon.Co {
			t.Errorf("%q: Go %s %d %v, Nest %s %d %v", vao.ChuoiUTF8(), a, kq.Score, kq.CanCo, b, muon.Score, muon.Co)
		}
		n++
	}
	if n < 50 {
		t.Fatalf("corpus chỉ %d dòng", n)
	}
}
