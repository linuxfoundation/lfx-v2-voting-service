// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

// Run `make generate` (or `go generate ./api/...`) after editing any file in this
// package to regenerate the code in gen/. Before the first run, execute
// `make deps` to install the goa CLI at the exact version pinned in go.mod —
// the //go:generate directive below does NOT install goa automatically.
//
//go:generate make -C ../../../.. generate

package design

import (
	. "goa.design/goa/v3/dsl" //nolint:staticcheck // Goa DSL convention requires dot imports
)

// JWTAuth defines JWT security for the API
var JWTAuth = JWTSecurity("jwt", func() {
	Description("Heimdall JWT authorization")
	Scope("read:projects", "Read project data")
	Scope("manage:projects", "Manage projects")
	Scope("manage:voting", "Manage voting")
})

var _ = API("lfx-v2-voting-service", func() {
	Title("LFX V2 - Voting Service")
	Description("Proxy service for ITX voting system")
	Version("1.0")

	Server("voting-api", func() {
		Host("localhost", func() {
			URI("http://localhost:8080")
		})
	})
})

var _ = Service("vote", func() {
	Description("Vote service that proxies to ITX voting API")

	Security(JWTAuth)

	// Common error responses
	Error("BadRequest", BadRequestError, "Bad request")
	Error("Unauthorized", UnauthorizedError, "Unauthorized")
	Error("Forbidden", ForbiddenError, "Forbidden")
	Error("NotFound", NotFoundError, "Not found")
	Error("Conflict", ConflictError, "Conflict")
	Error("InternalServerError", InternalServerError, "Internal server error")
	Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

	Method("create_vote", func() {
		Description("Create a new vote (proxies to ITX POST /voting/poll)")

		Security(JWTAuth, func() {
			Scope("manage:projects")
			Scope("manage:voting")
		})

		Payload(func() {
			BearerTokenAttribute()
			VoteNameAttribute()
			VoteDescriptionAttribute()
			EndTimeAttribute()
			EndTimeTimezoneAttribute("Required. ITX honors `end_time` exactly as sent in this timezone.")
			ProjectUIDAttribute()
			CommitteeUIDAttribute()
			CommitteeUIDsAttribute()
			CommitteeFiltersAttribute()
			PollQuestionsAttribute()
			PollCommentPromptsAttribute()
			PseudoAnonymityAttribute()
			PollTypeAttribute(true)
			NumWinnersAttribute()
			AllowAbstainAttribute()
			AllowVoteChangeAttribute()
			QuorumPercentageAttribute()
			WinningThresholdPercentageAttribute()

			Required("name", "description", "end_time", "end_time_timezone", "project_uid", "committee_uid", "poll_questions")
		})

		Result(VoteResult)

		HTTP(func() {
			POST("/votes")

			Response(StatusCreated)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("Conflict", StatusConflict)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("get_vote", func() {
		Description("Get vote details (proxies to ITX GET /voting/poll/{poll_id})")

		Security(JWTAuth, func() {
			Scope("manage:projects")
			Scope("manage:voting")
		})

		Payload(func() {
			BearerTokenAttribute()
			VoteIDAttribute()

			Required("uid")
		})

		Result(func() {
			Attribute("vote", VoteResult)
			EtagAttribute()
			Required("vote")
		})

		HTTP(func() {
			GET("/votes/{uid}")
			Response(StatusOK, func() {
				Body("vote")
				Header("etag:ETag")
			})
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("update_vote", func() {
		Description("Update vote (proxies to ITX PUT /voting/poll/{poll_id}). Only allowed when status is 'disabled'. " +
			"Send the ETag returned by GET /votes/{uid} as If-Match to reject the update with 412 if the vote changed since " +
			"it was read; without If-Match the update is applied unconditionally. " +
			"Update semantics (PUT, PATCH, ETag): this is a full replacement at the V2 boundary, with documented exceptions for " +
			"optional fields that are omitted. The service builds a complete ITX update from the payload, so uid, name, description, " +
			"end_time, end_time_timezone and poll_questions are required and the question list is replaced as sent; project_uid is " +
			"also needed in practice (an empty value is rejected with 400). pseudo_anonymity and allow_abstain are always sent, so " +
			"an omitted value is sent as false rather than preserved. committee_uid is always sent: when omitted or empty ITX " +
			"receives an empty committee_id. committee_uids, committee_filters and poll_comment_prompts are left out of the ITX " +
			"request when omitted or empty. " +
			"Omitted optional fields, as ITX applies them: quorum_percentage and winning_threshold_percentage are cleared " +
			"(ITX keeps them only for a majority vote, so resend both on every majority update); poll_type is preserved, and an " +
			"explicit value replaces it (an explicitly empty or unknown poll_type is rejected with 400); allow_vote_change is " +
			"preserved, and an explicit true or false replaces it; num_winners is preserved when the stored type is meek_stv, " +
			"and an explicit value (2 to 50) replaces it, while a change from another type to meek_stv with no count uses two " +
			"winners and a non-meek_stv type does not retain a previous count. These ITX-side rules are documented in the " +
			"service's contract notes and cannot be confirmed from this service, which only omits the field; ITX owns the " +
			"effect on the stored record for any field not listed here. " +
			"If-Match is optional and is forwarded verbatim to ITX, which does the comparison: a stale value returns 412, " +
			"a malformed value returns whatever ITX answers (400 when ITX reports a validation error), and a missing value " +
			"returns no error (the update is applied unconditionally; this endpoint never returns 428). " +
			"See https://github.com/linuxfoundation/lfx-skills/blob/main/skills/lfx-platform-architecture/references/update-semantics-policy.md")

		Security(JWTAuth, func() {
			Scope("manage:projects")
			Scope("manage:voting")
		})

		Error("PreconditionFailed", PreconditionFailedError, "Precondition failed")

		Payload(func() {
			BearerTokenAttribute()
			IfMatchAttribute()
			VoteIDAttribute()
			VoteNameAttribute()
			VoteDescriptionAttribute()
			EndTimeAttribute()
			EndTimeTimezoneAttribute("Required. ITX honors `end_time` exactly as sent in this timezone.")
			ProjectUIDAttribute()
			CommitteeUIDAttribute()
			CommitteeUIDsAttribute()
			CommitteeFiltersAttribute()
			PollQuestionsAttribute()
			PollCommentPromptsAttribute()
			PseudoAnonymityAttribute()
			PollTypeAttribute(false)
			NumWinnersAttribute()
			AllowAbstainAttribute()
			AllowVoteChangeAttribute()
			QuorumPercentageAttribute()
			WinningThresholdPercentageAttribute()

			Required("uid", "name", "description", "end_time", "end_time_timezone", "poll_questions")
		})

		Result(VoteResult)

		HTTP(func() {
			PUT("/votes/{uid}")
			Header("if_match:If-Match")
			Response(StatusOK)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("PreconditionFailed", StatusPreconditionFailed)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("delete_vote", func() {
		Description("Delete or cancel a vote (proxies to ITX DELETE /voting/poll/{poll_id}). A disabled (draft) vote is deleted. An active vote is cancelled: the vote and its responses are permanently removed, and recipients receive a cancellation notice; response cleanup runs asynchronously. Ended votes, whether closed early, closed automatically or past end_time, cannot be deleted; ITX returns 400 'ended polls cannot be deleted'. Requires writer on the vote.")

		Security(JWTAuth, func() {
			Scope("manage:projects")
			Scope("manage:voting")
		})

		Payload(func() {
			BearerTokenAttribute()
			VoteIDAttribute()

			Required("uid")
		})

		HTTP(func() {
			DELETE("/votes/{uid}")
			Response(StatusNoContent)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("extend_vote", func() {
		Description("Extend a vote's end time (proxies to ITX POST /voting/poll/{poll_id}/extend)")

		Security(JWTAuth, func() {
			Scope("manage:projects")
			Scope("manage:voting")
		})

		Payload(func() {
			BearerTokenAttribute()
			VoteIDAttribute()
			EndTimeAttribute()
			EndTimeTimezoneAttribute("Required. ITX honors `end_time` exactly as sent in this timezone.")

			Required("uid", "end_time", "end_time_timezone")
		})

		Result(VoteResult)

		HTTP(func() {
			POST("/votes/{uid}/extend")
			Response(StatusOK)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("end_vote", func() {
		Description("End an active vote immediately (proxies to ITX POST /voting/poll/{poll_id}/end). Idempotent for an already-ended vote; a disabled vote returns 409. Ending preserves the vote and its results; to cancel and remove an active vote use delete_vote.")

		Security(JWTAuth, func() {
			Scope("manage:projects")
			Scope("manage:voting")
		})

		Payload(func() {
			BearerTokenAttribute()
			VoteIDAttribute()

			Required("uid")
		})

		Result(VoteResult)

		HTTP(func() {
			POST("/votes/{uid}/end")
			Response(StatusOK)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("Conflict", StatusConflict)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("enable_vote", func() {
		Description("Enable a vote for voting (proxies to ITX PUT /voting/poll/{poll_id}/enable). " +
			"Update semantics (PUT, PATCH, ETag): this is a targeted action, not a representation update. It takes no request " +
			"body and returns 204 with no body. Its effect is a state transition: ITX moves the vote from disabled to active and " +
			"sends the ballot emails to all recipients, and the vote's revision advances (a client holding an earlier ETag gets 412 " +
			"on its next update). No other field of the vote is changed by the caller. If-Match is not applicable: the endpoint " +
			"neither reads nor forwards one, so it never returns 412 or 428 for a stale or missing value. " +
			"See https://github.com/linuxfoundation/lfx-skills/blob/main/skills/lfx-platform-architecture/references/update-semantics-policy.md")

		Security(JWTAuth, func() {
			Scope("manage:projects")
			Scope("manage:voting")
		})

		Payload(func() {
			BearerTokenAttribute()
			VoteIDAttribute()

			Required("uid")
		})

		HTTP(func() {
			PUT("/votes/{uid}/enable")
			Response(StatusNoContent)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("bulk_resend_vote", func() {
		Description("Bulk resend vote email to select recipients (proxies to ITX POST /voting/poll/{poll_id}/bulk_resend)")

		Security(JWTAuth, func() {
			Scope("manage:projects")
			Scope("manage:voting")
		})

		Payload(func() {
			BearerTokenAttribute()
			VoteIDAttribute()
			Attribute("recipient_ids", ArrayOf(String), "Vote response (ballot) IDs to resend the vote email to", func() {
				Example([]string{"cba14f40-1636-11ec-9621-0242ac130002", "cba14f40-1636-11ec-9621-0242ac130003"})
			})

			Attribute("personalized_links", Boolean, "When true, each recipient's email links to a personal "+
				"HMAC-signed URL that lets them submit or update their vote response without logging in. "+
				"When false or omitted, recipients receive the standard vote link.", func() {
				Default(false)
			})

			Required("uid", "recipient_ids")
		})

		HTTP(func() {
			POST("/votes/{uid}/bulk_resend")
			Response(StatusNoContent)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("get_vote_results", func() {
		Description("Get vote results (proxies to ITX GET /voting/poll/{poll_id}/results)")

		Security(JWTAuth, func() {
			Scope("manage:projects")
			Scope("manage:voting")
		})

		Payload(func() {
			BearerTokenAttribute()
			VoteIDAttribute()

			Required("uid")
		})

		Result(VoteResultsResult)

		HTTP(func() {
			GET("/votes/{uid}/results")
			Response(StatusOK)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	// Vote Response Methods (ballot submission)

	Method("create_vote_response", func() {
		Description("Submit a vote response (proxies to ITX POST /voting/vote)")

		Security(JWTAuth, func() {
			Scope("manage:projects")
			Scope("manage:voting")
		})

		Payload(func() {
			BearerTokenAttribute()

			Attribute("vote_response_uid", String, "Vote response identifier", func() {
				Format(FormatUUID)
				Example("b03cdbaf-53b1-4d47-bc04-dd7e459dd309")
			})

			Attribute("vote_uid", String, "Vote/poll identifier this response belongs to", func() {
				Format(FormatUUID)
				Example("a02bdbaf-53b1-4d47-bc04-dd7e459dd308")
			})

			VoteResponseBallotAttributes(createCommentNote)

			Required("vote_response_uid", "vote_uid", "abstain")
		})

		HTTP(func() {
			POST("/vote_responses")
			Response(StatusNoContent)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("get_vote_response", func() {
		Description("Get vote response details (proxies to ITX GET /voting/vote/{vote_id})")

		Security(JWTAuth, func() {
			Scope("manage:projects")
			Scope("manage:voting")
		})

		Payload(func() {
			BearerTokenAttribute()

			Attribute("vote_response_uid", String, "Vote response identifier", func() {
				Format(FormatUUID)
				Example("b03cdbaf-53b1-4d47-bc04-dd7e459dd309")
			})

			Required("vote_response_uid")
		})

		Result(func() {
			Attribute("vote_response", VoteResponseResult)
			EtagAttribute()
			Required("vote_response")
		})

		HTTP(func() {
			GET("/vote_responses/{vote_response_uid}")
			Response(StatusOK, func() {
				Body("vote_response")
				Header("etag:ETag")
			})
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("update_vote_response", func() {
		Description("Update vote response (proxies to ITX PUT /voting/vote/{vote_id}). " +
			"Returns 409 when the vote does not allow changing a submitted ballot. " +
			"Send the ETag returned by GET /vote_responses/{vote_response_uid} as If-Match to reject the change with 412 " +
			"if the ballot changed since it was read; without If-Match the change is applied unconditionally. " +
			"Update semantics (PUT, PATCH, ETag): this is mixed, not a pure replace or merge. abstain is required. " +
			"user_vote_content is optional but always sent: the submitted answers are replaced as sent, and an omitted " +
			"user_vote_content is forwarded as an empty array rather than preserving the earlier answers. " +
			"comment_responses is merged per field: omitting it preserves the ballot's existing comments, and including it " +
			"(even as an empty array) validates and replaces them. " +
			"If-Match is optional and is forwarded verbatim to ITX, which does the comparison: a stale value returns 412, " +
			"a malformed value returns whatever ITX answers (400 when ITX reports a validation error), and a missing value " +
			"returns no error (the change is applied unconditionally; this endpoint never returns 428). " +
			"See https://github.com/linuxfoundation/lfx-skills/blob/main/skills/lfx-platform-architecture/references/update-semantics-policy.md")

		Security(JWTAuth, func() {
			Scope("manage:projects")
			Scope("manage:voting")
		})

		Error("PreconditionFailed", PreconditionFailedError, "Precondition failed")

		Payload(func() {
			BearerTokenAttribute()
			IfMatchAttribute()

			Attribute("vote_response_uid", String, "Vote response identifier", func() {
				Format(FormatUUID)
				Example("b03cdbaf-53b1-4d47-bc04-dd7e459dd309")
			})

			VoteResponseBallotAttributes(updateCommentNote)

			Required("vote_response_uid", "abstain")
		})

		HTTP(func() {
			PUT("/vote_responses/{vote_response_uid}")
			Header("if_match:If-Match")
			Response(StatusNoContent)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("Conflict", StatusConflict)
			Response("PreconditionFailed", StatusPreconditionFailed)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	// Personalized vote link methods. Heimdall admits these anonymously; the
	// HMAC-signed vote_token is the only authorization and identifies the ballot.

	Method("create_vote_response_by_link", func() {
		Description("Submit a vote response using a personalized vote link token, without logging in " +
			"(proxies to ITX POST /voting/vote). The ballot is identified only by the token. " +
			"External callers send no Authorization header: the gateway (Heimdall) admits the request " +
			"anonymously and supplies the JWT shown in this spec's security requirement.")

		// Heimdall admits this route anonymously and still mints its JWT (principal
		// "_anonymous"); JWTAuth only proves the request came through the gateway. No
		// scopes apply. The vote_token is the only authorization.
		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VoteLinkTokenAttribute()
			VoteResponseBallotAttributes(createCommentNote)
			Required("vote_token", "abstain")
		})

		HTTP(func() {
			POST("/vote_links/responses")
			Response(StatusNoContent)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("Conflict", StatusConflict)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("update_vote_response_by_link", func() {
		Description("Update a vote response using a personalized vote link token, without logging in " +
			"(proxies to ITX PUT /voting/vote/{vote_id}). The ballot is identified only by the token. " +
			"External callers send no Authorization header: the gateway (Heimdall) admits the request " +
			"anonymously and supplies the JWT shown in this spec's security requirement. " +
			"Omitting comment_responses preserves existing comments; including it (even empty) replaces them. " +
			"Returns 409 when the vote does not allow changing a submitted ballot. " +
			"Update semantics (PUT, PATCH, ETag): same mixed semantics as PUT /vote_responses/{vote_response_uid}. " +
			"abstain is required. user_vote_content is optional but always sent: the submitted answers are replaced as sent, and " +
			"an omitted user_vote_content is forwarded as an empty array rather than preserving the earlier answers. " +
			"comment_responses is merged per field (omitted preserves existing comments, " +
			"included even as an empty array replaces them). " +
			"If-Match is not supported: this endpoint declares no If-Match header and sends none to ITX, so the change is " +
			"always applied unconditionally and it never returns 412 or 428. " +
			"See https://github.com/linuxfoundation/lfx-skills/blob/main/skills/lfx-platform-architecture/references/update-semantics-policy.md")

		// Heimdall admits this route anonymously and still mints its JWT (principal
		// "_anonymous"); JWTAuth only proves the request came through the gateway. No
		// scopes apply. The vote_token is the only authorization.
		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VoteLinkTokenAttribute()
			VoteResponseBallotAttributes(updateCommentNote)
			Required("vote_token", "abstain")
		})

		HTTP(func() {
			PUT("/vote_links/responses")
			Response(StatusNoContent)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("Conflict", StatusConflict)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("get_vote_ballot_by_link", func() {
		Description("Get the vote's questions and the link holder's own ballot using a personalized vote " +
			"link token, without logging in. The vote and ballot are identified only by the token. " +
			"External callers send no Authorization header: the gateway (Heimdall) admits the request " +
			"anonymously and supplies the JWT shown in this spec's security requirement.")

		// Heimdall admits this route anonymously and still mints its JWT (principal
		// "_anonymous"); JWTAuth only proves the request came through the gateway. No
		// scopes apply. The vote_token is the only authorization.
		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VoteLinkTokenAttribute()
			Required("vote_token")
		})

		Result(VoteLinkBallotResult)

		HTTP(func() {
			POST("/vote_links/ballot")
			Response(StatusOK)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("resend_vote_response", func() {
		Description("Resend vote email (proxies to ITX POST /voting/vote/{vote_id}/resend)")

		Security(JWTAuth, func() {
			Scope("manage:projects")
			Scope("manage:voting")
		})

		Payload(func() {
			BearerTokenAttribute()

			Attribute("vote_response_uid", String, "Vote response identifier", func() {
				Format(FormatUUID)
				Example("b03cdbaf-53b1-4d47-bc04-dd7e459dd309")
			})

			Required("vote_response_uid")
		})

		HTTP(func() {
			POST("/vote_responses/{vote_response_uid}/resend")
			Response(StatusNoContent)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})
})

// Serve OpenAPI spec files for API documentation
var _ = Service("openapi", func() {
	Files("/_voting/openapi.json", "gen/http/openapi.json", func() {
		Meta("swagger:generate", "false")
	})
	Files("/_voting/openapi.yaml", "gen/http/openapi.yaml", func() {
		Meta("swagger:generate", "false")
	})
	Files("/_voting/openapi3.json", "gen/http/openapi3.json", func() {
		Meta("swagger:generate", "false")
	})
	Files("/_voting/openapi3.yaml", "gen/http/openapi3.yaml", func() {
		Meta("swagger:generate", "false")
	})
})
