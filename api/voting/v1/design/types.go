// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package design

import (
	. "goa.design/goa/v3/dsl" //nolint:staticcheck // Goa DSL convention requires dot imports
)

//
// Reusable Attribute Functions
//

// BearerTokenAttribute is a reusable token attribute for JWT authentication.
func BearerTokenAttribute() {
	Token("token", String, "JWT token", func() {
		Example("eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...")
	})
}

// EtagAttribute is a reusable ETag header attribute (for responses).
func EtagAttribute() {
	Attribute("etag", String, "ETag header value", func() {
		Example("123")
	})
}

// IfMatchAttribute is a reusable If-Match header attribute (for conditional requests).
func IfMatchAttribute() {
	Attribute("if_match", String, "If-Match header value for conditional requests", func() {
		Example("123")
	})
}

// VoteLinkTokenAttribute is the DSL attribute for the HMAC-signed token from a personalized vote link.
func VoteLinkTokenAttribute() {
	Attribute("vote_token", String, "Signed token from the personalized vote link (the vote_token in the "+
		"emailed URL's fragment). Identifies the ballot; treat it as a credential and never log it.", func() {
		MinLength(1)
		MaxLength(1024)
		Example("v1.k2026a.eyJ2IjoiOGYzYzJhMWUtNGI1ZC00ZTZmLTlhN2ItMWMyZDNlNGY1YTZiIiwiciI6ImNiYTE0ZjQwLTE2MzYtMTFlYy05NjIxLTAyNDJhYzEzMDAwMiIsImlhdCI6MTc5MzIzMjAwMH0.vY-4FhdIHtowj0UaclJQCHvcT86Fqs47AV_AQMMNKrU")
	})
}

// VoteResponseBallotAttributes is the DSL for the ballot fields shared by every vote response
// submit and update method. commentNote is appended to the comment_responses description to
// state the method's omission semantics (create vs. update differ).
func VoteResponseBallotAttributes(commentNote string) {
	Attribute("user_vote_content", ArrayOf(VoteAnswerInput), "Vote answers", func() {
		Example([]any{
			map[string]any{
				"question_id": "a02bdbaf-53b1-4d47-bc04-dd7e459dd308",
				"choice_ids":  []string{"b03cdbaf-53b1-4d47-bc04-dd7e459dd309"},
			},
		})
	})

	Attribute("abstain", Boolean, "Whether to abstain from voting", func() {
		Default(false)
	})

	Attribute("comment_responses", ArrayOf(CommentResponse), "The voter's free-text "+
		"responses to the poll's comment prompts. Allowed regardless of whether abstain is true — an "+
		"abstaining voter skips the ballot but may still comment. Each prompt_id must match one of the "+
		"poll's comment prompts and must not repeat; each comment_text is required (cannot be empty "+
		"after trimming) and is rejected with a 400 if longer than 5000 characters. "+commentNote, func() {
		Example([]any{
			map[string]any{
				"prompt_id":    "a02bdbaf-53b1-4d47-bc04-dd7e459dd308",
				"comment_text": "Because the incumbent has done great work this term.",
			},
		})
	})
}

// Comment-preservation notes passed to VoteResponseBallotAttributes.
const (
	createCommentNote = "Optional; only meaningful if the poll has poll_comment_prompts."
	updateCommentNote = "Omitting this field entirely preserves the vote's existing comments untouched; " +
		"including it (even as an empty array) validates and replaces them."
)

// VoteIDAttribute is the DSL attribute for vote ID (UUID).
func VoteIDAttribute() {
	Attribute("uid", String, "Vote UID", func() {
		Format(FormatUUID)
		Example("a02bdbaf-53b1-4d47-bc04-dd7e459dd308")
	})
}

// VoteNameAttribute is the DSL attribute for vote name.
func VoteNameAttribute() {
	Attribute("name", String, "Vote name", func() {
		Example("Q1 2026 Technical Steering Committee Election")
		MinLength(1)
		MaxLength(200) // matches the 200-rune service-level guard in vote_service.go
	})
}

// VoteDescriptionAttribute is the DSL attribute for vote description.
func VoteDescriptionAttribute() {
	Attribute("description", String, "Vote description", func() {
		Example("Vote for the TSC members for Q1 2026")
	})
}

// EndTimeAttribute is the DSL attribute for end time.
func EndTimeAttribute() {
	Attribute("end_time", String, "End time in RFC3339 format", func() {
		Format(FormatDateTime)
		Example("2026-02-15T23:59:59Z")
	})
}

// EndTimeTimezoneAttribute is the DSL attribute for the end time timezone.
// behaviorNote describes the field's semantics per call site; it differs per
// endpoint (requests: required, ITX honors end_time exactly as sent in this
// timezone; responses: absent when none is stored).
func EndTimeTimezoneAttribute(behaviorNote string) {
	Attribute("end_time_timezone", String, "IANA timezone name used to interpret end_time (e.g. \"America/New_York\"). "+behaviorNote, func() {
		Example("America/New_York")
		MinLength(1)
	})
}

// ProjectUIDAttribute is the DSL attribute for project UID.
func ProjectUIDAttribute() {
	Attribute("project_uid", String, "LFX Project UID", func() {
		Example("a09P000000DsCBuIRT")
	})
}

// CommitteeUIDAttribute is the DSL attribute for committee UID.
func CommitteeUIDAttribute() {
	Attribute("committee_uid", String, "LFX Committee UID", func() {
		Format(FormatUUID)
		Example("a02bdbaf-53b1-4d47-bc04-dd7e459dd308")
	})
}

// CommitteeFiltersAttribute is the DSL attribute for committee filters.
func CommitteeFiltersAttribute() {
	Attribute("committee_filters", ArrayOf(String, func() {
		Enum("Voting Rep", "Alternate Voting Rep", "Observer", "Emeritus")
	}), "Committee voting status filters", func() {
		Example([]string{"Voting Rep", "Alternate Voting Rep"})
	})
}

// PollQuestionsAttribute is the DSL attribute for poll questions.
func PollQuestionsAttribute() {
	Attribute("poll_questions", ArrayOf(PollQuestion), "Questions for the vote")
}

// PseudoAnonymityAttribute is the DSL attribute for pseudo-anonymity.
func PseudoAnonymityAttribute() {
	Attribute("pseudo_anonymity", Boolean, "Enable pseudo-anonymity", func() {
		Default(false)
	})
}

// PollTypeAttribute is the DSL attribute for poll type.
// withDefault enables the create-only default.
func PollTypeAttribute(withDefault bool) {
	Attribute("poll_type", String, "Type of poll", func() {
		Enum("generic", "condorcet_irv", "meek_stv", "instant_runoff_vote", "majority")
		if withDefault {
			Default("generic")
		}
	})
}

// NumWinnersAttribute is the DSL attribute for number of winners.
// Deliberately no Default: an omitted num_winners must stay omitted so
// non-STV poll types do not leak a fabricated winner count upstream to ITX.
// The service layer applies the meek_stv default (2) on create only.
func NumWinnersAttribute() {
	Attribute("num_winners", Int, "Number of winners. Sent upstream only when explicitly provided; meek_stv creates default to 2 when omitted. Updates leave omitted counts for ITX to resolve.", func() {
		Minimum(2)
		Maximum(50)
	})
}

// AllowAbstainAttribute is the DSL attribute for allow abstain.
func AllowAbstainAttribute() {
	Attribute("allow_abstain", Boolean, "Allow voters to abstain", func() {
		Default(false)
	})
}

// AllowVoteChangeAttribute is the DSL attribute for allowing voters to change a submitted ballot.
// Deliberately no Default: an omitted value must stay omitted so ITX applies its create
// default (true) and preserves the stored value on update instead of overwriting it.
func AllowVoteChangeAttribute() {
	Attribute("allow_vote_change", Boolean, "Allow voters to change a submitted ballot (choices, comments or abstention) "+
		"until the vote ends. Omitted on create means allowed; omitted on update preserves the stored value.")
}

// CommitteeUIDsAttribute is the DSL attribute for multiple committee UIDs.
func CommitteeUIDsAttribute() {
	Attribute("committee_uids", ArrayOf(String), "Multiple committee UIDs", func() {
		Example([]string{"a02bdbaf-53b1-4d47-bc04-dd7e459dd308", "b03cdbaf-53b1-4d47-bc04-dd7e459dd309"})
	})
}

// PollCommentPromptsAttribute is the DSL attribute for poll comment prompts.
// Uses the request-only type: prompt IDs are server-assigned and never
// accepted on create or update requests.
func PollCommentPromptsAttribute() {
	Attribute("poll_comment_prompts", ArrayOf(PollCommentPromptInput), "Comment prompts for the vote")
}

// QuorumPercentageAttribute is the DSL attribute for quorum percentage.
// ITX stores it only for majority votes and clears it on an update that omits it.
func QuorumPercentageAttribute() {
	Attribute("quorum_percentage", Int, "Quorum percentage required. Stored by ITX only for a majority vote, which requires 1–100. "+
		"An update that omits it clears the stored value, so resend it on every majority update.", func() {
		Minimum(0)
		Maximum(100)
		Example(50)
	})
}

// WinningThresholdPercentageAttribute is the DSL attribute for winning threshold percentage.
// ITX stores it only for majority votes and clears it on an update that omits it.
func WinningThresholdPercentageAttribute() {
	Attribute("winning_threshold_percentage", Int, "Winning threshold percentage. Stored by ITX only for a majority vote, which requires 1–100. "+
		"An update that omits it clears the stored value, so resend it on every majority update.", func() {
		Minimum(0)
		Maximum(100)
		Example(51)
	})
}

//
// Type Definitions
//

// VoteResult represents a created vote (maps to ITX PollService)
var VoteResult = Type("VoteResult", func() {
	Description("Vote details")

	Attribute("uid", String, "Vote identifier", func() {
		Format(FormatUUID)
		Example("a02bdbaf-53b1-4d47-bc04-dd7e459dd308")
	})

	Attribute("name", String, "Vote name")
	Attribute("description", String, "Vote description")
	Attribute("creation_time", String, "Creation time", func() {
		Format(FormatDateTime)
	})

	Attribute("last_modified_time", String, "Last modified time", func() {
		Format(FormatDateTime)
	})

	Attribute("end_time", String, "End time", func() {
		Format(FormatDateTime)
		Example("2026-02-15T23:59:59Z")
	})

	EndTimeTimezoneAttribute("Absent when no timezone is stored.")

	Attribute("early_end_time", String, "Actual close time when the poll ended before end_time, either manually or automatically after all voters responded. Absent when the poll closed on schedule or is still active. RFC3339.", func() {
		Format(FormatDateTime)
		Example("2026-02-10T14:32:11Z")
	})

	Attribute("status", String, "Vote status", func() {
		Enum("disabled", "active", "ended")
		Example("disabled")
	})

	Attribute("project_uid", String, "Project UID")
	Attribute("project_name", String, "Project slug as stored upstream. Absent when the caller cannot view the project.")
	Attribute("committee_uid", String, "Committee UID")
	Attribute("committee_name", String, "Committee name")
	Attribute("committee_filters", ArrayOf(String), "Committee voting status filters", func() {
		Example([]string{"Voting Rep", "Alternate Voting Rep"})
	})
	Attribute("committee_type", String, "Committee type")
	Attribute("committee_voting_status", Boolean, "Committee voting status")
	Attribute("pseudo_anonymity", Boolean, "Pseudo-anonymity enabled")
	Attribute("total_voting_request_invitations", Int, "Total invitations sent")
	Attribute("num_response_received", Int, "Responses received")
	Attribute("poll_questions", ArrayOf(PollQuestion), "Vote questions")
	Attribute("poll_comment_prompts", ArrayOf(PollCommentPrompt), "Comment prompts for the vote")
	Attribute("poll_type", String, "Poll type", func() {
		Enum("generic", "condorcet_irv", "meek_stv", "instant_runoff_vote", "majority")
		Default("generic")
	})
	Attribute("num_winners", Int, "Number of winners. Absent when no winner count is stored upstream.")
	Attribute("allow_abstain", Boolean, "Allow abstain")
	Attribute("allow_vote_change", Boolean, "Whether voters may change a submitted ballot until the vote ends. "+
		"Votes created before this setting existed report true.", func() {
		Example(false)
	})
	Attribute("quorum_percentage", Int, "Quorum percentage set for a majority vote. Absent when none is stored.", func() {
		Example(50)
	})
	Attribute("winning_threshold_percentage", Int, "Winning threshold percentage set for a majority vote. Absent when none is stored.", func() {
		Example(51)
	})
	Attribute("created_by", VoteCreator, "Who created the vote. Absent when no creator is recorded.")

	Required("uid", "name", "description", "status", "project_uid", "committee_uid", "allow_vote_change")
})

// VoteCreator identifies the user who created a vote. It carries only the LFID username
// and display name; the creator's email and user id are never exposed.
var VoteCreator = Type("VoteCreator", func() {
	Description("Creator of a vote")

	Attribute("username", String, "LFID username of the vote's creator", func() {
		Example("jdoe")
	})
	Attribute("name", String, "Display name of the vote's creator", func() {
		Example("Jane Doe")
	})
})

// PollQuestion represents a question in a vote
var PollQuestion = Type("PollQuestion", func() {
	Description("Vote question")

	Attribute("question_id", String, "Question identifier", func() {
		Format(FormatUUID)
	})

	Attribute("prompt", String, "Question prompt", func() {
		Example("Who should be elected to the TSC?")
	})

	Attribute("type", String, "Question type", func() {
		Enum("single_choice", "multiple_choice")
		Example("single_choice")
	})

	Attribute("choices", ArrayOf(PollChoice), "Answer choices")

	Required("prompt", "type", "choices")
})

// PollChoice represents an answer choice
var PollChoice = Type("PollChoice", func() {
	Description("Answer choice")

	Attribute("choice_id", String, "Choice identifier", func() {
		Format(FormatUUID)
	})

	Attribute("choice_text", String, "Choice text", func() {
		Example("John Doe")
	})

	Required("choice_text")
})

// PollCommentPromptInput represents a comment prompt on create/update requests.
// Prompt IDs are server-assigned, so the request type carries only the text.
var PollCommentPromptInput = Type("PollCommentPromptInput", func() {
	Description("Comment prompt for collecting feedback (request)")

	Attribute("prompt", String, "Comment prompt text", func() {
		Example("Please provide any additional feedback")
	})

	Required("prompt")
})

// PollCommentPrompt represents a comment prompt in vote responses
var PollCommentPrompt = Type("PollCommentPrompt", func() {
	Description("Comment prompt for collecting feedback")

	Attribute("prompt_id", String, "Comment prompt identifier (server-assigned)", func() {
		Format(FormatUUID)
	})
	Attribute("prompt", String, "Comment prompt text", func() {
		Example("Please provide any additional feedback")
	})

	Required("prompt_id", "prompt")
})

// CommentResponse represents a voter's free-text response to a comment prompt
// (matches ITX CommentResponse structure)
var CommentResponse = Type("CommentResponse", func() {
	Description("A voter's free-text response to a comment prompt")

	Attribute("prompt_id", String, "The comment prompt this response answers", func() {
		Format(FormatUUID)
	})
	Attribute("comment_text", String, "The voter's free-text response")

	Required("prompt_id", "comment_text")
})

// BadRequestError represents a 400 Bad Request error
var BadRequestError = Type("BadRequestError", func() {
	Description("Bad request error response")
	Attribute("code", String, "HTTP status code")
	Attribute("message", String, "Error message")
	Required("code", "message")
})

// NotFoundError represents a 404 Not Found error
var NotFoundError = Type("NotFoundError", func() {
	Description("Not found error response")
	Attribute("code", String, "HTTP status code")
	Attribute("message", String, "Error message")
	Required("code", "message")
})

// ConflictError represents a 409 Conflict error
var ConflictError = Type("ConflictError", func() {
	Description("Conflict error response")
	Attribute("code", String, "HTTP status code")
	Attribute("message", String, "Error message")
	Required("code", "message")
})

// PreconditionFailedError represents a 412 Precondition Failed error
var PreconditionFailedError = Type("PreconditionFailedError", func() {
	Description("Precondition failed error response: the resource changed since the If-Match revision")
	Attribute("code", String, "HTTP status code")
	Attribute("message", String, "Error message")
	Required("code", "message")
})

// InternalServerError represents a 500 Internal Server Error
var InternalServerError = Type("InternalServerError", func() {
	Description("Internal server error response")
	Attribute("code", String, "HTTP status code")
	Attribute("message", String, "Error message")
	Required("code", "message")
})

// ServiceUnavailableError represents a 503 Service Unavailable error
var ServiceUnavailableError = Type("ServiceUnavailableError", func() {
	Description("Service unavailable error response")
	Attribute("code", String, "HTTP status code")
	Attribute("message", String, "Error message")
	Required("code", "message")
})

// UnauthorizedError represents a 401 Unauthorized error
var UnauthorizedError = Type("UnauthorizedError", func() {
	Description("Unauthorized error response")
	Attribute("code", String, "HTTP status code")
	Attribute("message", String, "Error message")
	Required("code", "message")
})

// ForbiddenError represents a 403 Forbidden error
var ForbiddenError = Type("ForbiddenError", func() {
	Description("Forbidden error response")
	Attribute("code", String, "HTTP status code")
	Attribute("message", String, "Error message")
	Required("code", "message")
})

// VoteResponseResult represents a vote response (ballot submission)
var VoteResponseResult = Type("VoteResponseResult", func() {
	Description("Vote response details")

	Attribute("vote_response_uid", String, "Vote response identifier", func() {
		Format(FormatUUID)
		Example("b03cdbaf-53b1-4d47-bc04-dd7e459dd309")
	})

	Attribute("vote_uid", String, "Vote/poll identifier", func() {
		Format(FormatUUID)
		Example("a02bdbaf-53b1-4d47-bc04-dd7e459dd308")
	})

	Attribute("project_uid", String, "Project identifier")
	Attribute("vote_status", String, "Vote status", func() {
		Example("responded")
	})
	Attribute("abstained", Boolean, "Whether the voter abstained", func() {
		Example(false)
	})
	Attribute("allow_abstain", Boolean, "Whether abstention is allowed")
	Attribute("allow_vote_change", Boolean, "Whether the vote lets voters change a submitted ballot until it ends. "+
		"Votes created before this setting existed report true.", func() {
		Example(false)
	})
	Attribute("can_change_vote", Boolean, "Whether this submitted ballot can still be changed with "+
		"PUT /vote_responses/{vote_response_uid}. Omitted when ITX does not report it.", func() {
		Example(false)
	})
	Attribute("would_end_vote", Boolean, "Whether submitting this pending ballot now would be the final response "+
		"that ends the vote. False once a ballot is submitted, for removed voters, and when the vote is not active. "+
		"Also false when the vote's response counts cannot be read; the ballot is still returned.", func() {
		Example(false)
	})
	Attribute("vote_creation_time", String, "Vote creation time", func() {
		Format(FormatDateTime)
	})
	Attribute("user_name", String, "Voter name")
	Attribute("profile_picture", String, "Voter profile picture URL")
	Attribute("user_id", String, "User identifier")
	Attribute("user_email", String, "User email")
	Attribute("user_role", String, "User role")
	Attribute("user_voting_status", String, "User voting status")
	Attribute("user_org_name", String, "User organization name")
	Attribute("user_org_id", String, "User organization ID")
	Attribute("ses_message_id", String, "SES message ID")
	Attribute("ses_message_last_sent_time", String, "SES message last sent time")
	Attribute("ses_bounce_type", String, "SES bounce type")
	Attribute("ses_bounce_subtype", String, "SES bounce subtype")
	Attribute("ses_complaint_exists", Boolean, "SES complaint exists")
	Attribute("ses_complaint_type", String, "SES complaint type")
	Attribute("ses_complaint_date", String, "SES complaint date")
	Attribute("ses_delivery_successful", Boolean, "SES delivery successful")
	Attribute("ses_email_opened", Boolean, "SES email opened")
	Attribute("ses_email_opened_last_time", String, "SES email opened last time")
	Attribute("ses_link_clicked", Boolean, "SES link clicked")
	Attribute("ses_link_clicked_last_time", String, "SES link clicked last time")
	Attribute("poll_answers", ArrayOf(VoteAnswer), "Vote answers")
	Attribute("comment_responses", ArrayOf(CommentResponse), "The voter's free-text responses to "+
		"the poll's comment prompts. Always an array (empty if the poll has no comment prompts "+
		"or the voter left none).")

	Required("vote_response_uid", "vote_uid", "project_uid", "vote_status", "comment_responses", "would_end_vote",
		"allow_vote_change")
})

// VoteLinkBallotResult is what a personalized vote link holder may see: the vote's ballot
// fields, the project's UID and slug (no committee, creator or response counts) and their own
// ballot's state.
var VoteLinkBallotResult = Type("VoteLinkBallotResult", func() {
	Description("The vote and the link holder's ballot, as returned to a personalized vote link")

	Attribute("vote_uid", String, "Vote identifier", func() {
		Format(FormatUUID)
		Example("a02bdbaf-53b1-4d47-bc04-dd7e459dd308")
	})
	Attribute("project_uid", String, "LFX project UID the vote belongs to", func() {
		Format(FormatUUID)
		Example("7cad5a8d-19d0-41a4-81a6-043453daf9ee")
	})
	Attribute("project_slug", String, "LFX project slug. Absent when no slug is stored upstream or the link holder cannot view the project.", func() {
		Example("cncf")
	})
	Attribute("name", String, "Vote name")
	Attribute("description", String, "Vote description")
	Attribute("status", String, "Vote status; ballots can be submitted or updated only while active", func() {
		Enum("disabled", "active", "ended")
		Example("active")
	})
	Attribute("end_time", String, "End time", func() {
		Format(FormatDateTime)
		Example("2026-02-15T23:59:59Z")
	})
	EndTimeTimezoneAttribute("Absent when no timezone is stored.")
	Attribute("early_end_time", String, "Actual close time when the poll ended before end_time, either manually or automatically after all voters responded. Absent when the poll closed on schedule or is still active. RFC3339.", func() {
		Format(FormatDateTime)
	})
	Attribute("poll_type", String, "Poll type", func() {
		Enum("generic", "condorcet_irv", "meek_stv", "instant_runoff_vote", "majority")
		Default("generic")
	})
	Attribute("num_winners", Int, "Number of winners. Absent when no winner count is stored upstream.")
	Attribute("allow_abstain", Boolean, "Whether abstaining is allowed")
	Attribute("allow_vote_change", Boolean, "Whether the vote lets voters change a submitted ballot until it ends. "+
		"Votes created before this setting existed report true.", func() {
		Example(false)
	})
	Attribute("pseudo_anonymity", Boolean, "Whether the vote is pseudo-anonymous; if so, ballot contents are never returned")
	Attribute("poll_questions", ArrayOf(PollQuestion), "Vote questions with their choices")
	Attribute("poll_comment_prompts", ArrayOf(PollCommentPrompt), "Comment prompts for the vote")
	Attribute("ballot", VoteLinkBallot, "The link holder's own ballot")

	Required("vote_uid", "project_uid", "name", "description", "status", "pseudo_anonymity", "ballot",
		"allow_vote_change")
})

// VoteLinkBallot is the link holder's own ballot state.
var VoteLinkBallot = Type("VoteLinkBallot", func() {
	Description("The link holder's own ballot")

	Attribute("vote_status", String, "Ballot status from ITX, e.g. awaiting_response or responded", func() {
		Example("awaiting_response")
	})
	Attribute("already_voted", Boolean, "True when a ballot has been submitted (vote_status responded, or ended after "+
		"voting), so changes use PUT /vote_links/responses while the vote is active", func() {
		Example(false)
	})
	Attribute("voter_removed", Boolean, "True when the recipient was removed from the vote and can no longer vote", func() {
		Example(false)
	})
	Attribute("can_change_vote", Boolean, "Whether this submitted ballot can still be changed with "+
		"PUT /vote_links/responses. Returned on pseudo-anonymous votes too; omitted when ITX does not report it.", func() {
		Example(false)
	})
	Attribute("would_end_vote", Boolean, "Whether submitting this pending ballot now would be the final response "+
		"that ends the vote. False once a ballot is submitted, for removed voters, and when the vote is not active. "+
		"Returned on pseudo-anonymous votes too; response counts are never returned.", func() {
		Example(false)
	})
	Attribute("abstained", Boolean, "Whether the submitted ballot abstained. Omitted on pseudo-anonymous votes.", func() {
		Example(false)
	})
	Attribute("poll_answers", ArrayOf(VoteAnswer), "The submitted answers. Omitted on pseudo-anonymous votes and before voting.")
	Attribute("comment_responses", ArrayOf(CommentResponse), "The submitted comments. Omitted on pseudo-anonymous votes and before voting.")

	Required("vote_status", "already_voted", "voter_removed", "would_end_vote")

	Example(map[string]any{
		"vote_status":     "awaiting_response",
		"already_voted":   false,
		"voter_removed":   false,
		"can_change_vote": false,
		"would_end_vote":  false,
	})
})

// VoteAnswer represents an answer to a poll question
var VoteAnswer = Type("VoteAnswer", func() {
	Description("Vote answer for a question")

	Attribute("question_id", String, "Question identifier", func() {
		Format(FormatUUID)
	})
	Attribute("prompt", String, "Question prompt")
	Attribute("type", String, "Question type", func() {
		Enum("single_choice", "multiple_choice")
	})
	Attribute("user_choice", ArrayOf(VoteChoiceAnswer), "User's selected choices")
	Attribute("ranked_user_choice", ArrayOf(RankedVoteChoiceAnswer), "User's ranked choices")

	Required("question_id", "prompt", "type")
})

// VoteChoiceAnswer represents a selected answer choice
var VoteChoiceAnswer = Type("VoteChoiceAnswer", func() {
	Description("Selected answer choice")

	Attribute("choice_id", String, "Choice identifier", func() {
		Format(FormatUUID)
	})
	Attribute("choice_text", String, "Choice text")

	Required("choice_id", "choice_text")
})

// RankedVoteChoiceAnswer represents a ranked answer choice
var RankedVoteChoiceAnswer = Type("RankedVoteChoiceAnswer", func() {
	Description("Ranked answer choice")

	Attribute("choice_id", String, "Choice identifier", func() {
		Format(FormatUUID)
	})
	Attribute("choice_text", String, "Choice text")
	Attribute("choice_rank", Int, "Choice rank (1-based)", func() {
		Minimum(1)
	})

	Required("choice_id", "choice_text", "choice_rank")
})

// VoteAnswerInput represents an answer submission
var VoteAnswerInput = Type("VoteAnswerInput", func() {
	Description("Answer submission for a question")

	Attribute("question_id", String, "Question identifier", func() {
		Format(FormatUUID)
		Example("a02bdbaf-53b1-4d47-bc04-dd7e459dd308")
	})
	Attribute("choice_ids", ArrayOf(String), "Selected choice IDs", func() {
		Example([]string{"b03cdbaf-53b1-4d47-bc04-dd7e459dd309"})
	})
	Attribute("ranked_choices", ArrayOf(RankedChoiceInput), "Ranked choices")

	Required("question_id")
})

// RankedChoiceInput represents a ranked choice submission
var RankedChoiceInput = Type("RankedChoiceInput", func() {
	Description("Ranked choice submission")

	Attribute("choice_id", String, "Choice identifier", func() {
		Format(FormatUUID)
		Example("b03cdbaf-53b1-4d47-bc04-dd7e459dd309")
	})
	Attribute("choice_rank", Int, "Choice rank (1-based)", func() {
		Minimum(1)
		Example(1)
	})

	Required("choice_id", "choice_rank")
})

// VoteResultsResult represents aggregated poll/vote results (matches ITX structure)
var VoteResultsResult = Type("VoteResultsResult", func() {
	Description("Aggregated poll/vote results")

	Attribute("results_held", Boolean, "True when the results are withheld because the vote is pseudo-anonymous "+
		"and has not ended. An explicit false from ITX is preserved as-is; clients must not treat absence as a held "+
		"or final state on its own. While held, only the participation counts and poll_end_time are returned.")
	Attribute("poll_results", ArrayOf(PollResultItem), "Poll results data. Absent while results are held.")
	Attribute("comment_results", ArrayOf(CommentResultItem), "Comment results. Absent while results are held.")
	Attribute("num_recipients", Int, "Number of recipients")
	Attribute("num_votes_cast", Int, "Number of votes cast")
	Attribute("num_abstained", Int, "Number who abstained. Absent while results are held.")
	Attribute("poll_end_time", String, "Poll end time", func() {
		Format(FormatDateTime)
	})

	Attribute("poll_end_time_timezone", String, "IANA timezone name used to interpret poll_end_time (e.g. \"America/New_York\"). Absent when the poll has no stored timezone.", func() {
		Example("America/New_York")
	})

	Required("num_recipients", "num_votes_cast")
})

// PollResultItem represents results for a single poll question
var PollResultItem = Type("PollResultItem", func() {
	Description("Results for a single poll question")

	Attribute("question", PollQuestionDetail, "Question details")
	Attribute("generic_choice_votes", ArrayOf(GenericChoiceVote), "Vote counts for non-ranked questions")
	Attribute("ranked_choice_votes", ArrayOf(RankedChoiceVote), "Ranked choice voting results")
	Attribute("ranked_choice_winner_info", RankedChoiceWinnerInfo, "Winner information for ranked choice")
	Attribute("irv_round_summary", ArrayOf(IRVRoundSummary), "IRV round summary")
	Attribute("meek_stv_round_summary", ArrayOf(MeekSTVRoundSummary), "Meek STV round summary")

	Required("question")
})

// PollQuestionDetail represents question details in results
var PollQuestionDetail = Type("PollQuestionDetail", func() {
	Description("Question details")

	Attribute("question_id", String, "Question identifier", func() {
		Format(FormatUUID)
	})
	Attribute("prompt", String, "Question prompt")
	Attribute("type", String, "Question type")
	Attribute("choices", ArrayOf(PollChoice), "Answer choices")

	Required("question_id", "prompt", "type", "choices")
})

// GenericChoiceVote represents vote counts for non-ranked questions
var GenericChoiceVote = Type("GenericChoiceVote", func() {
	Description("Vote count for a single choice")

	Attribute("choice_id", String, "Choice identifier", func() {
		Format(FormatUUID)
	})
	Attribute("vote_count", Int, "Number of votes")
	Attribute("percentage", Float64, "Percentage of votes")

	Required("choice_id", "vote_count", "percentage")
})

// RankedChoiceVote represents ranked choice voting results
var RankedChoiceVote = Type("RankedChoiceVote", func() {
	Description("Ranked choice voting results for a choice")

	Attribute("choice_id", String, "Choice identifier", func() {
		Format(FormatUUID)
	})
	Attribute("rank_counts", ArrayOf(RankCount), "Vote counts per rank")
	Attribute("condorcet_matrix", ArrayOf(CondorcetMatrixEntry), "Condorcet matrix entries")

	Required("choice_id", "rank_counts")
})

// CondorcetMatrixEntry represents a pairwise comparison in the Condorcet matrix
var CondorcetMatrixEntry = Type("CondorcetMatrixEntry", func() {
	Description("Condorcet matrix entry for pairwise comparison")

	Attribute("choice_id", String, "Choice identifier")
	Attribute("other_choice_id", String, "Other choice identifier")
	Attribute("choice_id_wins", Int, "Number of times choice_id wins against other_choice_id")
	Attribute("other_choice_id_wins", Int, "Number of times other_choice_id wins against choice_id")
	Attribute("result", String, "Result string (e.g., '23(10)')")

	Required("choice_id", "other_choice_id", "choice_id_wins", "other_choice_id_wins", "result")
})

// RankCount represents vote count at a specific rank
var RankCount = Type("RankCount", func() {
	Description("Vote count at a specific rank")

	Attribute("rank", Int, "Rank position", func() {
		Minimum(1)
	})
	Attribute("count", Int, "Number of votes at this rank")

	Required("rank", "count")
})

// RankedChoiceWinnerInfo represents winner information for ranked choice
var RankedChoiceWinnerInfo = Type("RankedChoiceWinnerInfo", func() {
	Description("Winner information for ranked choice voting")

	Attribute("poll_choices", ArrayOf(PollChoice), "Winning choices")
	Attribute("condorcet_irv_used_for_eliminations", Boolean, "Whether Condorcet IRV was used")

	Required("poll_choices")
})

// IRVRoundSummary represents instant runoff voting round summary
var IRVRoundSummary = Type("IRVRoundSummary", func() {
	Description("Instant runoff voting round summary")

	Attribute("round_number", Int, "Round number")
	Attribute("votes", ArrayOf(VoteCount), "Vote counts per choice")
	Attribute("total_votes", Int, "Total votes in this round")
	Attribute("min_votes", Int, "Minimum votes")
	Attribute("exhausted_votes", Int, "Number of exhausted votes")
	Attribute("transferred_votes", ArrayOf(VoteCount), "Transferred votes")
	Attribute("threshold", Int, "Winning threshold")
	Attribute("eliminated_choice_id", String, "ID of eliminated choice")
	Attribute("message", String, "Round message")

	Required("round_number", "votes", "total_votes", "exhausted_votes", "threshold", "message")
})

// VoteCount represents vote count for a choice
var VoteCount = Type("VoteCount", func() {
	Description("Vote count for a choice")

	Attribute("choice_id", String, "Choice identifier")
	Attribute("vote_count", Int, "Number of votes")
	Attribute("percentage", Float64, "Percentage of votes")

	Required("choice_id", "vote_count")
})

// MeekSTVRoundSummary represents Meek STV round summary
var MeekSTVRoundSummary = Type("MeekSTVRoundSummary", func() {
	Description("Meek STV round summary")

	Attribute("round_number", Int, "Round number")
	Attribute("votes", ArrayOf(MeekSTVVoteCount), "Vote counts per choice")
	Attribute("total_votes", Int, "Total votes in this round")
	Attribute("exhausted_votes", Float64, "Exhausted ballots in this round; decimal, rounded to two places by ITX")
	Attribute("threshold", Float64, "Quota needed to be elected; decimal, rounded to two places by ITX")
	Attribute("message", String, "Round message")
	Attribute("elected_choices", ArrayOf(MeekSTVElectedChoice), "Elected choices in this round")
	Attribute("eliminated_choices", ArrayOf(MeekSTVVoteCount), "Eliminated choices in this round")
	Attribute("transferred_votes", ArrayOf(MeekSTVVoteCount), "Transferred votes")
	Attribute("surplus_votes", ArrayOf(MeekSTVVoteCount), "Surplus votes")

	Required("round_number", "votes", "total_votes", "exhausted_votes", "threshold", "message")
})

// MeekSTVVoteCount represents vote count in Meek STV
var MeekSTVVoteCount = Type("MeekSTVVoteCount", func() {
	Description("Vote count for Meek STV")

	Attribute("choice_id", String, "Choice identifier")
	Attribute("vote_count", Float64, "Number of votes; decimal, rounded to two places by ITX")

	Required("choice_id", "vote_count")
})

// MeekSTVElectedChoice represents an elected choice in Meek STV
var MeekSTVElectedChoice = Type("MeekSTVElectedChoice", func() {
	Description("Elected choice in Meek STV")

	Attribute("choice_id", String, "Choice identifier")
	Attribute("vote_count", Float64, "Number of votes; decimal, rounded to two places by ITX")
	Attribute("surplus_votes", Float64, "Surplus votes over threshold; decimal, rounded to two places by ITX")

	Required("choice_id", "vote_count", "surplus_votes")
})

// CommentResultItem represents the results for a single comment prompt, including
// every voter's response to it (matches ITX comment_results structure)
var CommentResultItem = Type("CommentResultItem", func() {
	Description("Results for a single comment prompt, grouped with every response to it. Every " +
		"comment prompt on the poll is included, even one with zero responses.")

	Attribute("prompt", PollCommentPrompt, "The comment prompt these responses answer")
	Attribute("responses", ArrayOf(CommentResponseWithUser), "The comment responses submitted for this prompt")

	Required("prompt", "responses")
})

// CommentResponseWithUser represents a voter's comment response with attribution
// (matches ITX CommentResponseWithUser structure)
var CommentResponseWithUser = Type("CommentResponseWithUser", func() {
	Description("A voter's free-text comment response, with attribution")

	Attribute("vote_id", String, "The vote that submitted this comment. Absent for comments on an ended "+
		"pseudo-anonymous poll, which carry the comment text only.", func() {
		Format(FormatUUID)
	})
	Attribute("user_id", String, "The LFX identifier of the voter who submitted this comment. Absent "+
		"entirely when the poll has pseudo_anonymity enabled.")
	Attribute("comment_text", String, "The comment text")
	Attribute("user_name", String, "The name of the voter who submitted this comment. Absent "+
		"entirely when the poll has pseudo_anonymity enabled.")
	Attribute("profile_picture", String, "URL of the voter's profile picture. Absent "+
		"entirely when the poll has pseudo_anonymity enabled.")
	Attribute("vote_creation_time", String, "The time the voter submitted this comment (their vote_creation_time). "+
		"Absent for comments on an ended pseudo-anonymous poll.", func() {
		Format(FormatDateTime)
	})
	Attribute("abstained", Boolean, "Whether the voter who submitted this comment abstained from voting on the poll. "+
		"Absent for comments on an ended pseudo-anonymous poll.")

	Required("comment_text")
})
