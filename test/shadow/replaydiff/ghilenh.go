package replaydiff

// Bộ ghi lệnh gửi ra của replay worker SP4a (spec SP4 §6.1), phía Go: GhiAMQP
// thay mq.Publisher, GhiES là Elasticsearch giả (httptest) mà client ES thật
// của Go trỏ vào. Phía Nest có bản tương ứng trong
// scripts/probe/p-offline-worker.mjs (AmqpConnection giả, ES giả cùng giao
// thức); hai bên cùng trả BanGhiAMQP/BanGhiES để ChayWorker so.

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/ddevtk/flash-sale-golang/internal/platform/mq"
	"github.com/ddevtk/flash-sale-golang/test/golden"
)

// BanGhiAMQP là một lượt publish (kể cả lượt bị broker từ chối). Không có
// timestamp và trace (spec SP4 §6.1: bỏ khi so).
type BanGhiAMQP struct {
	Exchange   string          `json:"exchange"`
	RoutingKey string          `json:"routingKey"`
	Body       json.RawMessage `json:"body"`
	MessageID  string          `json:"messageId"`
	Type       string          `json:"type"`
	// Persistent: deliveryMode 2 (Go: amqp.Publishing.DeliveryMode; Nest:
	// option persistent của AmqpConnection.publish).
	Persistent bool           `json:"persistent"`
	Headers    map[string]any `json:"headers"`
}

// BanGhiES là một request tới ES: Path gồm cả query; Body qua ThanTuVanBan.
type BanGhiES struct {
	Method string          `json:"method"`
	Path   string          `json:"path"`
	Body   json.RawMessage `json:"body"`
}

// headerTrace: header AMQP do instrumentation chèn, không so.
var headerTrace = map[string]bool{"traceparent": true, "tracestate": true}

// ChuanHeaderAMQP bỏ header trace và đưa giá trị về dạng JSON (như bên Nest
// trả qua cổng điều khiển). nil ⇒ map rỗng.
func ChuanHeaderAMQP(h map[string]any) map[string]any {
	ra := map[string]any{}
	for k, v := range h {
		if headerTrace[k] {
			continue
		}
		b, err := json.Marshal(v)
		if err != nil {
			ra[k] = fmt.Sprint(v)
			continue
		}
		var x any
		_ = json.Unmarshal(b, &x)
		ra[k] = x
	}
	return ra
}

// ThanTuVanBan đưa thân thô về JSON so được bằng SoThan: rỗng ⇒ nil; một giá
// trị JSON ⇒ nguyên văn; NDJSON (bulk ES) ⇒ {"ndjson":[dòng…]}; còn lại ⇒
// chuỗi JSON. Hai phía dùng cùng luật (thanTuVanBan của p-offline-worker.mjs).
func ThanTuVanBan(b []byte) json.RawMessage {
	if len(bytes.TrimSpace(b)) == 0 {
		return nil
	}
	if json.Valid(b) {
		return json.RawMessage(bytes.Clone(b))
	}
	var dong []json.RawMessage
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 0, 64<<10), 16<<20)
	ndjson := true
	for sc.Scan() {
		d := bytes.TrimSpace(sc.Bytes())
		if len(d) == 0 {
			continue
		}
		if !json.Valid(d) {
			ndjson = false
			break
		}
		dong = append(dong, json.RawMessage(bytes.Clone(d)))
	}
	if ndjson && sc.Err() == nil && len(dong) > 0 {
		ra, _ := json.Marshal(map[string][]json.RawMessage{"ndjson": dong})
		return ra
	}
	ra, _ := json.Marshal(string(b))
	return ra
}

// ── AMQP ────────────────────────────────────────────────────────────────────

// GhiAMQP thay *mq.Publisher (cùng chữ ký Publish) cho worker Go trong
// replay: ghi mọi lượt publish tới "broker". Công tắc theo bước
// (DatCongTac): BrokerTuChoi ⇒ ghi rồi trả lỗi (broker nack); MatKetNoi ⇒
// mq.ErrMatKetNoi ngay, không ghi — như Publisher thật kiểm connected trước
// khi gửi, và như Nest bỏ qua publish khi amqp.connected = false.
type GhiAMQP struct {
	mu                sync.Mutex
	tuChoi, matKetNoi bool
	ghi               []BanGhiAMQP
}

// ErrBrokerTuChoi là lỗi GhiAMQP trả khi bước đặt BrokerTuChoi.
var ErrBrokerTuChoi = errors.New("replaydiff: broker giả từ chối (nack)")

// DatCongTac đặt công tắc cho bước b.
func (a *GhiAMQP) DatCongTac(b golden.BuocWorker) {
	a.mu.Lock()
	a.tuChoi, a.matKetNoi = b.BrokerTuChoi, b.MatKetNoi
	a.mu.Unlock()
}

// Connected như mq.Conn.Connected.
func (a *GhiAMQP) Connected() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return !a.matKetNoi
}

// BiChan: replay không có connection.blocked (golden Nest không có trạng
// thái này), nên luôn false.
func (a *GhiAMQP) BiChan() bool { return false }

// Publish ghi thuộc tính mà mq.Publisher thật gửi cho m (mq.ThuocTinh), bỏ
// Timestamp và header trace.
func (a *GhiAMQP) Publish(_ context.Context, m mq.TinNhan) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.matKetNoi {
		return mq.ErrMatKetNoi
	}
	p := mq.ThuocTinh(m)
	a.ghi = append(a.ghi, BanGhiAMQP{Exchange: m.Exchange, RoutingKey: m.RoutingKey, Body: ThanTuVanBan(p.Body),
		MessageID: p.MessageId, Type: p.Type, Persistent: p.DeliveryMode == amqp.Persistent, Headers: ChuanHeaderAMQP(p.Headers)})
	if a.tuChoi {
		return ErrBrokerTuChoi
	}
	return nil
}

// Lay trả nhật ký rồi xoá.
func (a *GhiAMQP) Lay() []BanGhiAMQP {
	a.mu.Lock()
	defer a.mu.Unlock()
	ra := a.ghi
	a.ghi = nil
	return ra
}

// ── ES ──────────────────────────────────────────────────────────────────────

// phanHoiES là một response của kịch bản ES giả.
type phanHoiES struct {
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body"`
	// TreMs: chờ bấy nhiêu ms (sau khi đã ghi request) rồi mới trả — biến thể
	// ES chậm hơn timeout của breaker (lời gọi vẫn chạy nền tới cùng).
	TreMs int `json:"treMs,omitempty"`
}

// docKichBanES: vắng ⇒ [200 {}]; object ⇒ một response; mảng ⇒ lần lượt;
// body vắng hay null ⇒ {} (như docKichBanES của p-offline-worker.mjs).
func docKichBanES(raw json.RawMessage) ([]phanHoiES, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return []phanHoiES{{Status: http.StatusOK, Body: json.RawMessage(`{}`)}}, nil
	}
	var ds []phanHoiES
	if raw[0] == '[' {
		if err := json.Unmarshal(raw, &ds); err != nil {
			return nil, fmt.Errorf("replaydiff: esTraVe: %w", err)
		}
	} else {
		var p phanHoiES
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("replaydiff: esTraVe: %w", err)
		}
		ds = []phanHoiES{p}
	}
	if len(ds) == 0 {
		return nil, errors.New("replaydiff: esTraVe là mảng rỗng")
	}
	for i := range ds {
		if ds[i].Status < 100 || ds[i].Status > 599 {
			return nil, fmt.Errorf("replaydiff: esTraVe[%d]: status %d", i, ds[i].Status)
		}
		if ds[i].TreMs < 0 {
			return nil, fmt.Errorf("replaydiff: esTraVe[%d]: treMs %d", i, ds[i].TreMs)
		}
		// `p.body ?? {}` của bản Nest: body vắng hay null ⇒ {}.
		if b := bytes.TrimSpace(ds[i].Body); len(b) == 0 || string(b) == "null" {
			ds[i].Body = json.RawMessage(`{}`)
		}
	}
	return ds, nil
}

// GhiES là Elasticsearch giả: ghi {method, path+query, body} mọi request
// (giải gzip — client Nest bật compression) ngay khi nhận, trả response theo
// kịch bản của bước (sau treMs nếu có), kèm X-Elastic-Product để client v8
// qua kiểm sản phẩm.
type GhiES struct {
	URL string
	srv *httptest.Server
	mu  sync.Mutex
	kb  []phanHoiES
	ghi []BanGhiES
}

// MoGhiES mở server (127.0.0.1, cổng ngẫu nhiên), kịch bản mặc định 200 {}.
func MoGhiES() *GhiES {
	e := &GhiES{}
	e.kb, _ = docKichBanES(nil)
	e.srv = httptest.NewServer(e)
	e.URL = e.srv.URL
	return e
}

// Close đóng server.
func (e *GhiES) Close() { e.srv.Close() }

// DatKichBan đặt kịch bản response (esTraVe của bước) và xoá nhật ký.
func (e *GhiES) DatKichBan(raw json.RawMessage) error {
	kb, err := docKichBanES(raw)
	if err != nil {
		return err
	}
	e.mu.Lock()
	e.kb, e.ghi = kb, nil
	e.mu.Unlock()
	return nil
}

// Lay trả nhật ký rồi xoá.
func (e *GhiES) Lay() []BanGhiES {
	e.mu.Lock()
	defer e.mu.Unlock()
	ra := e.ghi
	e.ghi = nil
	return ra
}

func (e *GhiES) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var than io.Reader = r.Body
	if strings.EqualFold(r.Header.Get("Content-Encoding"), "gzip") {
		gz, err := gzip.NewReader(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		defer gz.Close()
		than = gz
	}
	b, err := io.ReadAll(than)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	e.mu.Lock()
	e.ghi = append(e.ghi, BanGhiES{Method: r.Method, Path: r.URL.RequestURI(), Body: ThanTuVanBan(b)})
	p := e.kb[0]
	if len(e.kb) > 1 {
		e.kb = e.kb[1:]
	}
	e.mu.Unlock()
	if p.TreMs > 0 {
		select {
		case <-time.After(time.Duration(p.TreMs) * time.Millisecond):
		case <-r.Context().Done():
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Elastic-Product", "Elasticsearch")
	w.WriteHeader(p.Status)
	if r.Method != http.MethodHead {
		_, _ = w.Write(p.Body)
	}
}
