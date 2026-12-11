package collector

import (
	"testing"
	"time"

	"github.com/uptriva/docker-connector/internal/docker"
)

func newTestCollector() *StatsCollector {
	return NewStatsCollector(nil, 30*time.Second)
}

func statsWith(total, system uint64, online uint32) docker.StatsJSON {
	var s docker.StatsJSON
	s.CPUStats.CPUUsage.TotalUsage = total
	s.CPUStats.SystemCPUUsage = system
	s.CPUStats.OnlineCPUs = online
	return s
}

func TestCPUPercentFirstSampleIsZero(t *testing.T) {
	c := newTestCollector()
	if got := c.cpuPercent("c1", statsWith(1000, 10000, 2)); got != 0 {
		t.Errorf("first sample = %v, want 0 (no previous point)", got)
	}
}

func TestCPUPercentDeltaMath(t *testing.T) {
	c := newTestCollector()
	c.cpuPercent("c1", statsWith(1000, 10000, 2))
	got := c.cpuPercent("c1", statsWith(1500, 11000, 2))
	want := (500.0 / 1000.0) * 2 * 100
	if got != want {
		t.Errorf("cpuPercent = %v, want %v", got, want)
	}
}

func TestCPUPercentZeroSystemDelta(t *testing.T) {
	c := newTestCollector()
	c.cpuPercent("c1", statsWith(1000, 10000, 2))
	if got := c.cpuPercent("c1", statsWith(2000, 10000, 2)); got != 0 {
		t.Errorf("zero system delta = %v, want 0", got)
	}
}

func TestCPUPercentContainerRestart(t *testing.T) {
	c := newTestCollector()
	c.cpuPercent("c1", statsWith(5000, 10000, 2))
	if got := c.cpuPercent("c1", statsWith(100, 11000, 2)); got != 0 {
		t.Errorf("negative cpu delta (restart) = %v, want 0", got)
	}
}

func TestCPUPercentOnlineCPUsFallback(t *testing.T) {
	c := newTestCollector()
	var first docker.StatsJSON
	first.CPUStats.CPUUsage.TotalUsage = 1000
	first.CPUStats.SystemCPUUsage = 10000
	first.CPUStats.OnlineCPUs = 0
	first.CPUStats.CPUUsage.PercpuUsage = []uint64{1, 2, 3, 4}
	c.cpuPercent("c1", first)

	var second docker.StatsJSON
	second.CPUStats.CPUUsage.TotalUsage = 1500
	second.CPUStats.SystemCPUUsage = 11000
	second.CPUStats.OnlineCPUs = 0
	second.CPUStats.CPUUsage.PercpuUsage = []uint64{1, 2, 3, 4}
	got := c.cpuPercent("c1", second)
	want := (500.0 / 1000.0) * 4 * 100
	if got != want {
		t.Errorf("percpu fallback = %v, want %v", got, want)
	}
}

func TestCPUPercentIndependentContainers(t *testing.T) {
	c := newTestCollector()
	c.cpuPercent("c1", statsWith(1000, 10000, 1))
	c.cpuPercent("c2", statsWith(5000, 10000, 1))
	got1 := c.cpuPercent("c1", statsWith(2000, 11000, 1))
	got2 := c.cpuPercent("c2", statsWith(6000, 11000, 1))
	if got1 != 100 || got2 != 100 {
		t.Errorf("per-container state mixed up: c1=%v c2=%v, both want 100", got1, got2)
	}
}

func TestPruneMissing(t *testing.T) {
	c := newTestCollector()
	c.cpuPercent("gone", statsWith(1, 1, 1))
	c.cpuPercent("stays", statsWith(1, 1, 1))
	c.pruneMissing(map[string]bool{"stays": true})
	c.mu.Lock()
	_, goneExists := c.prev["gone"]
	_, staysExists := c.prev["stays"]
	c.mu.Unlock()
	if goneExists {
		t.Error("pruned container still in prev map")
	}
	if !staysExists {
		t.Error("active container was wrongly pruned")
	}
}
