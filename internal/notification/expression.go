package notification

import (
	"errors"
	"fmt"
	"time"

	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/types"
	"github.com/expr-lang/expr"
	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/vm"
	"github.com/rs/zerolog/log"
)

// maxExpressionTime is far beyond any real filter, which takes microseconds. expr
// limits memory but not time, so nested loops over a range could run for hours.
const maxExpressionTime = time.Second

var errExpressionTooSlow = errors.New("expression took too long")

// The envs add when to give up to what an expression sees. A program only runs
// against the env it was compiled for.
type (
	containerEnv struct {
		types.NotificationContainer
		Deadline time.Time `expr:"__deadline"`
	}
	logEnv struct {
		types.NotificationLog
		Deadline time.Time `expr:"__deadline"`
	}
	statEnv struct {
		types.NotificationStat
		Deadline time.Time `expr:"__deadline"`
	}
	eventEnv struct {
		types.NotificationEvent
		Deadline time.Time `expr:"__deadline"`
	}
)

func CompileContainerExpression(s string) (*vm.Program, error) { return compile(s, containerEnv{}) }
func CompileLogExpression(s string) (*vm.Program, error)       { return compile(s, logEnv{}) }
func CompileMetricExpression(s string) (*vm.Program, error)    { return compile(s, statEnv{}) }
func CompileEventExpression(s string) (*vm.Program, error)     { return compile(s, eventEnv{}) }

func compile(s string, env any) (*vm.Program, error) {
	return expr.Compile(s, expr.Env(env), expr.Patch(deadlinePatcher{}),
		expr.Function("__checkDeadline", func(params ...any) (any, error) {
			if time.Now().After(params[0].(time.Time)) {
				return nil, errExpressionTooSlow
			}
			return true, nil
		}, new(func(time.Time) bool)),
		// The built-in one gives "1.234567e+06" for 1234567.
		expr.Function("string", func(params ...any) (any, error) {
			return fmt.Sprintf("%v", container.ReadableNumbers(params[0])), nil
		}, new(func(any) string)))
}

// deadlinePatcher checks the deadline on every step of every loop.
type deadlinePatcher struct{}

func (deadlinePatcher) Visit(node *ast.Node) {
	if p, ok := (*node).(*ast.PredicateNode); ok {
		p.Node = &ast.SequenceNode{Nodes: []ast.Node{
			&ast.CallNode{
				Callee:    &ast.IdentifierNode{Value: "__checkDeadline"},
				Arguments: []ast.Node{&ast.IdentifierNode{Value: "__deadline"}},
			},
			p.Node,
		}}
	}
}

// TooSlow reports whether an expression was stopped, so the preview can say so.
func (s *Subscription) TooSlow() bool { return s.tooSlow.Load() }

// run evaluates one of the subscription's programs. One that hits the deadline is
// not run again until the rule is edited or reloaded: log alerts share a goroutine,
// so a rule this slow on every line would hold up everyone else's.
func (s *Subscription) run(program *vm.Program, env any) (any, error) {
	if s.tooSlow.Load() {
		return nil, errExpressionTooSlow
	}
	result, err := expr.Run(program, env)
	if errors.Is(err, errExpressionTooSlow) {
		s.tooSlow.Store(true)
		log.Warn().Int("id", s.ID).Str("name", s.Name).Msg("alert expression took too long, ignoring this alert until it is edited")
	}
	return result, err
}
