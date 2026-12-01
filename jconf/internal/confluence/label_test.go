package confluence

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestLabelsList(t *testing.T) {
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		apiJSON(t, w, map[string]any{
			"results": []any{
				map[string]any{"name": "runbook", "prefix": "global"},
				map[string]any{"name": "ops", "prefix": "global"},
			},
			"start": 0,
			"limit": 25,
			"size":  2,
		})
	})
	labels, err := client.Labels(context.Background(), "123")
	pass(t, "Labels", err)
	sameCall(t, apiOne(t, calls()), http.MethodGet, "/content/123/label")
	sameInt(t, "labels", len(labels), 2)
	same(t, "name", labels[0].Name, "runbook")
	same(t, "prefix", labels[0].Prefix, "global")
}

func TestLabelsEmptyList(t *testing.T) {
	client, _ := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		apiJSON(t, w, map[string]any{"results": []any{}, "start": 0, "limit": 25, "size": 0})
	})
	labels, err := client.Labels(context.Background(), "123")
	pass(t, "Labels", err)
	if labels == nil {
		t.Fatal("labels = nil, want an empty slice")
	}
	sameInt(t, "labels", len(labels), 0)
}

func TestAddLabel(t *testing.T) {
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		apiJSON(t, w, map[string]any{
			"results": []any{
				map[string]any{"name": "runbook", "prefix": "global"},
				map[string]any{"name": "ops", "prefix": "global"},
			},
			"start": 0,
			"limit": 25,
			"size":  2,
		})
	})
	labels, err := client.AddLabel(context.Background(), "123", "ops")
	pass(t, "AddLabel", err)
	sameInt(t, "labels", len(labels), 2)

	call := apiOne(t, calls())
	sameCall(t, call, http.MethodPost, "/content/123/label")
	sent := decodeInto[[]Label](t, call.Body)
	sameInt(t, "sent", len(sent), 1)
	same(t, "sent name", sent[0].Name, "ops")
	same(t, "sent prefix", sent[0].Prefix, "global")
}

func TestAddLabelDry(t *testing.T) {
	client, calls := apiServer(t, Options{DryRun: true}, func(w http.ResponseWriter, _ apiCall) {
		t.Error("a dry run must send nothing")
	})
	dry, err := client.AddLabelDry(context.Background(), "123", "ops")
	pass(t, "AddLabelDry", err)
	same(t, "method", dry.Method, http.MethodPost)
	same(t, "path", dry.Path, "/rest/api/content/123/label")
	if !strings.Contains(string(dry.Body), `"prefix":"global"`) {
		t.Fatalf("dry body = %s, want the global label", dry.Body)
	}
	sameCount(t, calls(), 0)
}
