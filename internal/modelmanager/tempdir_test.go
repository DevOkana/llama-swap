package modelmanager

import (
	"os"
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
		// A reload may still be writing next to the config.
		for i := 0; i < 100 && os.RemoveAll(dir) != nil; i++ {
			time.Sleep(10 * time.Millisecond)
		}
	})
	return dir
}
