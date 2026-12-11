// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package eventsync

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/linuxfoundation/lfx-v2-voting-service/internal/domain"
	"github.com/stretchr/testify/assert"
)

func TestSync_ParentWaitLimit(t *testing.T) {
	cases := map[string]struct {
		kind    domain.MappingKind
		uid     string
		payload func(*testing.T) Entry
	}{
		"vote response": {
			kind: domain.MappingKindVoteResponse,
			uid:  "vote-123",
			payload: func(t *testing.T) Entry {
				return putJSON(t, "itx-poll-vote.vote-123", responsePayload("vote-123", "poll-456"))
			},
		},
		"vote result": {
			kind:    domain.MappingKindVoteResult,
			uid:     "poll-456",
			payload: func(t *testing.T) Entry { return putJSON(t, "itx-poll-results.poll-456", resultPayload("poll-456")) },
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Run("retries and starts the clock while the parent is missing", func(t *testing.T) {
				h := newHarness(t)
				assert.Equal(t, Retry, h.sync(tc.payload(t)))
				assert.True(t, h.store.hasWait(tc.kind, tc.uid))
			})

			t.Run("drops once the parent has been missing past the limit", func(t *testing.T) {
				h := newHarness(t)
				h.store.SeedWait(tc.kind, tc.uid, maxParentWait)
				assert.Equal(t, Ack, h.sync(tc.payload(t)))
				assert.Empty(t, h.pub.publishedVoteResponses)
				assert.Empty(t, h.pub.publishedVoteResults)
			})

			t.Run("keeps retrying when the wait clock cannot be read", func(t *testing.T) {
				h := newHarness(t)
				h.store.WaitErr = errors.New("db down")
				assert.Equal(t, Retry, h.sync(tc.payload(t)))
			})

			t.Run("clears the clock when the parent is found", func(t *testing.T) {
				h := newHarness(t)
				h.store.Seed(domain.MappingKindVote, "poll-456", domain.MappingSynced)
				h.store.SeedWait(tc.kind, tc.uid, 2*time.Minute)
				assert.Equal(t, Ack, h.sync(tc.payload(t)))
				assert.False(t, h.store.hasWait(tc.kind, tc.uid))
			})
		})
	}
}

func TestSync_VoteResultDeletedParentUsesWaitLimit(t *testing.T) {
	entry := func(t *testing.T) Entry { return putJSON(t, "itx-poll-results.poll-456", resultPayload("poll-456")) }

	h := newHarness(t)
	h.store.Seed(domain.MappingKindVote, "poll-456", domain.MappingTombstoned)
	assert.Equal(t, Retry, h.sync(entry(t)))

	h.store.SeedWait(domain.MappingKindVoteResult, "poll-456", maxParentWait)
	assert.Equal(t, Ack, h.sync(entry(t)))
	assert.Empty(t, h.pub.publishedVoteResults)
}

func TestSync_UnavailableParentNeverStartsWaitClock(t *testing.T) {
	h := newHarness(t, func(d *Deps) { d.Mappings = unavailableStore{d.Mappings.(*memoryStore)} })
	assert.Equal(t, Retry, h.sync(putJSON(t, "itx-poll-vote.vote-123", responsePayload("vote-123", "poll-456"))))
	assert.Equal(t, Retry, h.sync(putJSON(t, "itx-poll-results.poll-456", resultPayload("poll-456"))))
	assert.False(t, h.store.hasWait(domain.MappingKindVoteResponse, "vote-123"))
	assert.False(t, h.store.hasWait(domain.MappingKindVoteResult, "poll-456"))
}

// unavailableStore reports every parent read as a storage failure.
type unavailableStore struct{ *memoryStore }

func (unavailableStore) State(context.Context, domain.MappingKind, string) domain.MappingState {
	return domain.MappingUnavailable
}
