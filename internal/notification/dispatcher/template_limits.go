package dispatcher

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"text/template"
	"text/template/parse"
	"time"
)

const (
	// maxTemplateSource bounds one action, which runs to its end before the next check.
	maxTemplateSource = 64 << 10
	// maxTemplateBytes leaves room for a log line at its own 1 MiB cap, escaped.
	maxTemplateBytes = 8 << 20
	maxTemplateSteps = 100_000
	// maxTemplateTime is for steps that are slow on their own, like comparing long text.
	maxTemplateTime = 2 * time.Second
	// maxTemplateText is for text the functions return, which a variable can hold on to
	// without it ever being output.
	maxTemplateText = 64 << 20
)

var errTemplateTooLarge = errors.New("template output is too large")

// templateLimits is what one payload may still use, shared by all of its fields.
// text/template has no limits of its own, and {{range 100000000000}} is valid.
type templateLimits struct {
	bytes int
	steps int
	text  int
	until time.Time
}

func (l *templateLimits) render(text string, data any) (string, error) {
	tmpl, err := template.New("webhook").Funcs(l.funcs()).Parse(text)
	if err != nil {
		return "", fmt.Errorf("failed to parse template: %w", err)
	}
	for _, t := range tmpl.Templates() {
		if t.Tree != nil {
			countSteps(t.Root)
		}
	}
	out := &limitedOutput{limits: l}
	if err := tmpl.Execute(out, data); err != nil {
		return "", fmt.Errorf("failed to execute template: %w", err)
	}
	return out.String(), nil
}

// charge adds text a function returned to the total for this payload.
func (l *templateLimits) charge(s string) (string, error) {
	if l.text -= len(s); l.text < 0 {
		return "", errTemplateTooLarge
	}
	return s, nil
}

// funcs replaces the built-ins that return new text, so a value cannot be doubled
// through variables without ever being written out.
func (l *templateLimits) funcs() template.FuncMap {
	funcs := template.FuncMap{
		"__step": func() (string, error) {
			if l.steps--; l.steps < 0 || time.Now().After(l.until) {
				return "", errors.New("template runs for too long")
			}
			return "", nil
		},
		"printf": func(format string, args ...any) (string, error) {
			// Each verb can print any argument, through %[1]s, and pad it to its width.
			size := textSize(args) * strings.Count(format, "%")
			for _, verb := range formatVerb.FindAllString(format, -1) {
				if strings.Contains(verb, "*") {
					return "", errors.New("printf: a width from an argument is not supported")
				}
				for _, number := range formatNumber.FindAllString(verb, -1) {
					n, err := strconv.Atoi(number)
					if err != nil || n > maxTemplateBytes {
						return "", errTemplateTooLarge
					}
					size += n
				}
			}
			if size > maxTemplateBytes {
				return "", errTemplateTooLarge
			}
			return l.charge(fmt.Sprintf(format, args...))
		},
	}
	for name, fn := range map[string]func(...any) string{
		"print": fmt.Sprint, "println": fmt.Sprintln,
		"html": template.HTMLEscaper, "js": template.JSEscaper, "urlquery": template.URLQueryEscaper,
	} {
		funcs[name] = func(args ...any) (string, error) {
			// Escaping grows a byte to six at most.
			if textSize(args)*6 > maxTemplateBytes {
				return "", errTemplateTooLarge
			}
			return l.charge(fn(args...))
		}
	}
	return funcs
}

// formatVerb is a verb up to its letter, so text around it ("*%s*", "<@&123> %s") is
// not read as a width.
var (
	formatVerb   = regexp.MustCompile(`%%|%[-+# 0]*(\[\d+\])?(\*|\d+)?(\.(\[\d+\])?(\*|\d+)?)?`)
	formatNumber = regexp.MustCompile(`\d+`)
)

// textSize is how long args are as text. It stops counting past the limit.
func textSize(args []any) int {
	size := 0
	for _, arg := range args {
		if s, ok := arg.(string); ok {
			size += len(s)
		} else {
			size += len(fmt.Sprint(arg))
		}
		if size > maxTemplateBytes {
			break
		}
	}
	return size
}

var stepNode = template.Must(template.New("").Funcs(template.FuncMap{"__step": func() string { return "" }}).Parse("{{__step}}")).Root.Nodes[0]

// countSteps puts a step before every action in list and in the lists inside it.
func countSteps(list *parse.ListNode) {
	if list == nil {
		return
	}
	nodes := []parse.Node{stepNode} // an empty loop body still takes a step
	for _, node := range list.Nodes {
		switch n := node.(type) {
		case *parse.RangeNode:
			countSteps(n.List)
			countSteps(n.ElseList)
		case *parse.IfNode:
			countSteps(n.List)
			countSteps(n.ElseList)
		case *parse.WithNode:
			countSteps(n.List)
			countSteps(n.ElseList)
		}
		nodes = append(nodes, stepNode, node)
	}
	list.Nodes = nodes
}

type limitedOutput struct {
	strings.Builder
	limits *templateLimits
}

func (o *limitedOutput) Write(p []byte) (int, error) {
	if o.limits.bytes -= len(p); o.limits.bytes < 0 {
		return 0, errTemplateTooLarge
	}
	return o.Builder.Write(p)
}
