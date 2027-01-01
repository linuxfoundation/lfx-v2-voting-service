// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"io"
	"log/slog"
	"testing"

	votesvc "github.com/linuxfoundation/lfx-v2-voting-service/gen/vote"
	"github.com/linuxfoundation/lfx-v2-voting-service/internal/domain"
	"github.com/linuxfoundation/lfx-v2-voting-service/internal/infrastructure/idmapper"
	"github.com/linuxfoundation/lfx-v2-voting-service/internal/service"
	"github.com/linuxfoundation/lfx-v2-voting-service/pkg/constants"
	"github.com/linuxfoundation/lfx-v2-voting-service/pkg/models/itx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type onePollClient struct {
	domain.PollClient
	projectUID string
}

func (c onePollClient) GetPoll(context.Context, string) (*itx.PollResponse, error) {
	return &itx.PollResponse{PollID: "vote-1", ProjectID: c.projectUID, ProjectName: "slug"}, nil
}

type aliceOnConfidential struct{}

func (aliceOnConfidential) CanViewProject(_ context.Context, username, projectUID string) (bool, error) {
	return projectUID == "public" || (username == "alice" && projectUID == "confidential"), nil
}

func TestGetVote_ProjectNameAccess(t *testing.T) {
	for name, tc := range map[string]struct {
		user    string
		project string
		named   bool
	}{
		"confidential, no grant": {user: "bob", project: "confidential"},
		"confidential, grant":    {user: "alice", project: "confidential", named: true},
		"public":                 {user: "bob", project: "public", named: true},
	} {
		t.Run(name, func(t *testing.T) {
			votes := service.NewVoteService(nil, onePollClient{projectUID: tc.project}, idmapper.NewNoOpMapper(),
				slog.New(slog.NewTextHandler(io.Discard, nil)), service.WithProjectAccess(aliceOnConfidential{}))
			ctx := context.WithValue(context.Background(), constants.PrincipalContextID, tc.user)

			got, err := NewVotingAPI(votes, nil).GetVote(ctx, &votesvc.GetVotePayload{UID: "vote-1"})

			require.NoError(t, err)
			assert.Equal(t, tc.project, got.Vote.ProjectUID)
			if tc.named {
				require.NotNil(t, got.Vote.ProjectName)
				assert.Equal(t, "slug", *got.Vote.ProjectName)
			} else {
				assert.Nil(t, got.Vote.ProjectName)
			}
		})
	}
}

// everyVoteClient returns the same confidential poll from each vote operation.
type everyVoteClient struct{ onePollClient }

func (c everyVoteClient) CreatePoll(ctx context.Context, _ *itx.CreatePollRequest) (*itx.PollResponse, error) {
	return c.GetPoll(ctx, "vote-1")
}

func (c everyVoteClient) UpdatePoll(ctx context.Context, _ string, _ *itx.UpdatePollRequest) (*itx.PollResponse, error) {
	return c.GetPoll(ctx, "vote-1")
}

func (c everyVoteClient) ExtendPoll(ctx context.Context, _ string, _ *itx.ExtendPollRequest) (*itx.PollResponse, error) {
	return c.GetPoll(ctx, "vote-1")
}

func (c everyVoteClient) EndPoll(ctx context.Context, _ string) (*itx.PollResponse, error) {
	return c.GetPoll(ctx, "vote-1")
}

func TestVoteWrites_OmitProjectNameWithoutAccess(t *testing.T) {
	votes := service.NewVoteService(nil, everyVoteClient{onePollClient{projectUID: "confidential"}}, idmapper.NewNoOpMapper(),
		slog.New(slog.NewTextHandler(io.Discard, nil)), service.WithProjectAccess(aliceOnConfidential{}))
	api := NewVotingAPI(votes, nil)
	ctx := context.WithValue(context.Background(), constants.PrincipalContextID, "bob")

	for name, call := range map[string]func() (*votesvc.VoteResult, error){
		"create": func() (*votesvc.VoteResult, error) { return api.CreateVote(ctx, &votesvc.CreateVotePayload{}) },
		"update": func() (*votesvc.VoteResult, error) {
			return api.UpdateVote(ctx, &votesvc.UpdateVotePayload{UID: "vote-1"})
		},
		"extend": func() (*votesvc.VoteResult, error) {
			return api.ExtendVote(ctx, &votesvc.ExtendVotePayload{UID: "vote-1"})
		},
		"end": func() (*votesvc.VoteResult, error) { return api.EndVote(ctx, &votesvc.EndVotePayload{UID: "vote-1"}) },
	} {
		t.Run(name, func(t *testing.T) {
			got, err := call()

			require.NoError(t, err)
			assert.Nil(t, got.ProjectName)
		})
	}
}
