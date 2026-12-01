package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"unicode"
)

type supportAPI struct {
	base, token string
	client      *http.Client
}

func (api supportAPI) get(path string, q url.Values, target any) error {
	req, err := http.NewRequest(http.MethodGet, api.base+path+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+api.token)
	resp, err := api.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s", path, resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(target)
}

type listNames []string

func (v *listNames) String() string { return strings.Join(*v, ", ") }
func (v *listNames) Set(s string) error {
	if strings.TrimSpace(s) == "" {
		return errors.New("expected a tag name or ID")
	}
	*v = append(*v, s)
	return nil
}

type supportCandidate struct {
	ID          string
	UserID      string `json:"user_id"`
	Name        string
	DisplayName string `json:"display_name"`
}

func (api supportAPI) resolve(path, key, value string) (string, error) {
	q := url.Values{"limit": {"100"}}
	if key == "members" {
		q.Set("search", value)
	}
	var matches []supportCandidate
	for {
		var result struct{ Data map[string]json.RawMessage }
		if err := api.get(path, q, &result); err != nil {
			return "", err
		}
		var page []supportCandidate
		if err := json.Unmarshal(result.Data[key], &page); err != nil {
			return "", err
		}
		for _, c := range page {
			if key == "members" {
				c.ID = c.UserID
				c.Name = c.DisplayName
			}
			if c.ID != "" && strings.Contains(strings.ToLower(c.Name), strings.ToLower(value)) {
				matches = append(matches, c)
			}
		}
		if key != "members" {
			if len(page) == 100 {
				return "", fmt.Errorf("%s directory reached its 100-entry limit; use an explicit ID", key)
			}
			break
		}
		var next *int
		if raw := result.Data["next_offset"]; raw != nil {
			if err := json.Unmarshal(raw, &next); err != nil {
				return "", err
			}
		}
		if next == nil {
			break
		}
		current, _ := strconv.Atoi(q.Get("offset"))
		if *next <= current {
			return "", errors.New("invalid member directory pagination")
		}
		q.Set("offset", strconv.Itoa(*next))
	}
	var exact []supportCandidate
	for _, c := range matches {
		if strings.EqualFold(value, c.Name) {
			exact = append(exact, c)
		}
	}
	if len(exact) > 0 {
		matches = exact
	}
	switch len(matches) {
	case 0:
		return "", fmt.Errorf("no matching %s for %q", key, value)
	case 1:
		return matches[0].ID, nil
	}
	var options []string
	for _, c := range matches {
		options = append(options, fmt.Sprintf("%q (%s)", c.Name, c.ID))
	}
	return "", fmt.Errorf("ambiguous %s %q; choose an ID: %s", key, value, strings.Join(options, ", "))
}

func (a *app) supportAPI() (supportAPI, error) {
	base := strings.TrimRight(os.Getenv("HELPIN_API_BASE_URL"), "/")
	if base == "" {
		base = "https://api.helpin.ai/public/v1"
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !(u.Scheme == "https" || (u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"))) {
		return supportAPI{}, errors.New("expected an HTTPS API base URL or HTTP loopback URL")
	}
	token := os.Getenv("HELPIN_API_TOKEN")
	if token == "" {
		return supportAPI{}, errors.New("set HELPIN_API_TOKEN to a workspace-scoped public API bearer token")
	}
	client := *a.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return supportAPI{base, token, &client}, nil
}

const replyQueueExample = "Conversations needing a reply:\n  helpin support conversations list --needs-human-reply --json"

func (a *app) support(args []string) error {
	const usage = "Usage: helpin support conversations list [options] | tasks <conversation-id> [options]"
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" ||
		(len(args) == 2 && args[0] == "conversations" && (args[1] == "--help" || args[1] == "-h")) {
		fmt.Fprintln(a.out, usage+"\n\n"+replyQueueExample)
		return nil
	}
	if len(args) >= 2 && args[0] == "conversations" && args[1] == "tasks" {
		return a.supportConversationTasks(args[2:])
	}
	if len(args) < 2 || args[0] != "conversations" || args[1] != "list" {
		return errors.New(usage)
	}
	fs := flag.NewFlagSet("support conversations list", flag.ContinueOnError)
	fs.SetOutput(a.out)
	fs.Usage = func() {
		fmt.Fprintln(a.out, "Usage: helpin support conversations list [options]\n\n"+replyQueueExample+"\n\nSet HELPIN_API_TOKEN to a workspace-scoped public API bearer token. HELPIN_API_BASE_URL overrides the hosted /public/v1 endpoint.")
		fs.PrintDefaults()
	}
	inbox := fs.String("inbox", "", "Inbox name")
	inboxID := fs.String("inbox-id", "", "Inbox ID or shared")
	owner := fs.String("assignee", "", "Member display name, me, or unassigned")
	ownerID := fs.String("assignee-id", "", "Member user ID")
	var tags, tagIDs listNames
	fs.Var(&tags, "tag", "Tag name (repeatable)")
	fs.Var(&tagIDs, "tag-id", "Tag ID (repeatable)")
	priority := fs.String("priority", "", "low, medium, high, or urgent")
	status := fs.String("status", "", "Conversation status")
	search := fs.String("search", "", "Conversation search text")
	reply := fs.Bool("needs-human-reply", false, "Only conversations waiting for a human reply (use =false for the opposite)")
	view := fs.String("view", "summary", "summary or full")
	asJSON := fs.Bool("json", false, "Print the complete JSON response")
	limit := fs.Int("limit", 25, "Page size (1–100)")
	offset := fs.Int("offset", 0, "Zero-based offset")
	if err := fs.Parse(args[2:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 || *limit < 1 || *limit > 100 || *offset < 0 || (*view != "summary" && *view != "full") {
		return errors.New("invalid list options; see --help")
	}
	if (*inbox != "" && *inboxID != "") || (*owner != "" && *ownerID != "") {
		return errors.New("specify either a name or its ID")
	}
	api, err := a.supportAPI()
	if err != nil {
		return err
	}
	if *inbox != "" {
		*inboxID, err = api.resolve("/support/inboxes", "inboxes", *inbox)
		if err != nil {
			return err
		}
	}
	if *owner == "me" || *owner == "unassigned" {
		*ownerID = *owner
	} else if *owner != "" {
		*ownerID, err = api.resolve("/members", "members", *owner)
		if err != nil {
			return err
		}
	}
	q := url.Values{"view": {*view}, "limit": {strconv.Itoa(*limit)}, "offset": {strconv.Itoa(*offset)}}
	for k, v := range map[string]string{"inbox_id": *inboxID, "assigned_to": *ownerID, "priority": *priority, "status": *status, "search": *search} {
		if v != "" {
			q.Set(k, v)
		}
	}
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "needs-human-reply" {
			q.Set("needs_human_reply", strconv.FormatBool(*reply))
		}
	})
	for _, name := range tags {
		id, err := api.resolve("/support/tags", "tags", name)
		if err != nil {
			return err
		}
		tagIDs = append(tagIDs, id)
	}
	for _, id := range tagIDs {
		q.Add("tag_ids", id)
	}
	var raw json.RawMessage
	if err := api.get("/support/conversations", q, &raw); err != nil {
		return err
	}
	if *asJSON || *view == "full" {
		return json.NewEncoder(a.out).Encode(raw)
	}
	return printSupportTable(a.out, raw)
}

func printSupportTable(out io.Writer, raw json.RawMessage) error {
	var result struct {
		Data struct {
			Items []struct {
				ID, Subject, Priority, Status string
				NeedsReply                    bool `json:"needs_human_reply"`
			}
			Total int
			Next  *int `json:"next_offset"`
		}
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return err
	}

	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tPRIORITY\tSTATUS\tNEEDS REPLY\tSUBJECT")
	for _, row := range result.Data.Items {
		fmt.Fprintf(w, "%s\t%s\t%s\t%t\t%s\n", supportTableCell(row.ID), supportTableCell(row.Priority), supportTableCell(row.Status), row.NeedsReply, supportTableCell(row.Subject))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(out, "%d of %d conversations", len(result.Data.Items), result.Data.Total)
	if result.Data.Next != nil {
		fmt.Fprintf(out, " (next --offset %d)", *result.Data.Next)
	}
	_, err := fmt.Fprintln(out)
	return err
}

func supportTableCell(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}

func (a *app) supportConversationTasks(args []string) error {
	const usage = "Usage: helpin support conversations tasks <conversation-id> [--query text] [--json | --reply] [--limit N] [--offset N]"
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(a.out, usage)
		return nil
	}
	if len(args) == 0 {
		return errors.New(usage)
	}
	id := strings.TrimSpace(args[0])
	if id == "" || strings.HasPrefix(id, "-") || id == "." || id == ".." || strings.ContainsAny(id, "/\\") {
		return errors.New(usage)
	}
	fs := flag.NewFlagSet("support conversations tasks", flag.ContinueOnError)
	fs.SetOutput(a.out)
	fs.Usage = func() { fmt.Fprintln(a.out, usage); fs.PrintDefaults() }
	query := fs.String("query", "", "Literal text in the task title")
	reply := fs.Bool("reply", false, "Print a handoff reply for a title query on the first page")
	asJSON := fs.Bool("json", false, "Print the complete JSON response")
	limit := fs.Int("limit", 25, "Page size (1–100)")
	offset := fs.Int("offset", 0, "Zero-based offset")
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 || *limit < 1 || *limit > 100 || *offset < 0 {
		return errors.New(usage)
	}
	if *reply && (*asJSON || *offset != 0 || strings.TrimSpace(*query) == "") {
		return errors.New("--reply requires --query on the first page and cannot be combined with --json")
	}
	api, err := a.supportAPI()
	if err != nil {
		return err
	}
	var raw json.RawMessage
	q := url.Values{"limit": {strconv.Itoa(*limit)}, "offset": {strconv.Itoa(*offset)}}
	if strings.TrimSpace(*query) != "" {
		q.Set("query", strings.TrimSpace(*query))
	}
	if err := api.get("/support/conversations/"+url.PathEscape(id)+"/tasks", q, &raw); err != nil {
		return err
	}
	if *asJSON {
		return json.NewEncoder(a.out).Encode(raw)
	}
	var result struct {
		Data struct {
			Items []struct {
				Key     string `json:"task_key"`
				Name    string
				Primary bool `json:"is_primary"`
			}
			Next           *int   `json:"next_offset"`
			TitleMatch     string `json:"title_match"`
			SuggestedReply string `json:"suggested_reply"`
		}
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return err
	}
	if *reply {
		switch {
		case result.Data.Next != nil:
			_, err = fmt.Fprintf(a.out, "More linked tasks match. Narrow the query or list the next page with --offset %d.\n", *result.Data.Next)
		case result.Data.TitleMatch == "none":
			_, err = fmt.Fprintln(a.out, "No visible linked task title matches. Review the links without --query.")
		case result.Data.SuggestedReply != "":
			_, err = fmt.Fprintln(a.out, supportTableCell(result.Data.SuggestedReply))
		default:
			return errors.New("list the matching tasks without --reply because this server did not return a handoff reply")
		}
		return err
	}
	if len(result.Data.Items) == 0 {
		_, err := fmt.Fprintln(a.out, "No visible linked tasks on this page.")
		return err
	}
	w := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "TASK\tLINK\tTITLE")
	for _, row := range result.Data.Items {
		role := "related"
		if row.Primary {
			role = "primary"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\n", supportTableCell(row.Key), role, supportTableCell(row.Name))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if result.Data.Next != nil {
		_, err = fmt.Fprintf(a.out, "Next page: --offset %d\n", *result.Data.Next)
	}
	return err
}
