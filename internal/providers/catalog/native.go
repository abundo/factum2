package catalog

import (
	"fmt"
	"strconv"
	"strings"
)

// NativeInstantQuery builds PromQL against native factum_* series labeled by
// Factum uint resource_id (stringified at the label boundary).
func NativeInstantQuery(metric string, resourceID uint, rateWindow string) (alias string, query string, err error) {
	metric = strings.TrimSpace(metric)
	if resourceID == 0 {
		return "", "", fmt.Errorf("catalog: resource_id is required for native metrics")
	}
	if rateWindow == "" {
		rateWindow = "5m"
	}
	rid := strconv.FormatUint(uint64(resourceID), 10)
	matcher := `resource_id=` + quoteLabel(rid)
	switch metric {
	case MetricInterfaceTxBps, "tx_bps", "ifHCOutOctets":
		return MetricInterfaceTxBps,
			fmt.Sprintf(`8 * rate(factum_interface_transmit_bytes_total{%s}[%s])`, matcher, rateWindow), nil
	case MetricInterfaceRxBps, "rx_bps", "ifHCInOctets":
		return MetricInterfaceRxBps,
			fmt.Sprintf(`8 * rate(factum_interface_receive_bytes_total{%s}[%s])`, matcher, rateWindow), nil
	case MetricInterfaceSpeed, "ifHighSpeed", "speed_bps":
		return MetricInterfaceSpeed,
			fmt.Sprintf(`factum_interface_speed_bits_per_second{%s}`, matcher), nil
	case MetricInterfaceOper, "ifOperStatus", "oper_up":
		return MetricInterfaceOper,
			fmt.Sprintf(`factum_interface_oper_up{%s}`, matcher), nil
	default:
		return "", "", fmt.Errorf("catalog: unknown metric %q", metric)
	}
}
