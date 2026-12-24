package service

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/helpin-ai/helpin/server/internal/linkpreview"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

// Status dots use the workflow color where possible. Text is always included
// for notifications, screen readers and clients with different emoji palettes.
func slackStateIcon(color, stateType string) string {
	hex := strings.TrimPrefix(strings.TrimSpace(color), "#")
	if rgb, err := strconv.ParseUint(hex, 16, 24); err == nil && len(hex) == 6 {
		r, g, b := int(rgb>>16), int(rgb>>8&255), int(rgb&255)
		if max(r, g, b)-min(min(r, g), b) < 38 {
			return "⚪"
		}
		closest, best := "", 3*256*256
		for _, swatch := range []struct {
			icon    string
			r, g, b int
		}{
			{"🔴", 239, 68, 68}, {"🟠", 249, 130, 38}, {"🟡", 234, 185, 20}, {"🟢", 30, 174, 103}, {"🔵", 49, 128, 234}, {"🟣", 150, 81, 215},
		} {
			dr, dg, db := r-swatch.r, g-swatch.g, b-swatch.b
			if distance := dr*dr + dg*dg + db*db; distance < best {
				closest, best = swatch.icon, distance
			}
		}
		return closest
	}
	switch stateType {
	case model.PMStateTypeDone:
		return "🟢"
	case model.PMStateTypeStarted:
		return "🔵"
	case model.PMStateTypeBacklog:
		return "⚫"
	default:
		return "⚪"
	}
}

func slackTaskTypeIcon(value string) string {
	switch value {
	case model.PMTaskTypeBug:
		return "🐞"
	case model.PMTaskTypeFeature:
		return "✨"
	case model.PMTaskTypeChore:
		return "🔧"
	default:
		return "🏷️"
	}
}

func slackTaskLevel(value string) string {
	switch value {
	case model.PMTaskPriorityUrgent, model.PMTaskSeverityCritical:
		return "🔴"
	case model.PMTaskPriorityHigh, model.PMTaskSeverityMajor:
		return "🟠"
	case model.PMTaskPriorityMedium, model.PMTaskSeverityMinor:
		return "🟡"
	case model.PMTaskPriorityLow:
		return "🔵"
	default:
		return "⚪"
	}
}

func slackTaskValue(value string) string {
	if value == "" || value == "none" {
		return "None"
	}
	if parsed, err := time.Parse(time.DateOnly, value); err == nil {
		return parsed.Format("Jan 2, 2006")
	}
	return strings.ToUpper(value[:1]) + value[1:]
}

type slackTaskDelivery struct {
	Channel, Root, Task, Comment, Support, Inbox, Link, Actor, Grant string
	State, Priority, Severity, Kind, Deadline                        [2]string
	Blocked                                                          *bool
	Mode                                                             string `json:"mode,omitempty"`
	Created                                                          bool   `json:"created,omitempty"`
	IncludeTitle                                                     bool   `json:"include_title,omitempty"`
	StoppedCard                                                      string `json:"stopped_card,omitempty"`
}

type slackTaskChange struct{ icon, field, previous, current string }

// Suppress superseded fields if another edit landed before the worker ran.
// Never infer an actor from whichever activity happens to be most recent.
func (p slackTaskDelivery) changes(t repository.SlackTaskSummary) []slackTaskChange {
	var rows []slackTaskChange
	if p.State[0] != p.State[1] && p.State[1] == t.StateID && t.StateName != "" {
		rows = append(rows, slackTaskChange{slackStateIcon(t.StateColor, t.StateType), "Status", t.PreviousState, t.StateName})
	}
	add := func(values [2]string, current, icon, field string) {
		if values[0] != values[1] && values[1] == current {
			rows = append(rows, slackTaskChange{icon, field, slackTaskValue(values[0]), slackTaskValue(current)})
		}
	}
	add(p.Priority, t.Priority, slackTaskLevel(t.Priority), "Priority")
	add(p.Severity, t.Severity, slackTaskLevel(t.Severity), "Severity")
	add(p.Kind, t.TaskType, slackTaskTypeIcon(t.TaskType), "Type")
	add(p.Deadline, t.Deadline, "📅", "Due date")
	if p.Blocked != nil && *p.Blocked == t.Blocked {
		row := slackTaskChange{icon: "✅", current: "Unblocked"}
		if t.Blocked {
			row = slackTaskChange{icon: "⛔", current: "Blocked"}
		}
		rows = append(rows, row)
	}
	return rows
}

func (s *SlackService) taskAuthor(ctx context.Context, a *model.SupportChannelAccount, token, actor string, comment *model.PMComment) (feedSpeaker, error) {
	if comment != nil && (comment.AgentID != nil || comment.AgentRunID != nil || comment.AgentName != "") {
		return feedSpeaker{name: truncate(firstNonEmptyString(feedOneLine(comment.AgentName), "Helpin agent"), 100), icon: "🤖"}, nil
	}
	switch actor {
	case "system":
		return feedSpeaker{name: "Automation", icon: "⚙️"}, nil
	case taskGitAutomationActor:
		return feedSpeaker{name: "Git automation", icon: "⚙️"}, nil
	}
	if !isUUIDString(actor) {
		return feedSpeaker{name: "Task update"}, nil
	}
	name, id, err := s.repo.TaskAuthor(ctx, a.ID, a.WorkspaceID, actor)
	if err != nil {
		return feedSpeaker{}, err
	}
	author := feedSpeaker{name: truncate(firstNonEmptyString(feedOneLine(name), "Helpin member"), 100), colorSeed: actor}
	if id != "" {
		// Linking identifies the member, but does not grant permission to post
		// as them. Use their profile for attribution without sending a mention.
		lookup, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
		defer cancel()
		u, err := s.slackPerson(lookup, token, id)
		if err == nil && u.ID == id && !u.Deleted && !u.IsBot && u.TeamID == a.ExternalAccountID {
			if display := feedOneLine(u.displayName()); display != "" && !strings.Contains(display, "@") {
				author.name = truncate(display, 100)
			}
			if avatar, e := url.Parse(u.Profile.Image48); e == nil && avatar.Scheme == "https" && avatar.User == nil && (strings.HasSuffix(avatar.Hostname(), ".slack-edge.com") || strings.HasSuffix(avatar.Hostname(), ".slack.com")) {
				author.avatar = avatar.String()
			}
		}
	}
	return author, nil
}

func slackTaskFooter(author feedSpeaker, apiBase, href string) map[string]any {
	var elements []any
	avatar := author.avatar
	if avatar == "" && author.colorSeed != "" {
		avatar = linkpreview.InitialsAvatarURL(apiBase, supportTranscriptAvatarText(author.name, false), author.colorSeed)
	}
	if avatar != "" {
		elements = append(elements, map[string]any{"type": "image", "image_url": avatar, "alt_text": author.name})
	}
	// Keep names literal, including Slack formatting and mention syntax.
	if author.name != "" {
		elements = append(elements, slackText(strings.TrimSpace(author.icon+" "+author.name)+" ·"))
	}
	if href != "" {
		elements = append(elements, map[string]any{"type": "mrkdwn", "text": "<" + href + "|via Helpin>", "verbatim": true})
	} else {
		elements = append(elements, slackText("via Helpin"))
	}
	return map[string]any{"type": "context", "elements": elements}
}

func slackTaskURL(base string, t repository.SlackTaskSummary) string {
	if base == "" || t.Slug == "" {
		return ""
	}
	return strings.TrimRight(base, "/") + "/w/" + url.PathEscape(t.Slug) + "/pm/tasks/" + url.PathEscape(t.ID)
}

func slackTaskKeyElement(key, href string) map[string]any {
	if href == "" {
		return feedBold(key)
	}
	return map[string]any{"type": "link", "url": href, "text": key, "style": map[string]bool{"bold": true}}
}

// Outside two-way sync the task key is the only task information shared.
func slackTaskLinkCard(key, href string, p slackTaskDelivery, disconnected bool) (string, []any) {
	prefix, suffix := "🔗 Thread linked to ", ". Reply sync is off."
	switch {
	case disconnected:
		prefix, suffix = "🔗 Thread disconnected from ", "."
	case p.StoppedCard != "":
		prefix, suffix = "⏸️ Sync stopped for ", ". This thread is still linked."
	case p.Mode == model.SlackImport:
		prefix, suffix = "➡️ New replies from linked task editors will sync to ", "."
	case p.Created:
		prefix, suffix = "✨ Created ", " from this thread. Reply sync is off."
	}
	return prefix + key + suffix, []any{feedRichText("rich_text_section",
		map[string]string{"type": "text", "text": prefix}, slackTaskKeyElement(key, href),
		map[string]string{"type": "text", "text": suffix})}
}

func slackTaskCard(t repository.SlackTaskSummary, href string, includeTitle bool) (string, []any) {
	const prefix = "🔄 Two-way sync enabled for "
	key := model.FormatTaskKey(t.WorkspaceKey, t.DisplayID)
	text := prefix + key
	header := []any{map[string]string{"type": "text", "text": prefix}, slackTaskKeyElement(key, href)}
	if title := truncate(feedOneLine(t.Name), 350); includeTitle && title != "" {
		text += "\n" + title
		header = append(header, map[string]string{"type": "text", "text": "\n" + title})
	}
	blocks := []any{feedRichText("rich_text_section", header...)}
	var values []string
	if name := feedOneLine(t.StateName); name != "" {
		values = append(values, slackStateIcon(t.StateColor, t.StateType)+" "+name)
	}
	if t.Blocked {
		values = append(values, "⛔ Blocked")
	}
	if t.Priority != "" && t.Priority != "none" {
		values = append(values, slackTaskLevel(t.Priority)+" "+slackTaskValue(t.Priority)+" priority")
	}
	if t.Deadline != "" {
		values = append(values, "📅 Due "+slackTaskValue(t.Deadline))
	}
	if len(values) > 0 {
		line := strings.Join(values, " · ")
		text += "\n" + line
		blocks = append(blocks, map[string]any{"type": "context", "elements": []any{slackText(line)}})
	}
	return text, blocks
}

func slackChangeBlocks(key, href string, rows []slackTaskChange) (string, []any) {
	if len(rows) == 0 {
		return "", nil
	}
	link := slackTaskKeyElement(key, href)
	text := key + " updated"
	elements := []any{link, map[string]string{"type": "text", "text": " updated"}}
	if len(rows) == 1 {
		row := rows[0]
		if row.field == "" {
			prefix, suffix := row.icon+" ", " is now "+strings.ToLower(row.current)
			return prefix + key + suffix, []any{feedRichText("rich_text_section",
				map[string]string{"type": "text", "text": prefix}, link, map[string]string{"type": "text", "text": suffix})}
		}
		prefix := row.icon + " " + row.field + " changed on "
		text = prefix + key
		elements = []any{map[string]string{"type": "text", "text": prefix}, link}
	}
	for _, row := range rows {
		prefix := "\n"
		if len(rows) > 1 {
			prefix += row.icon + " "
			if row.field != "" {
				prefix += row.field + "  "
			}
		}
		if row.previous != "" {
			prefix += feedOneLine(row.previous) + " → "
		}
		value := feedOneLine(row.current)
		text += prefix + value
		elements = append(elements, map[string]string{"type": "text", "text": prefix}, feedBold(value))
	}
	return text, []any{feedRichText("rich_text_section", elements...)}
}
