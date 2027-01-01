// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package service

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/linuxfoundation/lfx-v2-voting-service/internal/domain"
	"github.com/linuxfoundation/lfx-v2-voting-service/pkg/constants"
	"github.com/linuxfoundation/lfx-v2-voting-service/pkg/models/itx"
)

// WithProjectAccess sets the check that decides whether a vote result may name
// its project. Without one, no vote result names it.
func WithProjectAccess(checker domain.ProjectAccessChecker) VoteServiceOption {
	return func(s *VoteService) {
		s.projectAccess = checker
	}
}

// WithBallotProjectAccess sets the check that decides whether a vote link ballot
// may name the vote's project, and the reader that resolves the link holder's
// username. Without a checker, no ballot names it.
func WithBallotProjectAccess(checker domain.ProjectAccessChecker, users domain.UserReader) VoteResponseServiceOption {
	return func(s *VoteResponseService) {
		s.projectAccess = checker
		s.users = users
	}
}

// ballotAccessBudget bounds every lookup that decides whether a ballot may name
// its project, so that a slow dependency omits the slug instead of holding the
// ballot past the server's write timeout.
const ballotAccessBudget = 3 * time.Second

// CanViewProject reports whether the request's principal can read the project.
// It fails closed.
func (s *VoteService) CanViewProject(ctx context.Context, projectUID string) bool {
	principal, _ := ctx.Value(constants.PrincipalContextID).(string)
	allowed, err := canViewProject(ctx, s.projectAccess, principal, projectUID)
	if err != nil {
		logAccessError(ctx, s.logger, err, projectUID)
	}
	return allowed
}

// linkHolderCanViewProject reports whether the link holder can read the project.
// The link routes are anonymous, so the holder is the ballot's recipient. A
// public project needs no lookup; otherwise the recipient's email is resolved to
// a username. It fails closed, and stops at the first failed call.
func (s *VoteResponseService) linkHolderCanViewProject(ctx context.Context, ballot *itx.VoteResponse, projectUID string) bool {
	ctx, cancel := context.WithTimeout(ctx, ballotAccessBudget)
	defer cancel()

	public, err := canViewProject(ctx, s.projectAccess, "", projectUID)
	if err != nil {
		logAccessError(ctx, s.logger, err, projectUID)
		return false
	}
	if public {
		return true
	}
	if s.users == nil || ballot.UserEmail == "" {
		return false
	}
	username, err := s.users.UsernameByEmail(ctx, ballot.UserEmail)
	if err != nil {
		if !errors.Is(err, domain.ErrUserNotFound) {
			s.logger.WarnContext(ctx, "Failed to resolve link holder username, omitting project slug", "error", err)
		}
		return false
	}
	allowed, err := canViewProject(ctx, s.projectAccess, username, projectUID)
	if err != nil {
		logAccessError(ctx, s.logger, err, projectUID)
	}
	return allowed
}

// canViewProject is false without a checker or when the check fails.
func canViewProject(ctx context.Context, checker domain.ProjectAccessChecker, username, projectUID string) (bool, error) {
	if checker == nil {
		return false, nil
	}
	allowed, err := checker.CanViewProject(ctx, username, projectUID)
	return allowed && err == nil, err
}

func logAccessError(ctx context.Context, logger *slog.Logger, err error, projectUID string) {
	logger.ErrorContext(ctx, "Project access check failed, omitting project name",
		"error", err,
		"project_uid", projectUID,
	)
}
