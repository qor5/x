package goquex_test

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/pkg/errors"
	"github.com/qor5/go-bus/quex"
	"github.com/qor5/go-que"
	"github.com/qor5/go-que/pg"
	"github.com/qor5/go-que/supervisor"
	"github.com/qor5/x/v3/goquex"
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

type recordingNotifier struct {
	mu     sync.Mutex
	errs   []any
	ctxKVs []map[string]any
}

func (n *recordingNotifier) Notify(e any, _ *http.Request, kvs map[string]any) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.errs = append(n.errs, e)
	n.ctxKVs = append(n.ctxKVs, kvs)
}

func (n *recordingNotifier) count() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return len(n.errs)
}

// TestWorkerService_EndToEnd enqueues through WithTracing and performs through
// a WorkerService started with supervisor.StartWorker and PerformWithTracing,
// against a real database: a job that succeeds is done and reports nothing,
// a job that fails is reported to the notifier.
func TestWorkerService_EndToEnd(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	sqlDB, err := suite.DB().DB()
	require.NoError(t, err)
	require.NoError(t, pg.Migrate(sqlDB))

	rawQ, err := pg.New(sqlDB)
	require.NoError(t, err)
	q := goquex.WithTracing(rawQ)

	const queue = "goquex-test"
	performed := make(chan string, 10)
	notifier := &recordingNotifier{}
	perform := goquex.PerformWithTracing(notifier)(func(_ context.Context, j que.Job) error {
		var name string
		if _, err := que.ParseArgs(j.Plan().Args, &name); err != nil {
			return err
		}
		performed <- name
		if name == "fail" {
			return errors.New("job failed on purpose")
		}
		return j.Done(ctx)
	})

	svc := goquex.NewWorkerService(func(ctx context.Context) (supervisor.WorkerController, error) {
		return supervisor.StartWorker(ctx, que.WorkerOptions{
			Queue:                     queue,
			Mutex:                     rawQ.Mutex(),
			Perform:                   perform,
			MaxLockPerSecond:          100,
			MaxPerformPerSecond:       100,
			MaxConcurrentPerformCount: 1,
		})
	}).WithName("goquex-test-worker")
	require.Equal(t, "goquex-test-worker", svc.GetName())
	require.NoError(t, svc.Start(ctx))
	t.Cleanup(func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer stopCancel()
		_ = svc.Stop(stopCtx)
	})

	noRetry := que.RetryPolicy{InitialInterval: time.Second, MaxInterval: time.Second, NextIntervalMultiplier: 1, IntervalRandomPercent: 0, MaxRetryCount: 0}
	ids, err := q.Enqueue(ctx, nil,
		que.Plan{Queue: queue, Args: que.Args("ok"), RunAt: time.Now(), RetryPolicy: noRetry},
		que.Plan{Queue: queue, Args: que.Args("fail"), RunAt: time.Now(), RetryPolicy: noRetry},
	)
	require.NoError(t, err)
	require.Len(t, ids, 2)

	seen := map[string]bool{}
	for len(seen) < 2 {
		select {
		case name := <-performed:
			seen[name] = true
		case <-ctx.Done():
			t.Fatalf("jobs were not performed, saw %v", seen)
		}
	}

	require.Eventually(t, func() bool { return notifier.count() == 1 }, 10*time.Second, 50*time.Millisecond)
	notifier.mu.Lock()
	defer notifier.mu.Unlock()
	require.ErrorContains(t, notifier.errs[0].(error), "job failed on purpose")
	require.Equal(t, queue, notifier.ctxKVs[0]["goque.queue.name"])
	require.Equal(t, "job_execution", notifier.ctxKVs[0]["goque.error.source"])
}

// Callers that still start workers through go-bus's quex keep compiling:
// quex.WorkerController is an alias of supervisor.WorkerController.
var _ = goquex.NewWorkerService(func(ctx context.Context) (quex.WorkerController, error) {
	return quex.StartWorker(ctx, que.WorkerOptions{})
})
