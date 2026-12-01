//go:build testdata

package setup

import (
	"net/http"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/tests"
)

func TestUserName_StraySpacesGoOnSave(t *testing.T) {
	token, err := generateToken("publisher@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	scenario := tests.ApiScenario{
		Name:            "a name saved with stray spaces is tidied",
		Method:          http.MethodPatch,
		URL:             "/api/collections/users/records/testuseralpha04",
		Body:            strings.NewReader(`{"name":"  Alpha   Publisher "}`),
		Headers:         map[string]string{"Authorization": token, "Content-Type": "application/json"},
		ExpectedStatus:  200,
		ExpectedContent: []string{`"name":"Alpha Publisher"`},
		TestAppFactory:  setupTestApp,
	}
	scenario.Test(t)
}
