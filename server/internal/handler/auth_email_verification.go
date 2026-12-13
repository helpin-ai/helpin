package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/helpin-ai/helpin/server/internal/middleware"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/service"
)

// VerifyEmail handles POST /api/auth/verify-email.
func (h *AuthHandler) VerifyEmail(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	result, err := h.authService.VerifyEmail(r.Context(), req.Token)
	switch {
	case errors.Is(err, service.ErrInvalidVerificationLink):
		writeErrorCode(w, http.StatusBadRequest, err.Error(), "invalid_verification_link")
	case errors.Is(err, service.ErrExpiredVerificationLink):
		writeErrorCode(w, http.StatusBadRequest, err.Error(), "expired_verification_link")
	case err != nil:
		slog.ErrorContext(r.Context(), "email verification failed", "error", err)
		writeError(w, http.StatusServiceUnavailable, "could not verify email right now")
	default:
		writeJSON(w, http.StatusOK, result)
	}
}

// RequestEmailVerification handles POST /api/auth/request-verification.
func (h *AuthHandler) RequestEmailVerification(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
		Token string `json:"token"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	req.Email, req.Token = strings.TrimSpace(req.Email), strings.TrimSpace(req.Token)
	if req.Token == "" {
		addr, err := mail.ParseAddress(req.Email)
		if err != nil || addr.Address != req.Email || len(req.Email) > 254 {
			writeError(w, http.StatusBadRequest, "enter a valid email address")
			return
		}
	} else if req.Email != "" {
		writeError(w, http.StatusBadRequest, "provide either an email address or a verification link")
		return
	}
	if !h.authService.AppEmailConfigured() {
		writeError(w, http.StatusServiceUnavailable, "verification emails are unavailable")
		return
	}

	// Keep both the response and its timing independent of whether an address
	// exists, has verified, is on cooldown, or encounters a mail delivery error.
	select {
	case h.verificationSlots <- struct{}{}:
		go func(ctx context.Context) {
			defer func() { <-h.verificationSlots }()
			ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			if err := h.authService.RequestEmailVerification(ctx, req.Email, req.Token); err != nil {
				slog.ErrorContext(ctx, "verification email request failed", "error", err)
			}
		}(context.WithoutCancel(r.Context()))
		writeJSON(w, http.StatusAccepted, model.MessageResponse{Message: "If this address needs verification, check your inbox for a link."})
	default:
		writeError(w, http.StatusServiceUnavailable, "please try again shortly")
	}
}

// ResendVerificationEmail handles POST /api/auth/resend-verification.
func (h *AuthHandler) ResendVerificationEmail(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	err := h.authService.ResendEmailVerification(r.Context(), userID)
	switch {
	case errors.Is(err, service.ErrVerificationCooldown):
		w.Header().Set("Retry-After", "60")
		writeError(w, http.StatusTooManyRequests, err.Error())
	case errors.Is(err, service.ErrAlreadyVerified):
		writeJSON(w, http.StatusOK, map[string]any{"email_verified": true, "message": "email already verified"})
	case err != nil:
		slog.ErrorContext(r.Context(), "resend verification failed", "user_id", userID, "error", err)
		writeError(w, http.StatusServiceUnavailable, "could not send a verification email right now")
	default:
		writeJSON(w, http.StatusOK, model.MessageResponse{Message: "verification email sent"})
	}
}
