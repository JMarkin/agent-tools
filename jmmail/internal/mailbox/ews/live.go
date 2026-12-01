package ews

import (
	"context"
	"sort"
	"strings"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
)

// Event is one calendar item for `jmmail calendar`.
type Event struct {
	Start    time.Time
	End      time.Time
	Subject  string
	Location string
}

// Contact is one address book entry; Personal marks the local contacts folder.
type Contact struct {
	Name     string
	Emails   []string
	Personal bool
}

// Task is one open task for `jmmail tasks`.
type Task struct {
	Subject string
	Due     time.Time
}

// Calendar lists events in a date range, read-only.
func (b *Backend) Calendar(ctx context.Context, start, end time.Time) ([]Event, error) {
	var answer itemEnvelope
	if err := b.transport.callXML(ctx, findCalendarEnvelope(start, end, pageSize), &answer); err != nil {
		return nil, err
	}
	page, err := parseItems(answer)
	if err != nil {
		return nil, err
	}
	events := make([]Event, 0, len(page.items))
	for _, item := range page.items {
		events = append(events, Event{
			Start:    parseStamp(item.Start),
			End:      parseStamp(item.End),
			Subject:  item.Subject,
			Location: item.Location.DisplayName,
		})
	}
	return events, nil
}

// Contacts merges personal contacts and a directory search, personal first.
func (b *Backend) Contacts(ctx context.Context, query string, limit int) ([]Contact, error) {
	if limit <= 0 {
		limit = pageSize
	}
	personal, err := b.personalContacts(ctx, query, limit)
	if err != nil {
		return nil, err
	}
	directory, err := b.directoryContacts(ctx, query, limit)
	if err != nil {
		return nil, err
	}
	combined := make([]Contact, 0, len(personal)+len(directory))
	combined = append(append(combined, personal...), directory...)
	if len(combined) > limit {
		combined = combined[:limit]
	}
	return combined, nil
}

func (b *Backend) personalContacts(ctx context.Context, query string, limit int) ([]Contact, error) {
	var answer itemEnvelope
	envelope := findContactsEnvelope(pageSize)
	if err := b.transport.callXML(ctx, envelope, &answer); err != nil {
		return nil, err
	}
	page, err := parseItems(answer)
	if err != nil {
		return nil, err
	}
	query = strings.ToLower(strings.TrimSpace(query))
	out := make([]Contact, 0, len(page.items))
	for _, item := range page.items {
		if query != "" && !strings.Contains(strings.ToLower(item.DisplayName), query) {
			continue
		}
		out = append(out, Contact{
			Name:     item.DisplayName,
			Emails:   entryValues(item.Emails),
			Personal: true,
		})
		if len(out) == limit {
			break
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (b *Backend) directoryContacts(ctx context.Context, query string, limit int) ([]Contact, error) {
	if query == "" {
		return nil, nil
	}
	var answer personaEnvelope
	if err := b.transport.callXML(ctx, findPeopleEnvelope(query, limit), &answer); err != nil {
		return nil, err
	}
	if len(answer.Response.Messages.Message) == 0 {
		return nil, nil
	}
	message := answer.Response.Messages.Message[0]
	if err := responseCode(message.ResponseCode); err != nil {
		return nil, errs.Unreachable("%v", err)
	}
	out := make([]Contact, 0, len(message.People))
	for _, person := range message.People {
		out = append(out, Contact{Name: person.DisplayName, Emails: entryValues(person.Emails)})
	}
	return out, nil
}

// Tasks lists tasks that are not completed, earliest due first.
func (b *Backend) Tasks(ctx context.Context) ([]Task, error) {
	var answer itemEnvelope
	if err := b.transport.callXML(ctx, findTasksEnvelope(pageSize), &answer); err != nil {
		return nil, err
	}
	page, err := parseItems(answer)
	if err != nil {
		return nil, err
	}
	out := make([]Task, 0, len(page.items))
	for _, item := range page.items {
		out = append(out, Task{Subject: item.Subject, Due: parseStamp(item.DueDate)})
	}
	return out, nil
}

func entryValues(entries []rawEntry) []string {
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.Value != "" {
			out = append(out, entry.Value)
		}
	}
	return out
}
