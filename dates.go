package larakit

import (
	"context"
	"time"

	"go.laravel.com/web"
)

// DateRange is the days that the dashboard shows. Days start at midnight UTC.
type DateRange struct {
	From time.Time
	// Until is the start of the day after the last one, so use < with it.
	Until time.Time
}

const day = 24 * time.Hour

// maxDays keeps a visitor from asking for endless work.
const maxDays = 3660

type datesKey struct{}

// Dates is the range that the visitor chose on the dashboard. Without a date filter it is
// the last 7 days.
func Dates(ctx context.Context) DateRange {
	if d, ok := ctx.Value(datesKey{}).(DateRange); ok {
		return d
	}
	return lastDays(7)
}

func lastDays(n int) DateRange {
	until := time.Now().UTC().Truncate(day).Add(day)
	return DateRange{From: until.Add(-time.Duration(n) * day), Until: until}
}

// Days is the start of each day in the range, oldest first.
func (d DateRange) Days() []time.Time {
	var days []time.Time
	for at := d.From; at.Before(d.Until); at = at.Add(day) {
		days = append(days, at)
	}
	return days
}

// Previous is the range of the same length just before this one.
func (d DateRange) Previous() DateRange {
	return DateRange{From: d.From.Add(-d.Until.Sub(d.From)), Until: d.From}
}

// chosen reads the range from a request, or says what is wrong with it.
func (p *Panel) chosen(r *web.Request) (DateRange, *web.Response) {
	q := r.URL.Query()
	first, last := q.Get("from"), q.Get("to")
	if p.Dates == 0 || (first == "" && last == "") {
		return lastDays(max(p.Dates, 1)), nil
	}
	from, err := time.Parse(time.DateOnly, first)
	if err != nil || from.Year() < 1970 {
		return DateRange{}, web.Invalid("from", "This is not a date.")
	}
	to, err := time.Parse(time.DateOnly, last)
	if err != nil || to.Year() < 1970 || to.Year() > 9000 {
		return DateRange{}, web.Invalid("to", "This is not a date.")
	}
	if to.Before(from) {
		return DateRange{}, web.Invalid("to", "The last day is before the first.")
	}
	d := DateRange{From: from, Until: to.Add(day)}
	if d.Until.Sub(d.From) > maxDays*day {
		return DateRange{}, web.Invalid("to", "This is more than 10 years.")
	}
	return d, nil
}
