package testfixture

import (
	"net"
	"testing"
)

// LoreLoopbackPorts picks distinct public (TCP and UDP) and health (TCP)
// ports while holding all listeners together. The probes close on return so
// the official Lore subprocess can bind them.
func LoreLoopbackPorts(t testing.TB) (public, health uint16) {
	t.Helper()
	loopback := net.IPv4(127, 0, 0, 1)
	for range 64 {
		publicTCP, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: loopback})
		if err != nil {
			t.Fatal(err)
		}
		addr := publicTCP.Addr().(*net.TCPAddr)
		publicUDP, err := net.ListenUDP("udp4", &net.UDPAddr{IP: loopback, Port: addr.Port})
		if err != nil {
			_ = publicTCP.Close()
			continue
		}
		healthTCP, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: loopback})
		_ = publicUDP.Close()
		_ = publicTCP.Close()
		if err != nil {
			t.Fatal(err)
		}
		healthPort := healthTCP.Addr().(*net.TCPAddr).Port
		_ = healthTCP.Close()
		return uint16(addr.Port), uint16(healthPort)
	}
	t.Fatal("could not find distinct loopback ports for Lore TCP, QUIC and health listeners")
	return 0, 0
}
