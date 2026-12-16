package handlers

import (
	"encoding/json"
	"errors"
	"net/http"

	"ministry-mapper/internal/audit"

	validation "ganigeorgiev.com/pocketbase/ozzo-validation/v4"
	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

type UpdateAddressRequest struct {
	AddressId    string          `json:"address_id"`
	MapId        string          `json:"map_id"`
	Notes        string          `json:"notes"`
	Status       string          `json:"status"`
	NotHomeTries int             `json:"not_home_tries"`
	DncTime      string          `json:"dnc_time"`
	Coordinates  json.RawMessage `json:"coordinates"` // null | {"lat": ..., "lng": ...}
	DeleteAoIds  []string        `json:"delete_ao_ids"`
	AddOptionIds []string        `json:"add_option_ids"`
}

func HandleUpdateAddress(c *core.RequestEvent, app core.App) error {
	var req UpdateAddressRequest
	if err := c.BindBody(&req); err != nil {
		return apis.NewBadRequestError("Invalid request body", nil)
	}

	if req.AddressId == "" || req.MapId == "" {
		return apis.NewBadRequestError("address_id and map_id are required", nil)
	}

	if !AuthorizeMapAccess(c, app, req.MapId) {
		return apis.NewForbiddenError("Unauthorized", nil)
	}
	if err := validateAddressFields(req.Status, req.Notes, req.NotHomeTries, req.DncTime, req.Coordinates); err != nil {
		return err
	}
	if len(req.DeleteAoIds) > maxAddressOptions {
		return invalidValue("Too many options")
	}

	actor := resolveActor(c, app)

	err := app.RunInTransaction(func(txApp core.App) error {
		address, err := txApp.FindRecordById("addresses", req.AddressId)
		if err != nil {
			return apis.NewNotFoundError("Address not found", nil)
		}
		if address.GetString("map") != req.MapId {
			return apis.NewForbiddenError("Address does not belong to the specified map", nil)
		}

		congregation := address.GetString("congregation")
		if err := validateAddressOptions(txApp, congregation, req.AddOptionIds); err != nil {
			return err
		}

		for _, aoId := range req.DeleteAoIds {
			ao, err := txApp.FindRecordById("address_options", aoId)
			if err != nil {
				continue // already gone — treat as success
			}
			if ao.GetString("address") != req.AddressId || ao.GetString("map") != req.MapId {
				return apis.NewForbiddenError("The address_option does not belong to this address", nil)
			}
			if err := txApp.Delete(ao); err != nil {
				return err
			}
		}

		if len(req.AddOptionIds) > 0 {
			aoCol, err := txApp.FindCachedCollectionByNameOrId("address_options")
			if err != nil {
				return err
			}
			for _, optId := range req.AddOptionIds {
				ao := core.NewRecord(aoCol)
				ao.Set("address", req.AddressId)
				ao.Set("option", optId)
				ao.Set("congregation", congregation)
				ao.Set("map", req.MapId)
				if err := txApp.SaveNoValidate(ao); err != nil {
					// PocketBase converts UNIQUE violations to validation.Errors — option already exists, skip.
					var ve validation.Errors
					if !errors.As(err, &ve) {
						return err
					}
				}
			}
		}

		notesChanged := address.GetString("notes") != req.Notes
		address.Set("notes", req.Notes)
		address.Set("status", req.Status)
		address.Set("not_home_tries", req.NotHomeTries)
		address.Set("dnc_time", req.DncTime)
		if len(req.Coordinates) == 0 || string(req.Coordinates) == "null" {
			address.Set("coordinates", nil)
		} else {
			address.Set("coordinates", req.Coordinates)
		}
		address.Set("updated_by", actor)
		tagAddressActor(c, address)

		if err := txApp.SaveNoValidate(address); err != nil {
			return err
		}
		// Status taps are in addresses_log; only a notes change gets a row.
		if !notesChanged {
			return nil
		}
		return audit.Write(txApp, c, audit.Entry{
			Action:       "address.notes",
			Collection:   "addresses",
			Record:       address.Id,
			Congregation: congregation,
			Summary:      "Changed the notes on " + address.GetString("code") + " in map " + mapName(txApp, req.MapId),
		})
	})

	if err != nil {
		return wrapTransactionError(err)
	}

	return c.NoContent(http.StatusNoContent)
}
