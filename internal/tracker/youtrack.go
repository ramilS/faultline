package tracker

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"

	"github.com/ramilS/faultline/internal/outbound"
)

var youtrackEntityID = regexp.MustCompile(`^\d+-\d+$`)

func youtrackRequest(destination Destination, draft Draft) (outbound.Request, error) {
	type project struct {
		ID string `json:"id"`
	}
	return postJSON(endpoint(destination.Target, "/api/issues?fields=idReadable"), bearer(destination.Secret), struct {
		Project     project `json:"project"`
		Summary     string  `json:"summary"`
		Description string  `json:"description"`
	}{project{destination.Settings.Project}, draft.title(), draft.markdown()})
}

// withYouTrackProjectID replaces a project key such as SHOP with the project's
// entity id, the only form POST /api/issues documents.
func withYouTrackProjectID(ctx context.Context, p *HTTPProvider, destination Destination) (Destination, error) {
	key := destination.Settings.Project
	if youtrackEntityID.MatchString(key) {
		return destination, nil
	}
	response, err := p.exchange(ctx, destination, outbound.Request{
		Method: http.MethodGet, URL: endpoint(destination.Target, "/api/admin/projects/"+url.PathEscape(key)+"?fields=id"),
		ContentType: outbound.ContentTypeJSON, Headers: bearer(destination.Secret),
	})
	if err != nil {
		return Destination{}, certainlyNotCreated(err)
	}
	id := textAt(response.Body, "/id")
	if id == "" {
		return Destination{}, &CreateError{Summary: fmt.Sprintf("youtrack: no project has the key %s", key)}
	}
	destination.Settings.Project = id
	return destination, nil
}

// readYouTrackTask builds the page's address itself: the reply has none.
func readYouTrackTask(destination Destination, reply []byte) ExternalRef {
	id := textAt(reply, "/idReadable")
	if id == "" {
		return ExternalRef{}
	}
	return ExternalRef{ID: id, URL: endpoint(destination.Target, "/issue/"+url.PathEscape(id))}
}
