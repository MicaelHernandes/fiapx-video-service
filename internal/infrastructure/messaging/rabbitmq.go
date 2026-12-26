package messaging

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

const (
	EventsExchange     = "fiapx.events"
	DeadLetterExchange = "fiapx.dlx"
	reconnectDelay     = 3 * time.Second
)

type QueueSpec struct {
	Name        string
	RoutingKeys []string
}

type Handler func(ctx context.Context, routingKey string, body []byte) error

type Broker struct {
	url    string
	mu     sync.Mutex
	conn   *amqp.Connection
	pub    *amqp.Channel
	queues []QueueSpec
}

func NewBroker(url string) *Broker {
	return &Broker{url: url}
}

func (b *Broker) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.conn != nil {
		_ = b.conn.Close()
	}
}

func (b *Broker) connection() (*amqp.Connection, error) {
	if b.conn != nil && !b.conn.IsClosed() {
		return b.conn, nil
	}
	conn, err := amqp.Dial(b.url)
	if err != nil {
		return nil, err
	}
	b.conn, b.pub = conn, nil
	return conn, nil
}

func (b *Broker) channel() (*amqp.Channel, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	conn, err := b.connection()
	if err != nil {
		return nil, err
	}
	return conn.Channel()
}

func (b *Broker) DeclareTopology(queues ...QueueSpec) error {
	b.queues = queues
	return b.declare()
}

func (b *Broker) declare() error {
	ch, err := b.channel()
	if err != nil {
		return err
	}
	defer func() { _ = ch.Close() }()

	if err := declareExchangesOn(ch); err != nil {
		return err
	}
	for _, q := range b.queues {
		if err := declareQueue(ch, q); err != nil {
			return fmt.Errorf("declare %s: %w", q.Name, err)
		}
	}
	return nil
}

func declareExchanges(conn *amqp.Connection) error {
	ch, err := conn.Channel()
	if err != nil {
		return err
	}
	defer func() { _ = ch.Close() }()
	return declareExchangesOn(ch)
}

func declareExchangesOn(ch *amqp.Channel) error {
	if err := ch.ExchangeDeclare(EventsExchange, amqp.ExchangeTopic, true, false, false, false, nil); err != nil {
		return err
	}
	return ch.ExchangeDeclare(DeadLetterExchange, amqp.ExchangeDirect, true, false, false, false, nil)
}

func declareQueue(ch *amqp.Channel, q QueueSpec) error {
	dlq := q.Name + ".dlq"
	if _, err := ch.QueueDeclare(dlq, true, false, false, false, amqp.Table{"x-queue-type": "quorum"}); err != nil {
		return err
	}
	if err := ch.QueueBind(dlq, dlq, DeadLetterExchange, false, nil); err != nil {
		return err
	}
	if _, err := ch.QueueDeclare(q.Name, true, false, false, false, amqp.Table{
		"x-queue-type":              "quorum",
		"x-dead-letter-exchange":    DeadLetterExchange,
		"x-dead-letter-routing-key": dlq,
	}); err != nil {
		return err
	}
	for _, key := range q.RoutingKeys {
		if err := ch.QueueBind(q.Name, key, EventsExchange, false, nil); err != nil {
			return err
		}
	}
	return nil
}

func (b *Broker) Publish(ctx context.Context, routingKey string, payload []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if err := b.ensurePublisher(); err != nil {
		return err
	}
	confirmation, err := b.pub.PublishWithDeferredConfirmWithContext(ctx, EventsExchange, routingKey, true, false, amqp.Publishing{
		ContentType:  "application/json",
		DeliveryMode: amqp.Persistent,
		Timestamp:    time.Now(),
		Body:         payload,
	})
	if err != nil {
		b.pub = nil
		return err
	}
	acked, err := confirmation.WaitContext(ctx)
	if err != nil {
		return err
	}
	if !acked {
		return errors.New("broker did not confirm message")
	}
	return nil
}

func (b *Broker) ensurePublisher() error {
	if b.pub != nil && !b.pub.IsClosed() && b.conn != nil && !b.conn.IsClosed() {
		return nil
	}
	conn, err := b.connection()
	if err != nil {
		return err
	}
	if err := declareExchanges(conn); err != nil {
		return err
	}
	ch, err := conn.Channel()
	if err != nil {
		return err
	}
	if err := ch.Confirm(false); err != nil {
		_ = ch.Close()
		return err
	}
	b.pub = ch
	return nil
}

func (b *Broker) Consume(ctx context.Context, queue string, prefetch int, handler Handler) {
	for ctx.Err() == nil {
		if err := b.consumeOnce(ctx, queue, prefetch, handler); err != nil {
			slog.Error("consumer stopped, reconnecting", "queue", queue, "error", err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(reconnectDelay):
		}
	}
}

func (b *Broker) consumeOnce(ctx context.Context, queue string, prefetch int, handler Handler) error {
	if err := b.declare(); err != nil {
		return err
	}
	ch, err := b.channel()
	if err != nil {
		return err
	}
	defer func() { _ = ch.Close() }()

	if err := ch.Qos(prefetch, 0, false); err != nil {
		return err
	}
	deliveries, err := ch.ConsumeWithContext(ctx, queue, "", false, false, false, false, nil)
	if err != nil {
		return err
	}

	var wg sync.WaitGroup
	defer wg.Wait()
	for delivery := range deliveries {
		wg.Add(1)
		go func(d amqp.Delivery) {
			defer wg.Done()
			handleDelivery(ctx, d, handler)
		}(delivery)
	}
	return errors.New("delivery channel closed")
}

func handleDelivery(ctx context.Context, d amqp.Delivery, handler Handler) {
	err := withRetry(ctx, 3, time.Second, func() error {
		return handler(ctx, d.RoutingKey, d.Body)
	})
	if err != nil {
		slog.Error("message sent to dead letter queue", "routing_key", d.RoutingKey, "error", err)
		_ = d.Nack(false, false)
		return
	}
	_ = d.Ack(false)
}

func withRetry(ctx context.Context, attempts int, delay time.Duration, fn func() error) error {
	var err error
	for attempt := 1; attempt <= attempts; attempt++ {
		if err = fn(); err == nil {
			return nil
		}
		if attempt < attempts {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(delay * time.Duration(attempt)):
			}
		}
	}
	return err
}
