package handlers

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"ministry-mapper/internal/audit"

	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

var codeFormatRegex = regexp.MustCompile(`^[a-zA-Z0-9-]+$`)

// HandleMapAdd adds multiple address codes to a map, creating an address record
// per code on every existing floor. Codes already present are skipped, not rejected.
func HandleMapAdd(e *core.RequestEvent, app core.App) error {
	requestInfo, _ := e.RequestInfo()
	data := requestInfo.Body

	// Kept on requestInfo.Body rather than BindBody: the per-element validation
	// of "codes" below reports the offending index, which a typed bind would
	// collapse into one generic unmarshal error.
	mapId, ok := data["map"].(string)
	if !ok || mapId == "" {
		return apis.NewBadRequestError("map is required", nil)
	}

	mapData, err := fetchMapData(app, mapId)
	if err != nil {
		return apis.NewNotFoundError("Error fetching map data", nil)
	}

	if !AuthorizeByRole(app, e.Auth.Id, mapData.GetString("congregation"), "administrator") {
		return apis.NewForbiddenError("Administrator access required", nil)
	}

	codesRaw, ok := data["codes"].([]interface{})
	if !ok || len(codesRaw) == 0 {
		return apis.NewBadRequestError("codes array is required and cannot be empty", nil)
	}
	if len(codesRaw) > maxMapHomes {
		return invalidValue(fmt.Sprintf("A map may have at most %d homes", maxMapHomes))
	}

	var codes []string
	seen := make(map[string]bool)

	for i, codeRaw := range codesRaw {
		code, ok := codeRaw.(string)
		if !ok || code == "" {
			return apis.NewBadRequestError(
				fmt.Sprintf("Invalid code at index %d: must be non-empty string", i),
				nil,
			)
		}

		if !codeFormatRegex.MatchString(code) {
			return apis.NewBadRequestError(
				fmt.Sprintf("Invalid code at index %d: '%s' must contain only alphanumeric characters and hyphens", i, code),
				nil,
			)
		}
		if len(code) > maxAddressCodeRunes {
			return apis.NewBadRequestError(
				fmt.Sprintf("Invalid code at index %d: at most %d characters", i, maxAddressCodeRunes),
				nil,
			)
		}

		if seen[code] {
			return apis.NewBadRequestError(
				fmt.Sprintf("Duplicate code in request: '%s'", code),
				nil,
			)
		}

		seen[code] = true
		codes = append(codes, code)
	}

	// Codes already in the DB are skipped, not rejected.
	var validCodes []string
	var existingCodes []string

	for _, code := range codes {
		if _, err := fetchAddressByCode(app, code, mapId); err != nil {
			validCodes = append(validCodes, code)
		} else {
			existingCodes = append(existingCodes, code)
		}
	}

	if len(validCodes) == 0 {
		return e.JSON(http.StatusOK, map[string]interface{}{
			"success":           true,
			"codes_requested":   len(codes),
			"codes_inserted":    0,
			"codes_skipped":     len(existingCodes),
			"addresses_created": 0,
			"existing_codes":    existingCodes,
			"message":           "All codes already exist",
		})
	}

	floors, err := fetchMapFloors(app, mapId)
	if err != nil {
		return apis.NewNotFoundError("Error fetching floors", nil)
	}
	if err := requireMapRoom(app, mapId, 0, len(validCodes)*len(floors)); err != nil {
		return err
	}

	defaultCode, err := fetchDefaultCongregationOption(app, mapData.GetString("congregation"))
	if err != nil {
		return apis.NewNotFoundError("Error fetching default code", nil)
	}

	err = app.RunInTransaction(func(txApp core.App) error {
		// Read the high-water mark inside the transaction. Read outside, two
		// concurrent additions to the same map observe the same value and hand
		// the same sequence to different codes, which puts their cells under
		// each other's column header and drops one from the Excel report.
		currentSequence, err := fetchMapMaxSequence(txApp, mapId)
		if err != nil {
			return err
		}

		collection, err := txApp.FindCollectionByNameOrId("addresses")
		if err != nil {
			return err
		}

		aoCollection, err := txApp.FindCachedCollectionByNameOrId("address_options")
		if err != nil {
			return err
		}

		createdBy := e.Auth.GetString("name")

		for _, code := range validCodes {
			currentSequence++
			for _, floor := range floors {
				record := core.NewRecord(collection)
				record.Set("code", code)
				record.Set("congregation", mapData.GetString("congregation"))
				record.Set("floor", floor)
				record.Set("map", mapId)
				record.Set("status", "not_done")
				record.Set("territory", mapData.GetString("territory"))
				record.Set("sequence", currentSequence)
				record.Set("source", "admin")
				record.Set("created_by", createdBy)

				if err := txApp.SaveNoValidate(record); err != nil {
					return err
				}
				aoRec := core.NewRecord(aoCollection)
				aoRec.Set("address", record.Id)
				aoRec.Set("option", defaultCode.Id)
				aoRec.Set("congregation", mapData.GetString("congregation"))
				aoRec.Set("map", mapId)
				if err := txApp.SaveNoValidate(aoRec); err != nil {
					return err
				}
			}
		}
		return audit.Write(txApp, e, audit.Entry{
			Action:       "map.codes_add",
			Collection:   "maps",
			Record:       mapId,
			Congregation: mapData.GetString("congregation"),
			Summary:      fmt.Sprintf("Added %s to map %s on %d floors", strings.Join(validCodes, ", "), mapName(txApp, mapId), len(floors)),
		})
	})

	if err != nil {
		return newServerError(err)
	}

	ProcessMapAggregates(mapId, app)

	totalInserted := len(validCodes) * len(floors)

	return e.JSON(http.StatusOK, map[string]interface{}{
		"success":           true,
		"codes_requested":   len(codes),
		"codes_inserted":    len(validCodes),
		"codes_skipped":     len(existingCodes),
		"addresses_created": totalInserted,
		"existing_codes":    existingCodes,
		"message": fmt.Sprintf(
			"%d codes processed (%d addresses created), %d skipped (already exist)",
			len(validCodes),
			totalInserted,
			len(existingCodes),
		),
	})
}
