package mq

import (
	"fmt"

	amqp "github.com/rabbitmq/amqp091-go"
)

// Exchange là một exchange Nest khai trong RABBITMQ_EXCHANGES.
type Exchange struct {
	Ten, Loai string
	Durable   bool
}

// Queue là một queue khai sẵn (DLQ) trong RABBITMQ_QUEUES.
type Queue struct {
	Ten     string
	Durable bool
	Args    amqp.Table
}

// Binding gắn Queue vào Exchange theo RoutingKey.
type Binding struct{ Queue, Exchange, RoutingKey string }

// Exchanges chép nguyên RABBITMQ_EXCHANGES (messaging/topology.ts, Nest
// 475ac71), cùng thứ tự: mỗi domain một cặp (events, dlx), đều topic + durable.
// TestTopology_KhopNest so với testdata/topology-475ac71.json.
var Exchanges = []Exchange{
	{Ten: "orders.events", Loai: "topic", Durable: true},
	{Ten: "orders.dlx", Loai: "topic", Durable: true},
	{Ten: "review.events", Loai: "topic", Durable: true},
	{Ten: "review.events.dlx", Loai: "topic", Durable: true},
	{Ten: "product.events", Loai: "topic", Durable: true},
	{Ten: "product.events.dlx", Loai: "topic", Durable: true},
	{Ten: "inventory.events", Loai: "topic", Durable: true},
	{Ten: "inventory.events.dlx", Loai: "topic", Durable: true},
	{Ten: "flash_sale.events", Loai: "topic", Durable: true},
	{Ten: "flash_sale.events.dlx", Loai: "topic", Durable: true},
	{Ten: "search.events", Loai: "topic", Durable: true},
	{Ten: "search.events.dlx", Loai: "topic", Durable: true},
	{Ten: "product-view.events", Loai: "topic", Durable: true},
	{Ten: "product-view.events.dlx", Loai: "topic", Durable: true},
}

// DLQs chép các queue của RABBITMQ_QUEUES (Nest không truyền argument nào).
// Queue của consumer KHÔNG ở đây: mỗi consumer tự khai (platform/inbox).
var DLQs = []Queue{
	{Ten: "review.events.dlq", Durable: true},
	{Ten: "product.events.dlq", Durable: true},
	{Ten: "inventory.events.dlq", Durable: true},
	{Ten: "flash_sale.events.dlq", Durable: true},
	{Ten: "search.sync.product.dlq", Durable: true},
	{Ten: "product-view.events.dlq", Durable: true},
}

// DLQBindings: mỗi DLQ bind "#" vào DLX của nó để message Nack(requeue=false)
// không bị broker drop. Cùng thứ tự với DLQs.
var DLQBindings = []Binding{
	{Queue: "review.events.dlq", Exchange: "review.events.dlx", RoutingKey: "#"},
	{Queue: "product.events.dlq", Exchange: "product.events.dlx", RoutingKey: "#"},
	{Queue: "inventory.events.dlq", Exchange: "inventory.events.dlx", RoutingKey: "#"},
	{Queue: "flash_sale.events.dlq", Exchange: "flash_sale.events.dlx", RoutingKey: "#"},
	{Queue: "search.sync.product.dlq", Exchange: "search.events.dlx", RoutingKey: "#"},
	{Queue: "product-view.events.dlq", Exchange: "product-view.events.dlx", RoutingKey: "#"},
}

// KhaiTopology khai Exchanges, DLQs rồi DLQBindings trên ch, như Golevelup
// làm lúc khởi động (assertExchange, assertQueue, bindQueue): autoDelete,
// internal, exclusive đều false, không argument. Idempotent khi tham số khớp
// cái đã có trên broker.
func KhaiTopology(ch *amqp.Channel) error {
	for _, e := range Exchanges {
		if err := ch.ExchangeDeclare(e.Ten, e.Loai, e.Durable, false, false, false, nil); err != nil {
			return fmt.Errorf("mq: khai exchange %s: %w", e.Ten, err)
		}
	}
	for _, q := range DLQs {
		if _, err := ch.QueueDeclare(q.Ten, q.Durable, false, false, false, q.Args); err != nil {
			return fmt.Errorf("mq: khai queue %s: %w", q.Ten, err)
		}
	}
	for _, b := range DLQBindings {
		if err := ch.QueueBind(b.Queue, b.RoutingKey, b.Exchange, false, nil); err != nil {
			return fmt.Errorf("mq: bind %s -> %s (%s): %w", b.Queue, b.Exchange, b.RoutingKey, err)
		}
	}
	return nil
}
