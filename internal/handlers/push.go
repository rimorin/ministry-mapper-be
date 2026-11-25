package handlers

import (
	"errors"
	"net/http"

	"ministry-mapper/internal/push"

	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

type pushSubscriptionRequest struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
}

// HandlePushKey gives the public key a phone subscribes with. It is empty
// where notifications are not set up, and the app then offers none.
func HandlePushKey(c *core.RequestEvent) error {
	return c.JSON(http.StatusOK, map[string]string{"key": push.PublicKey()})
}

func HandlePushSubscribe(c *core.RequestEvent, app core.App) error {
	if !push.Enabled() {
		return apis.NewApiError(http.StatusServiceUnavailable, "Notifications are not set up", nil)
	}
	var req pushSubscriptionRequest
	if err := c.BindBody(&req); err != nil {
		return apis.NewBadRequestError("Invalid request body", nil)
	}
	err := push.Save(app, c.Auth.Id, req.Endpoint, req.Keys.P256dh, req.Keys.Auth)
	if errors.Is(err, push.ErrInvalid) {
		return apis.NewBadRequestError("This browser's notifications are not supported", nil)
	}
	if err != nil {
		return newServerError(err)
	}
	return c.NoContent(http.StatusNoContent)
}

func HandlePushUnsubscribe(c *core.RequestEvent, app core.App) error {
	var req pushSubscriptionRequest
	if err := c.BindBody(&req); err != nil {
		return apis.NewBadRequestError("Invalid request body", nil)
	}
	if err := push.Remove(app, c.Auth.Id, req.Endpoint); err != nil {
		return newServerError(err)
	}
	return c.NoContent(http.StatusNoContent)
}
