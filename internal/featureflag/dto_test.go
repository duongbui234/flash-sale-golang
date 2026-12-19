package featureflag

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/test/dtocorpus"
)

// Corpus của scripts/probe/p-feature-flag-dto.mjs (ValidationPipe THẬT của
// Nest trên hai DTO feature-flag của dist, Node v24.15.0), không sửa tay.
const (
	fileCorpusFlagDTO = "../platform/jsquery/testdata/feature-flag-dto.jsonl"
	dauCorpusFlagDTO  = `{"_dau":{"node":"v24.15.0","script":"scripts/probe/p-feature-flag-dto.mjs","ghiChu":"Sinh từ Node — KHÔNG sửa tay"}}`
)

type dongFlagDTO struct {
	ID      string  `json:"id"`
	Dto     string  `json:"dto"`
	ThanB64 string  `json:"thanB64"`
	KetQua  string  `json:"ketQua"`
	MsgJSON *string `json:"msgJSON"`
	TatCa   *string `json:"tatCaJSON"`
	Nem     string  `json:"nem"`
	dong    int
}

func docCorpusFlagDTO(t *testing.T, dto string) []dongFlagDTO {
	t.Helper()
	raw, err := os.ReadFile(fileCorpusFlagDTO)
	if err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	var ra []dongFlagDTO
	for n := 1; sc.Scan(); n++ {
		if n == 1 {
			if sc.Text() != dauCorpusFlagDTO {
				t.Fatalf("dòng đầu = %s", sc.Text())
			}
			continue
		}
		var d dongFlagDTO
		if err := json.Unmarshal(sc.Bytes(), &d); err != nil {
			t.Fatalf("dòng %d: %v", n, err)
		}
		if d.Dto == dto {
			d.dong = n
			ra = append(ra, d)
		}
	}
	return ra
}

// kiemCorpusFlag: mỗi dòng của dto qua sc phải ra đúng kết quả của Nest —
// "qua" ⇒ không lỗi; "400" ⇒ lỗi 400, httpx.ChuoiJSONNode(msg) trùng byte
// msgJSON. Corpus feature-flag không có dòng 500.
func kiemCorpusFlag(t *testing.T, sc jsquery.SchemaThan, dto string, toiThieu int) {
	t.Helper()
	ds := docCorpusFlagDTO(t, dto)
	if len(ds) < toiThieu {
		t.Fatalf("corpus %s chỉ có %d dòng, muốn ≥ %d", dto, len(ds), toiThieu)
	}
	for _, d := range ds {
		b, err := base64.StdEncoding.DecodeString(d.ThanB64)
		if err != nil {
			t.Fatal(err)
		}
		v := jsbody.Undefined
		if len(b) > 0 {
			if v, err = jsbody.Parse(b); err != nil {
				t.Fatalf("dòng %d (%s): %v", d.dong, d.ID, err)
			}
		}
		_, err = sc.Validate(v)
		switch d.KetQua {
		case "qua":
			if err != nil {
				t.Errorf("dòng %d (%s): Nest qua, Go %v", d.dong, d.ID, err)
			}
		case "400":
			var um httpx.UserMessager
			if !errors.Is(err, httpx.ErrBadRequest) || !errors.As(err, &um) {
				t.Errorf("dòng %d (%s): Nest 400 %s, Go %v", d.dong, d.ID, *d.MsgJSON, err)
				continue
			}
			var buf bytes.Buffer
			httpx.ChuoiJSONNode(&buf, um.UserMessage())
			if buf.String() != *d.MsgJSON {
				t.Errorf("dòng %d (%s): msg Go %s, Nest %s", d.dong, d.ID, buf.String(), *d.MsgJSON)
			}
			dtocorpus.KiemTatCa(t, d.dong, d.ID, err, d.TatCa)
			if st, _ := httpx.StatusFor(err); st != http.StatusBadRequest {
				t.Errorf("dòng %d (%s): status %d", d.dong, d.ID, st)
			}
		default:
			t.Errorf("dòng %d (%s): ketQua %q không mong đợi", d.dong, d.ID, d.KetQua)
		}
	}
}

func TestSchemaTao_KhopCorpusNode(t *testing.T) { kiemCorpusFlag(t, schemaTao, "create", 120) }
func TestSchemaSua_KhopCorpusNode(t *testing.T) { kiemCorpusFlag(t, schemaSua, "update", 100) }

func thanQua(t *testing.T, sc jsquery.SchemaThan, than string) jsquery.Than {
	t.Helper()
	v, err := jsbody.Parse([]byte(than))
	if err != nil {
		t.Fatal(err)
	}
	th, err := sc.Validate(v)
	if err != nil {
		t.Fatalf("%s: %v", than, err)
	}
	return th
}

func TestTaoTuThan_NullVaVang(t *testing.T) {
	in := taoTuThan(thanQua(t, schemaTao, `{"name":"ks_x","description":null,"allowedRoles":["A","a\u0000"],"rolloutPercentage":50}`))
	if in.Name != "ks_x" {
		t.Fatalf("name %q", in.Name)
	}
	if !in.Description.Co || !in.Description.Null {
		t.Errorf("description null: %+v", in.Description)
	}
	if in.Enabled.Co || in.UserIDs.Co || in.ClientVisible.Co || in.KillSwitch.Co {
		t.Errorf("field vắng phải !Co: %+v", in)
	}
	if !in.Roles.Co || len(in.Roles.V) != 2 || in.Roles.V[1] != "a\x00" {
		t.Errorf("roles %+v", in.Roles)
	}
	if !in.Rollout.Co || in.Rollout.V != 50 {
		t.Errorf("rollout %+v", in.Rollout)
	}
	sua := suaTuThan(thanQua(t, schemaSua, `{"expectedVersion":2147483648,"enabled":null,"allowedUserIds":[]}`))
	if sua.ExpectedVersion != 2147483648 || !sua.Enabled.Null || !sua.UserIDs.Co || sua.UserIDs.Null || len(sua.UserIDs.V) != 0 || sua.UserIDs.V == nil {
		t.Errorf("sua %+v", sua)
	}
	if sua.Description.Co {
		t.Errorf("description vắng phải !Co")
	}
}
