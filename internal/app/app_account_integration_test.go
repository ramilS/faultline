//go:build integration

package app

import (
	"net/http"
	"strings"
	"testing"
)

func TestAMemberSeesOnlyTheirOwnGroupsAndRenamesOnlyThemselves(t *testing.T) {
	server, fixture := startServerForMemberOfWebOnly(t)
	if _, err := fixture.pool.Exec(t.Context(), `INSERT INTO groups (name) VALUES ('others')`); err != nil {
		t.Fatalf("seed a foreign group: %v", err)
	}
	owner := fixture.addOwner(t, server)

	groups := fixture.getJSON(t, server, "/api/v1/auth/groups")
	if strings.Contains(groups, "others") || !strings.Contains(groups, `{"groups":["`) {
		t.Errorf("own groups = %s, want the member's group without the foreign one", groups)
	}

	rename := func(body string) (int, string) {
		response := fixture.do(t, server, accessCase{method: http.MethodPatch, target: "/api/v1/auth/me", body: body})
		return response.StatusCode, response.body
	}
	if status, body := rename(`{"name":"  Ann  "}`); status != http.StatusOK || !strings.Contains(body, `"name":"Ann"`) {
		t.Errorf("rename = %d %s, want 200 with the trimmed name", status, body)
	}
	if status, body := rename(`{"name":"  "}`); status != http.StatusBadRequest {
		t.Errorf("blank rename = %d %s, want 400", status, body)
	}

	var ownerName, memberName string
	if err := fixture.pool.QueryRow(t.Context(),
		`SELECT (SELECT name FROM users WHERE id = $1), (SELECT name FROM users WHERE id = $2)`,
		owner.id, fixture.memberID).Scan(&ownerName, &memberName); err != nil {
		t.Fatalf("read names: %v", err)
	}
	if ownerName != "Owner" || memberName != "Ann" {
		t.Errorf("names = %q and %q, want Owner untouched and Ann", ownerName, memberName)
	}
}
