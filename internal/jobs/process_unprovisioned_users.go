package jobs

import (
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"ministry-mapper/internal/audit"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// unprovisionedUser holds the database row fields needed to process an unprovisioned user.
type unprovisionedUser struct {
	ID                              string `db:"id"`
	Name                            string `db:"name"`
	Email                           string `db:"email"`
	Disabled                        bool   `db:"disabled"`
	Created                         string `db:"created"`
	Verified                        bool   `db:"verified"`
	LastLogin                       string `db:"last_login"`
	UnprovisionedSince              string `db:"unprovisioned_since"`
	UnprovisionedWarningSentAt      string `db:"unprovisioned_warning_sent_at"`
	UnprovisionedFinalWarningSentAt string `db:"unprovisioned_final_warning_sent_at"`
	AdminAlertedAt                  string `db:"admin_alerted_at"`
}

type unprovisionedUserTmplData struct {
	emailChrome
	UserName      string
	DaysRemaining int
}

type unprovisionedAdminAlertTmplData struct {
	emailChrome
	NewUsers []unprovisionedNewUser
}

type unprovisionedNewUser struct {
	ID      string
	Name    string
	Email   string
	Created string
}

func deleteUnprovisioned(app core.App, u unprovisionedUser, why string) {
	record, err := app.FindRecordById("users", u.ID)
	if err != nil {
		log.Printf("processUnprovisionedUsers: cannot find user %s for deletion: %v", u.ID, err)
		return
	}
	err = app.RunInTransaction(func(txApp core.App) error {
		if err := txApp.Delete(record); err != nil {
			return err
		}
		return audit.WriteSystem(txApp, audit.Entry{
			Action: "account.delete", Collection: "users", Record: u.ID,
			Summary: "Deleted " + u.Email + ": " + why,
		})
	})
	if err != nil {
		log.Printf("processUnprovisionedUsers: failed to delete user %s: %v", u.ID, err)
		return
	}
	log.Printf("processUnprovisionedUsers: deleted unprovisioned user %s (%s)", u.Email, why)
}

// processUnprovisionedUsers enforces the unprovisioned-user lifecycle aligned with NIST SP 800-53 AC-2
// (automated account management) and IAM best-practice least-privilege principles.
//
// Timeline:
//   - On detection: Alert congregation administrators the first time the job runs after an
//     unprovisioned account is found (guarded by admin_alerted_at field — fires exactly once
//     regardless of job timing drift or downtime).
//   - Day 3:   Send first warning email to the user with two clear action paths.
//   - Day 6:   Send final warning email (24 h notice).
//   - Day 7:   Disable the account (NIST AC-2 "prompt deprovisioning").
//   - Day 37+: Permanently delete the disabled account (30-day investigation window per
//     "disable first, delete later" IAM best practice).
func processUnprovisionedUsers(app core.App) error {
	log.Println("processUnprovisionedUsers: starting")

	appURL := os.Getenv("PB_APP_URL")

	// Fetch all users with zero role assignments.
	var users []unprovisionedUser
	err := app.DB().NewQuery(`
		SELECT
			u.id, u.name, u.email, u.disabled, u.created, u.verified,
			COALESCE(u.last_login, '')                          AS last_login,
			COALESCE(u.unprovisioned_since, '')               AS unprovisioned_since,
			COALESCE(u.unprovisioned_warning_sent_at, '')       AS unprovisioned_warning_sent_at,
			COALESCE(u.unprovisioned_final_warning_sent_at, '') AS unprovisioned_final_warning_sent_at,
			COALESCE(u.admin_alerted_at, '')                    AS admin_alerted_at
		FROM users u
		LEFT JOIN roles r ON r.user = u.id
		GROUP BY u.id
		HAVING COUNT(r.id) = 0
	`).All(&users)
	if err != nil {
		return fmt.Errorf("processUnprovisionedUsers: query failed: %w", err)
	}

	if len(users) == 0 {
		log.Println("processUnprovisionedUsers: no unprovisioned users found")
		return nil
	}

	log.Printf("processUnprovisionedUsers: processing %d unprovisioned user(s)", len(users))

	now := time.Now().UTC()
	var newlyCreated []unprovisionedNewUser

	for _, u := range users {
		// Use unprovisioned_since if set (role was revoked from an existing user).
		// Fall back to created for brand-new accounts that never had a role.
		ageRef := u.Created
		if u.UnprovisionedSince != "" {
			ageRef = u.UnprovisionedSince
		}
		age := accountAgeDays(ageRef, now)

		// An invitation taken back or lapsed: the account once held a role and
		// never signed in, and only an invitation gives a role to such an
		// account. Its owner asked for nothing, so it goes unwarned.
		// The wait until this run leaves the assistant's Undo an account to
		// give the role back to.
		if u.UnprovisionedSince != "" && !u.Verified && u.LastLogin == "" {
			deleteUnprovisioned(app, u, "invited, never signed in, and no role left")
			continue
		}

		// Admin alert — queue if admins have not yet been notified about this account.
		// Guard against disabled accounts: if email delivery was down when the account
		// was first disabled, admin_alerted_at is never stamped. Without the !u.Disabled
		// check, the alert would re-queue on every run until Day 37 deletion.
		if u.AdminAlertedAt == "" && !u.Disabled {
			newlyCreated = append(newlyCreated, unprovisionedNewUser{
				ID:      u.ID,
				Name:    u.Name,
				Email:   u.Email,
				Created: formatCreated(u.Created),
			})
		}

		if u.Disabled {
			// Delete — disabled accounts past the 30-day investigation window.
			if age >= 37 {
				deleteUnprovisioned(app, u, fmt.Sprintf("disabled, with no role for %d days", age))
			}
			continue
		}

		// Disable — unprovisioned for 7+ days without a role assignment (NIST AC-2).
		if age >= 7 {
			record, err := app.FindRecordById("users", u.ID)
			if err != nil {
				log.Printf("processUnprovisionedUsers: cannot find user %s to disable: %v", u.ID, err)
				continue
			}
			record.Set("disabled", true)
			err = app.RunInTransaction(func(txApp core.App) error {
				if err := txApp.SaveNoValidate(record); err != nil {
					return err
				}
				return audit.WriteSystem(txApp, audit.Entry{
					Action: "account.disable", Collection: "users", Record: u.ID,
					Summary: fmt.Sprintf("Disabled %s: no role for %d days", u.Email, age),
				})
			})
			if err != nil {
				log.Printf("processUnprovisionedUsers: failed to disable user %s: %v", u.ID, err)
				continue
			}
			log.Printf("processUnprovisionedUsers: disabled unprovisioned user %s (account age %d days)", u.Email, age)
			continue
		}

		// Final warning — 24 h before disable (day 6).
		if age >= 6 && u.UnprovisionedFinalWarningSentAt == "" {
			daysLeft := 7 - age
			if err := sendUnprovisionedUserEmail(u.Email, u.Name, true, daysLeft, appURL); err != nil {
				log.Printf("processUnprovisionedUsers: final warning email failed for %s: %v", u.Email, err)
				continue
			}
			if err := updateUserField(app, u.ID, "unprovisioned_final_warning_sent_at", now.Format(time.RFC3339)); err != nil {
				log.Printf("CRITICAL processUnprovisionedUsers: final warning sent to %s but timestamp not saved — duplicate email may be sent on next run: %v", u.Email, err)
			}
			continue
		}

		// First warning — 4 days remaining (day 3).
		if age >= 3 && u.UnprovisionedWarningSentAt == "" {
			daysLeft := 7 - age
			if err := sendUnprovisionedUserEmail(u.Email, u.Name, false, daysLeft, appURL); err != nil {
				log.Printf("processUnprovisionedUsers: warning email failed for %s: %v", u.Email, err)
				continue
			}
			if err := updateUserField(app, u.ID, "unprovisioned_warning_sent_at", now.Format(time.RFC3339)); err != nil {
				log.Printf("CRITICAL processUnprovisionedUsers: warning sent to %s but timestamp not saved — duplicate email may be sent on next run: %v", u.Email, err)
			}
		}
	}

	// Alert congregation admins about any unprovisioned accounts not yet flagged.
	// Only stamp admin_alerted_at after at least one admin was successfully notified.
	if len(newlyCreated) > 0 {
		sent, err := alertAdminsUnprovisionedUsers(app, newlyCreated, appURL)
		if err != nil {
			log.Printf("processUnprovisionedUsers: admin alert failed: %v", err)
		} else if sent > 0 {
			for _, nu := range newlyCreated {
				if err := updateUserField(app, nu.ID, "admin_alerted_at", now.Format(time.RFC3339)); err != nil {
					log.Printf("CRITICAL processUnprovisionedUsers: admin alert sent for %s but admin_alerted_at not saved — alert may re-send: %v", nu.Email, err)
				}
			}
		}
	}

	log.Println("processUnprovisionedUsers: completed")
	return nil
}

// sendUnprovisionedUserEmail sends a warning or final-warning email to an unprovisioned user.
func sendUnprovisionedUserEmail(toEmail, toName string, isFinal bool, daysRemaining int, appURL string) error {
	templateFile := "user_unprovisioned_warning.html"
	subject := "Ministry Mapper: Please complete your account setup"
	if isFinal {
		templateFile = "user_unprovisioned_final_warning.html"
		subject = "Ministry Mapper: Your account will be deactivated in 24 hours"
	}

	chrome := emailChrome{
		Preheader: fmt.Sprintf("Your account has no role yet. %s left.", pluralize(daysRemaining, "day")),
		Kicker:    "Your account",
		Title:     "Your account needs a role",
		Subtitle:  fmt.Sprintf("%s left before it is disabled", pluralize(daysRemaining, "day")),
		Footer:    "Sent automatically when an account has no congregation or role. Contact your congregation administrator if you need help.",
	}
	if isFinal {
		chrome.Preheader = "Your account will be disabled in 24 hours."
		chrome.Title = "Last reminder: your account is disabled tomorrow"
		chrome.Subtitle = "It still has no congregation or role"
	}

	data := unprovisionedUserTmplData{
		emailChrome:   chrome,
		UserName:      displayName(toName, toEmail),
		DaysRemaining: daysRemaining,
	}
	htmlBody, textBody, err := renderEmail(templateFile, data)
	if err != nil {
		return fmt.Errorf("sendUnprovisionedUserEmail: %w", err)
	}

	return sendPlainEmail(toEmail, toName, subject, htmlBody, textBody)
}

// alertAdminsUnprovisionedUsers notifies all PocketBase superadmins about unprovisioned accounts.
// Superadmins are system-level owners and are the correct recipients since unprovisioned users
// have no congregation linkage yet — there is no congregation-scoped admin to notify.
// Returns the number of superadmins successfully notified so the caller can decide whether to
// stamp admin_alerted_at.
func alertAdminsUnprovisionedUsers(app core.App, newUsers []unprovisionedNewUser, appURL string) (int, error) {
	superusers, err := app.FindRecordsByFilter(core.CollectionNameSuperusers, "", "", 0, 0)
	if err != nil {
		return 0, fmt.Errorf("alertAdminsUnprovisionedUsers: query failed: %w", err)
	}

	if len(superusers) == 0 {
		log.Println("alertAdminsUnprovisionedUsers: no superadmins found to alert")
		return 0, nil
	}

	subject := fmt.Sprintf("Ministry Mapper: %d unprovisioned account(s) require attention", len(newUsers))
	sent := 0

	for _, su := range superusers {
		email := su.GetString("email")
		data := unprovisionedAdminAlertTmplData{
			emailChrome: emailChrome{
				Preheader:   fmt.Sprintf("%s need a congregation and role.", pluralize(len(newUsers), "new account")),
				Kicker:      "Superadmin alert",
				Title:       fmt.Sprintf("%s without a role", pluralize(len(newUsers), "new account")),
				Subtitle:    "Disabled automatically after 7 days",
				ButtonLabel: "Open the admin panel",
				ButtonURL:   appURL,
				Footer:      "Sent to Ministry Mapper superadmins when someone signs up without a congregation.",
			},
			NewUsers: newUsers,
		}
		htmlBody, textBody, err := renderEmail("user_unprovisioned_admin_alert.html", data)
		if err != nil {
			log.Printf("alertAdminsUnprovisionedUsers: template error for superadmin %s: %v", email, err)
			continue
		}
		if err := sendPlainEmail(email, "Superadmin", subject, htmlBody, textBody); err != nil {
			log.Printf("alertAdminsUnprovisionedUsers: email failed for superadmin %s: %v", email, err)
			continue
		}
		sent++
	}

	return sent, nil
}

// updateUserField sets a single string field on a user record without triggering full validation.
func updateUserField(app core.App, userID, field, value string) error {
	record, err := app.FindRecordById("users", userID)
	if err != nil {
		return err
	}
	record.Set(field, value)
	return app.SaveNoValidate(record)
}

// sendPlainEmail sends a single HTML email to one recipient.
// Shared by all user management job emails.
func sendPlainEmail(toEmail, toName, subject, htmlBody, textBody string) error {
	return sendHTMLEmail([]Recipient{{Email: toEmail, Name: toName}}, subject, htmlBody, textBody)
}

// accountAgeDays calculates how many full days have elapsed since the account was created.
func accountAgeDays(created string, now time.Time) int {
	t, err := parsePBDate(created)
	if err != nil {
		return 0
	}
	return int(now.Sub(t).Hours() / 24)
}

// formatCreated returns a human-readable creation timestamp for display in emails.
func formatCreated(created string) string {
	t, err := parsePBDate(created)
	if err != nil {
		return created
	}
	return t.Format("2 Jan 2006 15:04 UTC")
}

// displayName returns a user-friendly display name.
// Falls back to the email local-part if name is blank (e.g. user skipped the name field on sign-up).
func displayName(name, email string) string {
	if strings.TrimSpace(name) != "" {
		return name
	}
	if idx := strings.Index(email, "@"); idx > 0 {
		return email[:idx]
	}
	return email
}

// parsePBDate parses a PocketBase date string (multiple formats are attempted).
func parsePBDate(s string) (time.Time, error) {
	formats := []string{
		"2006-01-02 15:04:05.999Z07:00",
		"2006-01-02 15:04:05.999Z",
		"2006-01-02 15:04:05Z07:00",
		"2006-01-02 15:04:05Z",
		time.RFC3339,
		time.RFC3339Nano,
	}
	for _, f := range formats {
		if t, err := time.Parse(f, s); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("parsePBDate: cannot parse %q", s)
}
