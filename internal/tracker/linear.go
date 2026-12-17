package tracker

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"

	"github.com/ramilS/faultline/internal/outbound"
)

const (
	linearEndpoint    = "https://api.linear.app/graphql"
	linearCreateIssue = `mutation CreateIssue($input: IssueCreateInput!) { issueCreate(input: $input) { success issue { identifier url } } }`
	linearFindTeam    = `query FindTeam($key: String!) { teams(filter: { key: { eq: $key } }) { nodes { id } } }`
)

var linearID = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

type graphQLRequest struct {
	Query     string `json:"query"`
	Variables any    `json:"variables"`
}

func linearCall(destination Destination, query string, variables any) (outbound.Request, error) {
	headers := http.Header{}
	headers.Set("Authorization", destination.Secret)
	return postJSON(destination.Target, headers, graphQLRequest{Query: query, Variables: variables})
}

func linearRequest(destination Destination, draft Draft) (outbound.Request, error) {
	type issueInput struct {
		TeamID      string   `json:"teamId"`
		Title       string   `json:"title"`
		Description string   `json:"description"`
		LabelIDs    []string `json:"labelIds,omitempty"`
	}
	return linearCall(destination, linearCreateIssue, struct {
		Input issueInput `json:"input"`
	}{issueInput{destination.Settings.Team, draft.title(), draft.markdown(), destination.Settings.Labels}})
}

// withLinearTeamID replaces a team key such as ENG with the team's id, the only
// form issueCreate takes.
func withLinearTeamID(ctx context.Context, p *HTTPProvider, destination Destination) (Destination, error) {
	if linearID.MatchString(destination.Settings.Team) {
		return destination, nil
	}
	request, err := linearCall(destination, linearFindTeam, map[string]string{"key": destination.Settings.Team})
	if err != nil {
		return Destination{}, err
	}
	response, err := p.exchange(ctx, destination, request)
	if err == nil {
		err = linearRefusal(destination, response)
	}
	if err != nil {
		return Destination{}, certainlyNotCreated(err)
	}
	id := textAt(response.Body, "/data/teams/nodes/0/id")
	if id == "" {
		return Destination{}, &CreateError{Summary: fmt.Sprintf("linear: no team has the key %s", destination.Settings.Team)}
	}
	destination.Settings.Team = id
	return destination, nil
}

func linearRefusal(destination Destination, response outbound.Response) error {
	var reply struct {
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(response.Body, &reply); err != nil || len(reply.Errors) == 0 {
		return nil //nolint:nilerr // an unreadable answer is reported by the caller, which finds no task in it
	}
	return &CreateError{
		Summary: "linear: the request was refused",
		Reason:  shownReason(reply.Errors[0].Message, destination), Reply: excerpt(response.Body, destination),
	}
}

func readLinearTask(_ Destination, reply []byte) ExternalRef {
	return ExternalRef{ID: textAt(reply, "/data/issueCreate/issue/identifier"), URL: textAt(reply, "/data/issueCreate/issue/url")}
}
