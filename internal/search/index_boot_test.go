package search

// Tạo index products lúc boot (SP6 lát 4). Chuỗi request như
// ProductIndexBootstrap của Nest 7919b98, thêm lần kiểm lại dưới khoá.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func moiIndexBoot(t *testing.T, url, env string) (indexBoot, *bytes.Buffer, *int) {
	t.Helper()
	log, soKhoa := new(bytes.Buffer), new(int)
	return indexBoot{es: clientES(t, url), env: env, han: hanIndexBoot, log: slog.New(slog.NewTextHandler(log, nil)),
		now: func() time.Time { return time.Date(2026, 12, 31, 23, 59, 58, 0, time.FixedZone("ICT", 7*3600)) },
		khoa: func(ctx context.Context, f func(context.Context) error) error {
			*soKhoa++
			return f(ctx)
		}}, log, soKhoa
}

// cmd/api cho cả chuỗi boot 30 giây (bootTimeout). Elasticsearch treo chỉ được ăn một
// phần, nếu không process không lên dù bước này vốn được phép hỏng.
func TestHanIndexBoot_ConChoChoPhanConLaiCuaBoot(t *testing.T) {
	if hanIndexBoot > 10*time.Second {
		t.Errorf("hanIndexBoot = %s, tối đa 10s", hanIndexBoot)
	}
}

func TestTaoIndexNeuThieu_DaCoAlias_KhongLamGi(t *testing.T) {
	g := moiESGhi(t, 200, "")
	b, log, soKhoa := moiIndexBoot(t, g.srv.URL, "development")
	b.chay(context.Background())
	if got := cacLenh(g); !slices.Equal(got, []string{"HEAD /_alias/products"}) || *soKhoa != 0 || log.Len() != 0 {
		t.Errorf("lệnh %q, %d lần khoá, log %s; muốn đúng một HEAD, không khoá, không log", got, *soKhoa, log)
	}
}

func TestTaoIndexNeuThieu_Thieu_TaoIndexVaAlias(t *testing.T) {
	for _, ca := range []struct {
		env    string
		banSao float64
	}{{"development", 0}, {"production", 1}} {
		g := moiESGhi(t, 404, "", 404, "", 200, esOK)
		b, log, _ := moiIndexBoot(t, g.srv.URL, ca.env)
		b.chay(context.Background())
		muon := []string{"HEAD /_alias/products", "HEAD /_alias/products", "PUT /products_v1_202612311659"}
		if got := cacLenh(g); !slices.Equal(got, muon) {
			t.Fatalf("%s: lệnh %q, muốn %q; log %s", ca.env, got, muon, log)
		}
		var than, goc map[string]any
		if err := json.Unmarshal([]byte(g.lay()[2].than), &than); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(CauHinhIndexProducts(ca.env), &goc); err != nil {
			t.Fatal(err)
		}
		goc["aliases"] = map[string]any{"products": map[string]any{}}
		if !reflect.DeepEqual(than, goc) || than["settings"].(map[string]any)["number_of_replicas"] != ca.banSao {
			t.Errorf("%s: thân = %v\nmuốn %v", ca.env, than, goc)
		}
	}
}

// TestTaoIndexNeuThieu_ProcessKhacVuaTao: alias có mặt khi kiểm lại dưới khoá ⇒
// không tạo index thứ hai.
func TestTaoIndexNeuThieu_ProcessKhacVuaTao(t *testing.T) {
	g := moiESGhi(t, 404, "", 200, "")
	b, log, soKhoa := moiIndexBoot(t, g.srv.URL, "development")
	b.chay(context.Background())
	if got := cacLenh(g); len(got) != 2 || *soKhoa != 1 || log.Len() != 0 {
		t.Errorf("lệnh %q, %d lần khoá, log %s; muốn hai HEAD dưới một khoá, không log", got, *soKhoa, log)
	}
}

// TestTaoIndexNeuThieu_Loi_ChiGhiLog (NB-213): mọi lỗi chỉ ra một dòng log ERROR,
// không panic, không thử lại về sau.
func TestTaoIndexNeuThieu_Loi_ChiGhiLog(t *testing.T) {
	motLog := func(t *testing.T, log *bytes.Buffer) {
		t.Helper()
		if s := log.String(); strings.Count(s, "level=ERROR") != 1 || strings.Count(s, "\n") != 1 || !strings.Contains(s, "Failed to bootstrap product index") {
			t.Errorf("log = %q, muốn đúng một dòng ERROR", s)
		}
	}
	for ten, tra := range map[string][]any{
		"kiểm alias 500": {500, `{"error":"x"}`},
		"tạo index 400":  {404, "", 404, "", 400, `{"error":{"type":"resource_already_exists_exception"},"status":400}`},
	} {
		t.Run(ten, func(t *testing.T) {
			b, log, _ := moiIndexBoot(t, moiESGhi(t, tra...).srv.URL, "development")
			b.chay(context.Background())
			motLog(t, log)
		})
	}
	t.Run("không lấy được khoá", func(t *testing.T) {
		g := moiESGhi(t, 404, "")
		b, log, _ := moiIndexBoot(t, g.srv.URL, "development")
		b.khoa = func(context.Context, func(context.Context) error) error { return errors.New("DB chết") }
		b.chay(context.Background())
		motLog(t, log)
		if got := cacLenh(g); len(got) != 1 {
			t.Errorf("lệnh %q, muốn dừng sau HEAD đầu", got)
		}
	})
	t.Run("Elasticsearch treo", func(t *testing.T) {
		g := moiESGhiKichBan(t, phanHoiGia{status: 200, tre: 5 * time.Second})
		b, log, _ := moiIndexBoot(t, g.srv.URL, "development")
		b.han = 200 * time.Millisecond
		dau := time.Now()
		b.chay(context.Background())
		if d := time.Since(dau); d > 2*time.Second {
			t.Errorf("mất %v, muốn dừng ở hạn 200ms", d)
		}
		motLog(t, log)
	})
}
