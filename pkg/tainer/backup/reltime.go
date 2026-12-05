package backup

import (
	"fmt"
	"time"
)

// RelativeTime renders an RFC 3339 timestamp as "3 hours ago".
func RelativeTime(stamp string, now time.Time) string {
	t, err := time.Parse(time.RFC3339, stamp)
	if err != nil {
		return "at an unknown time"
	}
	ago := now.Sub(t)
	unit := func(n int, name string) string {
		if n == 1 {
			return fmt.Sprintf("1 %s ago", name)
		}
		return fmt.Sprintf("%d %ss ago", n, name)
	}
	switch {
	case ago < time.Minute:
		return "just now"
	case ago < time.Hour:
		return unit(int(ago/time.Minute), "minute")
	case ago < 24*time.Hour:
		return unit(int(ago/time.Hour), "hour")
	default:
		return unit(int(ago/(24*time.Hour)), "day")
	}
}
