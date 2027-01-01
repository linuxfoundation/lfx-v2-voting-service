// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package nats

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/linuxfoundation/lfx-v2-voting-service/internal/domain"
	votingconstants "github.com/linuxfoundation/lfx-v2-voting-service/pkg/constants"
)

const (
	accessCheckTimeout = 3 * time.Second
	// anonymousUser is the FGA user that only matches public (user:*) grants.
	anonymousUser = "_anonymous"
)

// NATSProjectAccessChecker checks project access through the fga-sync access
// check subject.
type NATSProjectAccessChecker struct {
	nc Requester
}

// NewProjectAccessChecker creates a NATS-based project access checker.
func NewProjectAccessChecker(nc Requester) *NATSProjectAccessChecker {
	return &NATSProjectAccessChecker{nc: nc}
}

// CanViewProject sends one "object#relation@user" check and reads back
// "{line}\t{true|false}".
func (c *NATSProjectAccessChecker) CanViewProject(ctx context.Context, username, projectUID string) (bool, error) {
	// A UID carrying a separator would change what is being checked.
	if projectUID == "" || strings.ContainsAny(projectUID, "#@: \t\r\n\f") {
		return false, nil
	}
	if username == "" {
		username = anonymousUser
	}
	line := fmt.Sprintf("project:%s#viewer@user:%s", projectUID, username)

	reqCtx, cancel := context.WithTimeout(ctx, accessCheckTimeout)
	defer cancel()

	msg, err := c.nc.RequestWithContext(reqCtx, votingconstants.AccessCheckSubject, []byte(line))
	if err != nil {
		return false, fmt.Errorf("access check request: %w", err)
	}

	got, allowed, found := strings.Cut(strings.TrimSpace(string(msg.Data)), "\t")
	if !found || got != line {
		// fga-sync reports failures as a plain-text reply.
		return false, errors.New("access check returned an error reply")
	}
	return allowed == "true", nil
}

var _ domain.ProjectAccessChecker = (*NATSProjectAccessChecker)(nil)
