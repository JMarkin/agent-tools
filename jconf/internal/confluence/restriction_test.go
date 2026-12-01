package confluence

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
)

// sentRestriction is the decoded PUT /restriction/byOperation/{op} body.
type sentRestriction struct {
	User  []struct{ Name string } `json:"user"`
	Group []struct{ Name string } `json:"group"`
}

// restrictionNamesOf flattens a decoded restriction list.
func restrictionNamesOf(entries []struct{ Name string }) []string {
	names := make([]string, len(entries))
	for i, entry := range entries {
		names[i] = entry.Name
	}
	return names
}

// restrictionFixture answers a byOperation read with one user and one group per operation.
func restrictionFixture() map[string]any {
	return map[string]any{
		"results": []any{
			map[string]any{
				"operation": "read",
				"restrictions": map[string]any{
					"user": map[string]any{"results": []any{
						map[string]any{"name": "alice", "type": "known"},
						map[string]any{"name": "bob", "type": "known"},
					}},
					"group": map[string]any{"results": []any{map[string]any{"name": "devs"}}},
				},
			},
			map[string]any{
				"operation": "update",
				"restrictions": map[string]any{
					"user":  map[string]any{"results": []any{}},
					"group": map[string]any{"results": []any{map[string]any{"name": "admins"}}},
				},
			},
		},
		"start": 0,
		"limit": 2,
		"size":  2,
	}
}

func TestRestrictions(t *testing.T) {
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		apiJSON(t, w, restrictionFixture())
	})
	restrictions, err := client.Restrictions(context.Background(), "123")
	pass(t, "Restrictions", err)
	call := apiOne(t, calls())
	sameCall(t, call, http.MethodGet, "/content/123/restriction/byOperation")
	same(t, "expand", call.Query.Get("expand"), expandRestrictions)
	sameList(t, "read users", restrictions.Read.Users, []string{"alice", "bob"})
	sameList(t, "read groups", restrictions.Read.Groups, []string{"devs"})
	sameList(t, "update users", restrictions.Update.Users, nil)
	sameList(t, "update groups", restrictions.Update.Groups, []string{"admins"})
}

func TestSetRestrictions(t *testing.T) {
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, call apiCall) {
		if call.Method == http.MethodPut {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		apiJSON(t, w, restrictionFixture())
	})
	set := Restrictions{
		Read:   RestrictionSet{Users: []string{"alice"}},
		Update: RestrictionSet{Groups: []string{"admins"}},
	}
	result, err := client.SetRestrictions(context.Background(), "123", set)
	pass(t, "SetRestrictions", err)
	calls0 := calls()
	sameCount(t, calls0, 3)
	sameCall(t, calls0[0], http.MethodPut, "/content/123/restriction/byOperation/read")
	sameCall(t, calls0[1], http.MethodPut, "/content/123/restriction/byOperation/update")
	sameCall(t, calls0[2], http.MethodGet, "/content/123/restriction/byOperation")
	read := decodeInto[sentRestriction](t, calls0[0].Body)
	sameList(t, "read users", restrictionNamesOf(read.User), []string{"alice"})
	sameList(t, "read groups", restrictionNamesOf(read.Group), nil)
	update := decodeInto[sentRestriction](t, calls0[1].Body)
	sameList(t, "update users", restrictionNamesOf(update.User), nil)
	sameList(t, "update groups", restrictionNamesOf(update.Group), []string{"admins"})
	sameList(t, "result read users", result.Read.Users, []string{"alice", "bob"})
	sameList(t, "result update groups", result.Update.Groups, []string{"admins"})
}

func TestSetRestrictionsClearsWithEmptySets(t *testing.T) {
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, call apiCall) {
		if call.Method == http.MethodPut {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		apiJSON(t, w, map[string]any{"results": []any{}, "start": 0, "limit": 10, "size": 0})
	})
	_, err := client.SetRestrictions(context.Background(), "123", Restrictions{})
	pass(t, "SetRestrictions", err)
	for _, call := range calls() {
		if call.Method == http.MethodPut {
			same(t, "payload", string(call.Body), `{"user":[],"group":[]}`)
		}
	}
}

func TestSetRestrictionsDry(t *testing.T) {
	client, calls := apiServer(t, Options{DryRun: true}, func(w http.ResponseWriter, _ apiCall) {
		t.Error("a dry run must send nothing")
	})
	set := Restrictions{Read: RestrictionSet{Users: []string{"alice"}}}
	dry, err := client.SetRestrictionsDry(context.Background(), "123", set)
	pass(t, "SetRestrictionsDry", err)
	sameCount(t, calls(), 0)
	same(t, "method", dry.Method, http.MethodPut)
	sameBool(t, "read path", strings.HasSuffix(dry.Path, "/restriction/byOperation/read"), true)
	sent := decodeInto[sentRestriction](t, dry.Body)
	sameList(t, "users", restrictionNamesOf(sent.User), []string{"alice"})
}

func TestRestrictionsNotFound(t *testing.T) {
	client, _ := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		w.WriteHeader(http.StatusNotFound)
	})
	_, err := client.Restrictions(context.Background(), "404")
	sameCode(t, err, errs.NotFound)
}
