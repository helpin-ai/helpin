package model

import "testing"

func TestCustomerChatContent(t *testing.T) {
	tests := []struct {
		name       string
		senderType string
		content    string
		want       string
	}{
		{name: "team reply drops underline tags", senderType: "user", content: "Please <u>read</u> this", want: "Please read this"},
		{name: "ai reply drops underline tags", senderType: "ai", content: "<u>Note</u>", want: "Note"},
		{name: "customer text is unchanged", senderType: "customer", content: "I typed <u>this</u>", want: "I typed <u>this</u>"},
		{name: "text without tags is unchanged", senderType: "user", content: "a < b > c", want: "a < b > c"},
		{name: "table cell break becomes a space", senderType: "user", content: "| a<br>b |", want: "| a b |"},
		{name: "inline code keeps its tags", senderType: "user", content: "Use `<br>` and <u>this</u>", want: "Use `<br>` and this"},
		{name: "code block keeps its tags", senderType: "ai", content: "<u>Hi</u>\n```html\n<u>a</u><br>\n```\n<br>", want: "Hi\n```html\n<u>a</u><br>\n```\n "},
		{name: "quoted code preserves tags", senderType: "user", content: "> ~~~html\n> <u>x</u><br>\n> ~~~\n<u>ok</u>", want: "> ~~~html\n> <u>x</u><br>\n> ~~~\nok"},
		{name: "indented code preserves tags", senderType: "user", content: "    <u>x</u>\n\n<u>ok</u>", want: "    <u>x</u>\n\nok"},
		{name: "unclosed backticks are plain text", senderType: "user", content: "a ` <u>b</u>", want: "a ` b"},
		{name: "escaped backtick is not code", senderType: "user", content: "\\`<u>b</u>`", want: "\\`b`"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := CustomerChatContent(tt.senderType, tt.content); got != tt.want {
				t.Errorf("CustomerChatContent(%q, %q) = %q, want %q", tt.senderType, tt.content, got, tt.want)
			}
		})
	}
}

func TestPublicWidgetMessage_StripsUnderline(t *testing.T) {
	msg := &SupportMessage{SenderType: "user", Content: "Hi <u>there</u>", Metadata: "{}"}
	got := PublicWidgetMessage(msg)
	if got == nil {
		t.Fatal("PublicWidgetMessage() = nil, want a public message")
	}
	if got.Content != "Hi there" {
		t.Errorf("PublicWidgetMessage().Content = %q, want %q", got.Content, "Hi there")
	}
}

func TestComposerMarkupLeavesPreviews(t *testing.T) {
	last := "Please <u>read</u> this<br>now"
	conversations := PublicWidgetConversations([]SupportConversation{{ID: "c", LastMessage: &last}})
	if got := *conversations[0].LastMessage; got != "Please read this now" {
		t.Errorf("widget last message = %q, want the tags removed", got)
	}
	if got := PortalMessagePreview("| a<br>b |\n\n<u>Note</u>"); got != "| a b | Note" {
		t.Errorf("PortalMessagePreview() = %q, want the tags removed", got)
	}
}
