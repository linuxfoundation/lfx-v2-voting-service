// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package eventsync

import (
	"context"
	"testing"

	"github.com/linuxfoundation/lfx-v2-voting-service/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// failingMarkStore fails MarkSynced calls with err once it has allowed `allow` of them.
type failingMarkStore struct {
	*memoryStore
	allow int
	err   error
}

func (s *failingMarkStore) MarkSynced(ctx context.Context, kind domain.MappingKind, uid string) error {
	if s.allow <= 0 {
		return s.err
	}
	s.allow--
	return s.memoryStore.MarkSynced(ctx, kind, uid)
}

func TestRestoreClearsTombstoneBeforePublish(t *testing.T) {
	cases := map[string]struct {
		kind  domain.MappingKind
		setup func(*harness)
		put   func(*testing.T) Entry
		del   Entry
	}{
		"vote": {
			kind: domain.MappingKindVote,
			put:  func(t *testing.T) Entry { return putJSON(t, "itx-poll.one", votePayload("one")) },
			del:  hardDelete("itx-poll.one"),
		},
		"vote result": {
			kind:  domain.MappingKindVoteResult,
			setup: func(h *harness) { h.store.Seed(domain.MappingKindVote, "one", domain.MappingSynced) },
			put:   func(t *testing.T) Entry { return putJSON(t, "itx-poll-results.one", resultPayload("one")) },
			del:   hardDelete("itx-poll-results.one"),
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Run("a rejected post-publish write leaves no stale tombstone", func(t *testing.T) {
				h := newHarness(t, withNoInviter(), withFailingMark(1, domain.ErrSourceSuperseded))
				if tc.setup != nil {
					tc.setup(h)
				}
				h.store.Seed(tc.kind, "one", domain.MappingTombstoned)

				assert.Equal(t, Retry, h.sync(tc.put(t)), "the post-publish state write is rejected")
				assert.Equal(t, domain.MappingSynced, h.store.State(context.Background(), tc.kind, "one"), "the tombstone was cleared before publishing")

				// The newer delete is processed, not skipped as already done.
				assert.Equal(t, Ack, h.sync(tc.del))
				assert.Equal(t, domain.MappingTombstoned, h.store.State(context.Background(), tc.kind, "one"))
			})

			t.Run("a superseded clear acks without publishing", func(t *testing.T) {
				h := newHarness(t, withNoInviter(), withFailingMark(0, domain.ErrSourceSuperseded))
				if tc.setup != nil {
					tc.setup(h)
				}
				h.store.Seed(tc.kind, "one", domain.MappingTombstoned)

				assert.Equal(t, Ack, h.sync(tc.put(t)))
				assert.Empty(t, h.pub.publishedVotes)
				assert.Empty(t, h.pub.publishedVoteResults)
				assert.Equal(t, domain.MappingTombstoned, h.store.State(context.Background(), tc.kind, "one"))
			})

			t.Run("a failed clear retries without publishing", func(t *testing.T) {
				h := newHarness(t, withNoInviter(), withFailingMark(0, domain.NewUnavailableError("state unavailable")))
				if tc.setup != nil {
					tc.setup(h)
				}
				h.store.Seed(tc.kind, "one", domain.MappingTombstoned)

				require.Equal(t, Retry, h.sync(tc.put(t)))
				assert.Empty(t, h.pub.publishedVotes)
				assert.Empty(t, h.pub.publishedVoteResults)
			})
		})
	}
}

// withFailingMark wraps the harness store so MarkSynced fails after `allow` calls.
func withFailingMark(allow int, err error) func(*Deps) {
	return func(d *Deps) {
		d.Mappings = &failingMarkStore{memoryStore: d.Mappings.(*memoryStore), allow: allow, err: err}
	}
}
