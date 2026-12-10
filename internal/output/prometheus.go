package output

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/uptriva/docker-connector/internal/config"
	"github.com/uptriva/docker-connector/internal/model"
)

const maxSeries = 5000

type containerMetric struct {
	sample    model.StatsSample
	updatedAt time.Time
}

type PrometheusOutput struct {
	cfg    config.PrometheusOutput
	mu     sync.RWMutex
	latest map[string]containerMetric
	events map[string]uint64
	server *http.Server
	warned bool
}

func NewPrometheusOutput(cfg config.PrometheusOutput) *PrometheusOutput {
	return &PrometheusOutput{
		cfg:    cfg,
		latest: map[string]containerMetric{},
		events: map[string]uint64{},
	}
}

func (o *PrometheusOutput) Name() string { return "prometheus" }

func (o *PrometheusOutput) SendBatch(ctx context.Context, items []model.Item) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	now := time.Now()
	for k, e := range o.latest {
		if now.Sub(e.updatedAt) > 30*time.Minute {
			delete(o.latest, k)
		}
	}
	for _, item := range items {
		switch v := item.(type) {
		case model.StatsSample:
			k := v.ContainerID
			if _, exists := o.latest[k]; !exists && len(o.latest) >= maxSeries {
				if !o.warned {
					log.Printf("prometheus output: series cap %d reached, dropping new series", maxSeries)
					o.warned = true
				}
				continue
			}
			o.latest[k] = containerMetric{sample: v, updatedAt: now}
		case model.Event:
			o.events[v.Host+"|"+v.Action] += 1
		}
	}
	return nil
}

func escLabel(v string) string {
	return strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "\n", "\\n").Replace(v)
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func containerLabels(s model.StatsSample) string {
	return fmt.Sprintf("{name=\"%s\",image=\"%s\"}", escLabel(s.Name), escLabel(s.Image))
}

func (o *PrometheusOutput) renderMetrics() string {
	o.mu.RLock()
	defer o.mu.RUnlock()
	var b strings.Builder

	writeSeries := func(name, help string, value func(model.StatsSample) float64) {
		fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s gauge\n", name, help, name)
		for _, k := range sortedKeys(o.latest) {
			e := o.latest[k]
			fmt.Fprintf(&b, "%s%s %g %d\n", name, containerLabels(e.sample), value(e.sample), e.sample.Ts.UnixMilli())
		}
	}

	writeSeries("docker_container_cpu_percent", "CPU usage percent per container", func(s model.StatsSample) float64 { return s.CPUPercent })
	writeSeries("docker_container_memory_bytes", "Memory usage in bytes per container", func(s model.StatsSample) float64 { return float64(s.MemoryBytes) })
	writeSeries("docker_container_memory_limit_bytes", "Memory limit in bytes per container", func(s model.StatsSample) float64 { return float64(s.MemoryLimit) })
	writeSeries("docker_container_memory_percent", "Memory usage percent of limit per container", func(s model.StatsSample) float64 { return s.MemoryPercent })
	writeSeries("docker_container_net_rx_bytes", "Cumulative network bytes received per container", func(s model.StatsSample) float64 { return float64(s.NetRxBytes) })
	writeSeries("docker_container_net_tx_bytes", "Cumulative network bytes transmitted per container", func(s model.StatsSample) float64 { return float64(s.NetTxBytes) })
	writeSeries("docker_container_block_read_bytes", "Cumulative block bytes read per container", func(s model.StatsSample) float64 { return float64(s.BlockReadBytes) })
	writeSeries("docker_container_block_write_bytes", "Cumulative block bytes written per container", func(s model.StatsSample) float64 { return float64(s.BlockWriteBytes) })
	writeSeries("docker_container_pids", "Process count per container", func(s model.StatsSample) float64 { return float64(s.Pids) })

	b.WriteString("# HELP docker_container_events_total Container lifecycle events seen by the connector\n# TYPE docker_container_events_total counter\n")
	for _, k := range sortedKeys(o.events) {
		parts := strings.SplitN(k, "|", 2)
		fmt.Fprintf(&b, "docker_container_events_total{host=\"%s\",action=\"%s\"} %d\n",
			escLabel(parts[0]), escLabel(parts[1]), o.events[k])
	}
	return b.String()
}

func (o *PrometheusOutput) Start(ctx context.Context) {
	listen := o.cfg.Listen
	if listen == "" {
		listen = ":9100"
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		w.Write([]byte(o.renderMetrics()))
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("ok"))
	})
	o.server = &http.Server{
		Addr:              listen,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		o.server.Shutdown(shutdownCtx)
	}()
	go func() {
		if err := o.server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Printf("prometheus output: %v", err)
		}
	}()
	log.Printf("prometheus output listening on %s", listen)
}
