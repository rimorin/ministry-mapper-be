package jobs

import (
	"fmt"
	"log"
	"time"

	"ministry-mapper/internal/audit"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// InviteDays is how long an invitation waits for a first sign-in.
const InviteDays = 14

// expireInvites takes back the roles given by invitations that nobody signed
// in to accept: an address typed wrongly must not hold a role for good. The
// daily unprovisioned-accounts job then removes an account left with none.
func expireInvites(app core.App, now time.Time) error {
	var rows []struct {
		ID    string `db:"id"`
		Email string `db:"email"`
	}
	err := app.DB().NewQuery(`
		SELECT r.id, u.email FROM roles r
		JOIN users u ON u.id = r.user
		WHERE u.verified = FALSE AND r.invited != '' AND r.invited < {:cutoff}
	`).Bind(dbx.Params{"cutoff": dbTime(now.AddDate(0, 0, -InviteDays))}).All(&rows)
	if err != nil {
		return fmt.Errorf("expireInvites: query failed: %w", err)
	}
	for _, row := range rows {
		role, err := app.FindRecordById("roles", row.ID)
		if err != nil {
			continue
		}
		err = app.RunInTransaction(func(txApp core.App) error {
			if err := txApp.Delete(role); err != nil {
				return err
			}
			return audit.WriteSystem(txApp, audit.Entry{
				Action: "member.invite.expire", Collection: "roles", Record: role.Id,
				Congregation: role.GetString("congregation"),
				Summary:      fmt.Sprintf("Ended the invitation to %s: no sign-in in %d days", row.Email, InviteDays),
			})
		})
		if err != nil {
			log.Printf("expireInvites: could not end invitation %s: %v", row.ID, err)
		}
	}
	return nil
}
