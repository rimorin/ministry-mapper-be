package handlers

import (
	"fmt"
	"log"
	"net/http"

	"ministry-mapper/internal/audit"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// HandleResetMap resets a map's 'not_home' and 'done' addresses back to 'not_done'
// and recalculates aggregates afterwards.
type ResetMapRequest struct {
	Map string `json:"map"`
}

func HandleResetMap(e *core.RequestEvent, app core.App) error {
	data := ResetMapRequest{}
	if err := e.BindBody(&data); err != nil {
		return apis.NewBadRequestError("Invalid request body", nil)
	}
	if data.Map == "" {
		return apis.NewBadRequestError("map is required", nil)
	}

	userName := e.Auth.GetString("name")
	mapId := data.Map

	mapData, err := fetchMapData(app, mapId)
	if err != nil {
		return apis.NewNotFoundError("Map not found", nil)
	}

	if !AuthorizeByRole(app, e.Auth.Id, mapData.GetString("congregation"), "administrator") {
		return apis.NewForbiddenError("Administrator access required", nil)
	}

	records, err := app.FindRecordsByFilter("addresses", "map = {:id} && (status = 'not_home' || status = 'done')", "", 0, 0, dbx.Params{"id": mapId})

	if err != nil {
		return apis.NewNotFoundError("Error fetching addresses", nil)
	}

	// Suppress per-address aggregate hook fires during the batch. The flag is
	// checked by HandleAddressAggregateUpdate; defer clears it after the explicit
	// ProcessMapAggregates call below so field-worker updates resume normally.
	flagKey := "bulk_reset:" + mapId
	app.Store().Set(flagKey, true)
	defer app.Store().Remove(flagKey)

	territoryID := mapData.GetString("territory")
	err = withTerritoryLock(app, territoryID, func() error {
		return app.RunInTransaction(func(txApp core.App) error {
			for _, record := range records {
				record.Set("status", "not_done")
				record.Set("not_home_tries", 0)
				record.Set("updated_by", userName)
				tagAddressActor(e, record)
				if err := txApp.SaveNoValidate(record); err != nil {
					return err
				}
			}
			territory, err := txApp.FindRecordById("territories", territoryID)
			if err != nil {
				return err
			}
			if err := recordMapReset(txApp, territory, mapId, e.Auth); err != nil {
				return err
			}
			return audit.Write(txApp, e, audit.Entry{
				Action:       "map.reset",
				Collection:   "maps",
				Record:       mapId,
				Congregation: mapData.GetString("congregation"),
				Summary:      fmt.Sprintf("Reset map %s: %d homes back to not done", mapName(txApp, mapId), len(records)),
			})
		})
	})

	if err != nil {
		return newServerError(err)
	}

	if err := ProcessMapAggregates(mapId, app); err != nil {
		log.Printf("Error recalculating aggregates for map %s: %v", mapId, err)
	}

	return e.JSON(http.StatusOK, "Map reset successfully")
}

// ResetMapTerritory processes the territory aggregates for a given map
func ResetMapTerritory(mapId string, app core.App) error {
	mapDetails, err := app.FindRecordById("maps", mapId)
	if err != nil {
		return apis.NewNotFoundError("Error fetching map details", nil)
	}
	ProcessTerritoryAggregates(mapDetails.GetString("territory"), app)
	return nil
}

// HandleResetTerritory resets a territory's 'not_home' and 'done' addresses back
// to 'not_done', then recalculates aggregates for each affected map and the territory.
type ResetTerritoryRequest struct {
	Territory string `json:"territory"`
}

func HandleResetTerritory(c *core.RequestEvent, app core.App) error {
	data := ResetTerritoryRequest{}
	if err := c.BindBody(&data); err != nil {
		return apis.NewBadRequestError("Invalid request body", nil)
	}
	if data.Territory == "" {
		return apis.NewBadRequestError("territory is required", nil)
	}

	userName := c.Auth.GetString("name")
	territoryId := data.Territory

	territory, err := app.FindRecordById("territories", territoryId)
	if err != nil {
		return apis.NewNotFoundError("Territory not found", nil)
	}

	if !AuthorizeByRole(app, c.Auth.Id, territory.GetString("congregation"), "administrator", "conductor") {
		return apis.NewForbiddenError("Administrator or conductor access required", nil)
	}

	records, err := app.FindRecordsByFilter("addresses", "territory = {:id} && (status = 'not_home' || status = 'done')", "", 0, 0, dbx.Params{"id": territoryId})

	if err != nil {
		return apis.NewNotFoundError("Error fetching addresses", nil)
	}

	// Collect affected map IDs before the transaction so Store flags can be set
	// for all of them upfront, suppressing per-address aggregate hook fires.
	mapIDSet := make(map[string]bool)
	for _, record := range records {
		if mapID, ok := record.Get("map").(string); ok && mapID != "" {
			mapIDSet[mapID] = true
		}
	}
	for mapID := range mapIDSet {
		app.Store().Set("bulk_reset:"+mapID, true)
	}
	defer func() {
		for mapID := range mapIDSet {
			app.Store().Remove("bulk_reset:" + mapID)
		}
	}()

	err = withTerritoryLock(app, territoryId, func() error {
		return app.RunInTransaction(func(txApp core.App) error {
			for _, record := range records {
				record.Set("status", "not_done")
				record.Set("not_home_tries", 0)
				record.Set("updated_by", userName)
				tagAddressActor(c, record)
				if err := txApp.SaveNoValidate(record); err != nil {
					return err
				}
			}
			current, err := txApp.FindRecordById("territories", territoryId)
			if err != nil {
				return err
			}
			if err := startTerritoryRound(txApp, current, c.Auth); err != nil {
				return err
			}
			return audit.Write(txApp, c, audit.Entry{
				Action:       "territory.reset",
				Collection:   "territories",
				Record:       territoryId,
				Congregation: territory.GetString("congregation"),
				Summary:      fmt.Sprintf("Reset territory %s: %d homes on %d maps back to not done", territory.GetString("code"), len(records), len(mapIDSet)),
			})
		})
	})

	if err != nil {
		return newServerError(err)
	}

	// Recalculate per-map aggregates for every affected map (skip cascading
	// territory recalc per map; we do it once below).
	for mapID := range mapIDSet {
		if err := ProcessMapAggregates(mapID, app, false); err != nil {
			log.Printf("Error recalculating aggregates for map %s: %v", mapID, err)
		}
	}

	if err := ProcessTerritoryAggregates(territoryId, app); err != nil {
		log.Printf("Error recalculating territory aggregates for %s: %v", territoryId, err)
	}

	return c.JSON(http.StatusOK, "Territory reset successfully")
}
