package model

import "time"

type Kind string

const (
	KindStats     Kind = "stats"
	KindLog       Kind = "log"
	KindEvent     Kind = "event"
	KindInventory Kind = "inventory"
)

type Item interface {
	ItemKind() Kind
}

type StatsSample struct {
	Ts              time.Time `json:"ts"`
	ContainerID     string    `json:"container_id"`
	Name            string    `json:"name"`
	Image           string    `json:"image"`
	CPUPercent      float64   `json:"cpu_percent"`
	MemoryBytes     uint64    `json:"memory_bytes"`
	MemoryLimit     uint64    `json:"memory_limit_bytes"`
	MemoryPercent   float64   `json:"memory_percent"`
	NetRxBytes      uint64    `json:"net_rx_bytes"`
	NetTxBytes      uint64    `json:"net_tx_bytes"`
	BlockReadBytes  uint64    `json:"block_read_bytes"`
	BlockWriteBytes uint64    `json:"block_write_bytes"`
	Pids            uint64    `json:"pids"`
}

func (StatsSample) ItemKind() Kind { return KindStats }

type LogEntry struct {
	EventID   string    `json:"event_id"`
	Ts        time.Time `json:"ts"`
	Source    string    `json:"source"`
	Host      string    `json:"host"`
	Container string    `json:"container"`
	Stream    string    `json:"stream"`
	Severity  string    `json:"severity"`
	Message   string    `json:"message"`
}

func (LogEntry) ItemKind() Kind { return KindLog }

type Event struct {
	Ts       time.Time `json:"ts"`
	Host     string    `json:"host"`
	Action   string    `json:"action"`
	Target   string    `json:"target"`
	Image    string    `json:"image"`
	Detail   string    `json:"detail"`
	Severity string    `json:"severity"`
}

func (Event) ItemKind() Kind { return KindEvent }

type ContainerInfo struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Image   string            `json:"image"`
	State   string            `json:"state"`
	Status  string            `json:"status"`
	Health  string            `json:"health,omitempty"`
	Created int64             `json:"created"`
	Project string            `json:"project,omitempty"`
	Service string            `json:"service,omitempty"`
	Labels  map[string]string `json:"labels,omitempty"`
}

type InventoryReport struct {
	Ts         time.Time       `json:"ts"`
	Host       string          `json:"host"`
	Containers []ContainerInfo `json:"containers"`
}

func (InventoryReport) ItemKind() Kind { return KindInventory }
