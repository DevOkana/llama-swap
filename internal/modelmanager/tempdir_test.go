package modelmanager

import (
	"testing"
	"time"
)

// tempDir is t.TempDir for tests whose tasks may still be writing the audit
// log or task store into it after the task reports a final state.
func tempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Cleanup(func() {
		for deadline := time.Now().Add(5 * time.Second); runningTasks.Load() > 0 && time.Now().Before(deadline); {
			time.Sleep(time.Millisecond)
		}
	})
	return dir
}
