package collector

import (
	"context"
	"log"
	"net/url"
	"sync"
	"time"

	"github.com/uptriva/docker-connector/internal/docker"
	"github.com/uptriva/docker-connector/internal/model"
)

const statsConcurrency = 8

type cpuPoint struct {
	totalUsage  uint64
	systemUsage uint64
	onlineCPUs  uint32
	percpuCount int
}

type StatsCollector struct {
	client   *docker.Client
	interval time.Duration
	mu       sync.Mutex
	prev     map[string]cpuPoint
}

func NewStatsCollector(client *docker.Client, interval time.Duration) *StatsCollector {
	return &StatsCollector{client: client, interval: interval, prev: map[string]cpuPoint{}}
}

func (c *StatsCollector) Name() string { return "stats" }

func (c *StatsCollector) listRunning(ctx context.Context) ([]docker.Container, error) {
	var containers []docker.Container
	query := url.Values{}
	query.Set("filters", `{"status":["running"]}`)
	if err := c.client.GetJSON(ctx, "/containers/json", query, &containers); err != nil {
		return nil, err
	}
	return containers, nil
}

func (c *StatsCollector) fetchStats(ctx context.Context, id string) (docker.StatsJSON, error) {
	var stats docker.StatsJSON
	query := url.Values{}
	query.Set("stream", "false")
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	err := c.client.GetJSON(reqCtx, "/containers/"+id+"/stats", query, &stats)
	return stats, err
}

func (c *StatsCollector) cpuPercent(id string, stats docker.StatsJSON) float64 {
	current := cpuPoint{
		totalUsage:  stats.CPUStats.CPUUsage.TotalUsage,
		systemUsage: stats.CPUStats.SystemCPUUsage,
		onlineCPUs:  stats.CPUStats.OnlineCPUs,
		percpuCount: len(stats.CPUStats.CPUUsage.PercpuUsage),
	}
	c.mu.Lock()
	prev, ok := c.prev[id]
	c.prev[id] = current
	c.mu.Unlock()
	if !ok {
		return 0
	}
	cpuDelta := float64(current.totalUsage) - float64(prev.totalUsage)
	systemDelta := float64(current.systemUsage) - float64(prev.systemUsage)
	if systemDelta <= 0 || cpuDelta < 0 {
		return 0
	}
	cpus := float64(current.onlineCPUs)
	if cpus == 0 {
		cpus = float64(current.percpuCount)
	}
	if cpus == 0 {
		cpus = 1
	}
	return (cpuDelta / systemDelta) * cpus * 100
}

func (c *StatsCollector) pruneMissing(active map[string]bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for id := range c.prev {
		if !active[id] {
			delete(c.prev, id)
		}
	}
}

func (c *StatsCollector) collect(ctx context.Context, out chan<- model.Item) {
	containers, err := c.listRunning(ctx)
	if err != nil {
		log.Printf("collector stats: list containers: %v", err)
		return
	}
	active := map[string]bool{}
	for _, container := range containers {
		active[container.ID] = true
	}
	c.pruneMissing(active)

	type result struct {
		container docker.Container
		stats     docker.StatsJSON
		err       error
	}
	results := make(chan result, len(containers))
	sem := make(chan struct{}, statsConcurrency)
	var wg sync.WaitGroup
	for _, container := range containers {
		wg.Add(1)
		go func(container docker.Container) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			stats, err := c.fetchStats(ctx, container.ID)
			results <- result{container: container, stats: stats, err: err}
		}(container)
	}
	wg.Wait()
	close(results)

	for res := range results {
		if res.err != nil {
			continue
		}
		stats := res.stats
		ts := time.Now().UTC()
		if stats.Read != "" {
			if parsed, parseErr := time.Parse(time.RFC3339Nano, stats.Read); parseErr == nil {
				ts = parsed.UTC()
			}
		}
		rx, tx := docker.NetworkTotals(stats)
		readIO, writeIO := docker.BlockTotals(stats)
		memUsage := docker.MemoryUsage(stats)
		var memPercent float64
		if stats.MemoryStats.Limit > 0 {
			memPercent = float64(memUsage) / float64(stats.MemoryStats.Limit) * 100
		}
		sample := model.StatsSample{
			Ts:              ts,
			ContainerID:     res.container.ID,
			Name:            res.container.Name(),
			Image:           res.container.Image,
			CPUPercent:      c.cpuPercent(res.container.ID, stats),
			MemoryBytes:     memUsage,
			MemoryLimit:     stats.MemoryStats.Limit,
			MemoryPercent:   memPercent,
			NetRxBytes:      rx,
			NetTxBytes:      tx,
			BlockReadBytes:  readIO,
			BlockWriteBytes: writeIO,
			Pids:            stats.PidsStats.Current,
		}
		select {
		case out <- sample:
		case <-ctx.Done():
			return
		}
	}
}

func (c *StatsCollector) Start(ctx context.Context, out chan<- model.Item) error {
	go func() {
		c.collect(ctx, out)
		ticker := time.NewTicker(c.interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				c.collect(ctx, out)
			}
		}
	}()
	return nil
}
