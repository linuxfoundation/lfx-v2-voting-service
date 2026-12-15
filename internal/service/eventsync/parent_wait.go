// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package eventsync

import (
	"context"
	"log/slog"
	"time"

	"github.com/linuxfoundation/lfx-v2-voting-service/internal/domain"
)

// maxParentWait bounds how long a child waits for its parent after the parent was
// first confirmed missing or deleted. It is measured from that first confirmation,
// not from the number of deliveries, so retries caused by an unrelated outage do
// not shorten it. A child dropped here is recovered by re-putting its current
// source record, guarded by the revision read, once its parent exists;
// scripts/reindex-vote-responses cannot, as it only replays documents that are
// already indexed and marked processed.
const maxParentWait = 10 * time.Minute

// awaitParent decides the outcome for a child whose parent is confirmed missing or
// deleted: Retry until maxParentWait has passed, then Ack with a warning so an
// orphan cannot hold a MaxAckPending slot forever. Stores without a parent-wait
// clock, and clock read failures, keep retrying.
func (s *Syncer) awaitParent(ctx context.Context, logger *slog.Logger, kind domain.MappingKind, id string) Outcome {
	waits, ok := s.deps.Mappings.(domain.ParentWaitState)
	if !ok {
		return Retry
	}
	elapsed, err := waits.ParentWaitElapsed(ctx, kind, id)
	if err != nil {
		logger.With(errKey, err).WarnContext(ctx, "failed to read parent wait state; retrying")
		return Retry
	}
	if elapsed >= maxParentWait {
		logger.WarnContext(ctx, "parent still missing after the wait limit; dropping until replayed", "waited", elapsed.String())
		return Ack
	}
	return Retry
}

// parentFound clears any recorded wait. Failure only leaves a stale clock row, so it is logged.
func (s *Syncer) parentFound(ctx context.Context, logger *slog.Logger, kind domain.MappingKind, id string) {
	waits, ok := s.deps.Mappings.(domain.ParentWaitState)
	if !ok {
		return
	}
	if err := waits.ClearParentWait(ctx, kind, id); err != nil {
		logger.With(errKey, err).WarnContext(ctx, "failed to clear parent wait state")
	}
}
