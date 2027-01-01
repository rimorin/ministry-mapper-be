package jobs

type signInCodeTmplData struct {
	emailChrome
	Code    string
	Minutes int64
}

// SignInCodeEmail is the email that carries a sign-in code. The code leads the
// subject so it shows in the notification, and there is no link to follow.
func SignInCodeEmail(code string, minutes int64) (subject, html, text string, err error) {
	html, text, err = renderEmail("sign_in_code.html", signInCodeTmplData{
		emailChrome: emailChrome{
			Preheader: "Enter it in Ministry Mapper to sign in.",
			Title:     "Your sign-in code",
			Footer:    "Sent because someone asked to sign in to Ministry Mapper with this email address.",
		},
		Code:    code,
		Minutes: minutes,
	})
	return code + " is your Ministry Mapper sign-in code", html, text, err
}
