package testfixture

import (
	"net"
	"testing"
)

func TestLoreLoopbackPortsAreDistinctAndReleased(t *testing.T) {
	loopback := net.IPv4(127, 0, 0, 1)
	for range 32 {
		public, health := LoreLoopbackPorts(t)
		if public == 0 || health == 0 || public == health {
			t.Fatalf("expected distinct assigned ports, got public=%d health=%d", public, health)
		}
		for _, port := range []uint16{public, health} {
			listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: loopback, Port: int(port)})
			if err != nil {
				t.Fatalf("TCP %d was not released: %v", port, err)
			}
			_ = listener.Close()
		}
		packet, err := net.ListenUDP("udp4", &net.UDPAddr{IP: loopback, Port: int(public)})
		if err != nil {
			t.Fatalf("UDP %d was not released: %v", public, err)
		}
		_ = packet.Close()
	}
}
