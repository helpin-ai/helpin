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
	card, blocks := slackTaskCard(task, slackTaskURL("https://helpin.example", task))
	for _, want := range []string{"ENG-42", "Fix <@U1> checkout", "🟣 In review", "🟠 High priority", "📅 Due Dec 24, 2026"} {
		if !strings.Contains(card, want) || !strings.Contains(fmt.Sprint(blocks), want) {
			t.Errorf("card missing %s: %v %v", want, card, blocks)
		}
	}
	if !strings.Contains(fmt.Sprint(blocks), "https://helpin.example/w/demo/pm/tasks/task") || strings.Contains(fmt.Sprint(blocks), "type:user") {
		t.Errorf("missing link or unwanted mention: %v", blocks)
	}
	p := slackTaskDelivery{State: [2]string{"released", "review"}, Priority: [2]string{"low", "high"}, Deadline: [2]string{"", task.Deadline}}
	text, blocks := slackChangeBlocks(p.changes(task))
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
	if text, _ := slackChangeBlocks(p.changes(task)); !strings.Contains(text, "🟡 Severity  Major → Minor") {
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
	text, _ = slackChangeBlocks(p.changes(task))
	if !strings.Contains(text, "Dec 24, 2026 → None") || !strings.Contains(text, "✅ Unblocked") {
		t.Fatalf("clear: %s", text)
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
