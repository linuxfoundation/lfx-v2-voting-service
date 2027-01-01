// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package domain

import "context"

// ProjectAccessChecker reports whether a user can read a project.
type ProjectAccessChecker interface {
	// CanViewProject reports whether username holds the viewer relation on the
	// project. An empty username is checked as the anonymous user, which matches
	// public projects only.
	CanViewProject(ctx context.Context, username, projectUID string) (bool, error)
}
