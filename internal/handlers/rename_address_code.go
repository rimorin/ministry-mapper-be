package handlers

import (
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"ministry-mapper/internal/audit"

	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

const maxAddressCodeRunes = 30

type RenameAddressCodeRequest struct {
	Map  string `json:"map"`
	From string `json:"from"`
	To   string `json:"to"`
}

// HandleMapCodeRename gives a unit a new number on every floor of a map,
// keeping its homes, their statuses and notes, and its place in the order.
func HandleMapCodeRename(c *core.RequestEvent, app core.App) error {
	var req RenameAddressCodeRequest
	if err := c.BindBody(&req); err != nil {
		return apis.NewBadRequestError("Invalid request body", nil)
	}
	to := strings.TrimSpace(req.To)
	if req.Map == "" || req.From == "" || to == "" {
		return apis.NewBadRequestError("map, from and to are required", nil)
	}
	if utf8.RuneCountInString(to) > maxAddressCodeRunes {
		return apis.NewBadRequestError("The new unit number is too long", nil)
	}
	if !codeFormatRegex.MatchString(to) {
		return apis.NewBadRequestError("The new unit number may only have letters, digits and hyphens", nil)
	}

	mapData, err := fetchMapData(app, req.Map)
	if err != nil {
		return apis.NewNotFoundError("Map not found", nil)
	}
	if !AuthorizeByRole(app, c.Auth.Id, mapData.GetString("congregation"), "administrator") {
		return apis.NewForbiddenError("Administrator access required", nil)
	}

	codes, err := fetchDistinctMapCodes(app, req.Map)
	if err != nil {
		return newServerError(err)
	}
	if slices.ContainsFunc(codes, func(code string) bool { return code != req.From && strings.EqualFold(code, to) }) {
		return apis.NewBadRequestError("The map already has that unit number", nil)
	}
	if !slices.Contains(codes, req.From) {
		return apis.NewNotFoundError("Unit not found", nil)
	}

	homes, err := fetchAddressesByCode(app, req.From, req.Map)
	if err != nil {
		return newServerError(err)
	}
	err = app.RunInTransaction(func(txApp core.App) error {
		for _, home := range homes {
			home.Set("code", to)
			if err := txApp.SaveNoValidate(home); err != nil {
				return err
			}
		}
		return audit.Write(txApp, c, audit.Entry{
			Action:       "map.code_rename",
			Collection:   "maps",
			Record:       req.Map,
			Congregation: mapData.GetString("congregation"),
			Summary:      "Renamed " + req.From + " to " + to + " in map " + mapName(txApp, req.Map),
		})
	})
	if err != nil {
		return newServerError(err)
	}
	return c.JSON(http.StatusOK, map[string]any{"renamed": len(homes)})
}
