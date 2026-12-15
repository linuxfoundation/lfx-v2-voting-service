// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package eventsync

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"log/slog"

	"github.com/linuxfoundation/lfx-v2-voting-service/internal/domain"
	"github.com/linuxfoundation/lfx-v2-voting-service/internal/logging"
	"github.com/linuxfoundation/lfx-v2-voting-service/pkg/models/itx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// marshalVoteData marshals a published VoteData back to its wire map so tests can
// assert on the exact JSON keys downstream indexer consumers see. Struct-field
// assertions alone cannot guard the indexer contract: a tag rename or a dropped
// `,omitempty` would silently change the wire format while field checks still pass.
func marshalVoteData(t *testing.T, vote *domain.VoteData) map[string]interface{} {
	t.Helper()
	payload, err := json.Marshal(vote)
	require.NoError(t, err)
	var wire map[string]interface{}
	require.NoError(t, json.Unmarshal(payload, &wire))
	return wire
}

func votePayload(pollID string) map[string]any {
	return map[string]any{
		"poll_id":        pollID,
		"name":           "Test Vote",
		"status":         "active",
		"project_id":     "project-sfid",
		"poll_questions": []any{},
	}
}

func voteState(h *harness, uid string) domain.MappingState {
	return h.store.State(context.Background(), domain.MappingKindVote, uid)
}

func TestSync_VoteUpdate(t *testing.T) {
	t.Run("unavailable state retries without publishing", func(t *testing.T) {
		h := newHarness(t)
		h.store.Seed(domain.MappingKindVote, "poll-123", domain.MappingUnavailable)
		require.Equal(t, Retry, h.sync(putJSON(t, "itx-poll.poll-123", votePayload("poll-123"))))
		require.Empty(t, h.pub.publishedVotes)
	})
	key := "itx-poll.poll-123"

	t.Run("publishes a created vote and records the mapping", func(t *testing.T) {
		h := newHarness(t)
		assert.Equal(t, Ack, h.sync(putJSON(t, key, votePayload("poll-123"))))
		require.Len(t, h.pub.publishedVotes, 1)
		assert.Equal(t, "poll-123", h.pub.publishedVotes[0].VoteUID)
		assert.Equal(t, "created", h.pub.publishedVoteActions[0])
		assert.Equal(t, domain.MappingSynced, voteState(h, "poll-123"))
	})

	t.Run("forwards end_time_timezone from the raw record to the published VoteData", func(t *testing.T) {
		h := newHarness(t)
		data := votePayload("poll-tz")
		data["end_time"] = "2026-02-15T23:59:59Z"
		data["end_time_timezone"] = "America/New_York"
		assert.Equal(t, Ack, h.sync(putJSON(t, "itx-poll.poll-tz", data)))
		require.Len(t, h.pub.publishedVotes, 1)
		assert.Equal(t, "America/New_York", h.pub.publishedVotes[0].EndTimeTimezone)
	})

	t.Run("wire format: end_time_timezone key present with value when set", func(t *testing.T) {
		h := newHarness(t)
		data := votePayload("poll-tz-wire")
		data["end_time"] = "2026-02-15T23:59:59Z"
		data["end_time_timezone"] = "America/New_York"
		assert.Equal(t, Ack, h.sync(putJSON(t, "itx-poll.poll-tz-wire", data)))
		require.Len(t, h.pub.publishedVotes, 1)
		wire := marshalVoteData(t, h.pub.publishedVotes[0])
		assert.Equal(t, "America/New_York", wire["end_time_timezone"],
			"indexer contract: end_time_timezone must marshal under exactly this key")
	})

	t.Run("wire format: end_time_timezone key absent when empty", func(t *testing.T) {
		h := newHarness(t)
		data := votePayload("poll-no-tz-wire")
		data["end_time"] = "2026-02-15T23:59:59Z"
		assert.Equal(t, Ack, h.sync(putJSON(t, "itx-poll.poll-no-tz-wire", data)))
		require.Len(t, h.pub.publishedVotes, 1)
		wire := marshalVoteData(t, h.pub.publishedVotes[0])
		_, ok := wire["end_time_timezone"]
		assert.False(t, ok,
			"indexer contract: empty end_time_timezone must be omitted from the wire (`json:\",omitempty\"`)")
	})

	t.Run("a vote with no prior mapping is a create", func(t *testing.T) {
		h := newHarness(t)
		h.sync(putJSON(t, key, votePayload("poll-123")))
		assert.Equal(t, "created", h.pub.publishedVoteActions[0])
	})

	t.Run("a vote with a synced mapping is an update", func(t *testing.T) {
		h := newHarness(t)
		h.store.Seed(domain.MappingKindVote, "poll-123", domain.MappingSynced)
		assert.Equal(t, Ack, h.sync(putJSON(t, key, votePayload("poll-123"))))
		assert.Equal(t, "updated", h.pub.publishedVoteActions[0])
	})

	t.Run("an update carries changed majority rules", func(t *testing.T) {
		h := newHarness(t)
		h.store.Seed(domain.MappingKindVote, "poll-123", domain.MappingSynced)

		data := votePayload("poll-123")
		data["poll_type"] = "majority"
		data["quorum_percentage"] = 60
		data["winning_threshold_percentage"] = "70"
		assert.Equal(t, Ack, h.sync(putJSON(t, key, data)))
		require.Len(t, h.pub.publishedVotes, 1)
		assert.Equal(t, "updated", h.pub.publishedVoteActions[0])
		wire := marshalVoteData(t, h.pub.publishedVotes[0])
		assert.Equal(t, float64(60), wire["quorum_percentage"])
		assert.Equal(t, float64(70), wire["winning_threshold_percentage"])

		delete(data, "quorum_percentage")
		delete(data, "winning_threshold_percentage")
		assert.Equal(t, Ack, h.sync(putJSON(t, key, data)))
		require.Len(t, h.pub.publishedVotes, 2)
		assert.Equal(t, "updated", h.pub.publishedVoteActions[1])
		wire = marshalVoteData(t, h.pub.publishedVotes[1])
		assert.NotContains(t, wire, "quorum_percentage", "a cleared rule is omitted, so the indexer's full-document write drops it")
		assert.NotContains(t, wire, "winning_threshold_percentage", "a cleared rule is omitted, so the indexer's full-document write drops it")
	})

	// Policy divergence: unlike vote results, a vote whose own mapping is tombstoned
	// (deleted, then re-sent) is still reported as an update, not a create.
	t.Run("policy: a tombstoned own mapping counts as an update", func(t *testing.T) {
		h := newHarness(t)
		h.store.Seed(domain.MappingKindVote, "poll-123", domain.MappingTombstoned)
		assert.Equal(t, Ack, h.sync(putJSON(t, key, votePayload("poll-123"))))
		require.Len(t, h.pub.publishedVotes, 1)
		assert.Equal(t, "updated", h.pub.publishedVoteActions[0])
		assert.Equal(t, domain.MappingSynced, voteState(h, "poll-123"))
	})

	t.Run("acks without publishing when the record cannot be converted", func(t *testing.T) {
		h := newHarness(t)
		data := votePayload("poll-789")
		data["total_voting_request_invitations"] = "invalid"
		assert.Equal(t, Ack, h.sync(putJSON(t, "itx-poll.poll-789", data)))
		assert.Empty(t, h.pub.publishedVotes)
	})

	t.Run("acks without publishing on a permanent ID mapping error", func(t *testing.T) {
		h := newHarness(t, withIDMapper(&mockIDMapper{projectErr: errors.New("unknown project")}))
		assert.Equal(t, Ack, h.sync(putJSON(t, key, votePayload("poll-123"))))
		assert.Empty(t, h.pub.publishedVotes)
	})

	// Policy divergence: votes (like vote results, unlike vote responses) retry a
	// conversion error when it is transient.
	t.Run("policy: a transient conversion error is retried", func(t *testing.T) {
		h := newHarness(t, withIDMapper(&mockIDMapper{projectErr: domain.NewUnavailableError("id mapper unavailable")}))
		assert.Equal(t, Retry, h.sync(putJSON(t, key, votePayload("poll-123"))))
		assert.Empty(t, h.pub.publishedVotes)
	})

	t.Run("acks without publishing when the vote UID is missing", func(t *testing.T) {
		h := newHarness(t)
		data := votePayload("")
		delete(data, "poll_id")
		assert.Equal(t, Ack, h.sync(putJSON(t, key, data)))
		assert.Empty(t, h.pub.publishedVotes)
	})

	t.Run("acks without publishing when the project has no v2 mapping", func(t *testing.T) {
		h := newHarness(t)
		data := votePayload("poll-123")
		delete(data, "project_id")
		assert.Equal(t, Ack, h.sync(putJSON(t, key, data)))
		assert.Empty(t, h.pub.publishedVotes)
		assert.Equal(t, domain.MappingAbsent, voteState(h, "poll-123"))
	})

	t.Run("retries a transient publish error and records no mapping", func(t *testing.T) {
		h := newHarness(t)
		h.pub.publishVoteErr = errors.New("timeout error")
		assert.Equal(t, Retry, h.sync(putJSON(t, key, votePayload("poll-123"))))
		assert.Equal(t, domain.MappingAbsent, voteState(h, "poll-123"))
	})

	t.Run("acks a permanent publish error and records no mapping", func(t *testing.T) {
		h := newHarness(t)
		h.pub.publishVoteErr = errors.New("invalid data format")
		assert.Equal(t, Ack, h.sync(putJSON(t, key, votePayload("poll-123"))))
		assert.Equal(t, domain.MappingAbsent, voteState(h, "poll-123"))
	})

	t.Run("retries when recording the mapping fails", func(t *testing.T) {
		h := newHarness(t)
		h.store.PutErr = errors.New("kv put failed")
		assert.Equal(t, Retry, h.sync(putJSON(t, key, votePayload("poll-123"))))
		assert.Len(t, h.pub.publishedVotes, 1)
	})
}

func TestSync_VoteDelete(t *testing.T) {
	t.Run("unavailable state does not publish a delete", func(t *testing.T) {
		h := newHarness(t)
		h.store.Seed(domain.MappingKindVote, "poll-123", domain.MappingUnavailable)
		require.Equal(t, Retry, h.sync(hardDelete("itx-poll.poll-123")))
		require.Empty(t, h.pub.publishedVotes)
	})
	key := "itx-poll.poll-123"

	t.Run("publishes a delete and tombstones the mapping", func(t *testing.T) {
		h := newHarness(t)
		h.store.Seed(domain.MappingKindVote, "poll-123", domain.MappingSynced)
		assert.Equal(t, Ack, h.sync(hardDelete(key)))
		require.Len(t, h.pub.publishedVotes, 1)
		assert.Equal(t, "poll-123", h.pub.publishedVotes[0].VoteUID)
		assert.Equal(t, "deleted", h.pub.publishedVoteActions[0])
		assert.Equal(t, domain.MappingTombstoned, voteState(h, "poll-123"))
	})

	t.Run("skips the publish when the mapping is already tombstoned", func(t *testing.T) {
		h := newHarness(t)
		h.store.Seed(domain.MappingKindVote, "poll-123", domain.MappingTombstoned)
		assert.Equal(t, Ack, h.sync(hardDelete(key)))
		assert.Empty(t, h.pub.publishedVotes) // no duplicate event
	})

	t.Run("retries a transient publish error and does not tombstone", func(t *testing.T) {
		h := newHarness(t)
		h.pub.publishVoteErr = errors.New("connection timeout")
		assert.Equal(t, Retry, h.sync(hardDelete(key)))
		assert.Equal(t, domain.MappingAbsent, voteState(h, "poll-123"))
	})

	t.Run("acks a permanent publish error and does not tombstone", func(t *testing.T) {
		h := newHarness(t)
		h.pub.publishVoteErr = errors.New("invalid data format")
		assert.Equal(t, Ack, h.sync(hardDelete(key)))
		assert.Equal(t, domain.MappingAbsent, voteState(h, "poll-123"))
	})

	t.Run("retries when tombstoning fails", func(t *testing.T) {
		h := newHarness(t)
		h.store.PutErr = errors.New("kv put failed")
		assert.Equal(t, Retry, h.sync(hardDelete(key)))
		assert.Len(t, h.pub.publishedVotes, 1)
	})
}

func TestConvertMapToVoteData(t *testing.T) {
	logging.InitStructureLogConfig()

	t.Run("successful conversion with all fields", func(t *testing.T) {
		v1Data := map[string]interface{}{
			"poll_id":                          "poll-123",
			"name":                             "Test Vote",
			"description":                      "Test Description",
			"creation_time":                    "2024-01-01T00:00:00Z",
			"last_modified_time":               "2024-01-02T00:00:00Z",
			"end_time":                         "2024-12-31T23:59:59Z",
			"end_time_timezone":                "America/New_York",
			"early_end_time":                   "2024-12-30T10:00:00Z",
			"status":                           "ended",
			"project_id":                       "project-sfid",
			"project_name":                     "Test Project",
			"committee_id":                     "committee-sfid",
			"committee_name":                   "Test Committee",
			"committee_type":                   "technical",
			"committee_voting_status":          true,
			"committee_filters":                []interface{}{"filter1", "filter2"},
			"total_voting_request_invitations": "10",
			"num_response_received":            "5",
			"poll_type":                        "single_choice",
			"pseudo_anonymity":                 false,
			"num_winners":                      "1",
			"allow_abstain":                    true,
			"poll_questions":                   []interface{}{},
			"poll_comment_prompts": []interface{}{
				map[string]interface{}{
					"prompt_id": "prompt-1",
					"prompt":    "Why did you vote this way?",
				},
			},
		}

		idMapper := &mockIDMapper{}
		ctx := context.Background()

		logger := slog.Default()
		result, err := convertMapToVoteData(ctx, v1Data, idMapper, logger)
		require.NoError(t, err)
		assert.NotNil(t, result)

		assert.Equal(t, "poll-123", result.VoteUID)
		assert.Equal(t, "poll-123", result.PollID)
		assert.Equal(t, "Test Vote", result.Name)
		assert.Equal(t, "Test Description", result.Description)
		assert.Equal(t, "ended", result.Status)
		assert.Equal(t, "project-sfid", result.ProjectID)
		assert.Equal(t, "project-sfid", result.ProjectUID) // NoOp mapper returns same value
		assert.Equal(t, "committee-sfid", result.CommitteeID)
		assert.Equal(t, "committee-sfid", result.CommitteeUID) // NoOp mapper returns same value
		assert.Equal(t, 10, result.TotalVotingRequestInvitations)
		assert.Equal(t, 5, result.NumResponseReceived)
		assert.Equal(t, 1, result.NumWinners)
		assert.True(t, result.AllowAbstain)
		assert.Equal(t, "2024-12-30T10:00:00Z", result.EarlyEndTime)
		assert.Equal(t, "America/New_York", result.EndTimeTimezone)

		require.Len(t, result.PollCommentPrompts, 1)
		assert.Equal(t, "prompt-1", result.PollCommentPrompts[0].PromptID)
		assert.Equal(t, "Why did you vote this way?", result.PollCommentPrompts[0].Prompt)
	})

	t.Run("handles missing optional fields", func(t *testing.T) {
		v1Data := map[string]interface{}{
			"poll_id":    "poll-456",
			"name":       "Minimal Vote",
			"status":     "draft",
			"project_id": "project-sfid",
		}

		idMapper := &mockIDMapper{}
		ctx := context.Background()

		logger := slog.Default()
		result, err := convertMapToVoteData(ctx, v1Data, idMapper, logger)
		require.NoError(t, err)
		assert.NotNil(t, result)

		assert.Equal(t, "poll-456", result.VoteUID)
		assert.Equal(t, "Minimal Vote", result.Name)
		assert.Equal(t, 0, result.TotalVotingRequestInvitations)
		assert.Equal(t, 0, result.NumResponseReceived)
		assert.Empty(t, result.EarlyEndTime)
		assert.Empty(t, result.EndTimeTimezone)
	})

	t.Run("resolves allow_vote_change, indexing legacy polls as allowed", func(t *testing.T) {
		tests := []struct {
			name  string
			value interface{}
			set   bool
			want  bool
		}{
			{name: "absent", want: true},
			{name: "false", value: false, set: true, want: false},
			{name: "true", value: true, set: true, want: true},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				v1Data := votePayload("poll-change")
				if tt.set {
					v1Data["allow_vote_change"] = tt.value
				}

				result, err := convertMapToVoteData(context.Background(), v1Data, &mockIDMapper{}, slog.Default())
				require.NoError(t, err)
				assert.Equal(t, tt.want, result.AllowVoteChange)

				wire := marshalVoteData(t, result)
				assert.Contains(t, wire, "allow_vote_change")
				assert.Equal(t, tt.want, wire["allow_vote_change"])
			})
		}
	})

	t.Run("maps the creator, dropping legacy or missing values", func(t *testing.T) {
		tests := []struct {
			name     string
			value    interface{}
			set      bool
			want     *itx.PollCreator
			wantWire map[string]interface{}
		}{
			{
				name:     "creator map",
				value:    map[string]interface{}{"id": "u-1", "username": "jdoe", "name": "Jane Doe", "email": "jane@example.com"},
				set:      true,
				want:     &itx.PollCreator{Username: "jdoe", Name: "Jane Doe"},
				wantWire: map[string]interface{}{"username": "jdoe", "name": "Jane Doe"},
			},
			{
				name:     "username only",
				value:    map[string]interface{}{"username": "jdoe"},
				set:      true,
				want:     &itx.PollCreator{Username: "jdoe"},
				wantWire: map[string]interface{}{"username": "jdoe"},
			},
			{
				name:     "name only",
				value:    map[string]interface{}{"name": "Jane Doe"},
				set:      true,
				want:     &itx.PollCreator{Name: "Jane Doe"},
				wantWire: map[string]interface{}{"name": "Jane Doe"},
			},
			{name: "legacy string", value: "abc@clients", set: true},
			{name: "legacy machine client map", value: map[string]interface{}{"username": "abc@clients"}, set: true},
			{name: "empty string", value: "", set: true},
			{name: "empty map", value: map[string]interface{}{}, set: true},
			{name: "empty fields", value: map[string]interface{}{"username": "", "name": ""}, set: true},
			{name: "whitespace fields", value: map[string]interface{}{"username": "  ", "name": "\t"}, set: true},
			{name: "null", value: nil, set: true},
			{name: "absent"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				v1Data := votePayload("poll-creator")
				if tt.set {
					v1Data["created_by"] = tt.value
				}

				result, err := convertMapToVoteData(context.Background(), v1Data, &mockIDMapper{}, slog.Default())
				require.NoError(t, err)
				assert.Equal(t, tt.want, result.CreatedBy)

				wire := marshalVoteData(t, result)
				if tt.want == nil {
					assert.NotContains(t, wire, "created_by", "nil creator is omitted from the indexer payload")
					return
				}
				assert.Equal(t, tt.wantWire, wire["created_by"],
					"only non-empty username and name are indexed")
			})
		}
	})

	t.Run("maps majority rules, omitting absent values from the wire", func(t *testing.T) {
		intPtr := func(n int) *int { return &n }
		tests := []struct {
			name          string
			rules         map[string]interface{}
			wantQuorum    *int
			wantThreshold *int
		}{
			{name: "both set as numbers", rules: map[string]interface{}{"quorum_percentage": 50, "winning_threshold_percentage": 66}, wantQuorum: intPtr(50), wantThreshold: intPtr(66)},
			{name: "both set as strings", rules: map[string]interface{}{"quorum_percentage": "50", "winning_threshold_percentage": "66"}, wantQuorum: intPtr(50), wantThreshold: intPtr(66)},
			{name: "quorum only", rules: map[string]interface{}{"quorum_percentage": 50}, wantQuorum: intPtr(50)},
			{name: "threshold only", rules: map[string]interface{}{"winning_threshold_percentage": 66}, wantThreshold: intPtr(66)},
			{name: "absent"},
			{name: "null", rules: map[string]interface{}{"quorum_percentage": nil, "winning_threshold_percentage": nil}},
			{name: "malformed", rules: map[string]interface{}{"quorum_percentage": "abc", "winning_threshold_percentage": true}},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				v1Data := votePayload("poll-rules")
				v1Data["poll_type"] = "majority"
				for k, v := range tt.rules {
					v1Data[k] = v
				}

				result, err := convertMapToVoteData(context.Background(), v1Data, &mockIDMapper{}, slog.Default())
				require.NoError(t, err, "a missing or malformed rule never fails conversion")
				assert.Equal(t, tt.wantQuorum, result.QuorumPercentage)
				assert.Equal(t, tt.wantThreshold, result.WinningThresholdPercentage)

				wire := marshalVoteData(t, result)
				for key, want := range map[string]*int{"quorum_percentage": tt.wantQuorum, "winning_threshold_percentage": tt.wantThreshold} {
					if want == nil {
						assert.NotContains(t, wire, key, "an absent rule is omitted from the indexer payload, not sent as 0 or null")
						continue
					}
					assert.Equal(t, float64(*want), wire[key], "indexer contract: the rule marshals under exactly this key")
				}
			})
		}
	})

	t.Run("drops zero-value early_end_time from raw DynamoDB", func(t *testing.T) {
		v1Data := map[string]interface{}{
			"poll_id":        "poll-zero",
			"name":           "Scheduled Close Vote",
			"status":         "ended",
			"project_id":     "project-sfid",
			"end_time":       "2026-02-15T23:59:59Z",
			"early_end_time": "0001-01-01T00:00:00Z",
		}

		idMapper := &mockIDMapper{}
		ctx := context.Background()

		logger := slog.Default()
		result, err := convertMapToVoteData(ctx, v1Data, idMapper, logger)
		require.NoError(t, err)
		assert.NotNil(t, result)
		assert.Empty(t, result.EarlyEndTime)
	})

	t.Run("returns error for invalid numeric string", func(t *testing.T) {
		v1Data := map[string]interface{}{
			"poll_id":                          "poll-789",
			"name":                             "Test Vote",
			"project_id":                       "project-sfid",
			"total_voting_request_invitations": "invalid",
		}

		idMapper := &mockIDMapper{}
		ctx := context.Background()

		logger := slog.Default()
		result, err := convertMapToVoteData(ctx, v1Data, idMapper, logger)
		assert.Error(t, err)
		assert.Nil(t, result)
		assert.Contains(t, err.Error(), "invalid syntax")
	})

	t.Run("returns error for invalid JSON", func(t *testing.T) {
		v1Data := map[string]interface{}{
			"poll_id": make(chan int), // Channels can't be marshaled to JSON
		}

		idMapper := &mockIDMapper{}
		ctx := context.Background()

		logger := slog.Default()
		result, err := convertMapToVoteData(ctx, v1Data, idMapper, logger)
		assert.Error(t, err)
		assert.Nil(t, result)
		assert.Contains(t, err.Error(), "failed to marshal v1Data to JSON")
	})
}
