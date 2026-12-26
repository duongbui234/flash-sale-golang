package mq

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	amqp "github.com/rabbitmq/amqp091-go"
)

// fixtureTopology là output của scripts/probe/p-topology.mjs: nguyên hai mảng
// RABBITMQ_EXCHANGES, RABBITMQ_QUEUES của Nest 475ac71 (bản dist).
type fixtureTopology struct {
	Exchanges []struct {
		Name                      string                 `json:"name"`
		Type                      string                 `json:"type"`
		Options                   map[string]interface{} `json:"options"`
		CreateExchangeIfNotExists bool                   `json:"createExchangeIfNotExists"`
	} `json:"RABBITMQ_EXCHANGES"`
	Queues []struct {
		Name                   string                 `json:"name"`
		Exchange               string                 `json:"exchange"`
		RoutingKey             string                 `json:"routingKey"`
		Options                map[string]interface{} `json:"options"`
		CreateQueueIfNotExists bool                   `json:"createQueueIfNotExists"`
	} `json:"RABBITMQ_QUEUES"`
}

func docFixtureTopology(t *testing.T) fixtureTopology {
	t.Helper()
	raw, err := os.ReadFile("testdata/topology-475ac71.json")
	if err != nil {
		t.Fatalf("đọc fixture: %v", err)
	}
	var f fixtureTopology
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	if len(f.Exchanges) == 0 || len(f.Queues) == 0 {
		t.Fatal("fixture rỗng")
	}
	return f
}

// chiCoDurable bắt mọi option Nest truyền mà bảng Go chưa port: options chỉ
// được có đúng khoá durable (kiểu bool).
func chiCoDurable(t *testing.T, ten string, opts map[string]interface{}) bool {
	t.Helper()
	d, ok := opts["durable"].(bool)
	if !ok || len(opts) != 1 {
		t.Fatalf("%s: options Nest = %v, bảng Go chỉ port durable — cần port thêm", ten, opts)
	}
	return d
}

// TestTopology_KhopNest: bảng Exchanges/DLQs/DLQBindings khớp từng phần tử,
// đúng thứ tự, với messaging/topology.ts của Nest 475ac71; sau đó chỉ thêm orders.dlq
// (ID-048).
func TestTopology_KhopNest(t *testing.T) {
	f := docFixtureTopology(t)

	if len(Exchanges) != len(f.Exchanges) {
		t.Fatalf("len(Exchanges) = %d, Nest có %d", len(Exchanges), len(f.Exchanges))
	}
	for i, n := range f.Exchanges {
		if !n.CreateExchangeIfNotExists {
			t.Fatalf("exchange %s: Nest dùng checkExchange, Go chưa port", n.Name)
		}
		want := Exchange{Ten: n.Name, Loai: n.Type, Durable: chiCoDurable(t, n.Name, n.Options)}
		if Exchanges[i] != want {
			t.Errorf("Exchanges[%d] = %+v, muốn %+v", i, Exchanges[i], want)
		}
	}

	n := len(f.Queues)
	if len(DLQs) != n+1 || len(DLQBindings) != n+1 {
		t.Fatalf("len(DLQs) = %d, len(DLQBindings) = %d, muốn %d queue của Nest và orders.dlq",
			len(DLQs), len(DLQBindings), n)
	}
	if q := DLQs[n]; q.Ten != "orders.dlq" || !q.Durable || len(q.Args) != 0 {
		t.Errorf("DLQs[%d] = %+v, muốn orders.dlq durable", n, q)
	}
	if b := DLQBindings[n]; b != (Binding{Queue: "orders.dlq", Exchange: "orders.dlx", RoutingKey: "#"}) {
		t.Errorf("DLQBindings[%d] = %+v", n, b)
	}
	for i, n := range f.Queues {
		if !n.CreateQueueIfNotExists {
			t.Fatalf("queue %s: Nest dùng checkQueue, Go chưa port", n.Name)
		}
		q := DLQs[i]
		if q.Ten != n.Name || q.Durable != chiCoDurable(t, n.Name, n.Options) || len(q.Args) != 0 {
			t.Errorf("DLQs[%d] = %+v, muốn {Ten:%s Durable:%v Args:rỗng}", i, q, n.Name, n.Options["durable"])
		}
		wantB := Binding{Queue: n.Name, Exchange: n.Exchange, RoutingKey: n.RoutingKey}
		if DLQBindings[i] != wantB {
			t.Errorf("DLQBindings[%d] = %+v, muốn %+v", i, DLQBindings[i], wantB)
		}
	}
}

// kenhGhi ghi lời gọi khai báo theo thứ tự; loiTai: lời gọi thứ n (từ 1) trả
// lỗi.
type kenhGhi struct {
	goi    []string
	loiTai int
}

func (k *kenhGhi) ghi(s string) error {
	k.goi = append(k.goi, s)
	if len(k.goi) == k.loiTai {
		return errors.New("NOT_FOUND giả")
	}
	return nil
}

func (k *kenhGhi) ExchangeDeclare(name, kind string, durable, autoDelete, internal, noWait bool, args amqp.Table) error {
	return k.ghi(fmt.Sprintf("exchange %s %s durable=%v auto=%v internal=%v nowait=%v args=%v", name, kind, durable, autoDelete, internal, noWait, args))
}

func (k *kenhGhi) QueueDeclare(name string, durable, autoDelete, exclusive, noWait bool, args amqp.Table) (amqp.Queue, error) {
	return amqp.Queue{Name: name}, k.ghi(fmt.Sprintf("queue %s durable=%v auto=%v exclusive=%v nowait=%v args=%v", name, durable, autoDelete, exclusive, noWait, args))
}

func (k *kenhGhi) QueueBind(name, key, exchange string, noWait bool, args amqp.Table) error {
	return k.ghi(fmt.Sprintf("bind %s %s %s nowait=%v args=%v", name, key, exchange, noWait, args))
}

// TestKhaiTopology_ThuTuVaThamSo: KhaiTopology (chạy lúc boot, mỗi lần
// publisher mở channel và trước khi inbox đăng ký lại) khai đủ 14 exchange, 7
// DLQ rồi 7 binding DLQ, đúng thứ tự và tham số của setupInitChannel
// Golevelup (không autoDelete/internal/exclusive, không argument).
func TestKhaiTopology_ThuTuVaThamSo(t *testing.T) {
	var muon []string
	for _, e := range Exchanges {
		muon = append(muon, fmt.Sprintf("exchange %s topic durable=true auto=false internal=false nowait=false args=map[]", e.Ten))
	}
	for _, q := range DLQs {
		muon = append(muon, fmt.Sprintf("queue %s durable=true auto=false exclusive=false nowait=false args=map[]", q.Ten))
	}
	for _, b := range DLQBindings {
		muon = append(muon, fmt.Sprintf("bind %s # %s nowait=false args=map[]", b.Queue, b.Exchange))
	}
	k := &kenhGhi{}
	if err := KhaiTopology(k); err != nil {
		t.Fatal(err)
	}
	if len(muon) != 28 || !slices.Equal(k.goi, muon) {
		t.Errorf("lời gọi = %q\nmuốn %q", k.goi, muon)
	}

	// Lỗi giữa chừng ⇒ dừng ngay, trả lỗi nêu tên.
	k = &kenhGhi{loiTai: 15}
	err := KhaiTopology(k)
	if err == nil || !strings.Contains(err.Error(), DLQs[0].Ten) || len(k.goi) != 15 {
		t.Errorf("lỗi ở lời gọi 15: err=%v, số lời gọi=%d, muốn lỗi nêu %s và dừng ở 15", err, len(k.goi), DLQs[0].Ten)
	}
}
