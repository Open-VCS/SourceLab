package cijob

import "testing"

func TestPipelineSchedulePreservesCadenceAfterMissedIntervals(t *testing.T) {
	row := PipelineSchedule{IntervalMinutes: 15, NextAt: 10000}
	for _, tc := range []struct{ now, want int64 }{{9999, 10000}, {10000, 10900}, {10900, 11800}, {15001, 15400}} {
		if next := row.NextAfter(tc.now); next != tc.want {
			t.Fatalf("schedule cursor at %d: got %d want %d", tc.now, next, tc.want)
		}
	}
	for _, invalid := range []int{-1, 0, 14, 10081} {
		if ValidPipelineInterval(invalid) {
			t.Fatalf("accepted unbounded interval %d", invalid)
		}
	}
}
