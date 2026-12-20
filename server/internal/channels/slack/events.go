// Package slack handles Slack's signed Events API and Web API protocol.
package slack

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
)

// Verify authenticates the untouched request body and limits replay to five minutes.
func Verify(secret, stamp, signature string, body []byte, now time.Time) bool {
	seconds, err := strconv.ParseInt(stamp, 10, 64)
	if err != nil || secret == "" || seconds < now.Unix()-300 || seconds > now.Unix()+300 {
		return false
	}
	encoded, ok := strings.CutPrefix(signature, "v0=")
	if !ok {
		return false
	}
	expected, err := hex.DecodeString(encoded)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("v0:" + stamp + ":"))
	mac.Write(body)
	return hmac.Equal(expected, mac.Sum(nil))
}

// Envelope identifies the installation and delivery.
type Envelope struct {
	Type      string  `json:"type"`
	Challenge string  `json:"challenge"`
	TeamID    string  `json:"team_id"`
	EventID   string  `json:"event_id"`
	EventTime int64   `json:"event_time"`
	Event     Message `json:"event"`
}

// Message carries the original Slack IDs as strings to preserve timestamp precision.
type Message struct {
	ChannelType      string `json:"channel_type,omitempty"`
	Tab              string `json:"tab,omitempty"`
	OldChannelID     string `json:"old_channel_id,omitempty"`
	NewChannelID     string `json:"new_channel_id,omitempty"`
	CurrentChannelID string `json:"-"`
	Type             string `json:"type"`
	Subtype          string `json:"subtype"`
	Channel          string `json:"channel"`
	User             string `json:"user"`
	Team             string `json:"team"`
	BotID            string `json:"bot_id"`
	TS               string `json:"ts"`
	ThreadTS         string `json:"thread_ts"`
	Text             string `json:"text"`
	Files            []File `json:"files"`
	Tokens           *struct {
		OAuth []string `json:"oauth"`
	} `json:"tokens,omitempty"`
	Blocks []struct {
		BlockID string `json:"block_id"`
	} `json:"blocks,omitempty"`

	// Parent caches the exact thread root during routing of a single event.
	Parent *Message `json:"-"`
}

// File holds only the metadata required to schedule an authenticated download.
type File struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Mime string `json:"mimetype"`
	Size int64  `json:"size"`
}

// Destination is the current Slack API address, even for a job queued before a rename.
func (m Message) Destination() string {
	if m.CurrentChannelID != "" {
		return m.CurrentChannelID
	}
	return m.Channel
}

// Root identifies the conversation independently of the individual sender.
func (m Message) Root() string {
	if m.ThreadTS != "" {
		return m.ThreadTS
	}
	return m.TS
}

// TaskReplyEvent marks Helpin-originated posts, including posts made with
// a user token that have no bot_id.
const TaskReplyEvent = "helpin_task_reply"

// IsTaskReply recognizes the footer even if Slack delivers the event before
// its Web API response has returned a timestamp.
func (m Message) IsTaskReply() bool {
	for _, block := range m.Blocks {
		if strings.HasPrefix(block.BlockID, TaskReplyEvent+"_") {
			return true
		}
	}
	return false
}

// HumanMessage admits ordinary channel messages and file shares, excluding echoes.
func (m Message) HumanMessage() bool {
	return (m.Type == "message" || m.Type == "app_mention") && (m.Subtype == "" || m.Subtype == "file_share") && m.BotID == "" && !m.IsTaskReply() && m.User != "" && m.TS != "" && m.Channel != ""
}

// Parse decodes an authenticated callback.
func Parse(body []byte) (Envelope, error) {
	var e Envelope
	if err := json.Unmarshal(body, &e); err != nil {
		return e, err
	}
	if e.Type == "event_callback" && (e.TeamID == "" || e.EventID == "") {
		return e, errors.New("incomplete Slack event envelope")
	}
	return e, nil
}
