// Package accounts finds accounts across the app, for an administrator adding
// someone to their congregation, who is not a member yet and so cannot be
// found through the congregation's own records.
package accounts

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// Row is one account found, with the role it holds in the searching
// congregation ("" when none).
type Row struct {
	UserID   string `db:"user_id"`
	Name     string `db:"name"`
	Email    string `db:"email"`
	Role     string `db:"role"`
	Disabled bool   `db:"disabled"`
}

// maxWords bounds the name words matched, and so the size of the query.
const maxWords = 5

// Search reads the verified accounts whose name, or a word in it, starts with
// query or one of words, or whose email is query exactly. An email is never
// matched by its start: each letter it confirmed would undo the masking. The
// active sort first, then the same name, then those matching more of the
// words, so the limit never leaves them out: "Wei Mi" finds Wei Ming before
// every other Ming.
func Search(app core.App, congregationID, query string, words []string, limit int) ([]Row, error) {
	query = strings.TrimSpace(query)
	params := dbx.Params{"congregation": congregationID, "prefix": likePrefix(query), "query": query}
	where := []string{`lower(u.email) = lower({:query})`, `lower(u.name) LIKE lower({:prefix}) ESCAPE '\'`}
	wordsMatched := "0"
	for i, w := range words[:min(len(words), maxWords)] {
		if utf8.RuneCountInString(w) >= 2 {
			key := "w" + strconv.Itoa(i)
			params[key] = w
			match := "instr(' ' || lower(u.name), ' ' || lower({:" + key + "})) > 0"
			where = append(where, match)
			wordsMatched += " + (" + match + ")"
		}
	}
	var rows []Row
	err := app.DB().NewQuery(`
		SELECT u.id AS user_id, COALESCE(u.name, '') AS name, u.email, u.disabled,
		       COALESCE((SELECT r.role FROM roles r WHERE r.user = u.id AND r.congregation = {:congregation}
		                 ORDER BY CASE r.role WHEN 'administrator' THEN 0 WHEN 'conductor' THEN 1
		                          WHEN 'read_only' THEN 2 ELSE 3 END LIMIT 1), '') AS role
		FROM users u
		WHERE u.verified = 1 AND (` + strings.Join(where, " OR ") + `)
		ORDER BY u.disabled, lower(u.name) = lower({:query}) DESC, ` + wordsMatched + ` DESC, lower(u.name)
		LIMIT ` + strconv.Itoa(limit)).Bind(params).All(&rows)
	return rows, err
}

// ShownEmail is the email to show the searcher: in full where they could see
// it already, a member's or the exact address they typed, and otherwise
// masked, enough to tell two people of one name apart but not to write to them.
func ShownEmail(r Row, query string) string {
	if r.Role != "" || strings.EqualFold(strings.TrimSpace(r.Email), strings.TrimSpace(query)) {
		return r.Email
	}
	return MaskEmail(r.Email)
}

// MaskEmail keeps the first two characters before the @ (one when there are
// only two) and the domain: "alexyourtm@gmail.com" becomes "al•••@gmail.com".
// The dots are fixed, so the length of what they hide is not given away.
func MaskEmail(email string) string {
	local, domain, ok := strings.Cut(email, "@")
	if !ok {
		return "•••"
	}
	keep := []rune(local)
	if len(keep) > 2 {
		keep = keep[:2]
	} else if len(keep) > 0 {
		keep = keep[:1]
	}
	return string(keep) + "•••@" + domain
}

func likePrefix(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s) + "%"
}
