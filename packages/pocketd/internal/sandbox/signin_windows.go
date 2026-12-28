package sandbox

import (
	"context"
	"errors"
)

func claudeSignIn(context.Context, []string, string, func(string), <-chan string) (string, error) {
	return "", errors.New("Signing Claude Code in for sandboxes isn't supported on Windows yet")
}
