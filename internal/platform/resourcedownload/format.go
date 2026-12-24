package resourcedownload

import "fmt"

// FormatBytes is n as a person reads a size: "14.8 GB", "512 MB", "900 KB".
// Units are powers of 1,024, named as the portal names them.
func FormatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d bytes", n)
	}
	// From wholeFrom on a size is written without a decimal.
	const wholeFrom = 100
	units := []string{"KB", "MB", "GB", "TB"}
	v := float64(n) / unit
	i := 0
	for v >= unit && i < len(units)-1 {
		v /= unit
		i++
	}
	if v >= wholeFrom || v == float64(int64(v)) {
		return fmt.Sprintf("%.0f %s", v, units[i])
	}
	return fmt.Sprintf("%.1f %s", v, units[i])
}
