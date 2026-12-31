package jobs

import (
	"fmt"
	"log"
	"net/url"
	"os"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/routine"
)

type roleGrantedTmplData struct {
	emailChrome
	UserName     string
	Congregation string
	Granter      string
	As           string
	CanDo        string
	// Days the invitation still stands, for an account that has never signed in.
	InviteDays int
	// The other ways in that the sign-in page offers, such as "Google or Apple".
	Providers string
}

var providerNames = map[string]string{"google": "Google", "apple": "Apple"}

// Each role's wording, as the app's role picker puts it.
var roleNotices = map[string]struct{ as, canDo string }{
	"publisher":     {"as a publisher", "The maps given to you are listed under My maps."},
	"read_only":     {"with read-only access", "You can view its territories and maps."},
	"conductor":     {"as a conductor", "You can update its maps and give them out to publishers."},
	"administrator": {"as an administrator", "You can manage its territories, maps, members and settings."},
}

// NotifyRoleGranted emails someone given a role, as nothing else tells them to
// sign in. Not opt-in, unlike map emails; a failed send is only logged.
func NotifyRoleGranted(app core.App, role, granter *core.Record) {
	if email, ok := roleGrantedEmail(app, role, granter); ok {
		routine.FireAndForget(func() { sendRoleGrantedEmail(email, role.Id) })
	}
}

// SendInvitation sends the same email but waits for the mail service, and
// reports whether it took it: an invited person has no other way to know.
func SendInvitation(app core.App, role, granter *core.Record) bool {
	email, ok := roleGrantedEmail(app, role, granter)
	return ok && sendRoleGrantedEmail(email, role.Id)
}

func sendRoleGrantedEmail(email assigneeEmail, roleID string) bool {
	err := sendPlainEmail(email.To, email.Name, email.Subject, email.HTML, email.Text)
	if err != nil {
		log.Printf("role granted email failed for role %s: %v", roleID, err)
	}
	return err == nil
}

func roleGrantedEmail(app core.App, role, granter *core.Record) (assigneeEmail, bool) {
	notice, known := roleNotices[role.GetString("role")]
	if !known {
		return assigneeEmail{}, false
	}
	user, err := app.FindRecordById("users", role.GetString("user"))
	if err != nil || user.GetBool("disabled") || user.Email() == "" {
		return assigneeEmail{}, false
	}
	congregation, err := app.FindRecordById("congregations", role.GetString("congregation"))
	if err != nil {
		log.Printf("NotifyRoleGranted: cannot load congregation for role %s: %v", role.Id, err)
		return assigneeEmail{}, false
	}
	// A superuser has no name, so the email does not say who added them.
	granterName := ""
	if granter != nil && !granter.IsSuperuser() {
		granterName = displayName(granter.GetString("name"), granter.Email())
	}
	name := congregation.GetString("name")
	signInURL := strings.TrimRight(os.Getenv("PB_APP_URL"), "/") + "/"
	inviteDays := 0
	var providers []string
	if !user.Verified() {
		inviteDays = InviteDays
		if oauth := user.Collection().OAuth2; oauth.Enabled {
			for _, provider := range oauth.Providers {
				if name, known := providerNames[provider.Name]; known {
					providers = append(providers, name)
				}
			}
		}
		// In the fragment, which no server or analytics request carries.
		signInURL += "#email=" + url.QueryEscape(user.Email())
	}
	data := roleGrantedTmplData{
		emailChrome: emailChrome{
			Preheader:   fmt.Sprintf("You were added to %s %s.", name, notice.as),
			Kicker:      name,
			Title:       "You were added to a congregation",
			Subtitle:    name,
			ButtonLabel: "Sign in",
			ButtonURL:   signInURL,
			Footer:      "Sent when your Ministry Mapper account is given access to a congregation.",
		},
		UserName:     displayName(user.GetString("name"), user.Email()),
		Congregation: name,
		Granter:      granterName,
		As:           notice.as,
		CanDo:        notice.canDo,
		InviteDays:   inviteDays,
		Providers:    strings.Join(providers, " or "),
	}
	htmlBody, textBody, err := renderEmail("role_granted.html", data)
	if err != nil {
		log.Printf("NotifyRoleGranted: %v", err)
		return assigneeEmail{}, false
	}
	return assigneeEmail{
		To:      user.Email(),
		Name:    user.GetString("name"),
		Subject: "Ministry Mapper: You were added to " + name,
		HTML:    htmlBody,
		Text:    textBody,
	}, true
}
