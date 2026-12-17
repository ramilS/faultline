package outbound

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"text/template"
	"text/template/parse"
)

const (
	MaxTemplateLength = 8 << 10
	MaxRenderedBytes  = 64 << 10
)

var errRenderedTooLarge = fmt.Errorf("rendered body exceeds %d bytes", MaxRenderedBytes)

var templateFuncs = template.FuncMap{
	"json":     templateJSON,
	"truncate": templateTruncate,
}

func templateJSON(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

func templateTruncate(limit int, value string) string {
	if limit < 1 {
		return ""
	}
	return Truncate(value, limit)
}

// RenderTemplate executes text against data, capping the output so a template
// cannot build an unbounded body. data must hold only strings and numbers, so
// that a template cannot reach a method or a secret.
func RenderTemplate(text string, data any) ([]byte, error) {
	parsed, err := parseTemplate(text)
	if err != nil {
		return nil, err
	}
	output := &cappedBuffer{limit: MaxRenderedBytes}
	if err := parsed.Execute(output, data); err != nil {
		if errors.Is(err, errRenderedTooLarge) {
			return nil, errRenderedTooLarge
		}
		return nil, err
	}
	return output.Bytes(), nil
}

// ValidateTemplate renders text for sample data, so a template that fails on a
// field name or a function call is refused when it is saved.
func ValidateTemplate(field, text string, sample any) ([]byte, error) {
	if len(text) > MaxTemplateLength {
		return nil, fmt.Errorf("%s must be at most %d bytes", field, MaxTemplateLength)
	}
	rendered, err := RenderTemplate(text, sample)
	if err != nil {
		return nil, fmt.Errorf("%s: %s", field, strings.TrimPrefix(err.Error(), "template: "))
	}
	return rendered, nil
}

func parseTemplate(text string) (*template.Template, error) {
	parsed, err := template.New("body").Funcs(templateFuncs).Parse(text)
	if err != nil {
		return nil, err
	}
	if parsed.Tree == nil {
		return parsed, nil
	}
	if len(parsed.Templates()) > 1 {
		return nil, errors.New("define and block are not supported")
	}
	if err := refuseLoops(parsed.Root); err != nil {
		return nil, err
	}
	return parsed, nil
}

// refuseLoops rejects range and template calls: the data has nothing to
// iterate, and {{range 1000000000}} would otherwise spin the sender.
func refuseLoops(node parse.Node) error {
	switch typed := node.(type) {
	case *parse.ListNode:
		if typed == nil {
			return nil
		}
		for _, child := range typed.Nodes {
			if err := refuseLoops(child); err != nil {
				return err
			}
		}
	case *parse.RangeNode:
		return errors.New("range is not supported")
	case *parse.TemplateNode:
		return errors.New("template calls are not supported")
	case *parse.IfNode:
		return refuseBranchLoops(&typed.BranchNode)
	case *parse.WithNode:
		return refuseBranchLoops(&typed.BranchNode)
	}
	return nil
}

func refuseBranchLoops(branch *parse.BranchNode) error {
	if err := refuseLoops(branch.List); err != nil {
		return err
	}
	return refuseLoops(branch.ElseList)
}

type cappedBuffer struct {
	bytes.Buffer
	limit int
}

func (b *cappedBuffer) Write(chunk []byte) (int, error) {
	if b.Len()+len(chunk) > b.limit {
		return 0, errRenderedTooLarge
	}
	return b.Buffer.Write(chunk)
}
