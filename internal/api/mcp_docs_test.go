package api_test

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ramilS/polundra/internal/apitoken"
)

func listedTools(t *testing.T, session *mcp.ClientSession) []*mcp.Tool {
	t.Helper()
	listed, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	return listed.Tools
}

func readRepositoryFile(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile("../../" + path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(content)
}

func TestDocsDescribeEveryMCPTool(t *testing.T) {
	docs := readRepositoryFile(t, "docs/mcp.md")
	_, section, _ := strings.Cut(docs, "\n### Issue connection\n")
	issueSection, rest, _ := strings.Cut(section, "\n### Admin connection\n")
	adminSection, _, _ := strings.Cut(rest, "\n### ")
	for name, connection := range map[string]struct {
		section string
		session *mcp.ClientSession
	}{
		"issue": {issueSection, newTriageWorld().connect(t, apitoken.ScopeReadWrite)},
		"admin": {adminSection, newAdminWorld().connect(t)},
	} {
		for _, tool := range listedTools(t, connection.session) {
			if !strings.Contains(connection.section, "`"+tool.Name+"` — ") && (name != "admin" || tool.Name != "list_projects") {
				t.Errorf("docs/mcp.md: the %s connection does not describe %s", name, tool.Name)
			}
		}
	}
}

func TestDocsListExactlyTheToolsOfAnAgent(t *testing.T) {
	_, section, _ := strings.Cut(readRepositoryFile(t, "docs/mcp.md"), "Over MCP an agent has only these tools: ")
	listed, _, _ := strings.Cut(section, ".")
	documented := strings.FieldsFunc(listed, func(character rune) bool { return character != '_' && !unicode.IsLetter(character) })
	slices.Sort(documented)
	if !slices.Equal(documented, agentReadTools) {
		t.Errorf("docs/mcp.md gives an agent %q, want %q", documented, agentReadTools)
	}
	if !strings.Contains(section, "A token with *Read and write* access adds only `update_issue`") {
		t.Error("docs/mcp.md does not say what write access adds to an agent")
	}
}

func TestAdminSkillNamesOnlyWhatTheAdminConnectionHas(t *testing.T) {
	skill := readRepositoryFile(t, "skills/polundra-admin/SKILL.md")
	if !strings.HasPrefix(skill, "---\nname: polundra-admin\ndescription: ") {
		t.Fatalf("skill starts with %.80q, want its frontmatter", skill)
	}
	schemas, err := json.Marshal(listedTools(t, newAdminWorld().connect(t)))
	if err != nil {
		t.Fatal(err)
	}
	known := map[string]bool{"search_issues": true}
	for _, word := range regexp.MustCompile(`[a-z]+(?:_[a-z]+)+`).FindAllString(string(schemas), -1) {
		known[word] = true
	}
	named := regexp.MustCompile("`([a-z]+(?:_[a-z]+)+)`").FindAllStringSubmatch(skill, -1)
	if len(named) == 0 {
		t.Fatal("the skill names no tool")
	}
	for _, match := range named {
		if !known[match[1]] {
			t.Errorf("the skill names %s, which no admin tool has", match[1])
		}
	}
}
