package jobs

import (
	"fmt"
	"log"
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
}

// What each role is called and lets someone do, as the app's role picker
// words it.
var roleNotices = map[string]struct{ as, canDo string }{
	"publisher":     {"as a publisher", "The maps given to you are listed under My maps."},
	"read_only":     {"with read-only access", "You can view its territories and maps."},
	"conductor":     {"as a conductor", "You can update its maps and give them out to publishers."},
	"administrator": {"as an administrator", "You can manage its territories, maps, members and settings."},
}

// NotifyRoleGranted emails someone just given a role in a congregation, since
// nothing else tells them to sign in. Unlike map emails it is not opt-in: it is
// about their access, and comes once, when the role is made. A failed send is
// logged and never fails the role.
func NotifyRoleGranted(app core.App, role, granter *core.Record) {
	email, ok := roleGrantedEmail(app, role, granter)
	if !ok {
		return
	}
	routine.FireAndForget(func() {
		if err := sendPlainEmail(email.To, email.Name, email.Subject, email.HTML, email.Text); err != nil {
			log.Printf("NotifyRoleGranted: email failed for role %s: %v", role.Id, err)
		}
	})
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
	// A superuser has no name to give; the email then says who was added, not by whom.
	granterName := ""
	if granter != nil && !granter.IsSuperuser() {
		granterName = displayName(granter.GetString("name"), granter.Email())
	}
	name := congregation.GetString("name")
	data := roleGrantedTmplData{
		emailChrome: emailChrome{
			Preheader:   fmt.Sprintf("You were added to %s %s.", name, notice.as),
			Kicker:      name,
			Title:       "You were added to a congregation",
			Subtitle:    name,
			ButtonLabel: "Sign in",
			ButtonURL:   strings.TrimRight(os.Getenv("PB_APP_URL"), "/") + "/",
			Footer:      "Sent when your Ministry Mapper account is given access to a congregation.",
		},
		UserName:     displayName(user.GetString("name"), user.Email()),
		Congregation: name,
		Granter:      granterName,
		As:           notice.as,
		CanDo:        notice.canDo,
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
