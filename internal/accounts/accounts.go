// Package accounts finds accounts across the app, for an administrator adding
// someone not yet in their congregation.
package accounts

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// Row is one account found; Role is its role in the searching congregation.
type Row struct {
	UserID   string `db:"user_id"`
	Name     string `db:"name"`
	Email    string `db:"email"`
	Role     string `db:"role"`
	Disabled bool   `db:"disabled"`
}

// maxWords bounds the size of the query.
const maxWords = 5

// Search finds verified accounts, and people invited to this congregation who
// have not signed in yet, by the start of their name or of a word in it, or by
// their exact email: matching an email's start would let each letter undo the
// masking. Active accounts, the same name, and more words
// matched sort first, so the limit never cuts them.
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
		WHERE (u.verified = 1 OR role != '') AND (` + strings.Join(where, " OR ") + `)
		ORDER BY u.disabled, lower(u.name) = lower({:query}) DESC, ` + wordsMatched + ` DESC, lower(u.name)
		LIMIT ` + strconv.Itoa(limit)).Bind(params).All(&rows)
	return rows, err
}

// ShownEmail is in full for a member or the exact address typed, else masked.
func ShownEmail(r Row, query string) string {
	if r.Role != "" || strings.EqualFold(strings.TrimSpace(r.Email), strings.TrimSpace(query)) {
		return r.Email
	}
	return MaskEmail(r.Email)
}

// MaskEmail keeps up to two leading characters and the domain, with fixed
// dots so the hidden length is not given away: "al•••@gmail.com".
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
