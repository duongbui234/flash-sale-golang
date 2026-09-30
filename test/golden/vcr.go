package golden

// Golden VCR của Elasticsearch (spec SP1 §13.2, S34). CI không có ES: lúc chụp
// một mục `es: vcr`, scripts/capture-golden.sh ghi cặp (body ES nguyên văn mà
// NestJS gửi — lấy bằng scripts/probe/p-search-es-body.mjs —, response ES dev
// cho đúng body đó) vào es/<id>.json. Replay (cmd/api/golden_fixture_test.go)
// dựng một ES giả phát lại cặp đó: body Go gửi phải bằng body Nest (so bằng
// JSON), và Go nhận đúng response ES đã ghi.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// TenThuMucES: thư mục VCR, cạnh responses/ và fixtures/.
const TenThuMucES = "es"

// ChiMucESDuocGhi: alias ES mà mọi VCR gọi (constants/search-events.ts:1 của
// Nest; hằng `products` của internal/search).
const ChiMucESDuocGhi = "products"

// ESDir trả đường dẫn tuyệt đối tới test/golden/es.
func ESDir() string {
	return filepath.Join(filepath.Dir(ResponsesDir()), TenThuMucES)
}

// VCR là nội dung một file es/<id>.json. Thứ tự key trong file theo thứ tự
// khai ở đây; body giữ nguyên thứ tự key mà Nest gửi và ES trả (bỏ `took`).
type VCR struct {
	// Path: path mà capture đã gửi cho mục đó — trùng path của golden.
	Path     string      `json:"path"`
	Request  VCRRequest  `json:"request"`
	Response VCRResponse `json:"response"`
}

// VCRRequest: request `POST /<Index>/_search` mà NestJS gửi.
type VCRRequest struct {
	Index string          `json:"index"`
	Body  json.RawMessage `json:"body"`
}

// VCRResponse: response ES dev cho đúng body đó, lúc chụp.
type VCRResponse struct {
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body"`
}

// DocVCR đọc es/<id>.json của repo.
func DocVCR(id string) (VCR, error) {
	return docVCRTrong(ESDir(), id)
}

func docVCRTrong(dir, id string) (VCR, error) {
	raw, err := os.ReadFile(filepath.Join(dir, id+".json"))
	if err != nil {
		return VCR{}, fmt.Errorf("đọc VCR es/%s.json: %w (chụp bằng scripts/capture-golden.sh?)", id, err)
	}
	v, err := docVCR(raw)
	if err != nil {
		return VCR{}, fmt.Errorf("VCR es/%s.json hỏng: %w", id, err)
	}
	return v, nil
}

// docVCR đọc STRICT một file VCR: trường lạ là lỗi; path bắt đầu bằng "/";
// index là ChiMucESDuocGhi; request.body là một object JSON; response.status
// là mã HTTP (100–599); response.body là JSON hợp lệ.
func docVCR(raw []byte) (VCR, error) {
	var v VCR
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		return VCR{}, err
	}
	if dec.More() {
		return VCR{}, errors.New("còn dữ liệu sau object JSON đầu tiên")
	}
	switch {
	case !strings.HasPrefix(v.Path, "/"):
		return VCR{}, fmt.Errorf("path %q phải bắt đầu bằng /", v.Path)
	case v.Request.Index != ChiMucESDuocGhi:
		return VCR{}, fmt.Errorf("request.index %q, muốn %q", v.Request.Index, ChiMucESDuocGhi)
	case !laObjectJSON(v.Request.Body):
		return VCR{}, errors.New("request.body phải là một object JSON")
	case v.Response.Status < 100 || v.Response.Status > 599:
		return VCR{}, fmt.Errorf("response.status %d không phải mã HTTP", v.Response.Status)
	case len(v.Response.Body) == 0 || !json.Valid(v.Response.Body):
		return VCR{}, errors.New("response.body phải là JSON hợp lệ")
	}
	return v, nil
}

func laObjectJSON(raw json.RawMessage) bool {
	var m map[string]json.RawMessage
	return len(raw) > 0 && json.Unmarshal(raw, &m) == nil && m != nil
}

// KiemThuMucES là chốt -short của thư mục VCR dir (spec SP1 §13.2) trên các
// mục reqs của requests.yaml; pathDaGui trả path đã gửi của một mục (PathDaGui
// trên repo thật). Trả vi phạm theo thứ tự ổn định:
//   - mục `es: vcr` có file <id>.json đọc được (docVCR) với path trùng path đã
//     gửi của mục;
//   - mục không phải `es: vcr` (kể cả `es: chet`) không có file;
//   - mọi phần tử khác của thư mục là file <id>.json của một mục `es: vcr`
//     (không file mồ côi, không thư mục con, không file lạ).
//
// Thư mục chưa có và không mục nào `es: vcr` thì không vi phạm.
func KiemThuMucES(dir string, reqs []Request, pathDaGui func(Request) (string, error)) []string {
	var bad []string
	laVCR := map[string]bool{}
	for _, r := range reqs {
		if r.ES == ESVCR {
			laVCR[r.ID] = true
		}
	}
	for _, r := range reqs {
		ten := filepath.Join(dir, r.ID+".json")
		_, errStat := os.Stat(ten)
		if r.ES != ESVCR {
			if errStat == nil {
				bad = append(bad, fmt.Sprintf("mục %q không khai `es: vcr` nhưng có es/%s.json — xoá file, hoặc khai lại rồi chụp", r.ID, r.ID))
			}
			continue
		}
		v, err := docVCRTrong(dir, r.ID)
		if err != nil {
			bad = append(bad, fmt.Sprintf("mục %q khai `es: vcr`: %v", r.ID, err))
			continue
		}
		p, err := pathDaGui(r)
		if err != nil {
			bad = append(bad, fmt.Sprintf("mục %q: %v", r.ID, err))
			continue
		}
		if v.Path != p {
			bad = append(bad, fmt.Sprintf("es/%s.json ghi path %q, mục gửi path %q — chụp lại", r.ID, v.Path, p))
		}
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return bad
	}
	if err != nil {
		return append(bad, fmt.Sprintf("đọc thư mục es: %v", err))
	}
	for _, e := range entries {
		id, laJSON := strings.CutSuffix(e.Name(), ".json")
		switch {
		case e.IsDir() || !laJSON:
			bad = append(bad, fmt.Sprintf("es/%s: không phải file <id>.json — thư mục es/ chỉ do scripts/capture-golden.sh ghi", e.Name()))
		case !laVCR[id] && !slices.ContainsFunc(reqs, func(r Request) bool { return r.ID == id }):
			bad = append(bad, fmt.Sprintf("es/%s mồ côi: requests.yaml không có mục %q — xoá đi", e.Name(), id))
		}
	}
	return bad
}

// kiemNguon: luật của Record.Nguon (spec SP1 §13.2) trên golden đã commit:
// golden chụp bằng probe ghi đúng NguonCuaProbe, golden chụp từ Nest sống
// không ghi gì.
func kiemNguon(rec Record) error {
	muon := ""
	if rec.Request.Probe != "" {
		muon = NguonCuaProbe(rec.Request.Probe)
	}
	if rec.Nguon != muon {
		return fmt.Errorf("nguon %q, muốn %q (probe %q)", rec.Nguon, muon, rec.Request.Probe)
	}
	return nil
}
