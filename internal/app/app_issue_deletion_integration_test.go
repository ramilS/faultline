//go:build integration

package app

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/ramilS/faultline/internal/auth"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
)

const ownerPassword = "owner-horse-battery"

func deleteAs(t *testing.T, server *httptest.Server, cookie *http.Cookie, path string) recordedResponse {
	t.Helper()
	request, err := http.NewRequest(http.MethodDelete, server.URL+path, http.NoBody)
	if err != nil {
		t.Fatalf("build DELETE %s: %v", path, err)
	}
	request.AddCookie(cookie)
	request.Header.Set("Origin", server.URL)
	return send(t, server, request)
}

func issueExists(t *testing.T, fixture *memberFixture, id int64) bool {
	t.Helper()
	var exists bool
	if err := fixture.pool.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM issues WHERE id = $1)`, id).Scan(&exists); err != nil {
		t.Fatalf("look up issue %d: %v", id, err)
	}
	return exists
}

func TestIssueDeletionIsRefusedToAMember(t *testing.T) {
	server, fixture := startServerForMemberOfWebOnly(t)
	localID := strconv.FormatInt(fixture.localIssue, 10)

	for _, path := range []string{
		"/api/v1/issues/" + localID,
		"/api/v1/issues?id=" + localID,
		"/api/v1/projects/web/issues",
	} {
		t.Run(path, func(t *testing.T) {
			response := deleteAs(t, server, fixture.cookie, path)
			if response.StatusCode != http.StatusForbidden {
				t.Fatalf("status = %d, want 403 (body %s)", response.StatusCode, response.body)
			}
			if !issueExists(t, fixture, fixture.localIssue) {
				t.Fatal("a member's refused delete removed the issue")
			}
		})
	}
}

func TestIssueDeletionByAnOwner(t *testing.T) {
	server, fixture := startServerForMemberOfWebOnly(t)
	authRepositories := storagepostgres.NewAuthRepository(fixture.pool)
	if _, err := auth.NewService(authRepositories.Users, authRepositories.Sessions, auth.ServiceOptions{}).
		CreateUser(t.Context(), "owner@example.com", "Owner", ownerPassword, auth.RoleOwner); err != nil {
		t.Fatalf("create owner: %v", err)
	}
	owner := signIn(t, server, "owner@example.com", ownerPassword)

	single := deleteAs(t, server, owner, "/api/v1/issues/"+strconv.FormatInt(fixture.localIssue, 10))
	if single.StatusCode != http.StatusNoContent || issueExists(t, fixture, fixture.localIssue) {
		t.Fatalf("single delete status = %d (body %s), want 204 and the issue gone", single.StatusCode, single.body)
	}
	again := deleteAs(t, server, owner, "/api/v1/issues/"+strconv.FormatInt(fixture.localIssue, 10))
	if again.StatusCode != http.StatusNotFound {
		t.Fatalf("repeated delete status = %d, want 404 (body %s)", again.StatusCode, again.body)
	}

	bulk := deleteAs(t, server, owner, "/api/v1/issues?id="+strconv.FormatInt(fixture.foreignIssue, 10)+"&id="+strconv.FormatInt(fixture.localIssue, 10))
	if bulk.StatusCode != http.StatusOK || bulk.body != `{"deleted":1}` || issueExists(t, fixture, fixture.foreignIssue) {
		t.Fatalf("bulk delete = %d %s, want 200 {\"deleted\":1}", bulk.StatusCode, bulk.body)
	}

	matching := deleteAs(t, server, owner, "/api/v1/projects/secret/issues?level=error")
	if matching.StatusCode != http.StatusOK || matching.body != `{"deleted":1,"has_more":false}` || issueExists(t, fixture, fixture.secondForeignIssue) {
		t.Fatalf("matching delete = %d %s, want 200 {\"deleted\":1,\"has_more\":false}", matching.StatusCode, matching.body)
	}
	unknown := deleteAs(t, server, owner, "/api/v1/projects/nowhere/issues")
	if unknown.StatusCode != http.StatusNotFound {
		t.Fatalf("matching delete in an unknown project = %d, want 404 (body %s)", unknown.StatusCode, unknown.body)
	}
}
