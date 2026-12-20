package app

import (
	"fmt"
	"time"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/text"
)

// FirstOf picks the first value that is not empty. It returns "" when all are.
func FirstOf(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// Dash fills an empty table cell with "-".
func Dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// Age shortens the time from since to now to one unit, the largest that fits:
// 5m, 3h, or 18d. A zero time gives "-".
func Age(since, now time.Time) string {
	if since.IsZero() {
		return "-"
	}
	d := now.Sub(since)
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

// CheckPort rejects a value outside 1 to 65535. flag names the flag in the
// message.
func CheckPort(flag string, p int) error {
	if p < 1 || p > 65535 {
		return fmt.Errorf("%s needs a port from 1 to 65535", flag)
	}
	return nil
}

// JoinDots joins the non-empty values with a middle dot, for one-line text.
func JoinDots(values ...string) string { return text.Join(" · ", values...) }
