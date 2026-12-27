package domain

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Cron is a parsed 5-field cron expression: minute hour day-of-month month
// day-of-week. Supported per field: "*", "*/n", "a", "a-b", "a-b/n", "a/n"
// and comma lists of those. Day-of-week accepts 0-7 (0 and 7 are Sunday).
// All times are UTC.
type Cron struct {
	expr                         string
	minute, hour, dom, month     map[int]bool
	dow                          map[int]bool
	domRestricted, dowRestricted bool
}

func (c *Cron) String() string { return c.expr }

func ParseCron(expr string) (*Cron, error) {
	fields := strings.Fields(strings.TrimSpace(expr))
	if len(fields) != 5 {
		return nil, fmt.Errorf("cron expression must have 5 fields (minute hour day month weekday), got %d", len(fields))
	}
	c := &Cron{expr: strings.Join(fields, " ")}
	var err error
	if c.minute, err = parseField(fields[0], 0, 59); err != nil {
		return nil, fmt.Errorf("minute field: %w", err)
	}
	if c.hour, err = parseField(fields[1], 0, 23); err != nil {
		return nil, fmt.Errorf("hour field: %w", err)
	}
	if c.dom, err = parseField(fields[2], 1, 31); err != nil {
		return nil, fmt.Errorf("day-of-month field: %w", err)
	}
	if c.month, err = parseField(fields[3], 1, 12); err != nil {
		return nil, fmt.Errorf("month field: %w", err)
	}
	if c.dow, err = parseField(fields[4], 0, 7); err != nil {
		return nil, fmt.Errorf("day-of-week field: %w", err)
	}
	if c.dow[7] { // 7 == Sunday == 0
		c.dow[0] = true
		delete(c.dow, 7)
	}
	c.domRestricted = fields[2] != "*"
	c.dowRestricted = fields[4] != "*"
	return c, nil
}

func parseField(field string, lo, hi int) (map[int]bool, error) {
	out := make(map[int]bool)
	for _, part := range strings.Split(field, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, fmt.Errorf("empty list item in %q", field)
		}
		base, step := part, 1
		if i := strings.Index(part, "/"); i >= 0 {
			base = part[:i]
			n, err := strconv.Atoi(part[i+1:])
			if err != nil || n < 1 {
				return nil, fmt.Errorf("invalid step in %q", part)
			}
			step = n
		}
		var start, end int
		switch {
		case base == "*":
			start, end = lo, hi
		case strings.Contains(base, "-"):
			bits := strings.SplitN(base, "-", 2)
			var err error
			if start, err = strconv.Atoi(bits[0]); err != nil {
				return nil, fmt.Errorf("invalid range %q", part)
			}
			if end, err = strconv.Atoi(bits[1]); err != nil {
				return nil, fmt.Errorf("invalid range %q", part)
			}
		default:
			v, err := strconv.Atoi(base)
			if err != nil {
				return nil, fmt.Errorf("invalid value %q", part)
			}
			start = v
			if step > 1 { // "a/n" means a..max step n
				end = hi
			} else {
				end = v
			}
		}
		if start < lo || end > hi || start > end {
			return nil, fmt.Errorf("value out of range %d-%d in %q", lo, hi, part)
		}
		for v := start; v <= end; v += step {
			out[v] = true
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("field %q matches nothing", field)
	}
	return out, nil
}

// Matches reports whether t (truncated to the minute, UTC) fires.
// Standard cron rule: when both day-of-month and day-of-week are
// restricted, a day matches if either matches.
func (c *Cron) Matches(t time.Time) bool {
	t = t.UTC()
	if !c.minute[t.Minute()] || !c.hour[t.Hour()] || !c.month[int(t.Month())] {
		return false
	}
	domOK := c.dom[t.Day()]
	dowOK := c.dow[int(t.Weekday())]
	if c.domRestricted && c.dowRestricted {
		return domOK || dowOK
	}
	return domOK && dowOK
}

// Next returns the first fire time strictly after from, at minute
// granularity. It scans minute by minute (worst case ~4 years for Feb 29,
// which is still only ~2M cheap checks) and returns the zero time if
// nothing matches within 5 years (e.g. "0 0 31 2 *").
func (c *Cron) Next(from time.Time) time.Time {
	t := from.UTC().Truncate(time.Minute).Add(time.Minute)
	limit := t.AddDate(5, 0, 0)
	for t.Before(limit) {
		// Cheap skips so sparse schedules don't scan every minute.
		if !c.month[int(t.Month())] {
			t = time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, time.UTC)
			continue
		}
		if c.Matches(t) {
			return t
		}
		t = t.Add(time.Minute)
	}
	return time.Time{}
}
