package inboundhtml

import (
	"regexp"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/net/html"
)

// ReplyDelimiter separates the sender's reply from Helpin's outgoing email.
const ReplyDelimiter = "-- Please type your reply above this line --"

var (
	_replyYear        = regexp.MustCompile(`\b(?:19|20)[0-9]{2}\b`)
	_replyDay         = regexp.MustCompile(`\b(?:0?[1-9]|[12][0-9]|3[01])\b`)
	_replyAttribution = regexp.MustCompile(`(?i)^(?:on .+ wrote|op .+ schreef(?: .+)?|am .+ schrieb .+|` +
		`le .+ a écrit|el .+ escribió|il .+ ha scritto|em .+ escreveu)\s*[:：]$`)
	_originalMessage = regexp.MustCompile(`(?i)^-{3,} *origineel bericht *-{3,}$`)
)

// Mark the header and its own history block together. Marking all subsequent
// siblings would also hide answers interleaved between quotations.
func markReplyBlocks(doc *goquery.Document, confidence string) string {
	var lastBody *html.Node
	doc.Find("blockquote, div").Each(func(_ int, candidate *goquery.Selection) {
		node := candidate.Get(0)
		if node.Data == "div" && !isOriginalMessageHeader(node) {
			return
		}
		if candidate.ParentsFiltered("blockquote, pre, code, ["+QuotedAttr+"='true']").Length() > 0 {
			return
		}
		start, end := node, node
		var delimiter bool
		if node.Data == "blockquote" {
			delimiter = hasReplyDelimiter(node)
			if header := attributionBefore(node); header != nil {
				start = header
			} else if !delimiter {
				return
			}
		} else {
			end = nextContent(node)
			if end == nil || end.Type != html.ElementNode || end.Data != "div" {
				return
			}
		}
		if !hasReplyAbove(start, lastBody) {
			return
		}
		candidate.AddNodes(start, end).SetAttr(QuotedAttr, "true")
		lastBody = end
		if delimiter {
			confidence = ProjectionConfidenceHigh
		} else if confidence == ProjectionConfidenceNone {
			confidence = ProjectionConfidenceMedium
		}
	})
	return confidence
}

func isOriginalMessageHeader(node *html.Node) bool {
	first := node.FirstChild
	if first == nil || first.Type != html.TextNode || !strings.HasPrefix(strings.TrimSpace(first.Data), "---") {
		return false
	}
	lines := headerLines(node)
	return len(lines) == 5 && _originalMessage.MatchString(lines[0]) && mailHeader(lines[1:])
}

func attributionBefore(body *html.Node) *html.Node {
	header := previousContent(body)
	// Some clients wrap just the blockquote in one extra div.
	if header == nil && body.Parent.Data == "div" && nextContent(body) == nil {
		header = previousContent(body.Parent)
	}
	if header == nil || header.Type != html.ElementNode || (header.Data != "p" && header.Data != "div") {
		return nil
	}
	lines := headerLines(header)
	if len(lines) == 1 && len(lines[0]) <= 400 && _replyYear.MatchString(lines[0]) &&
		_replyDay.MatchString(lines[0]) && _replyAttribution.MatchString(lines[0]) {
		return header
	}
	if mailHeader(lines) {
		return header
	}
	return nil
}

// A standalone line in a paragraph can be nested in spans. An example in
// prose or code, or a delimiter inside another citation, is not a boundary.
func hasReplyDelimiter(body *html.Node) bool {
	for node := range body.Descendants() {
		if node.Type != html.TextNode || strings.TrimSpace(node.Data) != ReplyDelimiter {
			continue
		}
		parent := node.Parent
		for parent != body && parent.Data == "span" {
			parent = parent.Parent
		}
		if parent != body && parent.Data != "p" && parent.Data != "div" {
			continue
		}
		lines := headerLines(parent)
		if len(lines) == 0 || lines[0] != ReplyDelimiter {
			continue
		}
		for parent != body && (parent.Data == "div" || parent.Data == "p") {
			parent = parent.Parent
		}
		if parent == body {
			return true
		}
	}
	return false
}

// Only accept a complete set of header rows, with no free-form lines.
func mailHeader(lines []string) bool {
	if len(lines) != 4 {
		return false
	}
	var from, to, sent, subject bool
	for _, line := range lines {
		key, value, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(value) == "" {
			return false
		}
		label := normalizeHeaderLabel(key)
		role := wordHeaderRoles[label]
		if label == "op" { // Dutch date row
			role = "sent"
		}
		switch role {
		case "from":
			from = strings.Contains(value, "@")
		case "to":
			to = true
		case "subject":
			subject = true
		case "sent":
			sent = _replyYear.MatchString(value)
		}
	}
	return from && to && sent && subject
}

// Read inline markup as text, preserving breaks between mail header rows.
// Reject containers that could also hold a reply or an attachment.
func headerLines(node *html.Node) []string {
	var text strings.Builder
	for child := range node.Descendants() {
		switch child.Type {
		case html.TextNode:
			if text.Len()+len(child.Data) > 1600 {
				return nil
			}
			text.WriteString(strings.ReplaceAll(child.Data, "\n", " "))
		case html.ElementNode:
			switch child.Data {
			case "br":
				text.WriteByte('\n')
			case "a", "span", "b", "strong", "em", "i", "font":
			default:
				return nil
			}
		}
	}
	var lines []string
	for line := range strings.SplitSeq(text.String(), "\n") {
		if line = strings.Join(strings.Fields(line), " "); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func previousContent(node *html.Node) *html.Node {
	for p := node.PrevSibling; p != nil; p = p.PrevSibling {
		if !replySpacer(p) {
			return p
		}
	}
	return nil
}

func nextContent(node *html.Node) *html.Node {
	for p := node.NextSibling; p != nil; p = p.NextSibling {
		if !replySpacer(p) {
			return p
		}
	}
	return nil
}

func replySpacer(node *html.Node) bool {
	switch node.Type {
	case html.CommentNode:
		return true
	case html.TextNode:
		return strings.TrimSpace(node.Data) == ""
	case html.ElementNode:
		if node.Data == "br" {
			return true
		}
		if node.Data == "div" || node.Data == "p" {
			for c := range node.ChildNodes() {
				if (c.Type == html.ElementNode && c.Data != "br") ||
					(c.Type == html.TextNode && strings.TrimSpace(c.Data) != "") {
					return false
				}
			}
			return true
		}
	}
	return false
}

// A standalone citation or a forwarded request may be the entire message.
func hasReplyAbove(start, lastBody *html.Node) bool {
	for n := start; n != nil && n.Data != "body"; n = n.Parent {
		for prev := previousContent(n); prev != nil; prev = previousContent(prev) {
			// Adjacent quotes share the same preceding reply. Avoid
			// walking back over the entire chain for each new block.
			if prev == lastBody {
				return true
			}
			part := goquery.NewDocumentFromNode(prev)
			if part.Is("style, script, .gmail_signature, .gmail_signature_prefix, " +
				".moz-signature, #Signature, [" + QuotedAttr + "]") {
				continue
			}
			text := strings.ToLower(strings.TrimSpace(part.Text()))
			if text != "" {
				return !strings.Contains(text, "forwarded message") &&
					!strings.Contains(text, "original message") && !strings.Contains(text, "doorgestuurd bericht")
			}
		}
	}
	return false
}
