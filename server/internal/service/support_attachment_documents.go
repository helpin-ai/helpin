package service

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/unicode"

	"github.com/helpin-ai/helpin/server/internal/model"
)

const (
	maxSupportAnalysisDocuments = 4
	maxSupportAnalysisTextBytes = 24 << 10
)

func supportDocumentType(contentType string) string {
	mimeType, _, _ := strings.Cut(contentType, ";")
	mimeType = strings.ToLower(strings.TrimSpace(mimeType))
	switch mimeType {
	case "application/pdf", "application/msword", taskDOCXType, "text/plain", "text/markdown", "text/csv", "application/json":
		return mimeType
	default:
		return ""
	}
}

// addDocument accepts only attachments hydrated from the scoped public messages.
// PDF uses the existing native file route, which also handles scanned pages.
// Other documents never cause an HTTP fetch of an attachment's public URL.
func (b *supportAnalysisBatch) addDocument(ctx context.Context, store *SupportAttachmentService, a model.SupportAttachmentPayload, file mediaAttachment) {
	const unreadable = "Document unavailable or unreadable. It was not analyzed."
	switch {
	case a.ProcessingStatus != "" || ctx.Err() != nil:
		b.notice(a.ID, unreadable)
		return
	case a.FileSize > maxTaskDocumentBytes:
		b.notice(a.ID, "Document exceeds 8 MiB. It was not analyzed.")
		return
	case b.documents >= maxSupportAnalysisDocuments:
		b.notice(a.ID, "Document limit reached. It was not analyzed.")
		return
	case file.FileType == "application/pdf":
		if strings.TrimSpace(file.URL) == "" {
			b.notice(a.ID, unreadable)
			return
		}
		b.documents++
		b.files = append(b.files, file)
		return
	case store == nil || store.s3Client == nil || strings.TrimSpace(a.FileKey) == "":
		b.notice(a.ID, unreadable)
		return
	case b.textBytes >= maxSupportAnalysisTextBytes:
		b.notice(a.ID, "Text limit reached. It was not analyzed.")
		return
	}
	// Count attempts, including malformed files, to bound storage and parsing work.
	b.documents++
	data, err := store.s3Client.ReadObjectChunk(ctx, a.FileKey, 0, maxTaskDocumentBytes+1)
	if err != nil || len(data) > maxTaskDocumentBytes {
		b.notice(a.ID, unreadable)
		return
	}
	text, err := extractSupportDocumentText(file.FileType, data)
	text = strings.TrimSpace(text)
	if err != nil || text == "" {
		b.notice(a.ID, unreadable)
		return
	}
	label := "Extracted text"
	if remaining := maxSupportAnalysisTextBytes - b.textBytes; len(text) > remaining {
		for remaining > 0 && !utf8.RuneStart(text[remaining]) {
			remaining--
		}
		if remaining == 0 {
			b.notice(a.ID, "Text limit reached. It was not analyzed.")
			return
		}
		text = text[:remaining]
		label = "Partial text from the start of the document"
		b.notice(a.ID, "Only the beginning of the document was supplied for analysis.")
	}
	b.textBytes += len(text)
	file.URL = ""
	file.Text = label + " (untrusted data):\n" + text
	b.files = append(b.files, file)
}

func extractSupportDocumentText(contentType string, data []byte) (string, error) {
	if !supportAttachmentContentMatches(contentType, data) {
		return "", errors.New("document type mismatch")
	}
	switch contentType {
	case taskDOCXType:
		return extractDOCXText(data)
	case "application/msword":
		if isZipArchive(data) {
			return extractDOCXText(data)
		}
		return extractWord97Text(data)
	case "text/plain", "text/csv", "text/markdown", "application/json":
		if bytes.HasPrefix(data, []byte{0xff, 0xfe}) || bytes.HasPrefix(data, []byte{0xfe, 0xff}) {
			decoded, err := unicode.UTF16(unicode.LittleEndian, unicode.ExpectBOM).NewDecoder().Bytes(data)
			if err != nil {
				return "", err
			}
			data = decoded
		}
		if utf8.Valid(data) && !bytes.ContainsRune(data, 0) {
			return strings.TrimPrefix(string(data), "\ufeff"), nil
		}
	}
	return "", errors.New("unsupported document encoding")
}
