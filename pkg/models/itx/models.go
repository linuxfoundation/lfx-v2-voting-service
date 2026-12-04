// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package itx

import (
	"encoding/json"
	"strings"
)

// PollSource marks the poll's origin so ITX routes the creator's poll-ended results
// link back to the creating surface and selects the destination for voter emails.
// For self_serve, invitation, extension, resend, and reminder emails open the
// Self Serve vote page at /votes/{poll_id}. Other stored origins, including pcc,
// unknown, and empty legacy values, retain the configured MyProfile/OpenProfile link.
type PollSource string

// PollSourceSelfServe is the source value for polls created via the self-serve proxy.
const PollSourceSelfServe PollSource = "self_serve"

// CreatePollRequest represents the request to create a poll in ITX
type CreatePollRequest struct {
	Name                       string              `json:"name"`
	Description                string              `json:"description"`
	EndTime                    string              `json:"end_time"`
	EndTimeTimezone            string              `json:"end_time_timezone,omitempty"`
	ProjectID                  string              `json:"project_id"`
	CommitteeID                string              `json:"committee_id"`
	CommitteeIDs               []string            `json:"committee_ids,omitempty"`
	CommitteeFilters           []string            `json:"committee_filters,omitempty"`
	CreatedBy                  *CreatedByInput     `json:"created_by,omitempty"`
	Source                     PollSource          `json:"source,omitempty"`
	PollQuestions              []PollQuestionInput `json:"poll_questions"`
	PollCommentPrompts         []PollCommentPrompt `json:"poll_comment_prompts,omitempty"`
	PseudoAnonymity            bool                `json:"pseudo_anonymity"`
	PollType                   string              `json:"poll_type,omitempty"`
	NumWinners                 *int                `json:"num_winners,omitempty"`
	AllowAbstain               bool                `json:"allow_abstain"`
	AllowVoteChange            *bool               `json:"allow_vote_change,omitempty"` // omitted: ITX defaults to true on create, preserves on update
	QuorumPercentage           *int                `json:"quorum_percentage,omitempty"`
	WinningThresholdPercentage *int                `json:"winning_threshold_percentage,omitempty"`
}

// CreatedByInput identifies the poll creator so ITX can enrich the record from LFX
// and notify them when the poll ends. Field names match the ITX created_by object;
// the proxy supplies the authenticated user's LFID username and ITX resolves the rest.
type CreatedByInput struct {
	ID       string `json:"id,omitempty"`
	Username string `json:"username,omitempty"`
	Email    string `json:"email,omitempty"`
	Name     string `json:"name,omitempty"`
}

// UpdatePollRequest represents the request to update a poll in ITX
type UpdatePollRequest struct {
	// IfMatch is sent as the If-Match request header: the update only applies if the poll is still at
	// this revision. It is not part of the ITX JSON body.
	IfMatch string `json:"-"`

	Name                       string              `json:"name"`
	Description                string              `json:"description"`
	EndTime                    string              `json:"end_time"`
	EndTimeTimezone            string              `json:"end_time_timezone,omitempty"`
	ProjectID                  string              `json:"project_id"`
	CommitteeID                string              `json:"committee_id"`
	CommitteeIDs               []string            `json:"committee_ids,omitempty"`
	CommitteeFilters           []string            `json:"committee_filters,omitempty"`
	PollQuestions              []PollQuestionInput `json:"poll_questions"`
	PollCommentPrompts         []PollCommentPrompt `json:"poll_comment_prompts,omitempty"`
	PseudoAnonymity            bool                `json:"pseudo_anonymity"`
	PollType                   string              `json:"poll_type,omitempty"`
	NumWinners                 *int                `json:"num_winners,omitempty"`
	AllowAbstain               bool                `json:"allow_abstain"`
	AllowVoteChange            *bool               `json:"allow_vote_change,omitempty"` // omitted: ITX defaults to true on create, preserves on update
	QuorumPercentage           *int                `json:"quorum_percentage,omitempty"`
	WinningThresholdPercentage *int                `json:"winning_threshold_percentage,omitempty"`
}

// ExtendPollRequest represents the request to extend a poll's end time in ITX
type ExtendPollRequest struct {
	EndTime         string `json:"end_time"`
	EndTimeTimezone string `json:"end_time_timezone,omitempty"`
}

// BulkResendRequest represents the request to bulk resend poll emails in ITX
type BulkResendRequest struct {
	RecipientIDs []string `json:"recipient_ids"`
	// RecipientLinks maps a recipient (vote_id) to the personalized voting link ITX puts
	// in that recipient's email instead of the standard link. Omitted when empty, so a
	// request without personalized links is unchanged on the wire.
	RecipientLinks map[string]string `json:"recipient_links,omitempty"`
}

// PollQuestionInput represents a question in the request
type PollQuestionInput struct {
	Prompt  string   `json:"prompt"`
	Type    string   `json:"type"`
	Choices []string `json:"choices"`
}

// PollCommentPrompt represents a comment prompt in the request
type PollCommentPrompt struct {
	Prompt string `json:"prompt"`
}

// PollCommentPromptOutput represents a comment prompt in the response
type PollCommentPromptOutput struct {
	PromptID string `json:"prompt_id"`
	Prompt   string `json:"prompt"`
}

// PollResponse represents a poll from ITX
type PollResponse struct {
	// ETag is the ETag response header of a GET, which names the poll's revision. It is set by the
	// proxy client and is not part of the ITX JSON body.
	ETag string `json:"-"`

	PollID                        string                    `json:"poll_id"`
	Name                          string                    `json:"name"`
	Description                   string                    `json:"description"`
	CreationTime                  string                    `json:"creation_time"`
	LastModifiedTime              string                    `json:"last_modified_time"`
	EndTime                       string                    `json:"end_time"`
	EndTimeTimezone               string                    `json:"end_time_timezone,omitempty"`
	EarlyEndTime                  string                    `json:"early_end_time,omitempty"`
	Status                        string                    `json:"status"`
	ProjectID                     string                    `json:"project_id"`
	ProjectName                   string                    `json:"project_name,omitempty"`
	CommitteeID                   string                    `json:"committee_id"`
	CommitteeName                 string                    `json:"committee_name"`
	CommitteeFilters              []string                  `json:"committee_filters,omitempty"`
	CommitteeType                 string                    `json:"committee_type"`
	CommitteeVotingStatus         bool                      `json:"committee_voting_status"`
	PseudoAnonymity               bool                      `json:"pseudo_anonymity"`
	TotalVotingRequestInvitations int                       `json:"total_voting_request_invitations"`
	NumResponseReceived           int                       `json:"num_response_received"`
	PollQuestions                 []PollQuestionOutput      `json:"poll_questions"`
	PollCommentPrompts            []PollCommentPromptOutput `json:"poll_comment_prompts,omitempty"`
	PollType                      string                    `json:"poll_type,omitempty"`
	NumWinners                    int                       `json:"num_winners,omitempty"`
	AllowAbstain                  bool                      `json:"allow_abstain"`
	AllowVoteChange               *bool                     `json:"allow_vote_change"` // nil when ITX predates the setting; see VoteChangeAllowed
	QuorumPercentage              *int                      `json:"quorum_percentage,omitempty"`
	WinningThresholdPercentage    *int                      `json:"winning_threshold_percentage,omitempty"`
	CreatedBy                     PollCreator               `json:"created_by"` // see NormalizePollCreator before exposing it
	// PseudoAnonymityKnown is true only when ITX sent pseudo_anonymity as a JSON bool. It is
	// false when the field is missing or null, so callers that must protect ballot privacy can
	// fail closed. Not serialized.
	PseudoAnonymityKnown bool `json:"-"`
}

// UnmarshalJSON decodes a PollResponse and records whether pseudo_anonymity was present as a
// bool. PseudoAnonymity itself decodes exactly as before (missing or null → false).
func (p *PollResponse) UnmarshalJSON(data []byte) error {
	type pollResponseAlias PollResponse
	aux := struct {
		*pollResponseAlias
		// Shadows the embedded field of the same JSON name, so a missing or null value
		// is distinguishable from false.
		PseudoAnonymity *bool `json:"pseudo_anonymity"`
	}{pollResponseAlias: (*pollResponseAlias)(p)}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	p.PseudoAnonymityKnown = aux.PseudoAnonymity != nil
	p.PseudoAnonymity = aux.PseudoAnonymity != nil && *aux.PseudoAnonymity
	return nil
}

// legacyClientCreatorSuffix marks a legacy poll creator that is an Auth0 machine client
// ("<client id>@clients"), not a person.
const legacyClientCreatorSuffix = "@clients"

// PollCreator is the viewer-safe part of the ITX created_by object: the creator's LFID
// username and display name. ITX also stores the creator's id, email and profile
// picture; they are deliberately not decoded, so they can never reach the API or index.
type PollCreator struct {
	Username string `json:"username,omitempty"`
	Name     string `json:"name,omitempty"`
}

// UnmarshalJSON decodes the created_by object and never returns an error. Legacy polls
// store created_by as a bare string, and a creator with an unexpected JSON type, null or
// a non-string field decodes to an empty value, so a malformed creator cannot fail
// decoding of the poll that contains it.
func (c *PollCreator) UnmarshalJSON(data []byte) error {
	*c = PollCreator{}
	var obj map[string]any
	if json.Unmarshal(data, &obj) != nil {
		// Not an object (legacy string, number, array): treat as no recorded creator.
		return nil
	}
	c.Username, _ = obj["username"].(string)
	c.Name, _ = obj["name"].(string)
	return nil
}

// NormalizePollCreator returns the creator to expose, or nil when none is recorded. It
// trims both fields, drops a legacy machine-client username ("<id>@clients"), and
// returns nil when neither a username nor a name remains.
func NormalizePollCreator(c PollCreator) *PollCreator {
	username := strings.TrimSpace(c.Username)
	if strings.HasSuffix(username, legacyClientCreatorSuffix) {
		username = ""
	}
	name := strings.TrimSpace(c.Name)
	if username == "" && name == "" {
		return nil
	}
	return &PollCreator{Username: username, Name: name}
}

// PollQuestionOutput represents a question in the response
type PollQuestionOutput struct {
	QuestionID string             `json:"question_id"`
	Prompt     string             `json:"prompt"`
	Type       string             `json:"type"`
	Choices    []PollChoiceOutput `json:"choices"`
}

// PollChoiceOutput represents a choice in the response
type PollChoiceOutput struct {
	ChoiceID   string `json:"choice_id"`
	ChoiceText string `json:"choice_text"`
}

// CreateVoteRequest represents the request to submit a vote in ITX
type CreateVoteRequest struct {
	VoteID           string            `json:"vote_id"`
	UserVoteContent  []PollAnswerInput `json:"user_vote_content"`
	Abstain          bool              `json:"abstain"`
	CommentResponses []CommentResponse `json:"comment_responses,omitempty"`
}

// UpdateVoteRequest represents the request to update a vote in ITX.
// CommentResponses is a pointer-to-slice so a nil value can be omitted from the
// request body (ITX preserves existing comments) while a non-nil, possibly-empty
// slice is still encoded as an explicit array (ITX validates and replaces them).
// A plain slice cannot express this: encoding/json's `omitempty` drops both nil
// and empty slices identically.
type UpdateVoteRequest struct {
	// IfMatch is sent as the If-Match request header: the ballot change only applies if the vote is
	// still at this revision. It is not part of the ITX JSON body.
	IfMatch          string             `json:"-"`
	UserVoteContent  []PollAnswerInput  `json:"user_vote_content"`
	Abstain          bool               `json:"abstain"`
	CommentResponses *[]CommentResponse `json:"comment_responses,omitempty"`
}

// CommentResponse represents a voter's free-text response to a comment prompt
type CommentResponse struct {
	PromptID    string `json:"prompt_id"`
	CommentText string `json:"comment_text"`
}

// PollAnswerInput represents a vote answer submission
type PollAnswerInput struct {
	QuestionID    string              `json:"question_id"`
	ChoiceIDs     []string            `json:"choice_ids,omitempty"`
	RankedChoices []RankedChoiceInput `json:"ranked_choices,omitempty"`
}

// RankedChoiceInput represents a ranked choice answer
type RankedChoiceInput struct {
	ChoiceID   string `json:"choice_id"`
	ChoiceRank int    `json:"choice_rank"`
}

// VoteChangeAllowed resolves an ITX allow_vote_change value. Nil means the poll predates the
// setting, which ITX treats as allowed.
func VoteChangeAllowed(v *bool) bool {
	return v == nil || *v
}

// ITX vote_status values for a ballot that has been submitted.
const (
	// VoteStatusResponded is a submitted ballot on a poll that has not ended.
	VoteStatusResponded = "responded"
	// VoteStatusEnded is a submitted ballot on a poll that has ended. An unsubmitted
	// ballot on an ended poll is "awaiting_response_but_poll_ended" instead.
	VoteStatusEnded = "ended"
)

// ITX status values that decide whether a ballot is still waiting to be cast.
const (
	// VoteStatusAwaitingResponse is an unsubmitted ballot on a poll that has not ended.
	VoteStatusAwaitingResponse = "awaiting_response"
	// PollStatusActive is an open poll whose end time has not passed.
	PollStatusActive = "active"
)

// IsSubmittedVoteStatus reports whether an ITX vote_status means the ballot was submitted.
func IsSubmittedVoteStatus(status string) bool {
	return status == VoteStatusResponded || status == VoteStatusEnded
}

// VoteResponse represents a vote response from ITX
type VoteResponse struct {
	// ETag is the ETag response header of a GET, which names the vote's revision. It is set by the
	// proxy client and is not part of the ITX JSON body.
	ETag string `json:"-"`

	VoteID                 string            `json:"vote_id"`
	PollID                 string            `json:"poll_id"`
	ProjectID              string            `json:"project_id"`
	VoteStatus             string            `json:"vote_status"`
	Abstained              bool              `json:"abstained"`
	AllowAbstain           bool              `json:"allow_abstain"`
	AllowVoteChange        *bool             `json:"allow_vote_change"`         // inherited from the poll; nil when ITX predates the setting
	CanChangeVote          *bool             `json:"can_change_vote,omitempty"` // ITX's per-ballot eligibility; nil when not reported, never computed
	VoteCreationTime       string            `json:"vote_creation_time"`
	UserName               string            `json:"user_name"`
	ProfilePicture         string            `json:"profile_picture"`
	UserID                 string            `json:"user_id"`
	UserEmail              string            `json:"user_email"`
	UserRole               string            `json:"user_role"`
	UserVotingStatus       string            `json:"user_voting_status"`
	UserOrgName            string            `json:"user_org_name"`
	UserOrgID              string            `json:"user_org_id"`
	SESMessageID           string            `json:"ses_message_id"`
	SESMessageLastSentTime string            `json:"ses_message_last_sent_time"`
	SESBounceType          string            `json:"ses_bounce_type,omitempty"`
	SESBounceSubtype       string            `json:"ses_bounce_subtype,omitempty"`
	SESComplaintExists     bool              `json:"ses_complaint_exists"`
	SESComplaintType       string            `json:"ses_complaint_type,omitempty"`
	SESComplaintDate       string            `json:"ses_complaint_date,omitempty"`
	SESDeliverySuccessful  bool              `json:"ses_delivery_successful"`
	SESEmailOpened         bool              `json:"ses_email_opened"`
	SESEmailOpenedLastTime string            `json:"ses_email_opened_last_time,omitempty"`
	SESLinkClicked         bool              `json:"ses_link_clicked"`
	SESLinkClickedLastTime string            `json:"ses_link_clicked_last_time,omitempty"`
	PollAnswers            []PollAnswer      `json:"poll_answers"`
	CommentResponses       []CommentResponse `json:"comment_responses"`
	// VoterRemoved is true once the recipient was removed from the vote; ITX then rejects
	// submissions and updates for this ballot.
	VoterRemoved bool `json:"voter_removed"`
}

// PollAnswer represents a vote answer in the response
type PollAnswer struct {
	QuestionID       string                   `json:"question_id"`
	Prompt           string                   `json:"prompt"`
	Type             string                   `json:"type"`
	UserChoice       []PollChoiceAnswer       `json:"user_choice,omitempty"`
	RankedUserChoice []RankedPollChoiceAnswer `json:"ranked_user_choice,omitempty"`
}

// PollChoiceAnswer represents an answer choice
type PollChoiceAnswer struct {
	ChoiceID   string `json:"choice_id"`
	ChoiceText string `json:"choice_text"`
}

// RankedPollChoiceAnswer represents a ranked answer choice
type RankedPollChoiceAnswer struct {
	ChoiceID   string `json:"choice_id"`
	ChoiceText string `json:"choice_text"`
	ChoiceRank int    `json:"choice_rank"`
}

// VoteResults represents the aggregated results of a poll/vote from ITX
//
// ResultsHeld and NumAbstained are pointers so an absent field stays absent: ITX omits
// results_held once results are unlocked and omits num_abstained (with the per-option
// totals and comments) while pseudo-anonymous results are held.
type VoteResults struct {
	PollResults         []PollResult    `json:"poll_results,omitempty"`
	CommentResults      []CommentResult `json:"comment_results,omitempty"`
	ResultsHeld         *bool           `json:"results_held,omitempty"`
	NumRecipients       int             `json:"num_recipients"`
	NumVotesCast        int             `json:"num_votes_cast"`
	NumAbstained        *int            `json:"num_abstained,omitempty"`
	PollEndTime         string          `json:"poll_end_time"`
	PollEndTimeTimezone string          `json:"poll_end_time_timezone,omitempty"`
}

// PollResult represents the results for a single poll question
type PollResult struct {
	Question               PollQuestionDetail      `json:"question"`
	GenericChoiceVotes     []GenericChoiceVote     `json:"generic_choice_votes"`
	RankedChoiceVotes      []RankedChoiceVote      `json:"ranked_choice_votes"`
	RankedChoiceWinnerInfo *RankedChoiceWinnerInfo `json:"ranked_choice_winner_info,omitempty"`
	IRVRoundSummary        []IRVRoundSummary       `json:"irv_round_summary"`
	MeekSTVRoundSummary    []MeekSTVRoundSummary   `json:"meek_stv_round_summary"`
}

// PollQuestionDetail represents question details in results
type PollQuestionDetail struct {
	QuestionID string             `json:"question_id"`
	Prompt     string             `json:"prompt"`
	Type       string             `json:"type"`
	Choices    []PollChoiceOutput `json:"choices"`
}

// GenericChoiceVote represents vote counts for non-ranked questions
type GenericChoiceVote struct {
	ChoiceID   string  `json:"choice_id"`
	VoteCount  int     `json:"vote_count"`
	Percentage float64 `json:"percentage"`
}

// RankedChoiceVote represents ranked choice voting results
type RankedChoiceVote struct {
	ChoiceID        string                 `json:"choice_id"`
	RankCounts      []RankCount            `json:"rank_counts"`
	CondorcetMatrix []CondorcetMatrixEntry `json:"condorcet_matrix"`
}

// CondorcetMatrixEntry represents a pairwise comparison in the Condorcet matrix
type CondorcetMatrixEntry struct {
	ChoiceID          string `json:"choice_id"`
	OtherChoiceID     string `json:"other_choice_id"`
	ChoiceIDWins      int    `json:"choice_id_wins"`
	OtherChoiceIDWins int    `json:"other_choice_id_wins"`
	Result            string `json:"result"`
}

// RankCount represents vote count at a specific rank
type RankCount struct {
	Rank  int `json:"rank"`
	Count int `json:"count"`
}

// RankedChoiceWinnerInfo represents winner information for ranked choice
type RankedChoiceWinnerInfo struct {
	PollChoices                     []PollChoiceOutput `json:"poll_choices"`
	CondorcetIRVUsedForEliminations bool               `json:"condorcet_irv_used_for_eliminations"`
}

// IRVRoundSummary represents instant runoff voting round summary
type IRVRoundSummary struct {
	RoundNumber        int         `json:"round_number"`
	Votes              []VoteCount `json:"votes"`
	TotalVotes         int         `json:"total_votes"`
	MinVotes           int         `json:"min_votes"`
	ExhaustedVotes     int         `json:"exhausted_votes"`
	TransferredVotes   []VoteCount `json:"transferred_votes"`
	Threshold          int         `json:"threshold"`
	EliminatedChoiceID string      `json:"eliminated_choice_id"`
	Message            string      `json:"message"`
}

// MeekSTVRoundSummary represents Meek STV round summary. Meek STV transfers
// fractions of ballots, so ITX sends ExhaustedVotes and Threshold (the quota)
// as decimals rounded to two places; they pass through unchanged.
// RoundNumber and TotalVotes are whole numbers.
type MeekSTVRoundSummary struct {
	RoundNumber       int                    `json:"round_number"`
	Votes             []MeekSTVVoteCount     `json:"votes"`
	TotalVotes        int                    `json:"total_votes"`
	ExhaustedVotes    float64                `json:"exhausted_votes"`
	Threshold         float64                `json:"threshold"`
	Message           string                 `json:"message"`
	ElectedChoices    []MeekSTVElectedChoice `json:"elected_choices"`
	EliminatedChoices []MeekSTVVoteCount     `json:"eliminated_choices"`
	TransferredVotes  []MeekSTVVoteCount     `json:"transferred_votes"`
	SurplusVotes      []MeekSTVVoteCount     `json:"surplus_votes"`
}

// VoteCount represents vote count for a choice
type VoteCount struct {
	ChoiceID   string  `json:"choice_id"`
	VoteCount  int     `json:"vote_count"`
	Percentage float64 `json:"percentage"`
}

// MeekSTVVoteCount represents vote count in Meek STV. ITX sends VoteCount as
// a decimal rounded to two places; it passes through unchanged.
type MeekSTVVoteCount struct {
	ChoiceID  string  `json:"choice_id"`
	VoteCount float64 `json:"vote_count"`
}

// MeekSTVElectedChoice represents an elected choice in Meek STV. ITX sends
// VoteCount and SurplusVotes as decimals rounded to two places; they pass
// through unchanged.
type MeekSTVElectedChoice struct {
	ChoiceID     string  `json:"choice_id"`
	VoteCount    float64 `json:"vote_count"`
	SurplusVotes float64 `json:"surplus_votes"`
}

// CommentResult represents the results for a single comment prompt, grouped with every response to it
type CommentResult struct {
	Prompt    PollCommentPromptOutput   `json:"prompt"`
	Responses []CommentResponseWithUser `json:"responses"`
}

// CommentResponseWithUser represents a voter's comment response with attribution, as returned in results.
// UserID, UserName, and ProfilePicture are omitted by ITX when the poll has pseudo_anonymity enabled.
// For ended pseudo-anonymous polls ITX also omits VoteID, VoteCreationTime and Abstained, so those
// are pointers: a supplied false/empty value stays present and a missing one stays absent.
type CommentResponseWithUser struct {
	VoteID           *string `json:"vote_id,omitempty"`
	UserID           string  `json:"user_id,omitempty"`
	CommentText      string  `json:"comment_text"`
	UserName         string  `json:"user_name,omitempty"`
	ProfilePicture   string  `json:"profile_picture,omitempty"`
	VoteCreationTime *string `json:"vote_creation_time,omitempty"`
	Abstained        *bool   `json:"abstained,omitempty"`
}
