package service

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func TestSlackTaskStatusColor(t *testing.T) {
	for _, tc := range []struct{ color, kind, icon string }{
		{"#8b5cf6", "started", "🟣"}, {"#16a34a", "done", "🟢"}, {"#3b82f6", "started", "🔵"},
		{"#ef4444", "done", "🔴"}, {"#a0a0a0", "unstarted", "⚪"}, {"", "done", "🟢"},
		{"invalid", "started", "🔵"}, {"", "backlog", "⚫"}, {"", "unstarted", "⚪"},
	} {
		if got := slackStateIcon(tc.color, tc.kind); got != tc.icon {
			t.Errorf("%s %s got %s want %s", tc.color, tc.kind, got, tc.icon)
		}
	}
}

func TestSlackTaskChangePresentation(t *testing.T) {
	task := repository.SlackTaskSummary{
		ID: "task", Slug: "demo", WorkspaceKey: "ENG", DisplayID: 42, Name: "Fix <@U1> checkout",
		StateID: "review", StateName: "In review", PreviousState: "Released", StateType: "started", StateColor: "#8b5cf6",
		Priority: "high", Deadline: "2026-12-24",
	}
	href := slackTaskURL("https://helpin.example", task)
	card, blocks := slackTaskCard(task, href, false)
	for _, want := range []string{"🔄 Two-way sync enabled for", "ENG-42", "🟣 In review", "🟠 High priority", "📅 Due Dec 24, 2026"} {
		if !strings.Contains(card, want) || !strings.Contains(fmt.Sprint(blocks), want) {
			t.Errorf("card missing %s: %v %v", want, card, blocks)
		}
	}
	if !strings.Contains(fmt.Sprint(blocks), "https://helpin.example/w/demo/pm/tasks/task") || strings.Contains(card+fmt.Sprint(blocks), task.Name) {
		t.Errorf("missing link or repeated title: %v", blocks)
	}
	card, blocks = slackTaskCard(task, href, true)
	if strings.Count(card, task.Name) != 1 || strings.Count(fmt.Sprint(blocks), task.Name) != 1 || strings.Contains(fmt.Sprint(blocks), "type:user") {
		t.Errorf("expected a single literal title on the initial card: %s %v", card, blocks)
	}
	p := slackTaskDelivery{State: [2]string{"released", "review"}, Priority: [2]string{"low", "high"}, Deadline: [2]string{"", task.Deadline}}
	text, blocks := slackChangeBlocks("ENG-42", href, p.changes(task))
	if strings.Count(text, "ENG-42") != 1 || strings.Count(fmt.Sprint(blocks), "ENG-42") != 1 || !strings.Contains(fmt.Sprint(blocks), href) {
		t.Errorf("expected one task link for a combined change: %s %v", text, blocks)
	}
	for _, want := range []string{"🟣 Status", "Released → In review", "🟠 Priority", "Low → High", "📅 Due date", "None → Dec 24, 2026"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %s: %s", want, text)
		}
	}
	if !strings.Contains(fmt.Sprint(blocks), "bold:true") {
		t.Fatalf("missing destination emphasis: %v", blocks)
	}
	task.Severity = "minor"
	p.Severity = [2]string{"major", "minor"}
	if text, _ := slackChangeBlocks("ENG-42", href, p.changes(task)); !strings.Contains(text, "🟡 Severity  Major → Minor") {
		t.Errorf("missing minor severity indicator: %v", text)
	}
	task.Severity = "critical"
	task.StateID = "next"
	task.Priority = "urgent"
	if rows := p.changes(task); len(rows) != 1 || rows[0].field != "Due date" {
		t.Fatalf("stale attributes included: %v", rows)
	}
	task.Deadline = ""
	if len(p.changes(task)) != 0 {
		t.Fatal("superseded update still shared")
	}
	p = slackTaskDelivery{Deadline: [2]string{"2026-12-24", ""}, Blocked: new(bool)}
	text, _ = slackChangeBlocks("ENG-42", href, p.changes(task))
	if !strings.Contains(text, "Dec 24, 2026 → None") || !strings.Contains(text, "✅ Unblocked") {
		t.Fatalf("clear: %s", text)
	}
}

func TestSlackSingleTaskChange(t *testing.T) {
	const href = "https://helpin.example/w/demo/pm/tasks/task"
	for _, tc := range []struct {
		name string
		row  slackTaskChange
		want string
	}{
		{
			name: "status",
			row:  slackTaskChange{icon: "🟢", field: "Status", previous: "Ready", current: "Done"},
			want: "🟢 Status changed on ENG-42\nReady → Done",
		},
		{
			name: "priority",
			row:  slackTaskChange{icon: "🔴", field: "Priority", previous: "High", current: "Urgent"},
			want: "🔴 Priority changed on ENG-42\nHigh → Urgent",
		},
		{
			name: "unknown previous state",
			row:  slackTaskChange{icon: "🟣", field: "Status", current: "In review"},
			want: "🟣 Status changed on ENG-42\nIn review",
		},
		{name: "blocked", row: slackTaskChange{icon: "⛔", current: "Blocked"}, want: "⛔ ENG-42 is now blocked"},
		{name: "unblocked", row: slackTaskChange{icon: "✅", current: "Unblocked"}, want: "✅ ENG-42 is now unblocked"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := []slackTaskChange{tc.row}
			text, blocks := slackChangeBlocks("ENG-42", href, rows)
			if text != tc.want || !strings.Contains(fmt.Sprint(blocks), href) || strings.Count(fmt.Sprint(blocks), "ENG-42") != 1 {
				t.Fatalf("incorrect change: %q %v", text, blocks)
			}
			_, blocks = slackChangeBlocks("ENG-42", "", rows)
			if strings.Contains(fmt.Sprint(blocks), "type:link") || !strings.Contains(fmt.Sprint(blocks), "ENG-42") {
				t.Errorf("expected a plain key without an app URL: %v", blocks)
			}
		})
	}
}

func TestSlackTaskNonHumanAttribution(t *testing.T) {
	s := &SlackService{}
	agent, err := s.taskAuthor(context.Background(), nil, "", "", &model.PMComment{AgentName: "Test agent", AgentID: strPtr("agent")})
	if err != nil || agent.name != "Test agent" || agent.icon != "🤖" {
		t.Fatalf("agent reply: %+v %v", agent, err)
	}
	automation, err := s.taskAuthor(context.Background(), nil, "", "system", nil)
	if err != nil || automation.name != "Automation" {
		t.Fatalf("automation: %+v %v", automation, err)
	}
	git, err := s.taskAuthor(context.Background(), nil, "", taskGitAutomationActor, nil)
	if err != nil || git.name != "Git automation" {
		t.Fatalf("Git automation: %+v %v", git, err)
	}
}
