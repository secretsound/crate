package obs

import (
	"bufio"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Resources are host and process numbers read without external
// dependencies. Fields that cannot be determined on the platform are zero
// and the matching Has* flag is false.
type Resources struct {
	Goroutines int `json:"goroutines"`
	// Go runtime memory.
	HeapBytes uint64 `json:"heapBytes"`
	SysBytes  uint64 `json:"sysBytes"`
	GCCycles  uint32 `json:"gcCycles"`

	// Process (from /proc/self).
	HasProcess  bool    `json:"hasProcess"`
	RSSBytes    uint64  `json:"rssBytes"`
	CPUSeconds  float64 `json:"cpuSeconds"`
	CPUPercent  float64 `json:"cpuPercent"` // since the previous sample; 0 on the first call
	OpenFDs     int     `json:"openFds"`
	StartedAt   int64   `json:"startedAt"` // unix seconds
	NumCPU      int     `json:"numCpu"`
	HasHost     bool    `json:"hasHost"`
	MemTotal    uint64  `json:"memTotalBytes"`
	MemAvail    uint64  `json:"memAvailableBytes"`
	Load1       float64 `json:"load1"`
	HasCgroup   bool    `json:"hasCgroup"`
	CgroupLimit uint64  `json:"cgroupLimitBytes"`
}

// Sampler computes CPU usage between calls.
type Sampler struct {
	started  time.Time
	lastWall time.Time
	lastCPU  float64
}

// NewSampler returns a Sampler; process start is taken as now.
func NewSampler() *Sampler { return &Sampler{started: time.Now()} }

// Read samples the current resource usage.
func (s *Sampler) Read() Resources {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	r := Resources{
		Goroutines: runtime.NumGoroutine(), HeapBytes: ms.HeapInuse, SysBytes: ms.Sys, GCCycles: ms.NumGC,
		NumCPU: runtime.NumCPU(), StartedAt: s.started.Unix(),
	}
	if rss, ok := procRSS("/proc/self/status"); ok {
		r.HasProcess, r.RSSBytes = true, rss
	} else {
		r.RSSBytes = ms.Sys
	}
	if cpu, ok := procCPUSeconds("/proc/self/stat"); ok {
		r.CPUSeconds = cpu
		now := time.Now()
		if !s.lastWall.IsZero() {
			if dt := now.Sub(s.lastWall).Seconds(); dt > 0 {
				r.CPUPercent = (cpu - s.lastCPU) / dt * 100
			}
		}
		s.lastWall, s.lastCPU = now, cpu
	} else {
		var ru syscall.Rusage
		if syscall.Getrusage(syscall.RUSAGE_SELF, &ru) == nil {
			r.CPUSeconds = float64(ru.Utime.Sec+ru.Stime.Sec) + float64(ru.Utime.Usec+ru.Stime.Usec)/1e6
		}
	}
	if ents, err := os.ReadDir("/proc/self/fd"); err == nil {
		r.OpenFDs = len(ents)
	}
	if total, avail, ok := procMeminfo("/proc/meminfo"); ok {
		r.HasHost, r.MemTotal, r.MemAvail = true, total, avail
	}
	if l, ok := procLoad("/proc/loadavg"); ok {
		r.Load1 = l
	}
	if lim, ok := cgroupLimit(); ok {
		r.HasCgroup, r.CgroupLimit = true, lim
	}
	return r
}

func procRSS(path string) (uint64, bool) {
	f, err := os.Open(path)
	if err != nil {
		return 0, false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "VmRSS:"); ok {
			return parseKB(v)
		}
	}
	return 0, false
}

func parseKB(v string) (uint64, bool) {
	f := strings.Fields(v)
	if len(f) == 0 {
		return 0, false
	}
	n, err := strconv.ParseUint(f[0], 10, 64)
	if err != nil {
		return 0, false
	}
	return n * 1024, true
}

// procCPUSeconds returns utime+stime of the process. /proc/self/stat has the
// command name in parentheses, which may contain spaces, so fields are
// counted after the last ')'.
func procCPUSeconds(path string) (float64, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	s := string(b)
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return 0, false
	}
	f := strings.Fields(s[i+1:])
	// After ")": state is f[0]; utime is field 14 overall => f[11], stime f[12].
	if len(f) < 13 {
		return 0, false
	}
	ut, err1 := strconv.ParseFloat(f[11], 64)
	st, err2 := strconv.ParseFloat(f[12], 64)
	if err1 != nil || err2 != nil {
		return 0, false
	}
	const clkTck = 100 // USER_HZ is 100 on every Linux platform Go supports
	return (ut + st) / clkTck, true
}

func procMeminfo(path string) (total, avail uint64, ok bool) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	var gotT, gotA bool
	for sc.Scan() {
		line := sc.Text()
		if v, ok := strings.CutPrefix(line, "MemTotal:"); ok {
			total, gotT = parseKB(v)
		} else if v, ok := strings.CutPrefix(line, "MemAvailable:"); ok {
			avail, gotA = parseKB(v)
		}
	}
	return total, avail, gotT && gotA
}

func procLoad(path string) (float64, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return 0, false
	}
	v, err := strconv.ParseFloat(f[0], 64)
	return v, err == nil
}

// cgroupLimit reads the container memory limit (cgroup v2, then v1).
func cgroupLimit() (uint64, bool) {
	for _, p := range []string{"/sys/fs/cgroup/memory.max", "/sys/fs/cgroup/memory/memory.limit_in_bytes"} {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		s := strings.TrimSpace(string(b))
		if s == "max" {
			return 0, false
		}
		n, err := strconv.ParseUint(s, 10, 64)
		if err != nil || n >= 1<<60 {
			return 0, false
		}
		return n, true
	}
	return 0, false
}

// DiskFree returns free and total bytes of the filesystem holding path.
func DiskFree(path string) (free, total uint64, ok bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, 0, false
	}
	return st.Bavail * uint64(st.Bsize), st.Blocks * uint64(st.Bsize), true
}
