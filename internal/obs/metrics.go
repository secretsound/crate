package obs

import (
	"fmt"
	"io"
	"sort"
	"strings"
)

// Snapshot is everything the /metrics endpoint reports.
type Snapshot struct {
	Version string

	Documents     int64
	StorageBytes  int64
	DatabaseBytes int64
	// Jobs counts queue entries by state (pending, running, failed, done).
	Jobs map[string]int64

	// Unix seconds; 0 means never.
	LastBackupAt        int64
	LastBackupSuccessAt int64
	LastScrubAt         int64
	LastScrubOK         bool
	ScrubProblems       int64

	Res Resources
}

// WriteProm writes s in the Prometheus text exposition format (0.0.4).
func WriteProm(w io.Writer, s Snapshot) error {
	var b strings.Builder
	metric := func(name, help, typ string) {
		fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, typ)
	}
	gauge := func(name, help string, v any) {
		metric(name, help, "gauge")
		fmt.Fprintf(&b, "%s %v\n", name, v)
	}

	metric("crate_info", "Build information.", "gauge")
	fmt.Fprintf(&b, "crate_info{version=%q} 1\n", s.Version)
	gauge("crate_documents", "Documents in the archive (excluding trash).", s.Documents)
	gauge("crate_storage_bytes", "Total size of stored original files.", s.StorageBytes)
	gauge("crate_database_bytes", "Size of the database file (0 when unknown, e.g. PostgreSQL).", s.DatabaseBytes)

	metric("crate_jobs", "Background jobs by state.", "gauge")
	states := make([]string, 0, len(s.Jobs))
	for k := range s.Jobs {
		states = append(states, k)
	}
	sort.Strings(states)
	for _, k := range states {
		fmt.Fprintf(&b, "crate_jobs{state=%q} %d\n", k, s.Jobs[k])
	}
	gauge("crate_jobs_failed", "Jobs currently in the failed state.", s.Jobs["failed"])

	gauge("crate_last_backup_timestamp_seconds", "Unix time of the last backup attempt (0 = never).", s.LastBackupAt)
	gauge("crate_last_backup_success_timestamp_seconds", "Unix time of the last successful backup (0 = never).", s.LastBackupSuccessAt)
	gauge("crate_last_scrub_timestamp_seconds", "Unix time of the last integrity scrub (0 = never).", s.LastScrubAt)
	ok := 0
	if s.LastScrubOK {
		ok = 1
	}
	gauge("crate_last_scrub_ok", "1 when the last integrity scrub found no problems.", ok)
	gauge("crate_scrub_problems", "Problems found by the last integrity scrub.", s.ScrubProblems)

	r := s.Res
	gauge("go_goroutines", "Number of goroutines.", r.Goroutines)
	gauge("go_memstats_heap_inuse_bytes", "Heap bytes in use.", r.HeapBytes)
	gauge("go_memstats_sys_bytes", "Bytes obtained from the system.", r.SysBytes)
	metric("go_gc_cycles_total", "Completed GC cycles.", "counter")
	fmt.Fprintf(&b, "go_gc_cycles_total %d\n", r.GCCycles)
	gauge("process_resident_memory_bytes", "Resident memory size.", r.RSSBytes)
	metric("process_cpu_seconds_total", "Total user and system CPU time.", "counter")
	fmt.Fprintf(&b, "process_cpu_seconds_total %g\n", r.CPUSeconds)
	gauge("process_open_fds", "Open file descriptors.", r.OpenFDs)
	gauge("process_start_time_seconds", "Process start time (unix seconds).", r.StartedAt)

	_, err := io.WriteString(w, b.String())
	return err
}
