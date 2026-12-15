package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/uptriva/docker-connector/internal/collector"
	"github.com/uptriva/docker-connector/internal/config"
	"github.com/uptriva/docker-connector/internal/docker"
	"github.com/uptriva/docker-connector/internal/model"
	"github.com/uptriva/docker-connector/internal/output"
	"github.com/uptriva/docker-connector/internal/pipeline"
	"github.com/uptriva/docker-connector/internal/updater"
)

var version = "dev"

type Collector interface {
	Name() string
	Start(ctx context.Context, out chan<- model.Item) error
}

func main() {
	cfgPath := flag.String("config", "config.yaml", "path to config file")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Printf("docker-connector %s\n", version)
		os.Exit(0)
	}

	updater.CheckPendingUpdate()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	client, err := docker.NewClient(cfg.Docker.Host, docker.TLSFiles{
		CA:         cfg.Docker.TLS.CA,
		Cert:       cfg.Docker.TLS.Cert,
		Key:        cfg.Docker.TLS.Key,
		SkipVerify: cfg.Docker.TLS.SkipVerify,
	})
	if err != nil {
		log.Fatalf("docker client: %v", err)
	}
	pingCtx, pingCancel := context.WithTimeout(context.Background(), 10*time.Second)
	if err := client.Ping(pingCtx); err != nil {
		pingCancel()
		log.Fatalf("docker api unreachable at %s: %v", cfg.Docker.Host, err)
	}
	pingCancel()
	log.Printf("docker api: %s reachable", cfg.Docker.Host)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var outputs []pipeline.Output
	if cfg.Outputs.Uptriva.Enabled {
		if cfg.Outputs.Uptriva.Endpoint == "" || cfg.Outputs.Uptriva.Token == "" {
			log.Fatal("outputs.uptriva requires endpoint and token")
		}
		uptrivaOut, err := output.NewUptrivaOutput(cfg.Outputs.Uptriva)
		if err != nil {
			log.Fatalf("outputs.uptriva: %v", err)
		}
		outputs = append(outputs, uptrivaOut)
		log.Printf("output uptriva -> %s", cfg.Outputs.Uptriva.Endpoint)
	}
	if cfg.Outputs.Webhook.Enabled {
		if cfg.Outputs.Webhook.URL == "" {
			log.Fatal("outputs.webhook requires url")
		}
		outputs = append(outputs, output.NewWebhookOutput(cfg.Outputs.Webhook))
		log.Printf("output webhook -> %s", cfg.Outputs.Webhook.URL)
	}
	var promOut *output.PrometheusOutput
	if cfg.Outputs.Prometheus.Enabled {
		promOut = output.NewPrometheusOutput(cfg.Outputs.Prometheus)
		outputs = append(outputs, promOut)
	}
	if len(outputs) == 0 {
		log.Fatal("no outputs enabled")
	}

	pipe := pipeline.New(cfg.Batch.Size, cfg.FlushInterval(), outputs...)

	var collectors []Collector
	if cfg.Collect.Inventory.Enabled {
		collectors = append(collectors, collector.NewInventoryCollector(client, time.Duration(cfg.Collect.Inventory.IntervalSeconds)*time.Second))
	}
	if cfg.Collect.Stats.Enabled {
		collectors = append(collectors, collector.NewStatsCollector(client, time.Duration(cfg.Collect.Stats.IntervalSeconds)*time.Second))
	}
	if cfg.Collect.Events.Enabled {
		collectors = append(collectors, collector.NewEventsCollector(client))
	}
	if cfg.Collect.Logs.Enabled {
		filter := collector.NewLogFilter(cfg.Collect.Logs.Include, cfg.Collect.Logs.Exclude, cfg.Collect.Logs.ExcludeMessages)
		collectors = append(collectors, collector.NewLogsCollector(client, cfg.Collect.Logs.MaxStreams, filter))
	}
	if len(collectors) == 0 {
		log.Fatal("no collectors enabled")
	}
	for _, c := range collectors {
		if err := c.Start(ctx, pipe.In()); err != nil {
			log.Fatalf("collector %s: %v", c.Name(), err)
		}
	}
	if promOut != nil {
		promOut.Start(ctx)
	}

	updater.Start(ctx, updater.Config{
		Enabled:       cfg.Update.Enabled != nil && *cfg.Update.Enabled,
		Repo:          cfg.Update.Repo,
		BinaryName:    "docker-connector",
		IntervalHours: cfg.Update.IntervalHours,
	}, version)
	updater.ConfirmUpdate()

	log.Printf("docker-connector %s running (%d collectors, %d outputs)", version, len(collectors), len(outputs))
	pipe.Run(ctx)
	log.Printf("shutdown complete")
}
