package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ramilS/faultline/internal/auth"
)

func TestInviteSaysWhyANameIsRefused(t *testing.T) {
	for _, refusal := range []error{auth.ErrNameTooLong, auth.ErrNameInvalid} {
		response := httptest.NewRecorder()
		(&InviteHandler{}).applyInviteError(response, "accept invite", refusal)
		if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), refusal.Error()) {
			t.Errorf("%v: answered %d %s", refusal, response.Code, response.Body)
		}
	}
}
