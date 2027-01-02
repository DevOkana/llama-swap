package router

import (
	"testing"
	"testing/fstest"

	"github.com/mostlygeek/llama-swap/internal/router/scheduler"
	"github.com/stretchr/testify/require"
)

func TestCapacity_HostMemory(t *testing.T) {
	fs := fstest.MapFS{}
	put := func(path, data string) { fs[path] = &fstest.MapFile{Data: []byte(data)} }
	put("proc/meminfo", "MemTotal: 10240 kB\nMemAvailable: 8192 kB\nSwapFree: 99999 kB")
	put("proc/self/cgroup", "0::/a/b")
	check := func(want, wantMost int64) {
		free, most, ok := hostFree(fs)
		require.True(t, ok)
		require.Equal(t, []int64{want, wantMost}, []int64{free, most})
	}
	put("sys/fs/cgroup/memory.max", "max")
	check(8<<20, 10<<20)
	for _, path := range []string{"a/b", "a"} {
		dir := "sys/fs/cgroup/" + path + "/memory."
		put(dir+"max", "6291456")
		put(dir+"stat", "anon 1048576\nfile 4194304\nshmem 524288\nkernel 524288")
		if path == "a" {
			put(dir+"max", "3145728")
			check(1<<20, 3<<20)
		} else {
			check(4<<20, 6<<20)
		}
	}
	put("proc/1/status", "PPid: 0\nRssAnon: 10 kB\nRssShmem: 2 kB\nRssFile: 900 kB\nVmExe: 1 kB\nVmLib: 6 kB")
	put("proc/2/status", "PPid:\t1\nRssAnon:\t5 kB\nRssShmem: 1 kB\nRssFile: 3 kB\nVmLib: 6 kB")
	require.Equal(t, scheduler.HostUse{Held: 18 << 10, Code: 7 << 10}, hostRSS(fs, map[int]string{1: "m"})["m"])
	// A forked worker reports the pages it shares with its parent again.
	put("proc/1/smaps_rollup", "Pss_Anon: 6 kB\nPss_Shmem: 1 kB")
	put("proc/2/smaps_rollup", "Pss_Anon: 4 kB\nPss_Shmem: 1 kB")
	require.Equal(t, int64(12<<10), hostRSS(fs, map[int]string{1: "m"})["m"].Held)
}

func TestCapacity_HostMissingReading(t *testing.T) {
	root := fstest.MapFS{}
	_, _, ok := hostFree(root)
	require.False(t, ok)
	root["proc/meminfo"] = &fstest.MapFile{Data: []byte("MemTotal: 8192 kB\nMemAvailable: 8192 kB")}
	root["sys/fs/cgroup/memory.max"] = &fstest.MapFile{Data: []byte("1000")}
	_, _, ok = hostFree(root)
	require.False(t, ok)
}
