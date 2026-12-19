package mq

import (
	"encoding/json"
	"os"
	"testing"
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
// đúng thứ tự, với messaging/topology.ts của Nest 475ac71.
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

	if len(DLQs) != len(f.Queues) || len(DLQBindings) != len(f.Queues) {
		t.Fatalf("len(DLQs) = %d, len(DLQBindings) = %d, Nest có %d queue",
			len(DLQs), len(DLQBindings), len(f.Queues))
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
