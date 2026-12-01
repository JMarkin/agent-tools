package ews

import (
	"context"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
)

const calendarFixture = `<Envelope><Body><FindItemResponse><ResponseMessages>
	<FindItemResponseMessage><ResponseCode>NoError</ResponseCode><RootFolder><Items>
	<CalendarItem><ItemId Id="ev-1"/><Subject>Синк по релизу</Subject>
		<Start>2026-11-14T10:00:00Z</Start><End>2026-11-14T10:30:00Z</End>
		<Location><DisplayName>Room 3</DisplayName></Location></CalendarItem>
	</Items></RootFolder></FindItemResponseMessage></ResponseMessages></FindItemResponse>
	</Body></Envelope>`

const contactsFixture = `<Envelope><Body><FindItemResponse><ResponseMessages>
	<FindItemResponseMessage><ResponseCode>NoError</ResponseCode><RootFolder><Items>
	<Contact><ItemId Id="c-1"/><DisplayName>Ivan Petrov</DisplayName>
		<EmailAddresses><Entry><Value>ip@example.com</Value></Entry></EmailAddresses></Contact>
	</Items></RootFolder></FindItemResponseMessage></ResponseMessages></FindItemResponse>
	</Body></Envelope>`

const peopleFixture = `<Envelope><Body><FindPeopleResponse><ResponseMessages>
	<FindPeopleResponseMessage><ResponseCode>NoError</ResponseCode>
	<FindPeopleResult><Personas>
		<Persona><DisplayName>Ivan Petrov</DisplayName>
			<EmailAddresses><Entry><Value>ivan@example.com</Value></Entry></EmailAddresses></Persona>
	</Personas></FindPeopleResult></FindPeopleResponseMessage></ResponseMessages>
	</FindPeopleResponse></Body></Envelope>`

const tasksFixture = `<Envelope><Body><FindItemResponse><ResponseMessages>
	<FindItemResponseMessage><ResponseCode>NoError</ResponseCode><RootFolder><Items>
	<Task><ItemId Id="t-1"/><Subject>Согласовать релиз</Subject>
		<DueDate>2026-11-20T00:00:00Z</DueDate><Status>NotStarted</Status></Task>
	</Items></RootFolder></FindItemResponseMessage></ResponseMessages></FindItemResponse>
	</Body></Envelope>`

func TestCalendarMapsEvents(t *testing.T) {
	backend := newBackend(&fakeTransport{responses: []string{calendarFixture}})
	events, err := backend.Calendar(context.Background(), time.Now(), time.Now().AddDate(0, 0, 7))
	if err != nil {
		t.Fatalf("calendar: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("events = %d", len(events))
	}
	event := events[0]
	if event.Subject != "Синк по релизу" || event.Location != "Room 3" {
		t.Fatalf("event = %+v", event)
	}
	if !event.Start.Equal(time.Date(2026, 11, 14, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("start = %v", event.Start)
	}
}

func TestContactsPutPersonalFirst(t *testing.T) {
	backend := newBackend(&fakeTransport{responses: []string{contactsFixture, peopleFixture}})
	contacts, err := backend.Contacts(context.Background(), "Ivan", 10)
	if err != nil {
		t.Fatalf("contacts: %v", err)
	}
	if len(contacts) != 2 {
		t.Fatalf("contacts = %d", len(contacts))
	}
	if !contacts[0].Personal || contacts[0].Name != "Ivan Petrov" {
		t.Fatalf("personal contact must come first: %+v", contacts[0])
	}
	if contacts[1].Personal || contacts[1].Emails[0] != "ivan@example.com" {
		t.Fatalf("directory contact = %+v", contacts[1])
	}
}

func TestDirectorySearchIsSkippedWithoutQuery(t *testing.T) {
	backend := newBackend(&fakeTransport{responses: []string{contactsFixture}})
	contacts, err := backend.Contacts(context.Background(), "", 10)
	if err != nil {
		t.Fatalf("contacts: %v", err)
	}
	if len(contacts) != 1 || !contacts[0].Personal {
		t.Fatalf("contacts = %+v", contacts)
	}
}

func TestTasksMapDue(t *testing.T) {
	backend := newBackend(&fakeTransport{responses: []string{tasksFixture}})
	tasks, err := backend.Tasks(context.Background())
	if err != nil {
		t.Fatalf("tasks: %v", err)
	}
	if len(tasks) != 1 || tasks[0].Subject != "Согласовать релиз" {
		t.Fatalf("tasks = %+v", tasks)
	}
	if !tasks[0].Due.Equal(time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("due = %v", tasks[0].Due)
	}
}

func TestLiveQueriesSurfaceTransportFailures(t *testing.T) {
	backend := newBackend(&fakeTransport{err: errs.Unreachable("dial: no route")})
	if _, err := backend.Calendar(context.Background(), time.Now(), time.Now()); errs.Code(err) != errs.CodeUnreachable {
		t.Fatalf("calendar code = %d", errs.Code(err))
	}
	if _, err := backend.Tasks(context.Background()); errs.Code(err) != errs.CodeUnreachable {
		t.Fatalf("tasks code = %d", errs.Code(err))
	}
}
