package middleware

// Rate limiting for the public help center AI endpoints. Answers cost LLM
// tokens on an unauthenticated surface, so the ceilings are strict: per-IP
// minute and day windows (fixed-window Redis counters, failing open when
// Redis is unavailable). Cache hits still pass through the limiter — the
// budget being protected is request volume, and cached answers are cheap
// enough that the generous minute window covers legitimate use.

import (
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	helpcenterAnswerPerMinutePerIP = 6
	helpcenterAnswerPerDayPerIP    = 60
	// A help assistant conversation sends a question every few seconds at
	// most; each one starts an agent run.
	helpAssistantPerMinutePerIP = 10
	helpAssistantPerDayPerIP    = 100

	onboardingReadPerMinutePerIP   = 6
	onboardingReadPerDayPerIP      = 30
	onboardingAnswerPerMinutePerIP = 3
	onboardingAnswerPerDayPerIP    = 12
)

// HelpcenterAnswerRateLimit limits POSTs to the public answer endpoints.
func HelpcenterAnswerRateLimit(redisClient *redis.Client) func(http.Handler) http.Handler {
	return ipRateLimit(redisClient, "hc:rl", helpcenterAnswerPerMinutePerIP, helpcenterAnswerPerDayPerIP)
}

// HelpAssistantRateLimit limits questions to the help assistant.
func HelpAssistantRateLimit(redisClient *redis.Client) func(http.Handler) http.Handler {
	return ipRateLimit(redisClient, "hca:rl", helpAssistantPerMinutePerIP, helpAssistantPerDayPerIP)
}

// OnboardingReadRateLimit limits the public onboarding previews, which each
// read a visitor's website and help center and may cost one AI call.
func OnboardingReadRateLimit(redisClient *redis.Client) func(http.Handler) http.Handler {
	return ipRateLimit(redisClient, "onb:rl", onboardingReadPerMinutePerIP, onboardingReadPerDayPerIP)
}

// OnboardingAnswerRateLimit limits the public onboarding preview answers,
// which each cost an AI call.
func OnboardingAnswerRateLimit(redisClient *redis.Client) func(http.Handler) http.Handler {
	return ipRateLimit(redisClient, "onba:rl", onboardingAnswerPerMinutePerIP, onboardingAnswerPerDayPerIP)
}

// VerificationRequestRateLimit complements the per-account database cooldown.
func VerificationRequestRateLimit(redisClient *redis.Client) func(http.Handler) http.Handler {
	return ipRateLimit(redisClient, "verify:rl", 6, 60)
}

// ipRateLimit applies per-IP minute and day windows under a key prefix.
func ipRateLimit(redisClient *redis.Client, prefix string, perMinute, perDay int) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if redisClient == nil {
				next.ServeHTTP(w, r)
				return
			}
			ip := clientIPForRateLimit(r)
			if ip == "" {
				next.ServeHTTP(w, r)
				return
			}
			now := time.Now().UTC()
			checks := []struct {
				key   string
				limit int
				ttl   time.Duration
			}{
				{fmt.Sprintf("%s:m:%s:%d", prefix, ip, now.Unix()/60), perMinute, 2 * time.Minute},
				{fmt.Sprintf("%s:d:%s:%s", prefix, ip, now.Format("20060102")), perDay, 48 * time.Hour},
			}
			for _, check := range checks {
				count, err := redisClient.Incr(r.Context(), check.key).Result()
				if err != nil {
					slog.WarnContext(r.Context(), "IP rate limit check failed", "error", err)
					break
				}
				if count == 1 {
					redisClient.Expire(r.Context(), check.key, check.ttl)
				}
				if count > int64(check.limit) {
					w.Header().Set("Retry-After", "60")
					http.Error(w, `{"error":"rate limit exceeded, retry shortly"}`, http.StatusTooManyRequests)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}
