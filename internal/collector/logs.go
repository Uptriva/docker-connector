package collector

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"io"
	"log"
	"net/url"
	"os"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/uptriva/docker-connector/internal/docker"
	"github.com/uptriva/docker-connector/internal/model"
)

const logReconcileInterval = 15 * time.Second

type logStream struct {
	cancel context.CancelFunc
}

type LogFilter struct {
	include  []string
	exclude  []string
	messages []*regexp.Regexp
}

func NewLogFilter(include, exclude, messagePatterns []string) *LogFilter {
	filter := &LogFilter{include: include, exclude: exclude}
	for _, pattern := range messagePatterns {
		compiled, err := regexp.Compile(pattern)
		if err != nil {
			log.Printf("collector logs: ignoring invalid message exclusion pattern %q: %v", pattern, err)
			continue
		}
		filter.messages = append(filter.messages, compiled)
	}
	return filter
}

func patternMatch(pattern, value string) bool {
	if pattern == value {
		return true
	}
	matched, err := path.Match(pattern, value)
	return err == nil && matched
}

func anyPatternMatch(patterns []string, value string) bool {
	for _, pattern := range patterns {
		if patternMatch(pattern, value) {
			return true
		}
	}
	return false
}

func (f *LogFilter) containerIncluded(name string) bool {
	if f == nil {
		return true
	}
	if anyPatternMatch(f.exclude, name) {
		return false
	}
	if len(f.include) == 0 {
		return true
	}
	return anyPatternMatch(f.include, name)
}

func (f *LogFilter) messageExcluded(message string) bool {
	if f == nil {
		return false
	}
	for _, pattern := range f.messages {
		if pattern.MatchString(message) {
			return true
		}
	}
	return false
}

type LogsCollector struct {
	client     *docker.Client
	host       string
	maxStreams int
	filter     *LogFilter
	mu         sync.Mutex
	streams    map[string]*logStream
}

func NewLogsCollector(client *docker.Client, maxStreams int, filter *LogFilter) *LogsCollector {
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "unknown"
	}
	return &LogsCollector{
		client:     client,
		host:       host,
		maxStreams: maxStreams,
		filter:     filter,
		streams:    map[string]*logStream{},
	}
}

func (c *LogsCollector) Name() string { return "logs" }

func parseTimestampLine(line string) (time.Time, string) {
	idx := strings.IndexByte(line, ' ')
	if idx <= 0 {
		return time.Now().UTC(), line
	}
	ts, err := time.Parse(time.RFC3339Nano, line[:idx])
	if err != nil {
		return time.Now().UTC(), line
	}
	return ts.UTC(), strings.TrimPrefix(line[idx+1:], " ")
}

func logEventID(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(sum[:16])
}

func (c *LogsCollector) inspectTty(ctx context.Context, id string) bool {
	var inspect docker.InspectContainer
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := c.client.GetJSON(reqCtx, "/containers/"+id+"/json", nil, &inspect); err != nil {
		return false
	}
	return inspect.Config.Tty
}

type frameReader struct {
	reader    *bufio.Reader
	tty       bool
	stdoutBuf strings.Builder
	stderrBuf strings.Builder
}

type frameLine struct {
	stream byte
	text   string
}

func popLine(buf *strings.Builder) (string, bool) {
	text := buf.String()
	idx := strings.IndexByte(text, '\n')
	if idx < 0 {
		return "", false
	}
	line := text[:idx]
	buf.Reset()
	buf.WriteString(text[idx+1:])
	return strings.TrimRight(line, "\r"), true
}

func (fr *frameReader) pop() (frameLine, bool) {
	if line, ok := popLine(&fr.stdoutBuf); ok {
		return frameLine{stream: 1, text: line}, true
	}
	if line, ok := popLine(&fr.stderrBuf); ok {
		return frameLine{stream: 2, text: line}, true
	}
	return frameLine{}, false
}

func (fr *frameReader) fill() (byte, error) {
	if fr.tty {
		chunk := make([]byte, 4096)
		n, err := fr.reader.Read(chunk)
		if n > 0 {
			fr.stdoutBuf.Write(chunk[:n])
		}
		return 1, err
	}
	header := make([]byte, 8)
	if _, err := io.ReadFull(fr.reader, header); err != nil {
		return 0, err
	}
	stream := header[0]
	size := binary.BigEndian.Uint32(header[4:8])
	if size > 1<<20 {
		return 0, io.ErrUnexpectedEOF
	}
	payload := make([]byte, size)
	if _, err := io.ReadFull(fr.reader, payload); err != nil {
		return 0, err
	}
	if stream == 2 {
		fr.stderrBuf.Write(payload)
	} else {
		fr.stdoutBuf.Write(payload)
	}
	return stream, nil
}

func (fr *frameReader) readLine() (byte, string, error) {
	for {
		if line, ok := fr.pop(); ok {
			return line.stream, line.text, nil
		}
		if _, err := fr.fill(); err != nil {
			if text := strings.TrimRight(fr.stdoutBuf.String(), "\r\n"); text != "" {
				fr.stdoutBuf.Reset()
				return 1, text, nil
			}
			if text := strings.TrimRight(fr.stderrBuf.String(), "\r\n"); text != "" {
				fr.stderrBuf.Reset()
				return 2, text, nil
			}
			return 0, "", err
		}
	}
}

func (c *LogsCollector) streamContainer(ctx context.Context, container docker.Container, out chan<- model.Item) {
	tty := c.inspectTty(ctx, container.ID)
	since := time.Now().UTC()
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		since = c.streamOnce(ctx, container, tty, since, out)
		select {
		case <-ctx.Done():
			return
		default:
		}
		since = since.Add(time.Nanosecond)
		time.Sleep(5 * time.Second)
	}
}

func (c *LogsCollector) streamOnce(ctx context.Context, container docker.Container, tty bool, since time.Time, out chan<- model.Item) time.Time {
	query := url.Values{}
	query.Set("stdout", "1")
	query.Set("stderr", "1")
	query.Set("follow", "1")
	query.Set("timestamps", "1")
	query.Set("since", since.UTC().Format(time.RFC3339Nano))
	resp, err := c.client.DoRequest(ctx, "/containers/"+container.ID+"/logs", query)
	if err != nil {
		return since
	}
	defer resp.Body.Close()
	fr := &frameReader{reader: bufio.NewReaderSize(resp.Body, 64*1024), tty: tty}
	name := container.Name()
	lastTs := since
	for {
		stream, line, err := fr.readLine()
		if err != nil {
			return lastTs
		}
		ts, message := parseTimestampLine(line)
		if strings.TrimSpace(message) == "" {
			continue
		}
		if ts.After(lastTs) {
			lastTs = ts
		}
		if c.filter.messageExcluded(message) {
			continue
		}
		streamName := "stdout"
		severity := "info"
		if stream == 2 {
			streamName = "stderr"
			severity = "error"
		}
		entry := model.LogEntry{
			EventID:   logEventID(c.host, container.ID, ts.Format(time.RFC3339Nano), message),
			Ts:        ts,
			Source:    "docker",
			Host:      c.host,
			Container: name,
			Stream:    streamName,
			Severity:  severity,
			Message:   message,
		}
		select {
		case out <- entry:
		case <-ctx.Done():
			return lastTs
		}
	}
}

func (c *LogsCollector) reconcile(ctx context.Context, out chan<- model.Item) {
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	var containers []docker.Container
	query := url.Values{}
	query.Set("filters", `{"status":["running"]}`)
	err := c.client.GetJSON(reqCtx, "/containers/json", query, &containers)
	cancel()
	if err != nil {
		return
	}
	desired := map[string]docker.Container{}
	for _, container := range containers {
		name := container.Name()
		if c.filter.containerIncluded(name) {
			desired[container.ID] = container
		}
	}
	c.mu.Lock()
	for key, stream := range c.streams {
		if _, ok := desired[key]; !ok {
			stream.cancel()
			delete(c.streams, key)
		}
	}
	for key, container := range desired {
		if _, exists := c.streams[key]; exists || len(c.streams) >= c.maxStreams {
			continue
		}
		streamCtx, cancelStream := context.WithCancel(ctx)
		c.streams[key] = &logStream{cancel: cancelStream}
		go c.streamContainer(streamCtx, container, out)
	}
	c.mu.Unlock()
}

func (c *LogsCollector) Start(ctx context.Context, out chan<- model.Item) error {
	go func() {
		for {
			c.reconcile(ctx, out)
			select {
			case <-ctx.Done():
				return
			case <-time.After(logReconcileInterval):
			}
		}
	}()
	return nil
}
