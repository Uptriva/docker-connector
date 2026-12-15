package config

import (
	"bytes"
	"fmt"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

type TLSConfig struct {
	CA         string `yaml:"ca"`
	Cert       string `yaml:"cert"`
	Key        string `yaml:"key"`
	SkipVerify bool   `yaml:"skip_verify"`
}

type Docker struct {
	Host string    `yaml:"host"`
	TLS  TLSConfig `yaml:"tls"`
}

type InventoryCollect struct {
	Enabled         bool `yaml:"enabled"`
	IntervalSeconds int  `yaml:"interval_seconds"`
}

type StatsCollect struct {
	Enabled         bool `yaml:"enabled"`
	IntervalSeconds int  `yaml:"interval_seconds"`
}

type EventsCollect struct {
	Enabled bool `yaml:"enabled"`
}

type LogsCollect struct {
	Enabled         bool     `yaml:"enabled"`
	MaxStreams      int      `yaml:"max_streams"`
	Include         []string `yaml:"include"`
	Exclude         []string `yaml:"exclude"`
	ExcludeMessages []string `yaml:"exclude_messages"`
}

type Collect struct {
	Inventory InventoryCollect `yaml:"inventory"`
	Stats     StatsCollect     `yaml:"stats"`
	Events    EventsCollect    `yaml:"events"`
	Logs      LogsCollect      `yaml:"logs"`
}

type UptrivaOutput struct {
	Enabled  bool   `yaml:"enabled"`
	Endpoint string `yaml:"endpoint"`
	Token    string `yaml:"token"`
}

type WebhookOutput struct {
	Enabled bool              `yaml:"enabled"`
	URL     string            `yaml:"url"`
	Headers map[string]string `yaml:"headers"`
}

type PrometheusOutput struct {
	Enabled bool   `yaml:"enabled"`
	Listen  string `yaml:"listen"`
}

type Outputs struct {
	Uptriva    UptrivaOutput    `yaml:"uptriva"`
	Webhook    WebhookOutput    `yaml:"webhook"`
	Prometheus PrometheusOutput `yaml:"prometheus"`
}

type Batch struct {
	Size         int `yaml:"size"`
	FlushSeconds int `yaml:"flush_seconds"`
}

type Update struct {
	Enabled       *bool  `yaml:"enabled"`
	IntervalHours int    `yaml:"interval_hours"`
	Repo          string `yaml:"repo"`
}

type Config struct {
	Docker  Docker  `yaml:"docker"`
	Collect Collect `yaml:"collect"`
	Outputs Outputs `yaml:"outputs"`
	Batch   Batch   `yaml:"batch"`
	Update  Update  `yaml:"update"`
}

func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	var c Config
	decoder := yaml.NewDecoder(bytes.NewReader(b))
	decoder.KnownFields(true)
	if err := decoder.Decode(&c); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	if c.Docker.Host == "" {
		c.Docker.Host = "unix:///var/run/docker.sock"
	}
	if c.Collect.Inventory.IntervalSeconds <= 0 {
		c.Collect.Inventory.IntervalSeconds = 60
	}
	if c.Collect.Stats.IntervalSeconds <= 0 {
		c.Collect.Stats.IntervalSeconds = 30
	}
	if c.Collect.Logs.MaxStreams <= 0 {
		c.Collect.Logs.MaxStreams = 20
	}
	if c.Batch.Size <= 0 {
		c.Batch.Size = 200
	}
	if c.Batch.FlushSeconds <= 0 {
		c.Batch.FlushSeconds = 10
	}
	if c.Update.Enabled == nil {
		enabled := true
		c.Update.Enabled = &enabled
	}
	if c.Update.IntervalHours <= 0 {
		c.Update.IntervalHours = 6
	}
	if c.Update.Repo == "" {
		c.Update.Repo = "uptriva/docker-connector"
	}
	c.Docker.Host = os.ExpandEnv(c.Docker.Host)
	c.Docker.TLS.CA = os.ExpandEnv(c.Docker.TLS.CA)
	c.Docker.TLS.Cert = os.ExpandEnv(c.Docker.TLS.Cert)
	c.Docker.TLS.Key = os.ExpandEnv(c.Docker.TLS.Key)
	c.Outputs.Uptriva.Token = os.ExpandEnv(c.Outputs.Uptriva.Token)
	for k, v := range c.Outputs.Webhook.Headers {
		c.Outputs.Webhook.Headers[k] = os.ExpandEnv(v)
	}
	return &c, nil
}

func (c *Config) FlushInterval() time.Duration {
	return time.Duration(c.Batch.FlushSeconds) * time.Second
}
