package mailbox

import (
	"reflect"
	"strings"
	"testing"
)

// Server writes are forbidden by the constitution (Principle I): the interface
// must stay incapable of them, not merely unused.
func TestBackendExposesNoWriteMethod(t *testing.T) {
	forbidden := []string{"store", "move", "delete", "write", "save", "append", "flag", "mark", "create", "update"}
	iface := reflect.TypeOf((*Backend)(nil)).Elem()
	for i := 0; i < iface.NumMethod(); i++ {
		name := strings.ToLower(iface.Method(i).Name)
		for _, word := range forbidden {
			if strings.Contains(name, word) {
				t.Errorf("Backend.%s looks like a server write", iface.Method(i).Name)
			}
		}
	}
}

func TestBackendKeepsTheReadContract(t *testing.T) {
	iface := reflect.TypeOf((*Backend)(nil)).Elem()
	want := map[string]bool{"Folders": false, "Sync": false, "FetchMIME": false}
	for i := 0; i < iface.NumMethod(); i++ {
		method := iface.Method(i).Name
		if _, ok := want[method]; ok {
			want[method] = true
		}
	}
	for name, seen := range want {
		if !seen {
			t.Errorf("Backend lost read method %s", name)
		}
	}
}
