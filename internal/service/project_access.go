// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package service

import (
	"context"
	"errors"
	"log/slog"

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

// CanViewProject reports whether the request's principal can read the project.
// It fails closed.
func (s *VoteService) CanViewProject(ctx context.Context, projectUID string) bool {
	principal, _ := ctx.Value(constants.PrincipalContextID).(string)
	return canViewProject(ctx, s.projectAccess, s.logger, principal, projectUID)
}

// linkHolderCanViewProject reports whether the link holder can read the project.
// The link routes are anonymous, so the holder is the ballot's recipient. A
// public project needs no lookup; otherwise the recipient's email is resolved to
// a username. It fails closed.
func (s *VoteResponseService) linkHolderCanViewProject(ctx context.Context, ballot *itx.VoteResponse, projectUID string) bool {
	if canViewProject(ctx, s.projectAccess, s.logger, "", projectUID) {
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
	return canViewProject(ctx, s.projectAccess, s.logger, username, projectUID)
}

func canViewProject(ctx context.Context, checker domain.ProjectAccessChecker, logger *slog.Logger, username, projectUID string) bool {
	if checker == nil {
		return false
	}
	allowed, err := checker.CanViewProject(ctx, username, projectUID)
	if err != nil {
		logger.ErrorContext(ctx, "Project access check failed, omitting project name",
			"error", err,
			"project_uid", projectUID,
		)
		return false
	}
	return allowed
}
