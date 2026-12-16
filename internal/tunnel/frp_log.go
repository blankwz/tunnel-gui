package tunnel

import (
	"bytes"
	"regexp"
	"strings"
	"sync"

	frplog "github.com/fatedier/frp/pkg/util/log"
	goliblog "github.com/fatedier/golib/log"
)

var ansiEscapeRegex = regexp.MustCompile(`\x1b\[[0-9;]*m`)

type logSinkFunc func(line string)

type frpLogDispatcher struct {
	mu      sync.RWMutex
	nextID  uint64
	sinks   map[uint64]logSinkFunc
	partial bytes.Buffer
}

var (
	globalDispatcherOnce sync.Once
	globalDispatcher     = &frpLogDispatcher{
		sinks: make(map[uint64]logSinkFunc),
	}
)

func ensureFrpLoggerHooked() {
	globalDispatcherOnce.Do(func() {
		frplog.Logger = goliblog.New(
			goliblog.WithOutput(globalDispatcher),
			goliblog.WithLevel(goliblog.InfoLevel),
			goliblog.WithCaller(false),
		)
	})
}

func activeFrpLogSinkCount() int {
	globalDispatcher.mu.RLock()
	defer globalDispatcher.mu.RUnlock()
	return len(globalDispatcher.sinks)
}

func registerFrpLogSink(fn logSinkFunc) func() {
	ensureFrpLoggerHooked()
	globalDispatcher.mu.Lock()
	globalDispatcher.nextID++
	id := globalDispatcher.nextID
	globalDispatcher.sinks[id] = fn
	globalDispatcher.mu.Unlock()

	return func() {
		globalDispatcher.mu.Lock()
		delete(globalDispatcher.sinks, id)
		globalDispatcher.mu.Unlock()
	}
}

func (d *frpLogDispatcher) Write(p []byte) (int, error) {
	d.mu.Lock()
	_, _ = d.partial.Write(p)
	var lines []string
	for {
		data := d.partial.Bytes()
		idx := bytes.IndexByte(data, '\n')
		if idx < 0 {
			break
		}
		line := string(data[:idx])
		d.partial.Next(idx + 1)
		line = strings.TrimSpace(ansiEscapeRegex.ReplaceAllString(line, ""))
		if line != "" {
			lines = append(lines, line)
		}
	}
	sinks := make([]logSinkFunc, 0, len(d.sinks))
	for _, s := range d.sinks {
		sinks = append(sinks, s)
	}
	d.mu.Unlock()

	for _, line := range lines {
		for _, s := range sinks {
			s(line)
		}
	}
	return len(p), nil
}
