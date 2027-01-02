//go:build testdata

package setup

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/tests"
)

// Who tries what, and is refused. A publisher account's refusals are in
// TestPublisher_StaffSurfacesAreRefused.
func TestRefusals(t *testing.T) {
	token := func(email string) string {
		t.Helper()
		token, err := generateToken(email)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	conductor := token("conductor@alpha.test")
	readOnly := token("readonly@alpha.test")
	admin := token("admin@alpha.test")
	otherAdmin := token("admin@beta.test")
	const otherLink = "testassignbeta001"
	const records = "/api/collections/"

	for _, c := range []struct {
		name, token, link, method, url, body string
		status                               int
	}{
		{"another congregation's administrator grants a role", otherAdmin, "", http.MethodPost, records + "roles/records",
			`{"user":"testuserbeta001","congregation":"testcongalpha01","role":"administrator"}`, 403},
		{"another congregation's administrator changes a role", otherAdmin, "", http.MethodPatch, records + "roles/records/testrolexcng01c",
			`{"role":"administrator"}`, 403},
		{"another congregation's administrator removes a role", otherAdmin, "", http.MethodDelete, records + "roles/records/testrolexcng01c", "", 403},
		{"another congregation's administrator changes a map", otherAdmin, "", http.MethodPatch, records + "maps/records/testmapalpha01a",
			`{"description":"Taken"}`, 403},
		{"another congregation's administrator deletes a map", otherAdmin, "", http.MethodDelete, records + "maps/records/testmapalpha01a", "", 403},
		{"another congregation's administrator makes a territory", otherAdmin, "", http.MethodPost, records + "territories/records",
			`{"congregation":"testcongalpha01","code":"T99","description":"Taken"}`, 403},
		{"another congregation's administrator changes a territory", otherAdmin, "", http.MethodPatch, records + "territories/records/testterralpha01",
			`{"description":"Taken"}`, 403},
		{"another congregation's administrator deletes a territory", otherAdmin, "", http.MethodDelete, records + "territories/records/testterralpha01", "", 403},
		{"another congregation's administrator makes a link", otherAdmin, "", http.MethodPost, records + "assignments/records",
			`{"map":"testmapalpha01a","congregation":"testcongalpha01","user":"testuserbeta001","type":"normal","publisher":"Me","expiry_date":"` + expiresIn(time.Hour) + `"}`, 403},
		{"another congregation's administrator deletes a group", otherAdmin, "", http.MethodDelete, records + "groups/records/" + seedGroupID, "", 403},
		{"another congregation's administrator renames a unit", otherAdmin, "", http.MethodPost, "/map/code/rename",
			`{"map":"testmapalpha01a","from":"10","to":"10A"}`, 403},

		{"a conductor renames a group", conductor, "", http.MethodPatch, records + "groups/records/" + seedGroupID, `{"name":"Taken"}`, 403},
		{"a read-only member resets a territory", readOnly, "", http.MethodPost, "/territory/reset", `{"territory":"testterralpha01"}`, 403},
		{"a read-only member deletes a territory", readOnly, "", http.MethodPost, "/territory/delete", `{"territory":"testterralpha01"}`, 403},
		{"a read-only member changes who holds a link", readOnly, "", http.MethodPost, "/assignment/assignees",
			`{"assignment":"testassignalpha01","assignees":["testuseralpha03"]}`, 403},

		{"another congregation's link reads the settings", "", otherLink, http.MethodGet, records + "congregations/records/testcongalpha01", "", 403},
		{"another congregation's link reads an option", "", otherLink, http.MethodGet, records + "options/records/testoptialpha01", "", 403},
		{"another congregation's link posts a message", "", otherLink, http.MethodPost, records + "messages/records",
			`{"map":"testmapalpha01a","congregation":"testcongalpha01","message":"hi","type":"publisher"}`, 403},
		{"a link claims another map's home as its own", "", "testassignalpha01", http.MethodPost, "/address/add",
			`{"address_id":"testbeta001a001","map_id":"testmapalpha01a","code":"77"}`, 403},

		{"a member changes their own email", conductor, "", http.MethodPatch, records + "users/records/testuseralpha02",
			`{"email":"new@example.test"}`, 400},
		{"an administrator changes a member's account", admin, "", http.MethodPatch, records + "users/records/testuseralpha02",
			`{"disabled":true}`, 404},
	} {
		scenario := tests.ApiScenario{
			Name:               c.name,
			Method:             c.method,
			URL:                c.url,
			Headers:            map[string]string{"Authorization": c.token, "link-id": c.link, "Content-Type": "application/json"},
			TestAppFactory:     setupTestApp,
			ExpectedStatus:     c.status,
			ExpectedContent:    []string{`"status":`},
			NotExpectedContent: []string{`"collectionId"`},
		}
		if c.body != "" {
			scenario.Body = strings.NewReader(c.body)
		}
		scenario.Test(t)
	}
}
