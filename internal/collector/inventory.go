package collector

import (
	"context"
	"log"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/uptriva/docker-connector/internal/docker"
	"github.com/uptriva/docker-connector/internal/model"
)

type InventoryCollector struct {
	client   *docker.Client
	host     string
	interval time.Duration
}

func NewInventoryCollector(client *docker.Client, interval time.Duration) *InventoryCollector {
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "unknown"
	}
	return &InventoryCollector{client: client, host: host, interval: interval}
}

func (c *InventoryCollector) Name() string { return "inventory" }

func parseHealth(status string) string {
	if strings.Contains(status, "(healthy)") {
		return "healthy"
	}
	if strings.Contains(status, "(unhealthy)") {
		return "unhealthy"
	}
	if strings.Contains(status, "(health: starting)") {
		return "starting"
	}
	return ""
}

func (c *InventoryCollector) collect(ctx context.Context) model.InventoryReport {
	reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var containers []docker.Container
	query := url.Values{}
	query.Set("all", "1")
	if err := c.client.GetJSON(reqCtx, "/containers/json", query, &containers); err != nil {
		log.Printf("collector inventory: %v", err)
		return model.InventoryReport{Ts: time.Now().UTC(), Host: c.host}
	}
	infos := make([]model.ContainerInfo, 0, len(containers))
	for _, container := range containers {
		info := model.ContainerInfo{
			ID:      container.ID,
			Name:    container.Name(),
			Image:   container.Image,
			State:   container.State,
			Status:  container.Status,
			Health:  parseHealth(container.Status),
			Created: container.Created,
			Project: container.ComposeProject(),
			Service: container.ComposeService(),
			Labels:  container.Labels,
		}
		infos = append(infos, info)
	}
	return model.InventoryReport{
		Ts:         time.Now().UTC(),
		Host:       c.host,
		Containers: infos,
	}
}

func (c *InventoryCollector) Start(ctx context.Context, out chan<- model.Item) error {
	go func() {
		emit := func() {
			report := c.collect(ctx)
			select {
			case out <- report:
			case <-ctx.Done():
				return
			}
		}
		emit()
		ticker := time.NewTicker(c.interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				emit()
			}
		}
	}()
	return nil
}
