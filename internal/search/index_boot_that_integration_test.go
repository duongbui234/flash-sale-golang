package search

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/test/testes"
)

// TestTaoIndexNeuThieu_NhieuProcess: 8 process boot cùng lúc, đồng hồ mỗi process
// một phút (tên index khác nhau), trên Elasticsearch thật chưa có gì ⇒ đúng một
// index đứng sau alias. Boot lại không tạo thêm.
func TestTaoIndexNeuThieu_NhieuProcess(t *testing.T) {
	e := testes.Mo(t)
	pool := poolDongBo(t)
	chay := func() {
		var wg sync.WaitGroup
		bat := make(chan struct{})
		for i := range 8 {
			d := DepsIndexBoot{Pool: pool, ES: clientES(t, e.URL), Env: "development", Log: slog.New(slog.DiscardHandler),
				Now: func() time.Time { return time.Date(2026, 12, 30, 1, i, 0, 0, time.UTC) }}
			wg.Go(func() { <-bat; TaoIndexNeuThieu(context.Background(), d) })
		}
		close(bat)
		wg.Wait()
	}
	chay()
	alias, index := chupES(t, e)
	if len(alias) != 1 || len(index) != 1 {
		t.Fatalf("alias products trỏ %q, có %d index; muốn đúng một", alias, len(index))
	}
	var muon struct {
		Mappings any `json:"mappings"`
	}
	var co any
	if err := json.Unmarshal(CauHinhIndexProducts("development"), &muon); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(index[alias[0]].Mappings, &co); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(co) != fmt.Sprint(muon.Mappings) && !reflect.DeepEqual(co, muon.Mappings) {
		t.Errorf("mappings =\n %v\nmuốn\n %v", co, muon.Mappings)
	}
	chay()
	if lai, _ := chupES(t, e); !reflect.DeepEqual(lai, alias) {
		t.Errorf("boot lại: alias trỏ %q, muốn %q", lai, alias)
	}
}
