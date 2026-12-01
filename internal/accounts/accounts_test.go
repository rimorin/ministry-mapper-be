package accounts

import "testing"

func TestMaskEmail(t *testing.T) {
	for _, c := range []struct{ email, want string }{
		{"alexyourtm@gmail.com", "al•••@gmail.com"},
		{"a3winson@gmail.com", "a3•••@gmail.com"},
		{"jo@live.com", "j•••@live.com"},
		{"j@live.com", "j•••@live.com"},
		{"蔡明亮@example.com", "蔡明•••@example.com"},
		{"not-an-email", "•••"},
	} {
		if got := MaskEmail(c.email); got != c.want {
			t.Errorf("MaskEmail(%q) = %q, want %q", c.email, got, c.want)
		}
	}
}

func TestShownEmail(t *testing.T) {
	stranger := Row{Email: "alexyourtm@gmail.com"}
	member := Row{Email: "alexyourtm@gmail.com", Role: "publisher"}
	for _, c := range []struct {
		name  string
		row   Row
		query string
		want  string
	}{
		{"a stranger found by name is masked", stranger, "Alex", "al•••@gmail.com"},
		{"a stranger found by the start of their email is masked", stranger, "alexyour", "al•••@gmail.com"},
		{"the exact address typed is shown", stranger, " AlexYourTM@gmail.com ", "alexyourtm@gmail.com"},
		{"a member's is shown", member, "Alex", "alexyourtm@gmail.com"},
	} {
		if got := ShownEmail(c.row, c.query); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
