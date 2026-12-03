// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package itx

import (
	"encoding/json"
	"testing"
)

func TestPollResponseUnmarshal_PseudoAnonymityPresence(t *testing.T) {
	tests := []struct {
		name      string
		body      string
		wantValue bool
		wantKnown bool
	}{
		{name: "true", body: `{"poll_id":"p1","pseudo_anonymity":true}`, wantValue: true, wantKnown: true},
		{name: "false", body: `{"poll_id":"p1","pseudo_anonymity":false}`, wantValue: false, wantKnown: true},
		{name: "missing", body: `{"poll_id":"p1"}`, wantValue: false, wantKnown: false},
		{name: "null", body: `{"poll_id":"p1","pseudo_anonymity":null}`, wantValue: false, wantKnown: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var p PollResponse
			if err := json.Unmarshal([]byte(tt.body), &p); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			if p.PollID != "p1" {
				t.Errorf("other fields not decoded: %+v", p)
			}
			if p.PseudoAnonymity != tt.wantValue || p.PseudoAnonymityKnown != tt.wantKnown {
				t.Errorf("PseudoAnonymity=%v Known=%v, want %v/%v", p.PseudoAnonymity, p.PseudoAnonymityKnown, tt.wantValue, tt.wantKnown)
			}
		})
	}

	t.Run("a non-bool value is still a decode error", func(t *testing.T) {
		var p PollResponse
		if err := json.Unmarshal([]byte(`{"pseudo_anonymity":"yes"}`), &p); err == nil {
			t.Error("expected an error, as before")
		}
	})
}

// TestPollResponseUnmarshal_MajorityRules guards the majority quorum and winning threshold
// read: stored values decode as set, and a poll without them leaves both nil.
func TestPollResponseUnmarshal_MajorityRules(t *testing.T) {
	t.Run("both present", func(t *testing.T) {
		var p PollResponse
		body := `{"poll_id":"p1","poll_type":"majority","quorum_percentage":50,"winning_threshold_percentage":66}`
		if err := json.Unmarshal([]byte(body), &p); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if p.QuorumPercentage == nil || *p.QuorumPercentage != 50 {
			t.Errorf("QuorumPercentage=%v, want 50", p.QuorumPercentage)
		}
		if p.WinningThresholdPercentage == nil || *p.WinningThresholdPercentage != 66 {
			t.Errorf("WinningThresholdPercentage=%v, want 66", p.WinningThresholdPercentage)
		}
	})

	t.Run("both absent", func(t *testing.T) {
		var p PollResponse
		if err := json.Unmarshal([]byte(`{"poll_id":"p1","poll_type":"majority"}`), &p); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if p.QuorumPercentage != nil || p.WinningThresholdPercentage != nil {
			t.Errorf("QuorumPercentage=%v WinningThresholdPercentage=%v, want both nil", p.QuorumPercentage, p.WinningThresholdPercentage)
		}
	})
}

func TestIsSubmittedVoteStatus(t *testing.T) {
	for status, want := range map[string]bool{
		"responded":                        true,
		"ended":                            true,
		"awaiting_response":                false,
		"awaiting_response_but_poll_ended": false,
		"":                                 false,
	} {
		if got := IsSubmittedVoteStatus(status); got != want {
			t.Errorf("IsSubmittedVoteStatus(%q) = %v, want %v", status, got, want)
		}
	}
}

func TestVoteResultsUnmarshal_Presence(t *testing.T) {
	boolPtr := func(b bool) *bool { return &b }
	intPtr := func(i int) *int { return &i }
	tests := []struct {
		name         string
		body         string
		wantHeld     *bool
		wantAbstain  *int
		wantVotes    int
		wantPolls    int
		wantComments int
	}{
		{name: "held true", body: `{"results_held":true,"num_recipients":10,"num_votes_cast":4,"poll_end_time":"2030-01-01T00:00:00Z"}`, wantHeld: boolPtr(true), wantVotes: 4},
		{name: "held false", body: `{"results_held":false,"num_recipients":10,"num_votes_cast":4,"num_abstained":1}`, wantHeld: boolPtr(false), wantAbstain: intPtr(1), wantVotes: 4},
		{name: "held missing", body: `{"num_recipients":10,"num_votes_cast":4,"num_abstained":1}`, wantAbstain: intPtr(1), wantVotes: 4},
		{name: "held null", body: `{"results_held":null,"num_recipients":10,"num_votes_cast":4}`, wantVotes: 4},
		{name: "abstained null", body: `{"num_abstained":null,"num_votes_cast":2}`, wantVotes: 2},
		{name: "abstained zero", body: `{"num_abstained":0,"num_votes_cast":2}`, wantAbstain: intPtr(0), wantVotes: 2},
		{name: "abstained positive", body: `{"num_abstained":3,"num_votes_cast":2}`, wantAbstain: intPtr(3), wantVotes: 2},
		{
			name:         "populated arrays",
			body:         `{"poll_results":[{"question":{"question_id":"q1"}}],"comment_results":[{"prompt":{"prompt_id":"c1"},"responses":[]}],"num_abstained":0}`,
			wantAbstain:  intPtr(0),
			wantPolls:    1,
			wantComments: 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var r VoteResults
			if err := json.Unmarshal([]byte(tt.body), &r); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			assertPtr(t, "ResultsHeld", r.ResultsHeld, tt.wantHeld)
			assertPtr(t, "NumAbstained", r.NumAbstained, tt.wantAbstain)
			if r.NumVotesCast != tt.wantVotes {
				t.Errorf("NumVotesCast = %d, want %d", r.NumVotesCast, tt.wantVotes)
			}
			if len(r.PollResults) != tt.wantPolls || len(r.CommentResults) != tt.wantComments {
				t.Errorf("poll/comment results = %d/%d, want %d/%d", len(r.PollResults), len(r.CommentResults), tt.wantPolls, tt.wantComments)
			}
		})
	}

	t.Run("anonymous comments carry text only", func(t *testing.T) {
		var r VoteResults
		body := `{"comment_results":[{"prompt":{"prompt_id":"c1"},"responses":[{"comment_text":"b"},{"comment_text":"b"}]}]}`
		if err := json.Unmarshal([]byte(body), &r); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		for i, resp := range r.CommentResults[0].Responses {
			if resp.CommentText != "b" || resp.VoteID != nil || resp.VoteCreationTime != nil || resp.Abstained != nil {
				t.Errorf("response %d has unexpected metadata: %+v", i, resp)
			}
		}
	})

	t.Run("named comments keep ids, times and both abstained values", func(t *testing.T) {
		var r VoteResults
		body := `{"comment_results":[{"prompt":{"prompt_id":"c1"},"responses":[` +
			`{"vote_id":"v1","user_id":"u1","comment_text":"a","vote_creation_time":"2030-01-01T00:00:00Z","abstained":false},` +
			`{"vote_id":"v2","comment_text":"b","vote_creation_time":"2030-01-02T00:00:00Z","abstained":true}]}]}`
		if err := json.Unmarshal([]byte(body), &r); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		got := r.CommentResults[0].Responses
		if got[0].VoteID == nil || *got[0].VoteID != "v1" || got[0].VoteCreationTime == nil || *got[0].VoteCreationTime != "2030-01-01T00:00:00Z" {
			t.Errorf("first response lost metadata: %+v", got[0])
		}
		if got[0].Abstained == nil || *got[0].Abstained {
			t.Errorf("explicit abstained=false must stay present and false: %+v", got[0])
		}
		if got[1].Abstained == nil || !*got[1].Abstained {
			t.Errorf("explicit abstained=true must stay present and true: %+v", got[1])
		}
	})

	for name, body := range map[string]string{
		"string held":         `{"results_held":"yes"}`,
		"string abstained":    `{"num_abstained":"3"}`,
		"bool abstained":      `{"num_abstained":true}`,
		"int comment vote":    `{"comment_results":[{"responses":[{"vote_id":5,"comment_text":"x"}]}]}`,
		"string comment bool": `{"comment_results":[{"responses":[{"abstained":"no","comment_text":"x"}]}]}`,
	} {
		t.Run("wrong type is a decode error: "+name, func(t *testing.T) {
			var r VoteResults
			if err := json.Unmarshal([]byte(body), &r); err == nil {
				t.Error("expected a decode error")
			}
		})
	}
}

func assertPtr[T comparable](t *testing.T, field string, got, want *T) {
	t.Helper()
	switch {
	case got == nil && want == nil:
	case got == nil || want == nil:
		t.Errorf("%s = %v, want %v", field, got, want)
	case *got != *want:
		t.Errorf("%s = %v, want %v", field, *got, *want)
	}
}

func TestVoteChangeAllowed(t *testing.T) {
	allowed, locked := true, false
	if !VoteChangeAllowed(nil) {
		t.Error("VoteChangeAllowed(nil) = false, want true for legacy polls")
	}
	if !VoteChangeAllowed(&allowed) {
		t.Error("VoteChangeAllowed(true) = false, want true")
	}
	if VoteChangeAllowed(&locked) {
		t.Error("VoteChangeAllowed(false) = true, want false")
	}
}

func TestVoteChangeFieldsJSON(t *testing.T) {
	boolPtr := func(b bool) *bool { return &b }

	t.Run("poll and ballot decoding keeps presence", func(t *testing.T) {
		tests := []struct {
			name       string
			body       string
			wantAllow  *bool
			wantChange *bool
		}{
			{name: "absent", body: `{"poll_id":"p1"}`},
			{name: "null", body: `{"poll_id":"p1","allow_vote_change":null,"can_change_vote":null}`},
			{name: "true", body: `{"poll_id":"p1","allow_vote_change":true,"can_change_vote":true}`, wantAllow: boolPtr(true), wantChange: boolPtr(true)},
			{name: "false", body: `{"poll_id":"p1","allow_vote_change":false,"can_change_vote":false}`, wantAllow: boolPtr(false), wantChange: boolPtr(false)},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				var poll PollResponse
				if err := json.Unmarshal([]byte(tt.body), &poll); err != nil {
					t.Fatalf("unmarshal poll: %v", err)
				}
				assertPtr(t, "PollResponse.AllowVoteChange", poll.AllowVoteChange, tt.wantAllow)

				var ballot VoteResponse
				if err := json.Unmarshal([]byte(tt.body), &ballot); err != nil {
					t.Fatalf("unmarshal ballot: %v", err)
				}
				assertPtr(t, "VoteResponse.AllowVoteChange", ballot.AllowVoteChange, tt.wantAllow)
				assertPtr(t, "VoteResponse.CanChangeVote", ballot.CanChangeVote, tt.wantChange)
			})
		}
	})

	t.Run("requests send the setting only when provided", func(t *testing.T) {
		tests := []struct {
			name    string
			value   *bool
			wantKey bool
			want    string
		}{
			{name: "nil omitted", value: nil},
			{name: "false sent", value: boolPtr(false), wantKey: true, want: "false"},
			{name: "true sent", value: boolPtr(true), wantKey: true, want: "true"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				for kind, req := range map[string]any{
					"create": CreatePollRequest{AllowVoteChange: tt.value},
					"update": UpdatePollRequest{AllowVoteChange: tt.value},
				} {
					body, err := json.Marshal(req)
					if err != nil {
						t.Fatalf("%s marshal: %v", kind, err)
					}
					var fields map[string]json.RawMessage
					if err := json.Unmarshal(body, &fields); err != nil {
						t.Fatalf("%s unmarshal: %v", kind, err)
					}
					got, ok := fields["allow_vote_change"]
					if ok != tt.wantKey {
						t.Fatalf("%s allow_vote_change present = %v, want %v (body %s)", kind, ok, tt.wantKey, body)
					}
					if ok && string(got) != tt.want {
						t.Errorf("%s allow_vote_change = %s, want %s", kind, got, tt.want)
					}
				}
			})
		}
	})
}

func TestPollCreatorUnmarshal(t *testing.T) {
	tests := []struct {
		name string
		body string
		want PollCreator
	}{
		{name: "object", body: `{"username":"jdoe","name":"Jane Doe"}`, want: PollCreator{Username: "jdoe", Name: "Jane Doe"}},
		{name: "object with private fields", body: `{"id":"u-1","username":"jdoe","name":"Jane Doe","email":"jane@example.com","profile_picture":"https://example.com/p.png"}`, want: PollCreator{Username: "jdoe", Name: "Jane Doe"}},
		{name: "legacy string", body: `"b7OEC8YkK0ClvTxsIsW48q2RursqnQfl@clients"`},
		{name: "null", body: `null`},
		{name: "number", body: `42`},
		{name: "array", body: `["jdoe"]`},
		{name: "non-string fields", body: `{"username":7,"name":true}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := PollCreator{Username: "stale", Name: "stale"}
			if err := json.Unmarshal([]byte(tt.body), &got); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			if got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}

	t.Run("marshals only username and name", func(t *testing.T) {
		var c PollCreator
		body := `{"id":"u-1","username":"jdoe","name":"Jane Doe","email":"jane@example.com","profile_picture":"p.png"}`
		if err := json.Unmarshal([]byte(body), &c); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		out, err := json.Marshal(c)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		if string(out) != `{"username":"jdoe","name":"Jane Doe"}` {
			t.Errorf("marshalled %s", out)
		}
	})
}

func TestNormalizePollCreator(t *testing.T) {
	tests := []struct {
		name string
		in   PollCreator
		want *PollCreator
	}{
		{name: "full creator", in: PollCreator{Username: "jdoe", Name: "Jane Doe"}, want: &PollCreator{Username: "jdoe", Name: "Jane Doe"}},
		{name: "trims whitespace", in: PollCreator{Username: " jdoe ", Name: " Jane Doe\t"}, want: &PollCreator{Username: "jdoe", Name: "Jane Doe"}},
		{name: "name only", in: PollCreator{Name: "Jane Doe"}, want: &PollCreator{Name: "Jane Doe"}},
		{name: "username only", in: PollCreator{Username: "jdoe"}, want: &PollCreator{Username: "jdoe"}},
		{name: "legacy machine client", in: PollCreator{Username: "b7OEC8YkK0ClvTxsIsW48q2RursqnQfl@clients"}, want: nil},
		{name: "whitespace only", in: PollCreator{Username: "  ", Name: "\t"}, want: nil},
		{name: "empty", want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := NormalizePollCreator(tt.in)
			switch {
			case tt.want == nil && got != nil:
				t.Errorf("got %+v, want nil", *got)
			case tt.want != nil && (got == nil || *got != *tt.want):
				t.Errorf("got %+v, want %+v", got, *tt.want)
			}
		})
	}
}

func TestPollResponseUnmarshal_CreatedBy(t *testing.T) {
	tests := []struct {
		name string
		body string
		want PollCreator
	}{
		{name: "present", body: `{"poll_id":"p1","pseudo_anonymity":true,"created_by":{"username":"jdoe","name":"Jane Doe","email":"jane@example.com"}}`, want: PollCreator{Username: "jdoe", Name: "Jane Doe"}},
		{name: "legacy string", body: `{"poll_id":"p1","pseudo_anonymity":true,"created_by":"abc@clients"}`},
		{name: "absent", body: `{"poll_id":"p1","pseudo_anonymity":true}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var p PollResponse
			if err := json.Unmarshal([]byte(tt.body), &p); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			if p.PollID != "p1" || !p.PseudoAnonymity || !p.PseudoAnonymityKnown {
				t.Errorf("other fields not decoded: %+v", p)
			}
			if p.CreatedBy != tt.want {
				t.Errorf("CreatedBy = %+v, want %+v", p.CreatedBy, tt.want)
			}
		})
	}
}

// TestMeekSTVRoundSummaryUnmarshal guards the Meek STV fields ITX sends as decimals
// rounded to two places: they must decode exactly, whole numbers must still decode,
// and a wrong type must stay a decode error.
func TestMeekSTVRoundSummaryUnmarshal(t *testing.T) {
	t.Run("decimal counts decode exactly", func(t *testing.T) {
		body := `{"round_number":2,"total_votes":10,"threshold":3.33,"exhausted_votes":0.67,"message":"round 2",` +
			`"votes":[{"choice_id":"a","vote_count":3.34}],` +
			`"eliminated_choices":[{"choice_id":"c","vote_count":1.5}],` +
			`"transferred_votes":[{"choice_id":"b","vote_count":0.33}],` +
			`"surplus_votes":[{"choice_id":"b","vote_count":0.01}],` +
			`"elected_choices":[{"choice_id":"a","vote_count":3.33,"surplus_votes":0.12}]}`
		var r MeekSTVRoundSummary
		if err := json.Unmarshal([]byte(body), &r); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if r.RoundNumber != 2 || r.TotalVotes != 10 || r.Threshold != 3.33 || r.ExhaustedVotes != 0.67 {
			t.Errorf("round fields = %+v", r)
		}
		if len(r.Votes) != 1 || r.Votes[0].VoteCount != 3.34 {
			t.Errorf("votes = %+v", r.Votes)
		}
		if len(r.EliminatedChoices) != 1 || r.EliminatedChoices[0].VoteCount != 1.5 {
			t.Errorf("eliminated_choices = %+v", r.EliminatedChoices)
		}
		if len(r.TransferredVotes) != 1 || r.TransferredVotes[0].VoteCount != 0.33 {
			t.Errorf("transferred_votes = %+v", r.TransferredVotes)
		}
		if len(r.SurplusVotes) != 1 || r.SurplusVotes[0].VoteCount != 0.01 {
			t.Errorf("surplus_votes = %+v", r.SurplusVotes)
		}
		if len(r.ElectedChoices) != 1 || r.ElectedChoices[0].VoteCount != 3.33 || r.ElectedChoices[0].SurplusVotes != 0.12 {
			t.Errorf("elected_choices = %+v", r.ElectedChoices)
		}
	})

	t.Run("whole numbers still decode", func(t *testing.T) {
		var r MeekSTVRoundSummary
		body := `{"round_number":1,"total_votes":30,"threshold":11,"exhausted_votes":3,"votes":[{"choice_id":"a","vote_count":12}],"elected_choices":[{"choice_id":"a","vote_count":12,"surplus_votes":1}]}`
		if err := json.Unmarshal([]byte(body), &r); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if r.Threshold != 11 || r.ExhaustedVotes != 3 || r.Votes[0].VoteCount != 12 || r.ElectedChoices[0].VoteCount != 12 || r.ElectedChoices[0].SurplusVotes != 1 {
			t.Errorf("whole-number round = %+v", r)
		}
	})

	t.Run("string threshold is a decode error", func(t *testing.T) {
		var r MeekSTVRoundSummary
		if err := json.Unmarshal([]byte(`{"threshold":"3.33"}`), &r); err == nil {
			t.Error("expected a decode error")
		}
	})
}
