package cli

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mailbox/ews"
)

// liveBackend is the Exchange-only surface; an IMAP account never implements it.
type liveBackend interface {
	Calendar(ctx context.Context, start, end time.Time) ([]ews.Event, error)
	Contacts(ctx context.Context, query string, limit int) ([]ews.Contact, error)
	Tasks(ctx context.Context) ([]ews.Task, error)
}

func newLiveCmd(use, short string, run func(*app, context.Context, *cobra.Command) error) *cobra.Command {
	return &cobra.Command{
		Use:   use,
		Short: short,
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := openApp(cmd, true)
			if err != nil {
				return err
			}
			defer a.close()
			return run(a, cmd.Context(), cmd)
		},
	}
}

func (a *app) live() (liveBackend, error) {
	backend, err := a.requireBackend()
	if err != nil {
		return nil, err
	}
	live, ok := backend.(liveBackend)
	if !ok {
		return nil, errs.Unsupported("%s needs an Exchange account; this one is %s",
			a.account.Protocol, "imap")
	}
	return live, nil
}

func newCalendarCmd() *cobra.Command {
	cmd := newLiveCmd("calendar", "Upcoming events from the Exchange calendar", runCalendar)
	cmd.Flags().String("start", "", "range start, ISO date or timestamp")
	cmd.Flags().String("end", "", "range end, ISO date or timestamp")
	return cmd
}

func runCalendar(a *app, ctx context.Context, cmd *cobra.Command) error {
	live, err := a.live()
	if err != nil {
		return err
	}
	start, err := rangeStart(cmd)
	if err != nil {
		return err
	}
	end, err := rangeEnd(cmd)
	if err != nil {
		return err
	}
	events, err := live.Calendar(ctx, start, end)
	if err != nil {
		return err
	}
	for _, event := range events {
		a.print(eventLine(event))
	}
	return nil
}

func eventLine(event ews.Event) string {
	line := fmt.Sprintf("%s - %s %s", event.Start.UTC().Format(time.RFC3339),
		event.End.UTC().Format(time.RFC3339), event.Subject)
	if event.Location != "" {
		line += " @ " + event.Location
	}
	return line + "\n"
}

func rangeStart(cmd *cobra.Command) (time.Time, error) {
	raw, _ := cmd.Flags().GetString("start")
	if raw == "" {
		return time.Now(), nil
	}
	return parseDay(raw)
}

func rangeEnd(cmd *cobra.Command) (time.Time, error) {
	raw, _ := cmd.Flags().GetString("end")
	if raw == "" {
		return time.Now().AddDate(0, 0, 7), nil
	}
	return parseDay(raw)
}

func newContactsCmd() *cobra.Command {
	cmd := newLiveCmd("contacts QUERY", "Search personal contacts and the address directory", runContacts)
	cmd.Flags().Int("limit", defaultLimit, "maximum rows")
	return cmd
}

func runContacts(a *app, ctx context.Context, cmd *cobra.Command) error {
	live, err := a.live()
	if err != nil {
		return err
	}
	limit, _ := cmd.Flags().GetInt("limit")
	name := cmd.Flags().Arg(0)
	contacts, err := live.Contacts(ctx, name, limit)
	if err != nil {
		return err
	}
	for _, contact := range contacts {
		a.print(contactLine(contact))
	}
	return nil
}

func contactLine(contact ews.Contact) string {
	source := "gal"
	if contact.Personal {
		source = "personal"
	}
	return fmt.Sprintf("%s  %s [%s]\n", contact.Name, joinEmails(contact.Emails), source)
}

func joinEmails(emails []string) string {
	return strings.Join(emails, ",")
}

func newTasksCmd() *cobra.Command {
	return newLiveCmd("tasks", "Open tasks from the Exchange account", runTasks)
}

func runTasks(a *app, ctx context.Context, _ *cobra.Command) error {
	live, err := a.live()
	if err != nil {
		return err
	}
	tasks, err := live.Tasks(ctx)
	if err != nil {
		return err
	}
	for _, task := range tasks {
		a.print(taskLine(task))
	}
	return nil
}

func taskLine(task ews.Task) string {
	if task.Due.IsZero() {
		return task.Subject + "\n"
	}
	return fmt.Sprintf("%s  due: %s\n", task.Subject, task.Due.UTC().Format("2006-01-02"))
}
