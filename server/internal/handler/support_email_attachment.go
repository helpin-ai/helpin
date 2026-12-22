package handler

import (
	_ "embed"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/helpin-ai/helpin/server/internal/service"
)

//go:embed support_email_attachment.html
var attachmentPageHTML string

var attachmentPage = template.Must(template.New("attachment").Parse(attachmentPageHTML))

func attachmentPrivacyHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}

// EmailDownload is read-only, including when a mail scanner opens an expired link.
func (h *SupportAttachmentHandler) EmailDownload(w http.ResponseWriter, r *http.Request) {
	attachmentPrivacyHeaders(w)
	token := r.URL.Query().Get("token")
	target, err := h.attachmentService.ResolveEmailDownload(r.Context(), token)
	switch {
	case errors.Is(err, service.ErrSupportEmailLinkExpired):
		writeAttachmentPage(w, http.StatusGone, "This link has expired",
			"We can email a new download link to the original recipient. It will be valid for 30 days.", token)
	case err != nil:
		writeAttachmentError(w, r, err)
	default:
		w.Header().Set("Location", target)
		w.WriteHeader(http.StatusFound)
	}
}

// RenewEmailDownload accepts only the expired credential. The server chooses
// the recipient and never returns a usable link to the browser.
func (h *SupportAttachmentHandler) RenewEmailDownload(w http.ResponseWriter, r *http.Request) {
	attachmentPrivacyHeaders(w)
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	if http.NewCrossOriginProtection().Check(r) != nil || r.URL.RawQuery != "" ||
		r.ParseForm() != nil || len(r.PostForm) != 1 || len(r.PostForm["token"]) != 1 || r.PostForm.Get("token") == "" {
		writeAttachmentPage(w, http.StatusBadRequest, "We couldn’t verify this request",
			"Open the attachment link in the original email and try again.", "")
		return
	}
	if err := h.inboxService.RequestEmailAttachmentLink(r.Context(), r.PostForm.Get("token")); err != nil {
		writeAttachmentError(w, r, err)
		return
	}
	writeAttachmentPage(w, http.StatusOK, "New link sent",
		"We’ve emailed a new download link to the original recipient. It may take a few minutes to arrive.", "")
}

func writeAttachmentError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, service.ErrSupportAttachmentNotFound):
		writeAttachmentPage(w, http.StatusNotFound, "Attachment unavailable",
			"This file may have been removed, or the link is no longer valid.", "")
	case errors.Is(err, service.ErrSupportEmailLinkLimited):
		w.Header().Set("Retry-After", strconv.Itoa(int(service.SupportEmailLinkCooldown.Seconds())))
		writeAttachmentPage(w, http.StatusTooManyRequests, "Link already requested",
			"Please check your inbox and spam folder. Wait five minutes before requesting another link.", "")
	default:
		// Storage and email errors can contain private details.
		slog.ErrorContext(r.Context(), "support email attachment unavailable", "method", r.Method)
		writeAttachmentPage(w, http.StatusServiceUnavailable, "Temporarily unavailable",
			"We couldn’t complete your request. Please try again in a few minutes.", "")
	}
}

func writeAttachmentPage(w http.ResponseWriter, status int, title, message, token string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	w.WriteHeader(status)
	if err := attachmentPage.Execute(w, struct {
		Title, Message, Token string
		Sent                  bool
	}{title, message, token, status == http.StatusOK}); err != nil {
		slog.Error("render support email attachment page", "error", err)
	}
}
