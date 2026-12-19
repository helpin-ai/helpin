package model

const (
	SlackLinked = "linked"
	SlackImport = "import"
	SlackTwoWay = "two_way"
)

type SlackTaskThread struct {
	LinkID       string `json:"id"`
	ChannelID    string `json:"-"`
	ThreadTS     string `json:"-"`
	ChannelLabel string `json:"channel"`
	SyncMode     string `json:"mode"`
	SourceURL    string `json:"permalink,omitempty"`
	CommentID    string `json:"comment_id,omitempty"`
	Replies      int    `json:"replies"`
	Project      bool   `json:"project"`
	CanSend      *bool  `json:"can_send"`
}

type SlackTaskThreads struct {
	Connected bool              `json:"connected"`
	Threads   []SlackTaskThread `json:"threads"`
}

type SlackTaskThreadInput struct {
	Permalink     string `json:"permalink"`
	Mode          string `json:"mode"`
	ImportHistory bool   `json:"import_history"`
}
