package collector

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/uptriva/docker-connector/internal/docker"
	"github.com/uptriva/docker-connector/internal/model"
)

type EventsCollector struct {
	client *docker.Client
	host   string
}

func NewEventsCollector(client *docker.Client) *EventsCollector {
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "unknown"
	}
	return &EventsCollector{client: client, host: host}
}

func (c *EventsCollector) Name() string { return "events" }

func eventSeverity(action string) string {
	switch {
	case action == "oom":
		return "critical"
	case action == "die", action == "kill":
		return "warning"
	case strings.HasPrefix(action, "health_status"):
		if strings.Contains(action, "unhealthy") {
			return "warning"
		}
		return "info"
	default:
		return "info"
	}
}

func trackedAction(action string) bool {
	switch action {
	case "start", "stop", "die", "kill", "oom", "restart", "pause", "unpause", "create", "destroy":
		return true
	}
	if strings.HasPrefix(action, "health_status") {
		return true
	}
	return false
}

func (c *EventsCollector) stream(ctx context.Context, since int64, out chan<- model.Item) int64 {
	query := url.Values{}
	query.Set("filters", `{"type":["container"]}`)
	if since > 0 {
		query.Set("since", strconv.FormatInt(since, 10))
	}
	resp, err := c.client.DoRequest(ctx, "/events", query)
	if err != nil {
		log.Printf("collector events: stream request failed: %v", err)
		return since
	}
	defer resp.Body.Close()
	decoder := json.NewDecoder(resp.Body)
	lastTs := since
	for {
		var event docker.EventMessage
		if err := decoder.Decode(&event); err != nil {
			if err != io.EOF {
				log.Printf("collector events: stream decode: %v", err)
			}
			return lastTs
		}
		if event.Time > lastTs {
			lastTs = event.Time
		}
		if !trackedAction(event.Action) {
			continue
		}
		name := event.Actor.Attributes["name"]
		image := event.Actor.Attributes["image"]
		ts := time.Now().UTC()
		if event.Time > 0 {
			ts = time.Unix(event.Time, 0).UTC()
		}
		item := model.Event{
			Ts:       ts,
			Host:     c.host,
			Action:   event.Action,
			Target:   name,
			Image:    image,
			Detail:   event.Actor.ID,
			Severity: eventSeverity(event.Action),
		}
		select {
		case out <- item:
		case <-ctx.Done():
			return lastTs
		}
	}
}

func (c *EventsCollector) Start(ctx context.Context, out chan<- model.Item) error {
	go func() {
		since := time.Now().Unix()
		backoff := time.Second
		for {
			select {
			case <-ctx.Done():
				return
			default:
			}
			started := time.Now()
			since = c.stream(ctx, since, out)
			if time.Since(started) > 30*time.Second {
				backoff = time.Second
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			backoff = backoff * 2
			if backoff > 30*time.Second {
				backoff = 30 * time.Second
			}
			log.Printf("collector events: stream ended, reconnecting in %s", backoff)
		}
	}()
	return nil
}
