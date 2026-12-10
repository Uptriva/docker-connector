package output

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/uptriva/docker-connector/internal/config"
	"github.com/uptriva/docker-connector/internal/model"
)

type UptrivaOutput struct {
	cfg    config.UptrivaOutput
	client *http.Client
}

func NewUptrivaOutput(cfg config.UptrivaOutput) (*UptrivaOutput, error) {
	if u, err := url.Parse(cfg.Endpoint); err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("invalid uptriva endpoint %q", cfg.Endpoint)
	} else if u.Scheme != "https" {
		h := u.Hostname()
		if u.Scheme != "http" || (h != "localhost" && h != "127.0.0.1" && h != "::1") {
			return nil, fmt.Errorf("uptriva endpoint must use https (got %q) — refusing to send the bearer token in plaintext", cfg.Endpoint)
		}
	}
	client := &http.Client{
		Timeout: 20 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return &UptrivaOutput{cfg: cfg, client: client}, nil
}

func (o *UptrivaOutput) Name() string { return "uptriva" }

func (o *UptrivaOutput) post(ctx context.Context, path string, payload interface{}) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	endpoint := fmt.Sprintf("%s%s", o.cfg.Endpoint, path)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+o.cfg.Token)
	res, err := o.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	io.Copy(io.Discard, io.LimitReader(res.Body, 1<<20))
	if res.StatusCode >= 300 {
		return fmt.Errorf("uptriva ingest %s returned %d", path, res.StatusCode)
	}
	return nil
}

type ingestStatsSample struct {
	Ts              string  `json:"ts"`
	ContainerID     string  `json:"container_id"`
	Name            string  `json:"name"`
	Image           string  `json:"image"`
	CPUPercent      float64 `json:"cpu_percent"`
	MemoryBytes     uint64  `json:"memory_bytes"`
	MemoryLimit     uint64  `json:"memory_limit_bytes"`
	MemoryPercent   float64 `json:"memory_percent"`
	NetRxBytes      uint64  `json:"net_rx_bytes"`
	NetTxBytes      uint64  `json:"net_tx_bytes"`
	BlockReadBytes  uint64  `json:"block_read_bytes"`
	BlockWriteBytes uint64  `json:"block_write_bytes"`
	Pids            uint64  `json:"pids"`
}

type ingestLog struct {
	EventID   string `json:"event_id"`
	Ts        string `json:"ts"`
	Source    string `json:"source"`
	Host      string `json:"host"`
	Container string `json:"container"`
	Severity  string `json:"severity"`
	Message   string `json:"message"`
}

type ingestEvent struct {
	Ts       string `json:"ts"`
	Kind     string `json:"kind"`
	Action   string `json:"action"`
	Target   string `json:"target"`
	Detail   string `json:"detail"`
	Severity string `json:"severity"`
}

func (o *UptrivaOutput) SendBatch(ctx context.Context, items []model.Item) error {
	stats := []ingestStatsSample{}
	logs := []ingestLog{}
	events := []ingestEvent{}
	var inventory *model.InventoryReport
	for _, item := range items {
		switch v := item.(type) {
		case model.StatsSample:
			stats = append(stats, ingestStatsSample{
				Ts:              v.Ts.UTC().Format(time.RFC3339Nano),
				ContainerID:     v.ContainerID,
				Name:            v.Name,
				Image:           v.Image,
				CPUPercent:      v.CPUPercent,
				MemoryBytes:     v.MemoryBytes,
				MemoryLimit:     v.MemoryLimit,
				MemoryPercent:   v.MemoryPercent,
				NetRxBytes:      v.NetRxBytes,
				NetTxBytes:      v.NetTxBytes,
				BlockReadBytes:  v.BlockReadBytes,
				BlockWriteBytes: v.BlockWriteBytes,
				Pids:            v.Pids,
			})
		case model.LogEntry:
			logs = append(logs, ingestLog{
				EventID:   v.EventID,
				Ts:        v.Ts.UTC().Format(time.RFC3339Nano),
				Source:    v.Source,
				Host:      v.Host,
				Container: v.Container,
				Severity:  v.Severity,
				Message:   v.Message,
			})
		case model.Event:
			events = append(events, ingestEvent{
				Ts:       v.Ts.UTC().Format(time.RFC3339Nano),
				Kind:     "docker",
				Action:   v.Action,
				Target:   v.Host + "/" + v.Target,
				Detail:   v.Image,
				Severity: v.Severity,
			})
		case model.InventoryReport:
			report := v
			inventory = &report
		}
	}
	if len(stats) > 0 {
		if err := o.post(ctx, "/api/v1/uptime/ingest/docker-stats", map[string]interface{}{"samples": stats}); err != nil {
			return err
		}
	}
	if len(logs) > 0 {
		if err := o.post(ctx, "/api/v1/uptime/ingest/logs", map[string]interface{}{"logs": logs}); err != nil {
			return err
		}
	}
	if len(events) > 0 {
		if err := o.post(ctx, "/api/v1/uptime/ingest/events", map[string]interface{}{"events": events}); err != nil {
			return err
		}
	}
	if inventory != nil {
		if err := o.post(ctx, "/api/v1/uptime/ingest/inventory", map[string]interface{}{"inventory": inventory}); err != nil {
			return err
		}
	}
	return nil
}
