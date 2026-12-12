package obs

import (
	"bytes"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

func TestRingEvictsOldest(t *testing.T) {
	r := NewRing(3)
	for i := 1; i <= 5; i++ {
		r.Add(Entry{Msg: fmt.Sprint("m", i), level: slog.LevelInfo})
	}
	got := r.Query(0, slog.LevelDebug, "", 0)
	if len(got) != 3 || got[0].Msg != "m3" || got[2].Msg != "m5" {
		t.Fatalf("got %+v", got)
	}
	if got[0].Seq != 3 || got[2].Seq != 5 {
		t.Errorf("sequence numbers: %d..%d", got[0].Seq, got[2].Seq)
	}
	if after := r.Query(4, slog.LevelDebug, "", 0); len(after) != 1 || after[0].Msg != "m5" {
		t.Errorf("after=4: %+v", after)
	}
	if lim := r.Query(0, slog.LevelDebug, "", 2); len(lim) != 2 || lim[0].Msg != "m4" {
		t.Errorf("limit keeps newest: %+v", lim)
	}
}

func TestRingHandlerFiltersAndFormats(t *testing.T) {
	r := NewRing(50)
	var out bytes.Buffer
	next := slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelWarn})
	log := slog.New(r.Handler(next)).With("component", "jobs")
	log.Debug("hidden debug")
	log.Info("started worker", "id", 3, "name", "with space")
	log.Warn("disk almost full", slog.Group("disk", "free", 12))
	log.Error("Backup failed", "err", "boom")

	if strings.Contains(out.String(), "started worker") {
		t.Error("the wrapped handler must keep its own level")
	}
	if !strings.Contains(out.String(), "disk almost full") {
		t.Error("warnings must reach the wrapped handler")
	}
	all := r.Query(0, slog.LevelDebug, "", 0)
	if len(all) != 3 {
		t.Fatalf("debug records are not captured below info: %+v", all)
	}
	if all[0].Attrs != `component=jobs id=3 name="with space"` {
		t.Errorf("attrs: %q", all[0].Attrs)
	}
	if all[1].Attrs != "component=jobs disk.free=12" {
		t.Errorf("group attrs: %q", all[1].Attrs)
	}
	if got := r.Query(0, slog.LevelWarn, "", 0); len(got) != 2 {
		t.Errorf("level filter: %+v", got)
	}
	if got := r.Query(0, slog.LevelDebug, "BACKUP", 0); len(got) != 1 || got[0].Level != "ERROR" {
		t.Errorf("text filter (case-insensitive): %+v", got)
	}
	if got := r.Query(0, slog.LevelDebug, "disk.free", 0); len(got) != 1 {
		t.Errorf("text filter matches attrs: %+v", got)
	}
	if !strings.Contains(all[2].Line(), "ERROR Backup failed component=jobs err=boom") {
		t.Errorf("line: %s", all[2].Line())
	}
}

func TestRingSubscribe(t *testing.T) {
	r := NewRing(5)
	ch, cancel := r.Subscribe()
	r.Add(Entry{Msg: "one"})
	if e := <-ch; e.Msg != "one" || e.Seq != 1 {
		t.Errorf("%+v", e)
	}
	cancel()
	r.Add(Entry{Msg: "two"}) // must not block or panic after cancel
	// A full follower must not block the logger.
	_, cancel2 := r.Subscribe()
	defer cancel2()
	for i := 0; i < 1000; i++ {
		r.Add(Entry{Msg: "x"})
	}
}

func TestParseLevel(t *testing.T) {
	if l, ok := ParseLevel("WARN"); !ok || l != slog.LevelWarn {
		t.Error("warn")
	}
	if _, ok := ParseLevel("loud"); ok {
		t.Error("unknown level accepted")
	}
}

func TestWriteProm(t *testing.T) {
	var b bytes.Buffer
	err := WriteProm(&b, Snapshot{
		Version: "v1.2.3", Documents: 42, StorageBytes: 1000, DatabaseBytes: 7,
		Jobs:         map[string]int64{"pending": 5, "failed": 2},
		LastBackupAt: 1700000000, LastBackupSuccessAt: 1699990000, LastScrubAt: 1700000100, LastScrubOK: true,
		Res: Resources{Goroutines: 9, RSSBytes: 12345, CPUSeconds: 1.5},
	})
	if err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, want := range []string{
		`crate_info{version="v1.2.3"} 1`,
		"crate_documents 42",
		"crate_storage_bytes 1000",
		`crate_jobs{state="pending"} 5`,
		`crate_jobs{state="failed"} 2`,
		"crate_jobs_failed 2",
		"crate_last_backup_success_timestamp_seconds 1699990000",
		"crate_last_scrub_timestamp_seconds 1700000100",
		"crate_last_scrub_ok 1",
		"go_goroutines 9",
		"process_resident_memory_bytes 12345",
		"# TYPE process_cpu_seconds_total counter",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	// Every sample line must be preceded by HELP/TYPE for its family.
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		name := line[:strings.IndexAny(line, "{ ")]
		if !strings.Contains(out, "# TYPE "+name+" ") {
			t.Errorf("no TYPE line for %s", name)
		}
	}
}

func TestResourcesSample(t *testing.T) {
	s := NewSampler()
	r := s.Read()
	if r.Goroutines < 1 || r.NumCPU < 1 || r.SysBytes == 0 {
		t.Fatalf("%+v", r)
	}
}

func TestProcParsers(t *testing.T) {
	if n, ok := parseKB("   2048 kB"); !ok || n != 2048*1024 {
		t.Error("parseKB")
	}
}
