package raw

import (
	"context"
	"testing"
)

func TestUninitialized(t *testing.T) {
	var client Client
	if client.Publish(context.Background(), "test", nil) == nil {
		t.Fatal("publish requires a connection")
	}
	if client.Consume(context.Background(), ConsumerConfig{}, nil) == nil {
		t.Fatal("consume requires a connection")
	}
}
