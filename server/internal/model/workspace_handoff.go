package model

// MemberTaskImpact summarizes the open assignments affected by offboarding.
type MemberTaskImpact struct {
	Open       int64 `json:"open"`
	SoleActive int64 `json:"sole_active"`
}

// MemberTaskHandoff is an explicit choice to remove or transfer open assignments.
type MemberTaskHandoff struct {
	Action              string `json:"action"`
	ReplacementMemberID string `json:"replacement_member_id,omitempty"`
}
