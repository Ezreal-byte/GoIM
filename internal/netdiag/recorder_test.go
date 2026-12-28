package netdiag

import (
	"strings"
	"testing"
	"time"
)

func TestBoundedHistoryAndIncident(t *testing.T) {
	r := new(Recorder)
	now := time.Now().Unix()
	r.record(now-901, Received, 99, false)
	r.record(now-901, QueueMS, 45, true)
	r.record(now-901, QueueMS, 9, true)
	for range 10 {
		r.record(now-900, Offline, 1, false)
	}
	for i := now - 890; i < now; i++ {
		r.record(i, Retry, 1, false)
	}
	r.Sample(8, 700, 2)
	text := r.Report().String()
	for _, want := range []string{"Saved incident", "rx=99", "queue_max_ms=45", "down=10", "goim=8 nwt=700 ipmsg=2", "cpu_pct="} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Count(text, "retry=") > 600 {
		t.Fatal("history grew past its limit")
	}
	for i, name := range names {
		if name == "" {
			t.Fatalf("missing name %d", i)
		}
	}
}
