package cli

import (
	"context"
	"fmt"
	"strings"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/cache"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
)

// maxCandidates bounds the ambiguous-id list an agent has to read.
const maxCandidates = 5

// resolveMessage maps a short id or any unique prefix to one cached message.
func (a *app) resolveMessage(ctx context.Context, id string) (cache.Message, error) {
	if strings.TrimSpace(id) == "" {
		return cache.Message{}, errs.Config("message id is empty")
	}
	if err := a.requireStore(); err != nil {
		return cache.Message{}, err
	}
	matches, err := a.store.MessagesByShortID(ctx, id)
	if err != nil {
		return cache.Message{}, err
	}
	if len(matches) == 0 {
		return cache.Message{}, errs.NotFound("no message with id %q in the cache", id)
	}
	if matches[0].ShortID == id {
		return matches[0], nil // an exact handle beats every prefix neighbor
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	return cache.Message{}, errs.NotFound("ambiguous id %q: %s", id, candidates(matches))
}

func candidates(matches []cache.Message) string {
	parts := make([]string, 0, maxCandidates)
	for i, msg := range matches {
		if i == maxCandidates {
			parts = append(parts, fmt.Sprintf("and %d more", len(matches)-maxCandidates))
			break
		}
		parts = append(parts, msg.ShortID+" "+msg.Folder+" "+msg.Date.Format(cache.DateLayout)+" "+msg.Subject)
	}
	return strings.Join(parts, "; ")
}
