package handlers

import (
	"cmp"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

const (
	codeTries      = 5
	codeTriesEvery = 10 * time.Minute
)

// LimitCodeTries allows an account a few sign-in code tries at a time,
// whichever address they come from. PocketBase counts them per address, which
// leaves a six-digit code open to guessing from many addresses.
func LimitCodeTries() func(*core.RequestEvent) error {
	var mu sync.Mutex
	tries := map[string][]time.Time{}

	return func(e *core.RequestEvent) error {
		if e.Request.Method != http.MethodPost || !strings.HasSuffix(e.Request.URL.Path, "/auth-with-otp") {
			return e.Next()
		}
		var body struct {
			OTPId string `json:"otpId"`
			MFAId string `json:"mfaId"`
		}
		// Only what PocketBase reads the same way a second time: another
		// body could show one code here and a different one there.
		if !strings.HasPrefix(e.Request.Header.Get("Content-Type"), "application/json") || e.BindBody(&body) != nil {
			return e.BadRequestError("The code must be sent as JSON.", nil)
		}
		otp, err := e.App.FindOTPById(body.OTPId)
		if err != nil {
			return e.Next()
		}
		// Whoever gave the password first is not guessing their way in, and
		// a stranger using up the tries must not keep them out.
		mfaID := cmp.Or(e.Request.URL.Query().Get("mfaId"), body.MFAId)
		if mfa, err := e.App.FindMFAById(mfaID); err == nil && mfa.RecordRef() == otp.RecordRef() {
			collection, err := e.App.FindCachedCollectionByNameOrId(mfa.CollectionRef())
			if err == nil && !mfa.HasExpired(collection.MFA.DurationTime()) {
				return e.Next()
			}
		}

		now := time.Now()
		mu.Lock()
		recent := slices.DeleteFunc(tries[otp.RecordRef()], func(at time.Time) bool {
			return now.Sub(at) >= codeTriesEvery
		})
		allowed := len(recent) < codeTries
		if allowed {
			recent = append(recent, now)
		}
		tries[otp.RecordRef()] = recent
		mu.Unlock()

		if !allowed {
			return e.TooManyRequestsError("Too many tries. Please try again in 10 minutes.", nil)
		}
		return e.Next()
	}
}
