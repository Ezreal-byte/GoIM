// Package netdiag keeps a bounded, process-local history. No packet bodies,
// identifiers, addresses, paths or arbitrary event text enter the recorder.
package netdiag

import (
	"fmt"
	"runtime"
	"runtime/metrics"
	"strings"
	"sync"
	"time"
)

type Metric int

const (
	Received Metric = iota
	FastACK
	Sent
	Retry
	Heartbeat
	HeartbeatTimeout
	ReliableTimeout
	RemoteDisconnect
	Expired
	HandshakeExpired
	Quit
	Failover
	Offline
	Online
	Discovery
	Probe
	LegacyProbe
	Handshake
	AckMS
	AckSlow
	QueueDepth
	QueueMS
	CallbackMS
	AdapterMS
	AdapterChanged
	LockMS
	SaveMS
	Saves
	SaveErrors
	Volatile
	Snapshots
	NetworkChange
	TickMS
	GoPeers
	NWTPeers
	IPPeers
	Goroutines
	HeapMB
	GC
	CPU
	metricCount
	Released // local teardown
)

var names = [metricCount]string{
	"rx", "fast_ack", "tx", "retry", "heartbeat", "hb_timeout", "reliable_timeout", "disconnect", "expired", "handshake_expired",
	"quit", "failover", "down", "up", "discovery_rx", "probe_nwt", "probe_ipmsg", "handshake",
	"ack_max_ms", "ack_ge250", "queue_peak", "queue_max_ms", "callback_max_ms", "adapter_max_ms", "adapter_change",
	"lock_max_ms", "save_max_ms", "saves", "save_errors", "volatile", "snapshots", "network_change",
	"tick_ms", "goim", "nwt", "ipmsg", "goroutines", "heap_MiB", "gc_total", "cpu_pct",
}

type bucket struct {
	second int64
	values [metricCount]int64
}

type Recorder struct {
	mu        sync.Mutex
	history   [600]bucket
	incident  []bucket
	captured  int64
	recovered bool
	lastTick  time.Time
	lastCPU   time.Duration
}

func (r *Recorder) Count(m Metric) {
	if r != nil {
		r.record(time.Now().Unix(), m, 1, false)
	}
}

func (r *Recorder) Peak(m Metric, v int64) {
	if r != nil && v > 0 {
		r.record(time.Now().Unix(), m, v, true)
	}
}

func (r *Recorder) record(sec int64, m Metric, v int64, peak bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	b := r.at(sec)
	if peak {
		b.values[m] = max(v, b.values[m])
		return
	}
	b.values[m] += v
	// Preserve the lead-up even when export happens after the rolling window.
	if m == Offline && sec-r.captured >= 600 {
		down := int64(0)
		for i := sec - 4; i <= sec; i++ {
			prev := &r.history[i%int64(len(r.history))]
			if prev.second == i {
				down += prev.values[Offline]
			}
		}
		if down >= 10 {
			r.incident = r.window(sec, 31)
			r.captured = sec
			r.recovered = false
		}
	}
}

func (r *Recorder) at(sec int64) *bucket {
	b := &r.history[sec%int64(len(r.history))]
	if b.second != sec {
		*b = bucket{second: sec}
	}
	return b
}

func (r *Recorder) window(sec int64, size int) []bucket {
	out := make([]bucket, 0, size)
	for i := sec - int64(size) + 1; i <= sec; i++ {
		b := &r.history[i%int64(len(r.history))]
		if b.second == i {
			out = append(out, *b)
		}
	}
	return out
}

// Sample runs on the discovery ticker. CPU is process time divided by
// elapsed time and logical CPU count, rounded to the nearest percent.
func (r *Recorder) Sample(goim, nwt, ipmsg int64) {
	if r == nil {
		return
	}
	reads := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}, {Name: "/gc/cycles/total:gc-cycles"}}
	metrics.Read(reads)
	now, cpu := time.Now(), processTime()
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.recovered && r.captured != 0 && now.Unix() >= r.captured+31 && now.Unix() < r.captured+570 {
		// Refresh the saved window after recovery. Replace the slice atomically
		// so concurrent reports can format the previous copy outside the lock.
		r.incident = r.window(r.captured+30, 61)
		r.recovered = true
	}
	v := &r.at(now.Unix()).values
	v[GoPeers], v[NWTPeers], v[IPPeers] = goim, nwt, ipmsg
	v[Goroutines] = int64(runtime.NumGoroutine())
	v[HeapMB] = int64(reads[0].Value.Uint64() >> 20)
	v[GC] = int64(reads[1].Value.Uint64())
	v[CPU] = -1
	if gap := now.Sub(r.lastTick); !r.lastTick.IsZero() && gap > 0 {
		v[TickMS] = gap.Milliseconds()
		if cpu >= r.lastCPU && r.lastCPU >= 0 {
			v[CPU] = int64(100*float64(cpu-r.lastCPU)/float64(gap)/float64(runtime.NumCPU()) + 0.5)
		}
	}
	r.lastTick, r.lastCPU = now, cpu
}

// Report can only be populated by the aggregate recorder.
type Report struct{ text string }

func (s Report) String() string { return s.text }

func (r *Recorder) Report() Report {
	if r == nil {
		return Report{}
	}
	r.mu.Lock()
	now := time.Now().Unix()
	recent := r.window(now, len(r.history))
	incident, captured := r.incident, r.captured
	r.mu.Unlock()
	var out strings.Builder
	out.WriteString("Network history (UTC, 1s, last 10 min; omitted events=0; process CPU normalized, -1 unavailable)\n")
	write := func(rows []bucket) {
		for _, b := range rows {
			out.WriteString(time.Unix(b.second, 0).UTC().Format(time.RFC3339))
			for m, v := range b.values {
				if v != 0 || (Metric(m) >= GoPeers && b.values[Goroutines] > 0) {
					fmt.Fprintf(&out, " %s=%d", names[m], v)
				}
			}
			out.WriteByte('\n')
		}
	}
	out.WriteString("Samples every 5s: goim/nwt/ipmsg are visible online peers excluding self. up/down are native contact changes.\n")
	out.WriteString("ENet session losses: hb_timeout, reliable_timeout, disconnect (remote), expired (idle). quit is a verified peer exit.\n")
	write(recent)
	if len(incident) > 0 && captured-30 <= now-int64(len(r.history)) {
		out.WriteString("Saved incident (10 offline events within 5 seconds, up to 30s before and after)\n")
		write(incident)
	}
	return Report{text: out.String()}
}
