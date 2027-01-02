package router

import (
	"io/fs"
	"math"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/mostlygeek/llama-swap/internal/router/scheduler"
)

func memoryFields(root fs.FS, name string) map[string]int64 {
	data, _ := fs.ReadFile(root, name)
	fields := map[string]int64{}
	for line := range strings.SplitSeq(string(data), "\n") {
		parts := strings.Fields(line)
		if len(parts) < 2 {
			continue
		}
		key := strings.TrimSuffix(parts[0], ":")
		switch key {
		case "MemAvailable", "MemTotal", "anon", "kernel", "shmem", "RssAnon", "RssFile", "RssShmem", "Pss_Anon", "Pss_Shmem", "VmExe", "VmLib", "PPid":
			if n, err := strconv.ParseInt(parts[1], 10, 64); err == nil && n >= 0 {
				fields[key] = n
			}
		}
	}
	return fields
}

// hostFree returns the memory that can still be used and the most there can
// ever be. A container may only show its limit as MemTotal.
func hostFree(root fs.FS) (free, most int64, ok bool) {
	info := memoryFields(root, "proc/meminfo")
	if _, ok := info["MemAvailable"]; !ok || info["MemTotal"] == 0 {
		return 0, 0, false
	}
	free, most = info["MemAvailable"]*1024, info["MemTotal"]*1024
	const base = "sys/fs/cgroup"
	dir := base
	data, _ := fs.ReadFile(root, "proc/self/cgroup")
	for line := range strings.SplitSeq(string(data), "\n") {
		if sub, ok := strings.CutPrefix(line, "0::"); ok {
			dir = path.Join(base, path.Clean("/"+sub))
		}
	}
	for ; ; dir = path.Dir(dir) {
		raw, err := fs.ReadFile(root, dir+"/memory.max")
		if err == nil && strings.TrimSpace(string(raw)) != "max" {
			limit, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
			stat := memoryFields(root, dir+"/memory.stat")
			anon, a := stat["anon"]
			shmem, b := stat["shmem"]
			kernel, c := stat["kernel"]
			if err != nil || limit < 0 || !a || !b || !c {
				return 0, 0, false
			}
			most = min(most, limit)
			free = min(free, max(0, limit-anon-shmem-kernel))
		}
		if dir == base {
			return free, most, true
		}
	}
}

// Walk parent links so children of worker threads are included too.
func hostRSS(root fs.FS, owners map[int]string) map[string]scheduler.HostUse {
	out := map[string]scheduler.HostUse{}
	if len(owners) == 0 {
		return out
	}
	entries, _ := fs.ReadDir(root, "proc")
	parents := map[int]int{}
	rss := map[int]scheduler.HostUse{}
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		m := memoryFields(root, "proc/"+e.Name()+"/status")
		if parent := m["PPid"]; parent <= math.MaxInt32 {
			parents[pid] = int(parent)
		}
		rss[pid] = scheduler.HostUse{
			Held: (m["RssAnon"] + m["RssShmem"]) * 1024,
			// Mapped weights are also RssFile, so count no more than the libraries.
			Code: min(m["RssFile"], m["VmExe"]+m["VmLib"]) * 1024,
		}
	}
	members := map[string][]int{}
	for pid := range rss {
		member := pid
		for depth := 0; pid > 0 && depth <= len(parents); depth++ {
			if id := owners[pid]; id != "" {
				members[id] = append(members[id], member)
				break
			}
			pid = parents[pid]
		}
	}
	for id, pids := range members {
		var use scheduler.HostUse
		for _, pid := range pids {
			held := rss[pid].Held
			if len(pids) > 1 {
				// A forked worker shares pages with its parent; the
				// proportional size counts them once.
				m := memoryFields(root, "proc/"+strconv.Itoa(pid)+"/smaps_rollup")
				if anon, ok := m["Pss_Anon"]; ok {
					held = (anon + m["Pss_Shmem"]) * 1024
				}
			}
			use.Held += held
			use.Code = max(use.Code, rss[pid].Code)
		}
		out[id] = use
	}
	return out
}

func (b *baseRouter) startHostMemory(fifo *scheduler.FIFO, ids func() map[int]string) {
	root := os.DirFS("/")
	// Seed admission before the first request can reach the loop.
	if free, most, ok := hostFree(root); ok {
		fifo.OnHostMemory(time.Now(), free, most, nil)
	}
	go func() {
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-b.shutdownCtx.Done():
				return
			case <-ticker.C:
			}
			at := time.Now()
			// Read in this order, so memory taken in between is not missed.
			rss := hostRSS(root, ids())
			free, most, ok := hostFree(root)
			if ok {
				if b.runControl(b.shutdownCtx, func() { fifo.OnHostMemory(at, free, most, rss) }) != nil {
					return
				}
			}
		}
	}()
}
