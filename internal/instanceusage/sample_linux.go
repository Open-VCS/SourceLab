package instanceusage

import (
	"bufio"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

func resourceReader() func() counters {
	group := findCgroup()
	return func() counters {
		if group != "" {
			cpu, cpuOK := durationFromMicroseconds(stringField(readKernel(filepath.Join(group, "cpu.stat")), "usage_usec", " "))
			mem, memOK := parseCounter(readKernel(filepath.Join(group, "memory.current")))
			if cpuOK && memOK {
				result := counters{scope: "linux_cgroup_v2", cpu: &cpu, memory: &mem}
				if limit, ok := parseCounter(readKernel(filepath.Join(group, "memory.max"))); ok {
					result.memoryLimit = &limit
				}
				return result
			}
		}
		result := counters{scope: "versionlab_process"}
		var usage unix.Rusage
		if unix.Getrusage(unix.RUSAGE_SELF, &usage) == nil {
			cpu := time.Duration(usage.Utime.Nano() + usage.Stime.Nano())
			if cpu >= 0 {
				result.cpu = &cpu
			}
		}
		rss := strings.Fields(stringField(readKernel("/proc/self/status"), "VmRSS", ":"))
		if len(rss) == 2 && rss[1] == "kB" {
			if n, ok := parseCounter(rss[0]); ok && n <= math.MaxUint64/1024 {
				bytes := n * 1024
				result.memory = &bytes
			}
		}
		return result
	}
}

func durationFromMicroseconds(value string) (time.Duration, bool) {
	n, ok := parseCounter(value)
	if !ok || n > uint64(math.MaxInt64/int64(time.Microsecond)) {
		return 0, false
	}
	return time.Duration(n) * time.Microsecond, true
}

func parseCounter(value string) (uint64, bool) {
	n, err := strconv.ParseUint(strings.TrimSpace(value), 10, 64)
	return n, err == nil
}

func stringField(text, key, separator string) string {
	for _, line := range strings.Split(text, "\n") {
		field, value, ok := strings.Cut(line, separator)
		if ok && field == key {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// Kernel inputs are bounded and are never interpolated into the API.
func readKernel(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 16<<10))
	if err != nil {
		return ""
	}
	return string(data)
}

func findCgroup() string {
	group := stringField(readKernel("/proc/self/cgroup"), "0", "::")
	if !filepath.IsAbs(group) {
		return ""
	}
	// Find the real mount root, since containers can see only a subtree or
	// mount cgroup2 somewhere other than /sys/fs/cgroup.
	f, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return ""
	}
	defer f.Close()
	scanner := bufio.NewScanner(io.LimitReader(f, 1<<20))
	for scanner.Scan() {
		before, after, ok := strings.Cut(scanner.Text(), " - ")
		if !ok || !strings.HasPrefix(after, "cgroup2 ") {
			continue
		}
		fields := strings.Fields(before)
		if len(fields) < 5 {
			continue
		}
		if dir := cgroupPath(unescapeMount(fields[3]), unescapeMount(fields[4]), group); dir != "" {
			if _, err := os.Stat(filepath.Join(dir, "cpu.stat")); err == nil {
				return dir
			}
		}
	}
	return ""
}

func cgroupPath(root, mount, group string) string {
	if !filepath.IsAbs(root) || !filepath.IsAbs(mount) || !filepath.IsAbs(group) {
		return ""
	}
	relative, err := filepath.Rel(root, group)
	if err == nil && relative != ".." && !strings.HasPrefix(relative, "../") {
		return filepath.Join(mount, relative)
	}
	return ""
}

var mountEscapes = strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)

func unescapeMount(value string) string { return mountEscapes.Replace(value) }

func readVolume(path string) *Volume {
	if path == "" {
		return nil
	}
	var info unix.Statfs_t
	if err := unix.Statfs(path, &info); err != nil {
		return nil
	}
	size := info.Frsize
	if size <= 0 {
		size = info.Bsize
	}
	if size <= 0 {
		return nil
	}
	return volumeFromBlocks(info.Blocks, info.Bfree, info.Bavail, uint64(size))
}

func volumeFromBlocks(blocks, free, available, size uint64) *Volume {
	if size == 0 || blocks > math.MaxUint64/size || available > free || free > blocks {
		return nil
	}
	return &Volume{
		CapacityBytes:  blocks * size,
		UsedBytes:      (blocks - free) * size,
		AvailableBytes: available * size,
	}
}
