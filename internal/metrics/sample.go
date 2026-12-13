// Package metrics defines native time-series samples and VictoriaMetrics I/O.
package metrics

import (
	"strconv"
	"time"
)

// Metric names for the native IF-MIB path (RFC §8.1).
const (
	MetricReceiveBytesTotal  = "factum_interface_receive_bytes_total"
	MetricTransmitBytesTotal = "factum_interface_transmit_bytes_total"
	MetricSpeedBitsPerSecond = "factum_interface_speed_bits_per_second"
	MetricOperUp             = "factum_interface_oper_up"
	MetricReceiveErrorsTotal = "factum_interface_receive_errors_total"
	MetricSelfPollSeconds    = "factum_monitor_poll_duration_seconds"
	MetricSelfPollErrors     = "factum_monitor_poll_errors_total"
	MetricSelfSeriesDropped  = "factum_monitor_series_dropped_total"
	MetricProbeDurationSeconds = "factum_probe_duration_seconds"
	MetricProbeOK              = "factum_probe_ok"
)

// Sample is one labeled observation written to VM or queried for maps.
type Sample struct {
	Name      string
	Labels    map[string]string
	Value     float64
	Timestamp time.Time
}

// ResourceLabel returns the Factum uint resource_id label value.
func ResourceLabel(id uint) string {
	return strconv.FormatUint(uint64(id), 10)
}
