package analytics

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/christoffer1009/url-shortener-go/internal/domain"
	"github.com/christoffer1009/url-shortener-go/internal/store"
)

// WorkerStats reports throughput and backpressure metrics for async click persistence.
type WorkerStats struct {
	Enqueued   int64 `json:"enqueued"`
	Flushed    int64 `json:"flushed"`
	Dropped    int64 `json:"dropped"`
	FlushErrs  int64 `json:"flush_errors"`
	QueueDepth int   `json:"queue_depth"`
}

// Worker batches redirect ClickEvents off the hot HTTP path and flushes them
// periodically (or when batch size is reached) into the persistent Repository.
type Worker struct {
	repo          store.Repository
	logger        *slog.Logger
	ch            chan domain.ClickEvent
	flushInterval time.Duration
	batchSize     int

	stopCh   chan struct{}
	stopOnce sync.Once
	doneCh   chan struct{}

	enqueued  atomic.Int64
	flushed   atomic.Int64
	dropped   atomic.Int64
	flushErrs atomic.Int64
}

// NewWorker starts the background batching goroutine. Call Stop during shutdown to drain events.
func NewWorker(repo store.Repository, logger *slog.Logger, bufferSize, batchSize int, flushInterval time.Duration) *Worker {
	if bufferSize <= 0 {
		bufferSize = 4096
	}
	if batchSize <= 0 {
		batchSize = 100
	}
	if flushInterval <= 0 {
		flushInterval = 500 * time.Millisecond
	}
	if logger == nil {
		logger = slog.Default()
	}

	w := &Worker{
		repo:          repo,
		logger:        logger,
		ch:            make(chan domain.ClickEvent, bufferSize),
		flushInterval: flushInterval,
		batchSize:     batchSize,
		stopCh:        make(chan struct{}),
		doneCh:        make(chan struct{}),
	}
	go w.loop()
	return w
}

// Enqueue pushes a click event non-blockingly so redirects never stall on DB I/O.
func (w *Worker) Enqueue(ev domain.ClickEvent) {
	if ev.ClickedAt.IsZero() {
		ev.ClickedAt = time.Now().UTC()
	}
	select {
	case <-w.stopCh:
		w.dropped.Add(1)
	default:
		select {
		case w.ch <- ev:
			w.enqueued.Add(1)
		default:
			w.dropped.Add(1)
		}
	}
}

// Flush waits briefly for the worker to drain all queued events (useful in tests and shutdown).
func (w *Worker) Stop(ctx context.Context) {
	w.stopOnce.Do(func() {
		close(w.stopCh)
	})
	select {
	case <-w.doneCh:
	case <-ctx.Done():
	}
}

func (w *Worker) Stats() WorkerStats {
	return WorkerStats{
		Enqueued:   w.enqueued.Load(),
		Flushed:    w.flushed.Load(),
		Dropped:    w.dropped.Load(),
		FlushErrs:  w.flushErrs.Load(),
		QueueDepth: len(w.ch),
	}
}

func (w *Worker) loop() {
	defer close(w.doneCh)

	ticker := time.NewTicker(w.flushInterval)
	defer ticker.Stop()

	batch := make([]domain.ClickEvent, 0, w.batchSize)

	flush := func() {
		if len(batch) == 0 {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := w.repo.RecordClicksBatch(ctx, batch); err != nil {
			w.flushErrs.Add(1)
			w.logger.Warn("failed to flush click analytics batch", "count", len(batch), "error", err)
		} else {
			w.flushed.Add(int64(len(batch)))
		}
		batch = batch[:0]
	}

	for {
		select {
		case ev := <-w.ch:
			batch = append(batch, ev)
			if len(batch) >= w.batchSize {
				flush()
			}
		case <-ticker.C:
			flush()
		case <-w.stopCh:
			// Drain everything currently buffered before exiting.
			for {
				select {
				case ev := <-w.ch:
					batch = append(batch, ev)
					if len(batch) >= w.batchSize {
						flush()
					}
				default:
					flush()
					return
				}
			}
		}
	}
}
