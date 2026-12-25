package modelmanager

import (
	"os"
	"strings"
	"testing"
)

// The capacity router drops the groups when it loads the config, so a group
// edit has to be compared in the file.
func TestEditor_GroupMembershipWithCapacityRouter(t *testing.T) {
	m, path, _, _ := newTestManager(t, true, []string{"secret"})
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(raw), "groups:", "routing: {router: {use: capacity, settings: {capacity: {pools: {ram: 1}}, groups: {large: {swap: false, loadTogether: true, members: [a, b]}, other: {members: [c]}}}}}\nunused:", 1)
	start, end := strings.Index(text, "unused:"), strings.Index(text, "macros:")
	text = text[:start] + text[end:]
	if err := os.WriteFile(path, []byte(text), 0o640); err != nil {
		t.Fatal(err)
	}
	preview := func(group string) int {
		w := call(m, "POST", "/api/manager/edit/preview", "secret", editRequest{ID: "c", Base: sha([]byte(text)), Changes: map[string]string{"group": group}}, nil)
		t.Logf("%s: %s", group, w.Body.String())
		return w.Code
	}
	if code := preview("large"); code != 200 {
		t.Errorf("moving to another group: %d", code)
	}
	if code := preview("other"); code != 400 {
		t.Errorf("same group: %d", code)
	}
}
