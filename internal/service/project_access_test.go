// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/linuxfoundation/lfx-v2-voting-service/internal/domain"
	"github.com/linuxfoundation/lfx-v2-voting-service/pkg/models/itx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// grantChecker allows the listed "username/projectUID" pairs; the empty
// username stands for a public project.
type grantChecker struct {
	grants map[string]bool
	err    error
}

func (c grantChecker) CanViewProject(_ context.Context, username, projectUID string) (bool, error) {
	return c.grants[username+"/"+projectUID] || c.grants["/"+projectUID], c.err
}

type emailUsers struct {
	byEmail map[string]string
	lookups int
}

func (u *emailUsers) UsernameByEmail(_ context.Context, email string) (string, error) {
	u.lookups++
	if username, ok := u.byEmail[email]; ok {
		return username, nil
	}
	return "", domain.ErrUserNotFound
}

func TestCanViewProject(t *testing.T) {
	grants := map[string]bool{"alice/confidential": true, "/public": true}

	for name, tc := range map[string]struct {
		checker domain.ProjectAccessChecker
		user    string
		project string
		want    bool
	}{
		"no grant":     {checker: grantChecker{grants: grants}, user: "bob", project: "confidential"},
		"grant":        {checker: grantChecker{grants: grants}, user: "alice", project: "confidential", want: true},
		"public":       {checker: grantChecker{grants: grants}, user: "bob", project: "public", want: true},
		"failed check": {checker: grantChecker{grants: grants, err: errors.New("down")}, user: "alice", project: "confidential"},
		"no checker":   {user: "alice", project: "public"},
	} {
		t.Run(name, func(t *testing.T) {
			svc := NewVoteService(nil, nil, identityIDMapper{}, discardLogger(), WithProjectAccess(tc.checker))

			assert.Equal(t, tc.want, svc.CanViewProject(ctxWithPrincipal(tc.user), tc.project))
		})
	}
}

func TestGetBallotByLink_ProjectSlugAccess(t *testing.T) {
	grants := map[string]bool{"alice/confidential": true, "/public": true}

	for name, tc := range map[string]struct {
		project     string
		email       string
		want        string
		wantLookups int
	}{
		"recipient without a grant":  {project: "confidential", email: "bob@example.com", wantLookups: 1},
		"recipient without an LFID":  {project: "confidential", email: "guest@example.com", wantLookups: 1},
		"recipient with a grant":     {project: "confidential", email: "alice@example.com", want: "slug", wantLookups: 1},
		"public project, no lookups": {project: "public", email: "bob@example.com", want: "slug"},
	} {
		t.Run(name, func(t *testing.T) {
			users := &emailUsers{byEmail: map[string]string{"alice@example.com": "alice", "bob@example.com": "bob"}}
			votes := &ballotVoteClient{ballot: &itx.VoteResponse{VoteID: "ballot-1", PollID: "vote-1", UserEmail: tc.email}}
			poll := &itx.PollResponse{PollID: "vote-1", ProjectID: tc.project, ProjectName: "slug"}
			svc := NewVoteResponseService(nil, votes, identityIDMapper{}, discardLogger(),
				WithVoteLinkVerifier(fakeLinkSigner{}), WithPollReader(&ballotPollReader{poll: poll}),
				WithBallotProjectAccess(grantChecker{grants: grants}, users))

			got, err := svc.GetBallotByLink(context.Background(), "tok:vote-1:ballot-1")

			require.NoError(t, err)
			assert.Equal(t, tc.want, got.Poll.ProjectName)
			assert.Equal(t, tc.project, got.ProjectUID)
			assert.Equal(t, tc.wantLookups, users.lookups)
			assert.Equal(t, "slug", poll.ProjectName, "the poll read from ITX must not be modified")
		})
	}
}

// blockingChecker never answers; it reports how often it was asked.
type blockingChecker struct{ calls int }

func (c *blockingChecker) CanViewProject(ctx context.Context, _, _ string) (bool, error) {
	c.calls++
	<-ctx.Done()
	return false, ctx.Err()
}

func TestGetBallotByLink_FailedAccessCheckStopsAndOmitsSlug(t *testing.T) {
	users := &emailUsers{byEmail: map[string]string{"alice@example.com": "alice"}}
	checker := &blockingChecker{}
	votes := &ballotVoteClient{ballot: &itx.VoteResponse{VoteID: "ballot-1", PollID: "vote-1", UserEmail: "alice@example.com"}}
	poll := &itx.PollResponse{PollID: "vote-1", ProjectID: "confidential", ProjectName: "slug"}
	svc := NewVoteResponseService(nil, votes, identityIDMapper{}, discardLogger(),
		WithVoteLinkVerifier(fakeLinkSigner{}), WithPollReader(&ballotPollReader{poll: poll}),
		WithBallotProjectAccess(checker, users))

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	got, err := svc.GetBallotByLink(ctx, "tok:vote-1:ballot-1")

	require.NoError(t, err)
	assert.Empty(t, got.Poll.ProjectName)
	assert.Equal(t, 1, checker.calls)
	assert.Zero(t, users.lookups)
}
