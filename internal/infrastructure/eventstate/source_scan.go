// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package eventstate

import (
	"context"
	"errors"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// scanEntry is the latest stream message of one KV key.
type scanEntry struct {
	Subject  string
	Sequence uint64
	Header   nats.Header
	Data     []byte
}

// natsStateSource reads the legacy bucket. LastPerSubject delivers the latest
// message of every subject matching a filter, which is the current KV state
// (deletes and purges arrive as markers), so the cost is proportional to the
// number of live keys and not to the size or sparseness of the stream.
type natsStateSource struct {
	stream jetstream.Stream
}

const (
	scanBatchSize   = 1000
	scanFetchWait   = 30 * time.Second
	scanMaxIdle     = 4
	scanConsumerTTL = 10 * time.Minute
)

var (
	// ErrScanStalled reports a scan that stopped receiving entries before the
	// consumer's pending count reached zero.
	ErrScanStalled = errors.New("legacy source scan stalled before completing")
	// ErrScanIncomplete reports a scan that did not deliver every entry the
	// consumer announced, so the result must not be certified.
	ErrScanIncomplete = errors.New("legacy source scan did not deliver every entry; cutover is not verified")

	errInvalidScanMetadata = errors.New("legacy source scan message has unreadable metadata")
)

// LastPerSubject uses a short-lived, in-memory, ack-less pull consumer. It is
// deleted afterwards and expires on its own if this process dies, and it never
// alters the stream or any existing consumer. Reads are served by the consumer
// leader, so a follower cannot return stale state.
func (s natsStateSource) LastPerSubject(ctx context.Context, filter string, fn func(scanEntry) error) error {
	cons, err := s.stream.CreateConsumer(ctx, jetstream.ConsumerConfig{
		FilterSubject:     filter,
		DeliverPolicy:     jetstream.DeliverLastPerSubjectPolicy,
		AckPolicy:         jetstream.AckNonePolicy,
		MemoryStorage:     true,
		Replicas:          1,
		InactiveThreshold: scanConsumerTTL,
	})
	if err != nil {
		return err
	}
	name := cons.CachedInfo().Name
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = s.stream.DeleteConsumer(cleanup, name)
	}()
	return drainConsumer(ctx, cons, fn)
}

// pullConsumer is the part of a JetStream pull consumer the scan needs.
type pullConsumer interface {
	CachedInfo() *jetstream.ConsumerInfo
	Fetch(batch int, opts ...jetstream.FetchOpt) (jetstream.MessageBatch, error)
}

// drainConsumer delivers every entry the consumer announced.
func drainConsumer(ctx context.Context, cons pullConsumer, fn func(scanEntry) error) error {
	// The consumer is ack-less, so the server never redelivers a message the
	// client misses (for example across a brief disconnect). Completeness is
	// therefore checked explicitly: every delivery must lower the pending count
	// by exactly one, and the total delivered must equal the count announced when
	// the consumer was created.
	expected := cons.CachedInfo().NumPending
	remaining := expected
	delivered := uint64(0)
	idle := 0
	for remaining > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Ask for exactly what is pending (up to a batch), so the last batch
		// completes immediately instead of waiting for the fetch timeout.
		batch, err := cons.Fetch(int(min(remaining, scanBatchSize)), jetstream.FetchMaxWait(scanFetchWait))
		if err != nil {
			return err
		}
		got := 0
		for msg := range batch.Messages() {
			md, err := msg.Metadata()
			if err != nil {
				return errInvalidScanMetadata
			}
			got++
			delivered++
			if remaining == 0 || md.NumPending != remaining-1 {
				return ErrScanIncomplete
			}
			remaining = md.NumPending
			if err := fn(scanEntry{Subject: msg.Subject(), Sequence: md.Sequence.Stream, Header: msg.Headers(), Data: msg.Data()}); err != nil {
				return err
			}
		}
		if err := batch.Error(); err != nil && !errors.Is(err, nats.ErrTimeout) {
			return err
		}
		if got == 0 {
			if idle++; idle >= scanMaxIdle {
				return ErrScanStalled
			}
			continue
		}
		idle = 0
	}
	if delivered != expected {
		return ErrScanIncomplete
	}
	return nil
}

// isDeleteMessage reports whether a latest-per-subject message is a delete
// marker: a native KV delete or purge, or a server subject-delete marker.
func isDeleteMessage(h nats.Header) bool {
	if op := h.Get("KV-Operation"); op != "" {
		return op == "DEL" || op == "PURGE"
	}
	switch h.Get(jetstream.MarkerReasonHeader) {
	case "MaxAge", "Purge", "Remove":
		return true
	}
	return false
}
