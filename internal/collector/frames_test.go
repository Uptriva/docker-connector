package collector

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
	"time"
)

func frame(stream byte, payload string) []byte {
	header := make([]byte, 8)
	header[0] = stream
	binary.BigEndian.PutUint32(header[4:8], uint32(len(payload)))
	return append(header, []byte(payload)...)
}

func newFrameReader(data []byte, tty bool) *frameReader {
	return &frameReader{reader: bufio.NewReader(bytes.NewReader(data)), tty: tty}
}

func TestParseTimestampLine(t *testing.T) {
	ts, msg := parseTimestampLine("2026-01-15T10:30:00.123456789Z hello world")
	if msg != "hello world" {
		t.Errorf("message = %q", msg)
	}
	if ts.Format("2006-01-02") != "2026-01-15" {
		t.Errorf("ts = %v", ts)
	}
	_, msg2 := parseTimestampLine("no timestamp here")
	if msg2 != "no timestamp here" {
		t.Errorf("plain line mangled: %q", msg2)
	}
	before := time.Now()
	_, _ = parseTimestampLine("notimestamp")
	if time.Since(before) > time.Second {
		t.Error("fallback timestamp should be now")
	}
}

func TestLogEventIDDeterministic(t *testing.T) {
	a := logEventID("container", "stream", "line")
	b := logEventID("container", "stream", "line")
	c := logEventID("container", "stream", "other")
	if a != b {
		t.Error("same input must give same id (dedupe key)")
	}
	if a == c {
		t.Error("different input must give different id")
	}
	if len(a) != 32 {
		t.Errorf("id length = %d, want 32 hex chars of 16 bytes", len(a))
	}
}

func TestFrameReaderStdoutLine(t *testing.T) {
	data := frame(1, "hello\n")
	fr := newFrameReader(data, false)
	stream, text, err := fr.readLine()
	if err != nil {
		t.Fatal(err)
	}
	if stream != 1 || text != "hello" {
		t.Errorf("got stream=%d text=%q, want 1/hello", stream, text)
	}
}

func TestFrameReaderStderrLine(t *testing.T) {
	data := frame(2, "error happened\n")
	fr := newFrameReader(data, false)
	stream, text, err := fr.readLine()
	if err != nil {
		t.Fatal(err)
	}
	if stream != 2 || text != "error happened" {
		t.Errorf("got stream=%d text=%q", stream, text)
	}
}

func TestFrameReaderSplitLine(t *testing.T) {
	data := append(frame(1, "hel"), frame(1, "lo world\n")...)
	fr := newFrameReader(data, false)
	_, text, err := fr.readLine()
	if err != nil {
		t.Fatal(err)
	}
	if text != "hello world" {
		t.Errorf("split frame reassembly = %q, want 'hello world'", text)
	}
}

func TestFrameReaderPartialLineAtEOF(t *testing.T) {
	data := frame(1, "incomplete without newline")
	fr := newFrameReader(data, false)
	_, text, err := fr.readLine()
	if err != nil {
		t.Fatal(err)
	}
	if text != "incomplete without newline" {
		t.Errorf("trailing partial line = %q", text)
	}
}

func TestFrameReaderTTY(t *testing.T) {
	fr := newFrameReader([]byte("raw tty output\n"), true)
	stream, text, err := fr.readLine()
	if err != nil {
		t.Fatal(err)
	}
	if stream != 1 || text != "raw tty output" {
		t.Errorf("tty got stream=%d text=%q", stream, text)
	}
}

func TestFrameReaderMixedStreams(t *testing.T) {
	var data []byte
	data = append(data, frame(1, "out1\n")...)
	data = append(data, frame(2, "err1\n")...)
	data = append(data, frame(1, "out2\n")...)
	fr := newFrameReader(data, false)
	var results []string
	for {
		stream, text, err := fr.readLine()
		if err != nil {
			break
		}
		results = append(results, string(rune('0'+stream))+":"+text)
	}
	joined := strings.Join(results, ",")
	if !strings.Contains(joined, "1:out1") || !strings.Contains(joined, "2:err1") || !strings.Contains(joined, "1:out2") {
		t.Errorf("mixed stream parsing wrong: %s", joined)
	}
	if len(results) != 3 {
		t.Errorf("got %d lines, want 3", len(results))
	}
}

func TestFrameReaderCRLFStripped(t *testing.T) {
	data := frame(1, "windows line\r\n")
	fr := newFrameReader(data, false)
	_, text, err := fr.readLine()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text, "\r") {
		t.Errorf("CR not stripped: %q", text)
	}
}
