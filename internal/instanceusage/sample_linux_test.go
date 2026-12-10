package instanceusage

import (
	"math"
	"path/filepath"
	"testing"
	"time"
)

func TestCgroupMountPaths(t *testing.T) {
	for _, test := range []struct{ root, mount, group, want string }{
		{"/", "/sys/fs/cgroup", "/my-app.scope", "/sys/fs/cgroup/my-app.scope"},
		{"/parent/container", "/private/mount", "/parent/container/app", "/private/mount/app"},
		{"/parent/container", "/private/mount", "/parent/container", "/private/mount"},
		{"/parent/container", "/private/mount", "/parent/container-sibling", ""},
		{"/", "relative", "/", ""},
	} {
		if got := cgroupPath(test.root, test.mount, test.group); got != test.want {
			t.Errorf("cgroupPath(%q,%q,%q) = %q, want %q", test.root, test.mount, test.group, got, test.want)
		}
	}
	if got := unescapeMount(`/mount\040with\040spaces\134only`); got != `/mount with spaces\only` {
		t.Fatalf("mount decoding: %q", got)
	}
}

func TestKernelCountersAndFilesystem(t *testing.T) {
	micros := stringField(`usage_usec 215
system_usec 24
`, "usage_usec", " ")
	if got, ok := durationFromMicroseconds(micros); got != 215*time.Microsecond || !ok {
		t.Fatalf("unexpected CPU counter: %v, %v", got, ok)
	}
	if _, ok := durationFromMicroseconds("18446744073709551615"); ok {
		t.Fatal("accepted overflowing CPU counter")
	}
	if _, ok := parseCounter("max"); ok {
		t.Fatal("represented an unlimited cgroup cap as a number")
	}
	if fs := volumeFromBlocks(100, 35, 30, 1024); fs == nil || fs.CapacityBytes != 102400 || fs.AvailableBytes != 30720 || fs.UsedBytes != 66560 {
		t.Fatalf("used and available must distinguish reserved blocks: %#v", fs)
	}
	if volumeFromBlocks(math.MaxUint64, 1, 1, 4096) != nil || volumeFromBlocks(1, 2, 1, 4096) != nil {
		t.Fatal("invalid filesystem block counts should report unavailable")
	}

	dir := t.TempDir()
	if fs := readVolume(dir); fs == nil || fs.CapacityBytes == 0 {
		t.Fatalf("real temporary filesystem returned %#v", fs)
	}
	if fs := readVolume(filepath.Join(dir, "absent")); fs != nil {
		t.Fatal("missing volume should not report zero or a different filesystem")
	}
}
