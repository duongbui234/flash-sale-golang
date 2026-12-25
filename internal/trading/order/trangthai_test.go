package order

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// testdata/trang-thai.jsonl: assertTransition THẬT của Nest trên 64 cặp
// (scripts/probe/p-trangthai-don.mjs).
func TestKiemChuyen_KhopNest(t *testing.T) {
	raw, err := os.ReadFile("testdata/trang-thai.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	so := 0
	for _, dong := range bytes.Split(bytes.TrimSpace(raw), []byte("\n")) {
		var d struct {
			Tu, Sang string
			Loi      *struct {
				Status        int
				Code, Message string
				From, To      string
				Allowed       []string
			}
		}
		if err := json.Unmarshal(dong, &d); err != nil {
			t.Fatal(err)
		}
		so++
		err := kiemChuyen(d.Tu, d.Sang)
		if (err != nil) != (d.Loi != nil) {
			t.Errorf("%s → %s: %v, Nest %+v", d.Tu, d.Sang, err, d.Loi)
			continue
		}
		if err == nil {
			continue
		}
		than := httpx.ThanLoiTu(err)
		ct := map[string]json.RawMessage{}
		for _, kv := range err.(httpx.ChiTietLoier).ChiTietLoi() {
			ct[kv.Key] = kv.GiaTri
		}
		var from, to string
		var allowed []string
		for k, v := range map[string]any{"from": &from, "to": &to, "allowed": &allowed} {
			if err := json.Unmarshal(ct[k], v); err != nil {
				t.Fatalf("%s → %s: details.%s = %s", d.Tu, d.Sang, k, ct[k])
			}
		}
		if than.Status != d.Loi.Status || than.Code != d.Loi.Code || than.Msg != d.Loi.Message || from != d.Loi.From || to != d.Loi.To ||
			len(allowed) != len(d.Loi.Allowed) {
			t.Errorf("%s → %s: %+v %s; Nest %+v", d.Tu, d.Sang, than, ct, d.Loi)
		}
		for i, a := range d.Loi.Allowed {
			if allowed[i] != a {
				t.Errorf("%s → %s: allowed = %v, Nest %v", d.Tu, d.Sang, allowed, d.Loi.Allowed)
			}
		}
	}
	if so != 64 {
		t.Errorf("có %d cặp, muốn 64", so)
	}
}
