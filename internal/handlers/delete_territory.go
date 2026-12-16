package handlers

import (
	"fmt"
	"net/http"

	"ministry-mapper/internal/audit"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"
)

// HandleDeleteTerritory deletes a territory and all its child records atomically.
// Child records (address_options, assignments, messages, addresses, maps) are deleted
// via raw SQL to suppress cascade realtime events. The territory is deleted via
// txApp.Delete inside the same transaction, which fires exactly one realtime event
// after the transaction commits.
func HandleDeleteTerritory(e *core.RequestEvent, app core.App) error {
	requestInfo, _ := e.RequestInfo()
	data := requestInfo.Body
	territoryId, ok := data["territory"].(string)
	if !ok || territoryId == "" {
		return apis.NewBadRequestError("Missing territory ID", nil)
	}

	territory, err := app.FindRecordById("territories", territoryId)
	if err != nil {
		return apis.NewNotFoundError("Territory not found", nil)
	}

	if !AuthorizeByRole(app, e.Auth.Id, territory.GetString("congregation"), "administrator", "conductor") {
		return apis.NewForbiddenError("Administrator or conductor access required", nil)
	}

	err = app.RunInTransaction(func(txApp core.App) error {
		// Counted first: the deletes below leave nothing to count.
		var removed struct {
			Maps     int `db:"maps"`
			Homes    int `db:"homes"`
			Notes    int `db:"notes"`
			Links    int `db:"links"`
			Messages int `db:"messages"`
		}
		if err := txApp.DB().NewQuery(`
			SELECT
				(SELECT COUNT(*) FROM maps WHERE territory = {:id}) AS maps,
				(SELECT COUNT(*) FROM addresses WHERE territory = {:id}) AS homes,
				(SELECT COUNT(*) FROM addresses WHERE territory = {:id} AND notes != '') AS notes,
				(SELECT COUNT(*) FROM assignments WHERE map IN (SELECT id FROM maps WHERE territory = {:id})) AS links,
				(SELECT COUNT(*) FROM messages WHERE map IN (SELECT id FROM maps WHERE territory = {:id})) AS messages
		`).Bind(dbx.Params{"id": territoryId}).One(&removed); err != nil {
			return err
		}
		params := dbx.Params{"id": territoryId}
		for _, q := range []string{
			"DELETE FROM address_options WHERE map IN (SELECT id FROM maps WHERE territory = {:id})",
			"DELETE FROM assignments WHERE map IN (SELECT id FROM maps WHERE territory = {:id})",
			"DELETE FROM messages WHERE map IN (SELECT id FROM maps WHERE territory = {:id})",
			"DELETE FROM addresses WHERE map IN (SELECT id FROM maps WHERE territory = {:id})",
			"DELETE FROM maps WHERE territory = {:id}",
		} {
			if _, err := txApp.DB().NewQuery(q).Bind(params).Execute(); err != nil {
				return err
			}
		}
		if err := logTerritoryEvent(txApp, territory, "deleted", nil, e.Auth, types.NowDateTime()); err != nil {
			return err
		}
		if err := audit.Write(txApp, e, audit.Entry{
			Action:       "territory.delete",
			Collection:   "territories",
			Record:       territoryId,
			Congregation: territory.GetString("congregation"),
			Summary: fmt.Sprintf("Deleted territory %s %q with %d maps, %d homes (%d with notes), %d live links and %d messages",
				territory.GetString("code"), territory.GetString("description"),
				removed.Maps, removed.Homes, removed.Notes, removed.Links, removed.Messages),
		}); err != nil {
			return err
		}
		return txApp.Delete(territory)
	})

	if err != nil {
		return newServerError(err)
	}

	return e.JSON(http.StatusOK, "Territory deleted successfully")
}
