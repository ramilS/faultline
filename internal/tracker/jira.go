package tracker

import (
	"encoding/base64"
	"net/http"

	"github.com/ramilS/faultline/internal/outbound"
)

// adfNode is a node of the Atlassian Document Format, the only shape Jira
// Cloud's REST API v3 takes a description in.
type adfNode struct {
	Type    string    `json:"type"`
	Version int       `json:"version,omitempty"`
	Text    string    `json:"text,omitempty"`
	Marks   []adfMark `json:"marks,omitempty"`
	Content []adfNode `json:"content,omitempty"`
}

type adfMark struct {
	Type  string            `json:"type"`
	Attrs map[string]string `json:"attrs,omitempty"`
}

func adfText(text string, marks ...adfMark) adfNode {
	return adfNode{Type: "text", Text: text, Marks: marks}
}

func adfParagraph(content ...adfNode) adfNode { return adfNode{Type: "paragraph", Content: content} }

func (d Draft) atlassianDocument() adfNode {
	items := make([]adfNode, 0, len(d.facts()))
	for _, one := range d.facts() {
		items = append(items, adfNode{Type: "listItem", Content: []adfNode{
			adfParagraph(adfText(one.label+": ", adfMark{Type: "strong"}), adfText(one.value)),
		}})
	}
	content := []adfNode{{Type: "bulletList", Content: items}}
	if d.StackTrace != "" {
		content = append(content, adfNode{Type: "codeBlock", Content: []adfNode{adfText(d.StackTrace)}})
	}
	if d.IssueURL != "" {
		content = append(content, adfParagraph(adfText("Open in Faultline", adfMark{Type: "link", Attrs: map[string]string{"href": d.IssueURL}})))
	}
	return adfNode{Type: "doc", Version: 1, Content: content}
}

func jiraCredentials(destination Destination) string {
	return base64.StdEncoding.EncodeToString([]byte(destination.Settings.Email + ":" + destination.Secret))
}

func jiraRequest(destination Destination, draft Draft) (outbound.Request, error) {
	type key struct {
		Key string `json:"key"`
	}
	type name struct {
		Name string `json:"name"`
	}
	type fields struct {
		Project     key      `json:"project"`
		IssueType   name     `json:"issuetype"`
		Summary     string   `json:"summary"`
		Description adfNode  `json:"description"`
		Labels      []string `json:"labels,omitempty"`
	}
	settings := destination.Settings
	headers := http.Header{}
	headers.Set("Authorization", "Basic "+jiraCredentials(destination))
	headers.Set("Accept", outbound.ContentTypeJSON)
	return postJSON(endpoint(destination.Target, "/rest/api/3/issue"), headers, struct {
		Fields fields `json:"fields"`
	}{fields{key{settings.Project}, name{settings.IssueType}, draft.title(), draft.atlassianDocument(), settings.Labels}})
}

// readJiraTask builds the page's address itself: the reply links only to the
// REST resource.
func readJiraTask(destination Destination, reply []byte) ExternalRef {
	key := textAt(reply, "/key")
	if key == "" {
		return ExternalRef{}
	}
	return ExternalRef{ID: key, URL: endpoint(destination.Target, "/browse/"+key)}
}
