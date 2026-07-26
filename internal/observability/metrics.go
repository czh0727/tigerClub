// Package observability provides low-cardinality in-process service metrics.
package observability

import (
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type operationKey struct {
	kind      string
	operation string
	outcome   string
}

type operationValue struct {
	count       uint64
	durationSum time.Duration
}

type eventKey struct {
	kind  string
	event string
}

// Metrics stores bounded process-local counters used by the Prometheus endpoint.
type Metrics struct {
	service    string
	mu         sync.RWMutex
	operations map[operationKey]operationValue
	events     map[eventKey]uint64
	inflight   map[string]int64
}

// NewMetrics creates an empty metrics registry for one service process.
func NewMetrics(service string) *Metrics {
	return &Metrics{
		service:    service,
		operations: make(map[operationKey]operationValue),
		events:     make(map[eventKey]uint64),
		inflight:   make(map[string]int64),
	}
}

// ObserveOperation records a bounded operation result and duration.
func (m *Metrics) ObserveOperation(kind, operation, outcome string, duration time.Duration) {
	if m == nil {
		return
	}
	key := operationKey{
		kind:      sanitizeLabel(kind),
		operation: sanitizeLabel(operation),
		outcome:   sanitizeLabel(outcome),
	}
	m.mu.Lock()
	value := m.operations[key]
	value.count++
	value.durationSum += duration
	m.operations[key] = value
	m.mu.Unlock()
}

// IncrementEvent records a bounded internal event such as a cache hit or rate-limit trigger.
func (m *Metrics) IncrementEvent(kind, event string) {
	if m == nil {
		return
	}
	key := eventKey{kind: sanitizeLabel(kind), event: sanitizeLabel(event)}
	m.mu.Lock()
	m.events[key]++
	m.mu.Unlock()
}

// AddInflight adjusts a bounded in-flight gauge.
func (m *Metrics) AddInflight(kind string, delta int64) {
	if m == nil {
		return
	}
	kind = sanitizeLabel(kind)
	m.mu.Lock()
	m.inflight[kind] += delta
	m.mu.Unlock()
}

// WritePrometheus writes the registry using the Prometheus text exposition format.
func (m *Metrics) WritePrometheus(writer io.Writer, startedAt time.Time) {
	if m == nil {
		return
	}
	m.mu.RLock()
	operations := make(map[operationKey]operationValue, len(m.operations))
	for key, value := range m.operations {
		operations[key] = value
	}
	events := make(map[eventKey]uint64, len(m.events))
	for key, value := range m.events {
		events[key] = value
	}
	inflight := make(map[string]int64, len(m.inflight))
	for key, value := range m.inflight {
		inflight[key] = value
	}
	m.mu.RUnlock()

	service := escapeLabel(m.service)
	_, _ = fmt.Fprintf(writer, "# HELP tigerclub_service_up Service process liveness.\n")
	_, _ = fmt.Fprintf(writer, "# TYPE tigerclub_service_up gauge\n")
	_, _ = fmt.Fprintf(writer, "tigerclub_service_up{service=%q} 1\n", service)
	_, _ = fmt.Fprintf(writer, "# HELP tigerclub_service_uptime_seconds Service uptime in seconds.\n")
	_, _ = fmt.Fprintf(writer, "# TYPE tigerclub_service_uptime_seconds counter\n")
	_, _ = fmt.Fprintf(
		writer,
		"tigerclub_service_uptime_seconds{service=%q} %d\n",
		service,
		int64(time.Since(startedAt).Seconds()),
	)

	_, _ = fmt.Fprintln(writer, "# HELP tigerclub_operation_requests_total Completed bounded operations.")
	_, _ = fmt.Fprintln(writer, "# TYPE tigerclub_operation_requests_total counter")
	_, _ = fmt.Fprintln(writer, "# HELP tigerclub_operation_duration_seconds Operation duration.")
	_, _ = fmt.Fprintln(writer, "# TYPE tigerclub_operation_duration_seconds summary")
	operationKeys := make([]operationKey, 0, len(operations))
	for key := range operations {
		operationKeys = append(operationKeys, key)
	}
	sort.Slice(operationKeys, func(i, j int) bool {
		left := operationKeys[i].kind + "\x00" + operationKeys[i].operation + "\x00" + operationKeys[i].outcome
		right := operationKeys[j].kind + "\x00" + operationKeys[j].operation + "\x00" + operationKeys[j].outcome
		return left < right
	})
	for _, key := range operationKeys {
		value := operations[key]
		labels := fmt.Sprintf(
			"service=%q,kind=%q,operation=%q,outcome=%q",
			service,
			escapeLabel(key.kind),
			escapeLabel(key.operation),
			escapeLabel(key.outcome),
		)
		_, _ = fmt.Fprintf(writer, "tigerclub_operation_requests_total{%s} %d\n", labels, value.count)
		_, _ = fmt.Fprintf(
			writer,
			"tigerclub_operation_duration_seconds_sum{%s} %s\n",
			labels,
			strconv.FormatFloat(value.durationSum.Seconds(), 'f', 6, 64),
		)
		_, _ = fmt.Fprintf(writer, "tigerclub_operation_duration_seconds_count{%s} %d\n", labels, value.count)
	}

	_, _ = fmt.Fprintln(writer, "# HELP tigerclub_internal_events_total Bounded internal events.")
	_, _ = fmt.Fprintln(writer, "# TYPE tigerclub_internal_events_total counter")
	eventKeys := make([]eventKey, 0, len(events))
	for key := range events {
		eventKeys = append(eventKeys, key)
	}
	sort.Slice(eventKeys, func(i, j int) bool {
		return eventKeys[i].kind+"\x00"+eventKeys[i].event < eventKeys[j].kind+"\x00"+eventKeys[j].event
	})
	for _, key := range eventKeys {
		_, _ = fmt.Fprintf(
			writer,
			"tigerclub_internal_events_total{service=%q,kind=%q,event=%q} %d\n",
			service,
			escapeLabel(key.kind),
			escapeLabel(key.event),
			events[key],
		)
	}

	_, _ = fmt.Fprintln(writer, "# HELP tigerclub_inflight_operations Current in-flight bounded operations.")
	_, _ = fmt.Fprintln(writer, "# TYPE tigerclub_inflight_operations gauge")
	inflightKeys := make([]string, 0, len(inflight))
	for key := range inflight {
		inflightKeys = append(inflightKeys, key)
	}
	sort.Strings(inflightKeys)
	for _, key := range inflightKeys {
		_, _ = fmt.Fprintf(
			writer,
			"tigerclub_inflight_operations{service=%q,kind=%q} %d\n",
			service,
			escapeLabel(key),
			inflight[key],
		)
	}
}

func sanitizeLabel(value string) string {
	if value == "" {
		return "unknown"
	}
	var builder strings.Builder
	for _, character := range value {
		switch {
		case character >= 'a' && character <= 'z':
			builder.WriteRune(character)
		case character >= 'A' && character <= 'Z':
			builder.WriteRune(character + ('a' - 'A'))
		case character >= '0' && character <= '9':
			builder.WriteRune(character)
		case character == '_', character == '-', character == '.', character == '/':
			builder.WriteRune(character)
		default:
			builder.WriteByte('_')
		}
	}
	return builder.String()
}

func escapeLabel(value string) string {
	value = strings.ReplaceAll(value, "\\", "\\\\")
	value = strings.ReplaceAll(value, "\n", "\\n")
	return strings.ReplaceAll(value, "\"", "\\\"")
}
