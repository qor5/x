package gobusx_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/qor5/go-bus"
	"github.com/qor5/x/v3/gobusx"
	"github.com/qor5/x/v3/gormx"
	"github.com/stretchr/testify/require"
)

var suite *gormx.TestSuite

func TestMain(m *testing.M) {
	ctx := context.Background()
	suite = gormx.MustStartTestSuite(ctx)
	defer func() { _ = suite.Stop(ctx) }()
	m.Run()
}

// TestBus_EndToEnd runs Migrate and CreateBus against a real database, then
// publishes and consumes a message through the bus they set up.
func TestBus_EndToEnd(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	db := gobusx.DB(suite.DB())
	_, err := gobusx.Migrate(ctx, db)
	require.NoError(t, err)
	_, err = gobusx.Migrate(ctx, db)
	require.NoError(t, err, "Migrate must be safe to run again")

	b, err := gobusx.CreateBus(db)
	require.NoError(t, err)
	t.Cleanup(func() { _ = b.Close() })

	q := b.Queue("gobusx-test")
	sub, err := q.Subscribe(ctx, "orders.*")
	require.NoError(t, err)

	subs, err := b.BySubject(ctx, "orders.created")
	require.NoError(t, err)
	require.Len(t, subs, 1)

	got := make(chan *bus.Inbound, 1)
	consumer, err := q.StartConsumer(ctx, func(_ context.Context, msg *bus.Inbound) error {
		got <- msg
		return nil
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer stopCancel()
		_ = consumer.Stop(stopCtx)
	})

	_, err = b.Publish(ctx, &bus.Outbound{Message: bus.Message{
		Subject: "orders.created",
		Payload: json.RawMessage(`{"id":1}`),
	}})
	require.NoError(t, err)

	select {
	case msg := <-got:
		require.Equal(t, "orders.created", msg.Subject)
		require.JSONEq(t, `{"id":1}`, string(msg.Payload))
	case <-ctx.Done():
		t.Fatal("message was not consumed")
	}

	require.NoError(t, sub.Unsubscribe(ctx))
	subs, err = b.BySubject(ctx, "orders.created")
	require.NoError(t, err)
	require.Empty(t, subs)
}
