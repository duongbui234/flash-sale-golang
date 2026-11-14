package pg

import (
	"testing"
	"time"
)

func TestHanTxTheoEnv(t *testing.T) {
	if g := HanTxTheoEnv("production"); g != (HanTx{Cho: 2 * time.Second, Tong: 5 * time.Second}) {
		t.Errorf("production = %+v", g)
	}
	for _, env := range []string{"development", "Production", "", "test"} {
		if g := HanTxTheoEnv(env); g != (HanTx{Cho: 10 * time.Second, Tong: 300 * time.Second}) {
			t.Errorf("%q = %+v", env, g)
		}
	}
}
