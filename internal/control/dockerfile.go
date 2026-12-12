package control

import (
	"errors"
	"fmt"
	"strings"

	"github.com/moby/buildkit/frontend/dockerfile/command"
	"github.com/moby/buildkit/frontend/dockerfile/parser"
)

var (
	ErrNotFromBase     = errors.New("the image a Dockerfile builds must start FROM the hatch workspace base image")
	ErrSyntaxDirective = errors.New("a # syntax= directive would run another Dockerfile frontend; remove it")
	ErrBadDockerfile   = errors.New("the Dockerfile doesn't parse")
)

type stage struct{ base, name string }

// checkBase refuses a Dockerfile whose last stage, the image it builds, does
// not start FROM base, directly or through earlier stages. Other stages may
// start from any image: only what they copy into the last stage ships.
func checkBase(dockerfile, base string) error {
	if _, _, _, ok := parser.DetectSyntax([]byte(dockerfile)); ok {
		return ErrSyntaxDirective
	}
	parsed, err := parser.Parse(strings.NewReader(dockerfile))
	if err != nil {
		return fmt.Errorf("%w: %w", ErrBadDockerfile, err)
	}
	var stages []stage
	for _, n := range parsed.AST.Children {
		if !strings.EqualFold(n.Value, command.From) || n.Next == nil {
			continue
		}
		s := stage{base: n.Next.Value}
		if as := n.Next.Next; as != nil && strings.EqualFold(as.Value, "as") && as.Next != nil {
			s.name = strings.ToLower(as.Next.Value)
		}
		stages = append(stages, s)
	}
	if len(stages) == 0 {
		return fmt.Errorf("%w: it has no FROM instruction", ErrBadDockerfile)
	}
	for i := len(stages) - 1; ; {
		from := stages[i].base
		earlier := lastStageNamed(stages[:i], strings.ToLower(from))
		if earlier < 0 {
			if strings.Contains(from, "$") || from != base && !inRepository(from, base) {
				return fmt.Errorf("%w %s, with a literal tag or digest; it starts FROM %q", ErrNotFromBase, base, from)
			}
			return nil
		}
		i = earlier
	}
}

func lastStageNamed(stages []stage, name string) int {
	for i := len(stages) - 1; i >= 0; i-- {
		if stages[i].name == name {
			return i
		}
	}
	return -1
}
