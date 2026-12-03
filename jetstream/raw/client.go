// Package raw publishes and consumes application-defined byte payloads over JetStream.
package raw

import (
	"context"
	"fmt"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

type NATSConfig struct {
	URL            string
	InboxPrefix    string
	MaxReconnects  int
	ReconnectWait  time.Duration
	ConnectTimeout time.Duration
}

type Client struct {
	nc *nats.Conn
	js jetstream.JetStream
}

type ConsumerConfig struct {
	Stream        string
	DurableName   string
	FilterSubject string
	MaxDeliver    int
	AckWait       string
}

type Handler func(ctx context.Context, payload []byte, msg jetstream.Msg) error

func Connect(cfg NATSConfig) (*Client, error) {
	if cfg.URL == "" {
		cfg.URL = nats.DefaultURL
	}
	if cfg.MaxReconnects == 0 {
		cfg.MaxReconnects = -1
	}
	if cfg.ReconnectWait == 0 {
		cfg.ReconnectWait = 2 * time.Second
	}
	if cfg.ConnectTimeout == 0 {
		cfg.ConnectTimeout = 5 * time.Second
	}
	opts := []nats.Option{
		nats.MaxReconnects(cfg.MaxReconnects),
		nats.ReconnectWait(cfg.ReconnectWait),
		nats.Timeout(cfg.ConnectTimeout),
	}
	if cfg.InboxPrefix != "" {
		opts = append(opts, nats.CustomInboxPrefix(cfg.InboxPrefix))
	}
	conn, err := nats.Connect(cfg.URL, opts...)
	if err != nil {
		return nil, err
	}
	js, err := jetstream.New(conn)
	if err != nil {
		conn.Close()
		return nil, err
	}
	c := &Client{nc: conn, js: js}
	return c, nil
}

func (c *Client) Close() { c.nc.Drain() }

func (c *Client) EnsureStream(ctx context.Context, name string, subjects ...string) error {
	cfg := jetstream.StreamConfig{
		Name:      name,
		Subjects:  subjects,
		Retention: jetstream.LimitsPolicy,
		Storage:   jetstream.FileStorage,
	}
	_, err := c.js.CreateOrUpdateStream(ctx, cfg)
	return err
}

func (c *Client) Publish(ctx context.Context, subject string, payload []byte) error {
	if c.js == nil {
		return fmt.Errorf("jetstream client not initialized")
	}
	_, err := c.js.Publish(ctx, subject, payload)
	return err
}

func (c *Client) Consume(ctx context.Context, cfg ConsumerConfig, handler Handler) error {
	if c.js == nil {
		return fmt.Errorf("jetstream client not initialized")
	}
	maxDeliver := cfg.MaxDeliver
	if maxDeliver <= 0 {
		maxDeliver = 5
	}
	ackWait := 30 * time.Second
	if cfg.AckWait != "" {
		if d, err := time.ParseDuration(cfg.AckWait); err == nil {
			ackWait = d
		}
	}
	consumerCfg := jetstream.ConsumerConfig{
		Durable:       cfg.DurableName,
		FilterSubject: cfg.FilterSubject,
		AckPolicy:     jetstream.AckExplicitPolicy,
		MaxDeliver:    maxDeliver,
		AckWait:       ackWait,
		DeliverPolicy: jetstream.DeliverNewPolicy,
	}

	consumer, err := c.js.CreateOrUpdateConsumer(ctx, cfg.Stream, consumerCfg)
	if err != nil {
		return fmt.Errorf("create consumer %s/%s: %w", cfg.Stream, cfg.DurableName, err)
	}

	iter, err := consumer.Messages(jetstream.PullHeartbeat(10 * time.Second))
	if err != nil {
		return fmt.Errorf("consumer iterator: %w", err)
	}
	defer iter.Stop()

	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		msg, err := iter.Next()
		if err != nil {
			select {
			case <-ctx.Done():
				return ctx.Err()
			default:
			}
			time.Sleep(500 * time.Millisecond)
			continue
		}

		if err := handler(ctx, msg.Data(), msg); err != nil {
			meta, mdErr := msg.Metadata()
			if mdErr == nil && meta != nil && maxDeliver > 0 && int(meta.NumDelivered) >= maxDeliver {
				_ = msg.Term()
				continue
			}
			_ = msg.Nak()
			continue
		}
		_ = msg.Ack()
	}
}

func (c *Client) Stream() jetstream.JetStream { return c.js }
