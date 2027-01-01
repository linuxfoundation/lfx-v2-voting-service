// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package nats

import (
	"context"
	"errors"
	"testing"

	natsgo "github.com/nats-io/nats.go"
	"github.com/stretchr/testify/assert"
)

type accessRequester struct {
	reply   string
	err     error
	subject string
	sent    string
}

func (r *accessRequester) RequestWithContext(_ context.Context, subject string, data []byte) (*natsgo.Msg, error) {
	r.subject, r.sent = subject, string(data)
	if r.err != nil {
		return nil, r.err
	}
	return &natsgo.Msg{Data: []byte(r.reply)}, nil
}

func TestCanViewProject(t *testing.T) {
	const line = "project:p1#viewer@user:alice"

	for name, tc := range map[string]struct {
		requester accessRequester
		want      bool
		wantErr   bool
	}{
		"allowed":           {requester: accessRequester{reply: line + "\ttrue"}, want: true},
		"denied":            {requester: accessRequester{reply: line + "\tfalse"}},
		"request error":     {requester: accessRequester{err: errors.New("no responders")}, wantErr: true},
		"error reply":       {requester: accessRequester{reply: "failed to check relationship"}, wantErr: true},
		"reply for another": {requester: accessRequester{reply: "project:p2#viewer@user:alice\ttrue"}, wantErr: true},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := NewProjectAccessChecker(&tc.requester).CanViewProject(context.Background(), "alice", "p1")

			assert.Equal(t, tc.want, got)
			assert.Equal(t, tc.wantErr, err != nil)
			assert.Equal(t, "lfx.access_check.request", tc.requester.subject)
			assert.Equal(t, line, tc.requester.sent)
		})
	}
}

func TestCanViewProject_emptyUsernameIsAnonymous(t *testing.T) {
	requester := &accessRequester{reply: "project:p1#viewer@user:_anonymous\ttrue"}

	got, err := NewProjectAccessChecker(requester).CanViewProject(context.Background(), "", "p1")

	assert.NoError(t, err)
	assert.True(t, got)
}

func TestCanViewProject_unsafeUIDSendsNothing(t *testing.T) {
	for _, uid := range []string{"", "p1#writer", "p1\nproject:p2"} {
		requester := &accessRequester{}

		got, err := NewProjectAccessChecker(requester).CanViewProject(context.Background(), "alice", uid)

		assert.NoError(t, err)
		assert.False(t, got)
		assert.Empty(t, requester.subject)
	}
}
