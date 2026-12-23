package service

import (
	"fmt"
	"strings"

	"github.com/google/uuid"
)

type createTaskCommandInput struct {
	Name           string   `json:"name"`
	Description    *string  `json:"description"`
	TaskType       string   `json:"task_type"`
	Estimate       *int     `json:"estimate"`
	Priority       *string  `json:"priority"`
	Severity       *string  `json:"severity"`
	EpicID         *string  `json:"epic_id"`
	SprintID       *string  `json:"sprint_id"`
	TeamID         string   `json:"team_id"`
	WorkflowID     *string  `json:"workflow_id"`
	StateID        *string  `json:"state_id"`
	OwnerMemberIDs []string `json:"owner_member_ids"`
	LabelIDs       []string `json:"label_ids"`
	Deadline       *string  `json:"deadline"`
	Blocked        *bool    `json:"blocked"`
	Blocker        *string  `json:"blocker"`
	ChecklistItems []struct {
		Text       string  `json:"text"`
		Position   *int    `json:"position"`
		AssigneeID *string `json:"assignee_id"`
		DueDate    *string `json:"due_date"`
	} `json:"checklist_items"`
	SupportConversationID string `json:"support_conversation_id"`
}

// Validate the complete set before checking any links. The runtime can correct
// all invalid fields at once and skip identical calls that it already rejected.
func (req *createTaskCommandInput) validateIDs() error {
	var invalid []string
	check := func(field, value string) {
		// Older command clients use an empty string for an omitted optional ID.
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		id, err := uuid.Parse(value)
		if err != nil || id == uuid.Nil || (len(value) != 36 && len(value) != 32) {
			invalid = append(invalid, field)
		}
	}
	check("team_id", req.TeamID)
	check("epic_id", commandDerefString(req.EpicID))
	check("sprint_id", commandDerefString(req.SprintID))
	check("workflow_id", commandDerefString(req.WorkflowID))
	check("state_id", commandDerefString(req.StateID))
	check("support_conversation_id", req.SupportConversationID)
	for i, id := range req.OwnerMemberIDs {
		check(fmt.Sprintf("owner_member_ids[%d]", i), id)
	}
	for i, id := range req.LabelIDs {
		check(fmt.Sprintf("label_ids[%d]", i), id)
	}
	for i, item := range req.ChecklistItems {
		check(fmt.Sprintf("checklist_items[%d].assignee_id", i), commandDerefString(item.AssigneeID))
	}
	if len(invalid) != 0 {
		return errCommandArguments(fmt.Sprintf("Invalid UUID in %s. Use the actual IDs for the requested links and assignments. Omit unused optional fields or pass null. Never use placeholder strings.", strings.Join(invalid, ", ")))
	}
	return nil
}
