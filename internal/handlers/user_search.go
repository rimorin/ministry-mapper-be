package handlers

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"ministry-mapper/internal/accounts"
)

const (
	minUserSearchRunes = 3
	maxUserSearchRows  = 8
)

type userSearchResult struct {
	Id     string `json:"id"`
	Name   string `json:"name"`
	Email  string `json:"email"`
	Member bool   `json:"member"`
}

// HandleUserSearch finds the accounts an administrator may add to their
// congregation. It stands in for listing the users collection, which would
// hand every administrator the whole directory with full emails.
func HandleUserSearch(c *core.RequestEvent, app core.App) error {
	var body struct {
		Congregation string `json:"congregation"`
		Query        string `json:"query"`
	}
	if err := c.BindBody(&body); err != nil {
		return apis.NewBadRequestError("Invalid request body.", err)
	}
	query := strings.TrimSpace(body.Query)
	if body.Congregation == "" || utf8.RuneCountInString(query) < minUserSearchRunes {
		return apis.NewBadRequestError("Search needs a congregation and at least 3 characters.", nil)
	}
	if !AuthorizeByRole(app, c.Auth.Id, body.Congregation, "administrator") {
		return apis.NewForbiddenError("Administrator access required.", nil)
	}

	rows, err := accounts.Search(app, body.Congregation, query, strings.Fields(query), maxUserSearchRows)
	if err != nil {
		return newServerError(err)
	}
	users := []userSearchResult{}
	for _, r := range rows {
		// It cannot sign in, so a role would give it nothing.
		if r.Disabled {
			continue
		}
		users = append(users, userSearchResult{
			Id:     r.UserID,
			Name:   r.Name,
			Email:  accounts.ShownEmail(r, query),
			Member: r.Role != "",
		})
	}
	return c.JSON(http.StatusOK, map[string]any{"users": users})
}
