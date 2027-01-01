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
	codeTriesADay  = 20
)

// LimitCodeTries allows an account a few sign-in code tries at a time,
// whichever address they come from. PocketBase counts them per address, which
// leaves a six-digit code open to guessing from many addresses. A right code
// clears the account's count, and so does a restart.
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
		// Tries after the password have a count of their own, so a stranger
		// using up the tries does not keep out whoever knows it.
		account := otp.RecordRef()
		mfaID := cmp.Or(e.Request.URL.Query().Get("mfaId"), body.MFAId)
		if mfa, err := e.App.FindMFAById(mfaID); err == nil && mfa.RecordRef() == otp.RecordRef() {
			collection, err := e.App.FindCachedCollectionByNameOrId(mfa.CollectionRef())
			if err == nil && !mfa.HasExpired(collection.MFA.DurationTime()) {
				account += ":password"
			}
		}

		mu.Lock()
		kept, allowed := addCodeTry(tries[account], time.Now())
		tries[account] = kept
		mu.Unlock()

		if !allowed {
			return e.TooManyRequestsError("Too many tries. Please try again later.", nil)
		}
		if err := e.Next(); err != nil {
			return err
		}
		mu.Lock()
		delete(tries, account)
		mu.Unlock()
		return nil
	}
}

// addCodeTry drops tries older than a day and adds one now if it is allowed.
func addCodeTry(tries []time.Time, now time.Time) ([]time.Time, bool) {
	tries = slices.DeleteFunc(tries, func(at time.Time) bool {
		return now.Sub(at) >= 24*time.Hour
	})
	n := len(tries)
	if n >= codeTriesADay || n >= codeTries && now.Sub(tries[n-codeTries]) < codeTriesEvery {
		return tries, false
	}
	return append(tries, now), true
}
