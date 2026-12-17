package main

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"os"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
)

const (
	integrationFirstUnprivilegedPort = 1024
	integrationPastLastPort          = 65536
	integrationPortProbeAttempts     = 64
	integrationWindowsKernelProbes   = 8
)

// Keep previously issued ports distinct within this test process, even after
// closing the probes so that the real subprocesses can bind them.
var integrationPorts = struct {
	sync.Mutex
	used map[int]struct{}
}{used: make(map[int]struct{})}

// Stock Lore opens its own sockets, so the probe must release them before
// the subprocess can bind. On Linux keep those candidates out of the kernel's
// automatic source-port range so concurrent loopback clients don't take them
// during the handoff.
var integrationLinuxEphemeralPorts = sync.OnceValue(func() [2]int {
	if runtime.GOOS != "linux" {
		return [2]int{}
	}
	var first, last int
	raw, err := os.ReadFile("/proc/sys/net/ipv4/ip_local_port_range")
	if err != nil {
		return [2]int{}
	}
	if _, err := fmt.Sscan(string(raw), &first, &last); err != nil || first < 1 || first > last || last > 65535 {
		return [2]int{}
	}
	return [2]int{first, last}
})

func integrationProbePort(ephemeral [2]int) int {
	if ephemeral[0] == 0 {
		return 0
	}
	below := max(0, ephemeral[0]-integrationFirstUnprivilegedPort)
	startAbove := max(integrationFirstUnprivilegedPort, ephemeral[1]+1)
	count := below + integrationPastLastPort - startAbove
	if count == 0 {
		return 0
	}
	if offset := rand.IntN(count); offset < below {
		return integrationFirstUnprivilegedPort + offset
	} else {
		return startAbove + offset - below
	}
}

type integrationPortProbeResult struct {
	port      int
	duplicate bool
	tcpErr    error
	udpErr    error
}

func probeIntegrationLoopbackPort(port int, used map[int]struct{}) integrationPortProbeResult {
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
	if err != nil {
		return integrationPortProbeResult{tcpErr: err}
	}
	defer listener.Close()
	addr := listener.Addr().(*net.TCPAddr)
	if _, alreadyUsed := used[addr.Port]; alreadyUsed {
		return integrationPortProbeResult{duplicate: true}
	}
	// Official Lore shares this port between TCP gRPC and UDP QUIC. Keep
	// TCP open during the UDP probe; the subprocess opens both after return.
	packet, err := net.ListenUDP("udp4", &net.UDPAddr{IP: addr.IP, Port: addr.Port})
	if err != nil {
		return integrationPortProbeResult{udpErr: err}
	}
	_ = packet.Close()
	return integrationPortProbeResult{port: addr.Port}
}

func findIntegrationPort(ephemeral [2]int, windowsFallback bool, random func(int) int, probe func(int) integrationPortProbeResult) (int, error) {
	var fallbackProbes, duplicates, tcpErrors, udpErrors int
	var lastTCP, lastUDP error
	for attempt := range integrationPortProbeAttempts {
		fallback := windowsFallback && attempt >= integrationWindowsKernelProbes
		var port int
		if fallback {
			// A succession of OS-assigned TCP ports need not be usable for
			// UDP. Sample explicit unprivileged ports without assuming any
			// configured Windows dynamic or reserved port ranges.
			port = integrationFirstUnprivilegedPort + random(integrationPastLastPort-integrationFirstUnprivilegedPort)
			fallbackProbes++
		} else {
			port = integrationProbePort(ephemeral)
		}
		result := probe(port)
		switch {
		case result.tcpErr != nil:
			// Keep the ordinary bind behavior, including Linux's retry
			// on a busy explicit port. Windows fallback candidates may
			// also be reserved, so record the error and try another port.
			if !fallback && (port == 0 || !errors.Is(result.tcpErr, syscall.EADDRINUSE)) {
				return 0, fmt.Errorf("TCP loopback bind failed for candidate port %d: %w", port, result.tcpErr)
			}
			tcpErrors++
			lastTCP = result.tcpErr
		case result.duplicate:
			duplicates++
		case result.udpErr != nil:
			udpErrors++
			lastUDP = result.udpErr
		default:
			return result.port, nil
		}
	}
	return 0, fmt.Errorf("could not find a unique loopback port available for TCP and UDP after %d probes (explicit fallback: %d; duplicates: %d; TCP bind failures: %d, last: %v; UDP bind failures: %d, last: %v)",
		integrationPortProbeAttempts, fallbackProbes, duplicates, tcpErrors, lastTCP, udpErrors, lastUDP)
}

func freePort(t *testing.T) int {
	t.Helper()
	integrationPorts.Lock()
	defer integrationPorts.Unlock()
	port, err := findIntegrationPort(integrationLinuxEphemeralPorts(), runtime.GOOS == "windows", rand.IntN,
		func(port int) integrationPortProbeResult {
			return probeIntegrationLoopbackPort(port, integrationPorts.used)
		})
	if err != nil {
		t.Fatal(err)
	}
	integrationPorts.used[port] = struct{}{}
	return port
}

func TestIntegrationPortsAreDistinctAndReleased(t *testing.T) {
	const assigned = 32
	seen := make(map[int]bool, assigned)
	for range assigned {
		port := freePort(t)
		if seen[port] {
			t.Fatalf("port %d was returned twice", port)
		}
		seen[port] = true
		loopback := net.IPv4(127, 0, 0, 1)
		listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: loopback, Port: port})
		if err != nil {
			t.Fatalf("TCP port %d not released: %v", port, err)
		}
		packet, err := net.ListenUDP("udp4", &net.UDPAddr{IP: loopback, Port: port})
		_ = listener.Close()
		if err != nil {
			t.Fatalf("UDP port %d not released: %v", port, err)
		}
		_ = packet.Close()
	}
}

func TestIntegrationPortsAvoidHostEphemeralRange(t *testing.T) {
	raw, err := os.ReadFile("/proc/sys/net/ipv4/ip_local_port_range")
	if err != nil {
		t.Skipf("Linux ephemeral range unavailable: %v", err)
	}
	var first, last int
	if _, err := fmt.Sscan(string(raw), &first, &last); err != nil {
		t.Fatalf("read kernel ephemeral range: %v", err)
	}
	if first <= 1024 && last >= 65535 {
		t.Skip("no unprivileged ports outside the kernel ephemeral range")
	}
	for range 32 {
		port := freePort(t)
		if port >= first && port <= last {
			t.Fatalf("fixture selected port %d inside kernel ephemeral range [%d, %d]", port, first, last)
		}
	}
}

func TestIntegrationProbePortPortableAndCustomRanges(t *testing.T) {
	for _, test := range []struct {
		name      string
		ephemeral [2]int
		want      int
	}{
		{"platform fallback", [2]int{}, 0},
		{"whole usable range", [2]int{1024, 65535}, 0},
		{"only lower port", [2]int{1025, 65535}, 1024},
		{"only upper port", [2]int{1, 65534}, 65535},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := integrationProbePort(test.ephemeral); got != test.want {
				t.Fatalf("probe port = %d, want %d", got, test.want)
			}
		})
	}
}

func TestIntegrationPortsWindowsKeepFirstSuccessfulKernelPort(t *testing.T) {
	port, err := findIntegrationPort([2]int{}, true, func(int) int {
		t.Fatal("should not use explicit candidates when OS assignment succeeded")
		return 0
	}, func(candidate int) integrationPortProbeResult {
		if candidate != 0 {
			t.Fatalf("first candidate = %d, want kernel-assigned", candidate)
		}
		return integrationPortProbeResult{port: 53537}
	})
	if err != nil || port != 53537 {
		t.Fatalf("OS-assigned result = %d, %v", port, err)
	}
}

func TestIntegrationPortsWindowsTryExplicitCandidatesAfterKernelFailures(t *testing.T) {
	const candidateCount = integrationPastLastPort - integrationFirstUnprivilegedPort
	draws := []int{1701, 0, candidateCount - 1}
	probes, randomized := 0, 0
	port, err := findIntegrationPort([2]int{}, true, func(n int) int {
		if n != candidateCount || randomized >= len(draws) {
			t.Fatalf("unexpected random draw %d with bound %d", randomized, n)
		}
		offset := draws[randomized]
		randomized++
		return offset
	}, func(candidate int) integrationPortProbeResult {
		defer func() { probes++ }()
		if probes < integrationWindowsKernelProbes {
			if candidate != 0 || randomized != 0 {
				t.Fatalf("probe %d should use OS assignment without an explicit draw", probes)
			}
			return integrationPortProbeResult{udpErr: errors.New("fixture UDP bind busy")}
		}
		if want := integrationFirstUnprivilegedPort + draws[probes-integrationWindowsKernelProbes]; candidate != want {
			t.Fatalf("candidate = %d, want %d", candidate, want)
		}
		switch randomized {
		case 1:
			return integrationPortProbeResult{duplicate: true}
		case 2:
			return integrationPortProbeResult{tcpErr: errors.New("fixture TCP candidate reserved")}
		default:
			return integrationPortProbeResult{port: candidate}
		}
	})
	if err != nil || port != integrationPastLastPort-1 || randomized != len(draws) ||
		probes != integrationWindowsKernelProbes+len(draws) {
		t.Fatalf("fallback result = %d, %v; probes=%d explicit=%d", port, err, probes, randomized)
	}
}

func TestIntegrationPortsWindowsFallbackReallyDualBinds(t *testing.T) {
	port, err := findIntegrationPort([2]int{}, true, rand.IntN, func(candidate int) integrationPortProbeResult {
		if candidate == 0 {
			// Force the fallback without requiring a flaky host. Every
			// explicit candidate still binds real TCP and UDP sockets.
			return integrationPortProbeResult{duplicate: true}
		}
		return probeIntegrationLoopbackPort(candidate, nil)
	})
	if err != nil || port < integrationFirstUnprivilegedPort || port >= integrationPastLastPort {
		t.Fatalf("actual explicit dual-bind result = %d, %v", port, err)
	}
}

func TestIntegrationPortsWindowsReportsBoundedBindFailures(t *testing.T) {
	total, draws := 0, 0
	port, err := findIntegrationPort([2]int{}, true, func(int) int {
		draws++
		return draws
	}, func(candidate int) integrationPortProbeResult {
		defer func() { total++ }()
		if candidate == 0 && total%2 == 0 {
			return integrationPortProbeResult{duplicate: true}
		}
		if candidate != 0 && total%2 == 0 {
			return integrationPortProbeResult{tcpErr: errors.New("fixture TCP reservation")}
		}
		return integrationPortProbeResult{udpErr: errors.New("fixture UDP reservation")}
	})
	if port != 0 || err == nil || total != integrationPortProbeAttempts ||
		draws != integrationPortProbeAttempts-integrationWindowsKernelProbes {
		t.Fatalf("unavailable result = %d, %v; probes=%d explicit=%d", port, err, total, draws)
	}
	for _, want := range []string{
		"after 64 probes", "explicit fallback: 56", "duplicates: 4",
		"TCP bind failures: 28, last: fixture TCP reservation",
		"UDP bind failures: 32, last: fixture UDP reservation",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("missing %q in diagnostic: %v", want, err)
		}
	}
}

func TestIntegrationPortsOtherPlatformsKeepOrdinaryCandidates(t *testing.T) {
	total := 0
	port, err := findIntegrationPort([2]int{}, false, func(int) int {
		t.Fatal("non-Windows probe should never use Windows fallback")
		return 0
	}, func(candidate int) integrationPortProbeResult {
		if candidate != 0 {
			t.Fatalf("non-Windows fallback candidate = %d, want kernel-assigned", candidate)
		}
		total++
		return integrationPortProbeResult{duplicate: true}
	})
	if port != 0 || err == nil || total != integrationPortProbeAttempts ||
		!strings.Contains(err.Error(), "explicit fallback: 0; duplicates: 64") {
		t.Fatalf("ordinary result = %d, %v, probes=%d", port, err, total)
	}
}
