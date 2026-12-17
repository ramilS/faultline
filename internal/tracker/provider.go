package tracker

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"text/template"

	"github.com/ramilS/faultline/internal/outbound"
)

const (
	maxReplyExcerptBytes = 1 << 10
	maxReasonRunes       = 300
	maxExternalIDRunes   = 200
	defaultIDPointer     = "/id"
	defaultURLPointer    = "/url"
	userAgent            = "Faultline-Trackers"
)

// Provider creates one task in an external tracker. A refusal is a *CreateError.
type Provider interface {
	Create(ctx context.Context, destination Destination, draft Draft) (ExternalRef, error)
	// Preview is the request Create would send.
	Preview(destination Destination, draft Draft) (outbound.Request, error)
}

type protocol struct {
	request func(Destination, Draft) (outbound.Request, error)
	read    func(Destination, []byte) ExternalRef
	// resolve turns a key a person entered into the id the tracker's API takes.
	resolve func(context.Context, *HTTPProvider, Destination) (Destination, error)
	// refusal finds an error in an answer with a successful status.
	refusal func(Destination, outbound.Response) error
}

var protocols = map[Kind]protocol{
	KindLinear:   {request: linearRequest, read: readLinearTask, resolve: withLinearTeamID, refusal: linearRefusal},
	KindGitHub:   {request: githubRequest, read: readPointers("/number", "/html_url")},
	KindGitLab:   {request: gitlabRequest, read: readPointers("/iid", "/web_url")},
	KindJira:     {request: jiraRequest, read: readJiraTask},
	KindYouTrack: {request: youtrackRequest, read: readYouTrackTask, resolve: withYouTrackProjectID},
	KindHTTP:     {request: httpRequest, read: readHTTPTask},
}

type HTTPProvider struct{ client *http.Client }

// NewHTTPProvider sends through client, which must refuse the addresses a user
// may not reach: the URL of an integration is user input.
func NewHTTPProvider(client *http.Client) *HTTPProvider { return &HTTPProvider{client: client} }

func (p *HTTPProvider) Preview(destination Destination, draft Draft) (outbound.Request, error) {
	spoken, ok := protocols[destination.Kind]
	if !ok {
		return outbound.Request{}, invalid("kind must be one of " + kindList())
	}
	return spoken.request(destination, draft)
}

func (p *HTTPProvider) Create(ctx context.Context, destination Destination, draft Draft) (ExternalRef, error) {
	spoken := protocols[destination.Kind]
	if spoken.resolve != nil {
		resolved, err := spoken.resolve(ctx, p, destination)
		if err != nil {
			return ExternalRef{}, err
		}
		destination = resolved
	}
	request, err := p.Preview(destination, draft)
	if err != nil {
		return ExternalRef{}, &CreateError{Summary: string(destination.Kind) + ": the request could not be built", Reason: blank(err.Error(), destination)}
	}
	response, err := p.exchange(ctx, destination, request)
	if err != nil {
		return ExternalRef{}, err
	}
	if spoken.refusal != nil {
		if err := spoken.refusal(destination, response); err != nil {
			return ExternalRef{}, err
		}
	}
	ref := spoken.read(destination, response.Body)
	if ref.ID == "" {
		return ExternalRef{}, &CreateError{
			Summary: fmt.Sprintf("%s: HTTP %d, but the answer names no task", destination.Kind, response.Status),
			Reply:   excerpt(response.Body, destination), MayExist: true,
		}
	}
	ref.ID = outbound.Truncate(ref.ID, maxExternalIDRunes)
	if normalized, err := NormalizeTaskURL(ref.URL); err == nil {
		ref.URL = normalized
	} else {
		ref.URL = ""
	}
	return ref, nil
}

func (p *HTTPProvider) exchange(ctx context.Context, destination Destination, request outbound.Request) (outbound.Response, error) {
	request.UserAgent = userAgent
	response, err := outbound.Exchange(ctx, p.client, request)
	if err != nil {
		reason := unwrapURLError(err)
		return outbound.Response{}, &CreateError{
			Summary: string(destination.Kind) + ": the tracker could not be reached",
			Reason:  outbound.Truncate(blank(outbound.TransportReason(reason), destination), maxReasonRunes), MayExist: !neverSent(reason),
		}
	}
	if response.Status < 200 || response.Status > 299 {
		return outbound.Response{}, &CreateError{
			Summary: fmt.Sprintf("%s: HTTP %d", destination.Kind, response.Status),
			Reason:  refusalReason(response.Body, destination), Reply: excerpt(response.Body, destination), MayExist: response.Status >= 500,
		}
	}
	return response, nil
}

func postJSON(endpoint string, headers http.Header, payload any) (outbound.Request, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return outbound.Request{}, err
	}
	return outbound.Request{Method: http.MethodPost, URL: endpoint, Body: body, ContentType: outbound.ContentTypeJSON, Headers: headers}, nil
}

func bearer(token string) http.Header { return http.Header{"Authorization": {"Bearer " + token}} }

func endpoint(base, path string) string { return strings.TrimRight(base, "/") + path }

func readPointers(id, link string) func(Destination, []byte) ExternalRef {
	return func(_ Destination, reply []byte) ExternalRef {
		return ExternalRef{ID: textAt(reply, id), URL: textAt(reply, link)}
	}
}

func githubRequest(destination Destination, draft Draft) (outbound.Request, error) {
	headers := bearer(destination.Secret)
	headers.Set("Accept", "application/vnd.github+json")
	return postJSON(endpoint(destination.Target, "/repos/"+destination.Settings.Repository+"/issues"), headers, struct {
		Title  string   `json:"title"`
		Body   string   `json:"body"`
		Labels []string `json:"labels,omitempty"`
	}{draft.title(), draft.markdown(), destination.Settings.Labels})
}

func gitlabRequest(destination Destination, draft Draft) (outbound.Request, error) {
	project := url.PathEscape(destination.Settings.Project)
	headers := http.Header{}
	headers.Set("PRIVATE-TOKEN", destination.Secret)
	return postJSON(endpoint(destination.Target, "/api/v4/projects/"+project+"/issues"), headers, struct {
		Title       string `json:"title"`
		Description string `json:"description"`
		Labels      string `json:"labels,omitempty"`
	}{draft.title(), draft.markdown(), strings.Join(destination.Settings.Labels, ",")})
}

type fallbackPayload struct {
	Title       string `json:"title"`
	Body        string `json:"body"`
	IssueURL    string `json:"issue_url"`
	Level       string `json:"level"`
	Environment string `json:"environment"`
	Release     string `json:"release"`
	ProjectSlug string `json:"project"`
}

func httpRequest(destination Destination, draft Draft) (outbound.Request, error) {
	settings := destination.Settings
	request := outbound.Request{Method: settings.Method, URL: destination.Target, ContentType: outbound.ContentTypeJSON, Headers: http.Header{}}
	if destination.Secret != "" {
		request.Headers = bearer(destination.Secret)
	}
	for _, header := range destination.Headers {
		if strings.EqualFold(header.Name, "Content-Type") {
			request.ContentType = header.Value
			continue
		}
		request.Headers.Set(header.Name, header.Value)
	}
	var err error
	if destination.BodyTemplate == "" {
		request.Body, err = json.Marshal(fallbackPayload{
			Title: draft.title(), Body: draft.markdown(), IssueURL: draft.IssueURL, Level: draft.Level,
			Environment: draft.Environment, Release: draft.Release, ProjectSlug: draft.ProjectSlug,
		})
	} else {
		request.Body, err = outbound.RenderTemplate(destination.BodyTemplate, draft.templateData())
	}
	return request, err
}

func readHTTPTask(destination Destination, reply []byte) ExternalRef {
	settings := destination.Settings
	ref := ExternalRef{ID: textAt(reply, settings.IDPointer), URL: textAt(reply, settings.URLPointer)}
	if settings.URLTemplate == "" || ref.ID == "" {
		return ref
	}
	if link, err := renderTaskURL(settings.URLTemplate, ref.ID); err == nil {
		ref.URL = link
	}
	return ref
}

func renderTaskURL(text, id string) (string, error) {
	parsed, err := template.New("url").Option("missingkey=error").Parse(text)
	if err != nil {
		return "", err
	}
	if parsed.Tree == nil || strings.Count(text, "{{") != 1 || !strings.Contains(strings.ReplaceAll(text, " ", ""), "{{.ID}}") {
		return "", errURLTemplate
	}
	var out strings.Builder
	if err := parsed.Execute(&out, struct{ ID string }{url.PathEscape(id)}); err != nil {
		return "", err
	}
	return out.String(), nil
}
