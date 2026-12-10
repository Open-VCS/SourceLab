//go:build !linux

package instanceusage

func resourceReader() func() counters {
	return func() counters { return counters{scope: "unavailable"} }
}

func readVolume(_ string) *Volume { return nil }
