package integration

// App Nest offline tổng quát scripts/probe/p-offline.mjs (spec SP3 §4.1, QĐ3-4;
// plan sp3a Task 8) trên dist THẬT của NestJS, database thử có id tất định do
// Go dựng (testdb.TaoDatabaseIDTatDinh + seed) và Redis DB 15 (test giữ khoá
// file chung). Máy không có dist (CI) thì Skip báo to.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/test/testdb"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

const probePOffline = "scripts/probe/p-offline.mjs"

func canNestDistCategory(t *testing.T) {
	t.Helper()
	canNestDistCo(t, "probe offline category", "Build lại backend/dist rồi chạy lại.",
		"modules/category/category.controller.js", "modules/category/category.service.js")
}

// envProbeOffline: database id tất định + rbac, auth-seed, seed category; khoá DB 15 đã giữ.
func envProbeOffline(t *testing.T) []string {
	t.Helper()
	testredis.DB15(t)
	db := testdb.TaoDatabaseIDTatDinh(t)
	for _, s := range []string{"rbac.sql", "auth-seed.sql", "category-ks3.sql"} {
		testdb.NapSeed(t, db, s)
	}
	return append(os.Environ(), "PROBE_DATABASE_URL="+db.URL, "JWT_SECRET=ci-secret", "PROBE_KHOA_DB15=da-giu")
}

type ketQuaChup struct {
	Status  int                             `json:"status"`
	Headers [][2]string                     `json:"headers"`
	Body    string                          `json:"body"`
	DBSau   map[string][]map[string]*string `json:"dbSau"`
}

func chupPOffline(t *testing.T, env []string, muc map[string]any) ketQuaChup {
	t.Helper()
	f := filepath.Join(t.TempDir(), "muc.json")
	b, _ := json.Marshal(map[string]any{"muc": muc})
	if err := os.WriteFile(f, b, 0o600); err != nil {
		t.Fatal(err)
	}
	out, loi, code := chayNodeEnv(t, env, probePOffline, "--module", "category", "--chup", f)
	if code != 0 {
		t.Fatalf("--chup exit %d:\n%s\n%s", code, out, loi)
	}
	dong := strings.Split(strings.TrimSpace(out), "\n")
	var kq ketQuaChup
	if err := json.Unmarshal([]byte(dong[len(dong)-1]), &kq); err != nil {
		t.Fatalf("dòng cuối không phải JSON: %v\n%s", err, out)
	}
	return kq
}

func mucKS3(method, path, auth, body string) map[string]any {
	m := map[string]any{"module": "category", "method": method, "path": path, "auth": auth, "csrf": "co",
		"msDongHo": int64(1794625445678)}
	if body != "" {
		m["contentType"], m["body"] = "application/json", body
	}
	return m
}

func msgCua(t *testing.T, body string) string {
	t.Helper()
	var b struct {
		Msg string `json:"msg"`
	}
	if err := json.Unmarshal([]byte(body), &b); err != nil {
		t.Fatalf("thân %q: %v", body, err)
	}
	return b.Msg
}

// Bốn ca KS3 tiêu biểu ra đúng status và msg đã đo (KS3 M1 §1.4).
func TestProbeOffline_ChupKhopKS3(t *testing.T) {
	canNestDistCategory(t)
	env := envProbeOffline(t)
	for _, c := range []struct {
		ten    string
		muc    map[string]any
		status int
		msg    string
	}{
		{"c-root-ok", mucKS3("POST", "/api/v1/categories", "ADMIN", `{"name":"Mới","slug":"moi"}`), 201, "Tạo category thành công"},
		{"m-chinh-no-hoa", mucKS3("PATCH", "/api/v1/categories/01900000-0000-7000-8000-0000000000a1/move", "ADMIN",
			`{"newParentId":"01900000-0000-7000-8000-0000000000A1"}`), 500, "Internal server error"},
		{"d-product-da-xoa", mucKS3("DELETE", "/api/v1/categories/01900000-0000-7000-8000-00000000000d", "ADMIN", ""), 500, "Internal server error"},
		{"u-rong", mucKS3("PATCH", "/api/v1/categories/01900000-0000-7000-8000-0000000000a2", "ADMIN", `{}`), 200, "Cập nhật category thành công"},
		{"g-user", mucKS3("POST", "/api/v1/categories", "USER", `{"name":"x","slug":"x"}`), 403, "Permission denied: USER lacks 'category:create'"},
	} {
		kq := chupPOffline(t, env, c.muc)
		if kq.Status != c.status || msgCua(t, kq.Body) != c.msg {
			t.Errorf("%s: %d %q, muốn %d %q", c.ten, kq.Status, msgCua(t, kq.Body), c.status, c.msg)
		}
		if len(kq.DBSau["catalog.categories"]) == 0 || len(kq.DBSau["catalog.category_closures"]) == 0 {
			t.Errorf("%s: dbSau thiếu bảng: %v", c.ten, kq.DBSau)
		}
	}
}

// Hai lượt chụp create liên tiếp: cùng id tất định (xoá đặt lại sequence),
// createdAt = đồng hồ ảo.
func TestProbeOffline_IDTatDinh(t *testing.T) {
	canNestDistCategory(t)
	env := envProbeOffline(t)
	m := mucKS3("POST", "/api/v1/categories", "ADMIN", `{"name":"Mới","slug":"moi"}`)
	for range 2 {
		kq := chupPOffline(t, env, m)
		if !strings.Contains(kq.Body, `"id":"01a00000-0000-7000-8000-000000000001"`) ||
			!strings.Contains(kq.Body, `"createdAt":"2026-11-14T03:04:05.678Z"`) {
			t.Fatalf("thân %s", kq.Body)
		}
	}
}

// Văn bản SQL id tất định trong script trùng testdb.SQLIDTatDinh.
func TestProbeOffline_SQLIDTatDinh_TrungGo(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", probePOffline))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte("const SQL_ID_TAT_DINH = `"+testdb.SQLIDTatDinh+"`;")) {
		t.Fatal("SQL_ID_TAT_DINH của p-offline.mjs lệch testdb.SQLIDTatDinh")
	}
}

// --dua move chéo: ghi lại hành vi Nest (vòng cha–con, NB ứng viên e). Không
// đỏ khi 0 lượt có vòng — race không tất định — chỉ báo.
func TestProbeOffline_Dua_TaiTaoVong(t *testing.T) {
	canNestDistCategory(t)
	env := envProbeOffline(t)
	f := filepath.Join(t.TempDir(), "dua.json")
	b, _ := json.Marshal(map[string]any{"ten": "move-cheo", "lan": 10, "song": []map[string]any{
		mucKS3("PATCH", "/api/v1/categories/01900000-0000-7000-8000-00000000000a/move", "ADMIN", `{"newParentId":"01900000-0000-7000-8000-00000000000b"}`),
		mucKS3("PATCH", "/api/v1/categories/01900000-0000-7000-8000-00000000000b/move", "ADMIN", `{"newParentId":"01900000-0000-7000-8000-0000000000a2"}`),
	}})
	if err := os.WriteFile(f, b, 0o600); err != nil {
		t.Fatal(err)
	}
	out, loi, code := chayNodeEnv(t, env, probePOffline, "--module", "category", "--dua", f)
	if code != 0 {
		t.Fatalf("--dua exit %d:\n%s\n%s", code, out, loi)
	}
	soLan, soVong := 0, 0
	sc := bufio.NewScanner(strings.NewReader(out))
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() {
		var d struct {
			Lan   *int                            `json:"lan"`
			DBSau map[string][]map[string]*string `json:"dbSau"`
		}
		if json.Unmarshal(sc.Bytes(), &d) != nil || d.Lan == nil {
			continue
		}
		soLan++
		cha := map[string]string{}
		for _, r := range d.DBSau["catalog.categories"] {
			if r["parent_id"] != nil {
				cha[*r["id"]] = *r["parent_id"]
			}
		}
		if cha["01900000-0000-7000-8000-00000000000a"] == "01900000-0000-7000-8000-00000000000b" &&
			cha["01900000-0000-7000-8000-00000000000b"] == "01900000-0000-7000-8000-0000000000a2" {
			soVong++
		}
	}
	if soLan != 10 {
		t.Fatalf("%d lượt, muốn 10:\n%s", soLan, out)
	}
	t.Logf("Nest: %d/10 lượt có vòng cha–con", soVong)
}

// Module worker SP4a (plan SP4a Task 5, R-8): một bước nhịp của
// search-popular (SearchPopularService.refreshPopular THẬT) trên seed rỗng
// ghi key popular là "[]" với TTL 3600 s, ack, không AMQP/ES.
func TestProbeOffline_WorkerSearchPopular_NhipRong(t *testing.T) {
	canNestDistCo(t, "probe offline worker-search-popular", "Build lại backend/dist rồi chạy lại.",
		"modules/search/services/search-popular.service.js", "modules/search/infrastructure/elasticsearch-client.provider.js")
	env := envProbeOffline(t)
	f := filepath.Join(t.TempDir(), "buoc.json")
	if err := os.WriteFile(f, []byte(`{"buoc":{"loai":"nhip","worker":"search-popular","msDongHo":1794625445678}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out, loi, code := chayNodeEnv(t, env, probePOffline, "--module", "worker-search-popular", "--chup", f)
	if code != 0 {
		t.Fatalf("--chup exit %d:\n%s\n%s", code, out, loi)
	}
	dong := strings.Split(strings.TrimSpace(out), "\n")
	var kq struct {
		KetQua string            `json:"ketQua"`
		AMQP   []json.RawMessage `json:"amqp"`
		ES     []json.RawMessage `json:"es"`
		Redis  map[string]struct {
			Kieu   string  `json:"kieu"`
			GiaTri *string `json:"giaTri"`
			PTTL   int64   `json:"pttl"`
		} `json:"redis"`
	}
	if err := json.Unmarshal([]byte(dong[len(dong)-1]), &kq); err != nil {
		t.Fatalf("dòng cuối không phải JSON: %v\n%s", err, out)
	}
	k, co := kq.Redis["search:popular:v1:top20"]
	if kq.KetQua != "ack" || len(kq.AMQP) != 0 || len(kq.ES) != 0 || !co || k.Kieu != "string" || k.GiaTri == nil || *k.GiaTri != "[]" ||
		k.PTTL < 3590_000 || k.PTTL > 3600_000 {
		t.Fatalf("kết quả nhịp: %s", dong[len(dong)-1])
	}
}
