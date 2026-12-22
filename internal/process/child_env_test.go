package process

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mostlygeek/llama-swap/internal/config"
)

func TestProcessCommand_ChildCredentials(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires POSIX shell")
	}
	t.Setenv("MANAGER_CREDENTIAL", "test-manager")
	t.Setenv("LLAMA_SWAP_UI_SECRET", "test-ui")
	t.Setenv("HF_TOKEN", "test-hf")
	for _, placed := range []bool{false, true} {
		for _, explicit := range []bool{false, true} {
			t.Run(fmt.Sprintf("placed=%t/explicit=%t", placed, explicit), func(t *testing.T) {
				dir := t.TempDir()
				bin := filepath.Join(dir, "llama-server")
				start := filepath.Join(dir, "start")
				stop := filepath.Join(dir, "stop")
				check := `test -z "${LLAMA_SWAP_UI_SECRET+x}" && test "$HF_TOKEN" = test-hf && `
				if explicit {
					check += `test "$MANAGER_CREDENTIAL" = explicit`
				} else {
					check += `test -z "${MANAGER_CREDENTIAL+x}"`
				}
				script := fmt.Sprintf("#!/bin/sh\nif %s; then echo ok; else echo bad; fi > \"$1\"\nif [ \"$1\" = %q ]; then while :; do sleep 1; done; else kill \"$2\"; fi\n", check, start)
				if err := os.WriteFile(bin, []byte(script), 0755); err != nil {
					t.Fatal(err)
				}
				source := fmt.Sprintf("modelManager:\n  apiKeys: ['${env.MANAGER_CREDENTIAL}']\nmodels:\n  test:\n    cmd: %q\n    cmdStop: %q\n    proxy: http://127.0.0.1:1\n    checkEndpoint: none\n", bin+" "+start, bin+" "+stop+" ${PID}")
				if explicit {
					source += "    env: [MANAGER_CREDENTIAL=explicit]\n"
				}
				cfg, err := config.LoadConfigFromReader(strings.NewReader(source))
				if err != nil {
					t.Fatal("config load failed")
				}
				p := newProcessCommand(t, cfg.Models["test"])
				t.Cleanup(func() { p.Stop(testStopTimeout) })
				ctx, cancel := context.WithTimeout(context.Background(), testStartTimeout)
				defer cancel()
				if placed {
					err = p.EnsureReadyPlaced(ctx, testStartTimeout, GPUPlacement{UUIDs: []string{"GPU-test"}, Bytes: []int64{1}})
				} else {
					err = p.EnsureReady(ctx, testStartTimeout)
				}
				if err != nil {
					t.Fatal("start failed")
				}
				if string(waitForPlacedFile(t, start)) != "ok\n" {
					t.Error("unexpected start environment")
				}
				if err = p.Stop(testStopTimeout); err != nil {
					t.Fatal("stop failed")
				}
				if string(waitForPlacedFile(t, stop)) != "ok\n" {
					t.Error("unexpected stop environment")
				}
			})
		}
	}
}
