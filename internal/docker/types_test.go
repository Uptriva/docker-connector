package docker

import "testing"

func TestContainerName(t *testing.T) {
	cases := []struct {
		names  []string
		id     string
		expect string
	}{
		{[]string{"/web"}, "abcdef1234567890", "web"},
		{[]string{"/compose/web/1"}, "abcdef1234567890", "compose/web/1"},
		{nil, "abcdef1234567890", "abcdef123456"},
		{nil, "short", "short"},
		{[]string{""}, "abcdef1234567890", "abcdef123456"},
	}
	for _, c := range cases {
		got := (Container{ID: c.id, Names: c.names}).Name()
		if got != c.expect {
			t.Errorf("Name() for %v = %q, want %q", c.names, got, c.expect)
		}
	}
}

func TestComposeLabels(t *testing.T) {
	c := Container{Labels: map[string]string{
		"com.docker.compose.project": "gitea",
		"com.docker.compose.service": "server",
	}}
	if c.ComposeProject() != "gitea" {
		t.Errorf("ComposeProject = %q", c.ComposeProject())
	}
	if c.ComposeService() != "server" {
		t.Errorf("ComposeService = %q", c.ComposeService())
	}
	empty := Container{}
	if empty.ComposeProject() != "" || empty.ComposeService() != "" {
		t.Error("nil labels must yield empty compose metadata")
	}
}

func TestMemoryUsageSubtractsInactiveFile(t *testing.T) {
	var s StatsJSON
	s.MemoryStats.Usage = 1000
	s.MemoryStats.Stats.InactiveFile = 300
	if got := MemoryUsage(s); got != 700 {
		t.Errorf("MemoryUsage = %d, want 700", got)
	}
}

func TestMemoryUsageIgnoresOversizedInactiveFile(t *testing.T) {
	var s StatsJSON
	s.MemoryStats.Usage = 100
	s.MemoryStats.Stats.InactiveFile = 500
	if got := MemoryUsage(s); got != 100 {
		t.Errorf("MemoryUsage = %d, want 100 (inactive_file larger than usage must not underflow)", got)
	}
}

func TestNetworkTotals(t *testing.T) {
	var s StatsJSON
	s.Networks = map[string]struct {
		RxBytes uint64 `json:"rx_bytes"`
		TxBytes uint64 `json:"tx_bytes"`
	}{
		"eth0": {RxBytes: 100, TxBytes: 40},
		"eth1": {RxBytes: 50, TxBytes: 60},
	}
	rx, tx := NetworkTotals(s)
	if rx != 150 || tx != 100 {
		t.Errorf("NetworkTotals = %d/%d, want 150/100", rx, tx)
	}
}

func TestBlockTotals(t *testing.T) {
	var s StatsJSON
	s.BlkioStats.IOServiceBytesRecursive = []struct {
		Op    string `json:"op"`
		Value uint64 `json:"value"`
	}{
		{Op: "Read", Value: 10},
		{Op: "write", Value: 20},
		{Op: "read", Value: 5},
		{Op: "discard", Value: 99},
	}
	read, write := BlockTotals(s)
	if read != 15 || write != 20 {
		t.Errorf("BlockTotals = %d/%d, want 15/20", read, write)
	}
}
