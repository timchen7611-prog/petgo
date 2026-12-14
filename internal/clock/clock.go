package clock

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"time"
)

var Shanghai = mustShanghai()

func mustShanghai() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		loc = time.FixedZone("CST", 8*60*60)
	}
	return loc
}

func Now() time.Time { return time.Now().In(Shanghai) }

func StartOfDay(t time.Time) time.Time {
	t = t.In(Shanghai)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, Shanghai)
}

func EndOfDay(t time.Time) time.Time {
	t = t.In(Shanghai)
	return time.Date(t.Year(), t.Month(), t.Day(), 23, 59, 59, 0, Shanghai)
}

func NextDay(t time.Time) time.Time {
	return StartOfDay(t).AddDate(0, 0, 1)
}

// WallTime is a timezone-naive timestamp serialized without an offset.
type WallTime struct {
	T time.Time
}

func At(t time.Time) WallTime {
	if t.IsZero() {
		return WallTime{}
	}
	return WallTime{T: t.In(Shanghai)}
}

func (w WallTime) IsZero() bool { return w.T.IsZero() }

func (w WallTime) Before(t time.Time) bool { return !w.T.IsZero() && w.T.Before(t) }

func (w WallTime) After(t time.Time) bool { return w.T.After(t) }

func (w WallTime) Add(d time.Duration) WallTime { return At(w.T.Add(d)) }

func (w WallTime) MarshalJSON() ([]byte, error) {
	if w.T.IsZero() {
		return []byte("null"), nil
	}
	return json.Marshal(w.T.In(Shanghai).Format("2006-01-02T15:04:05"))
}

func (w WallTime) Value() (driver.Value, error) {
	if w.T.IsZero() {
		return nil, nil
	}
	return w.T.In(Shanghai).Format("2006-01-02 15:04:05"), nil
}

func (w *WallTime) Scan(value any) error {
	if w == nil {
		return fmt.Errorf("nil wall time")
	}
	if value == nil {
		w.T = time.Time{}
		return nil
	}
	switch v := value.(type) {
	case time.Time:
		// Drivers often tag a naive timestamp with UTC or Local. Keep the clock numbers.
		w.T = time.Date(v.Year(), v.Month(), v.Day(), v.Hour(), v.Minute(), v.Second(), v.Nanosecond(), Shanghai)
		return nil
	case string:
		return w.parse(v)
	case []byte:
		return w.parse(string(v))
	default:
		return fmt.Errorf("cannot scan time from %T", value)
	}
}

func (w *WallTime) parse(s string) error {
	if s == "" {
		w.T = time.Time{}
		return nil
	}
	layouts := []string{
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05.000",
		"2006-01-02 15:04:05.999999999",
		time.RFC3339,
	}
	var last error
	for _, layout := range layouts {
		t, err := time.ParseInLocation(layout, s, Shanghai)
		if err == nil {
			w.T = t
			return nil
		}
		last = err
	}
	return last
}

func WallPtr(t time.Time) *WallTime {
	if t.IsZero() {
		return nil
	}
	w := At(t)
	return &w
}

// Date is a calendar day.
type Date struct {
	T time.Time
}

func Today() Date {
	n := Now()
	return Date{T: time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, Shanghai)}
}

func DateOf(t time.Time) Date {
	t = t.In(Shanghai)
	return Date{T: time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, Shanghai)}
}

func ParseDate(s string) (Date, error) {
	t, err := time.ParseInLocation("2006-01-02", s, Shanghai)
	if err != nil {
		return Date{}, err
	}
	return Date{T: t}, nil
}

func (d Date) IsZero() bool { return d.T.IsZero() }

func (d Date) After(o Date) bool { return d.T.After(o.T) }

func (d Date) AddDate(years, months, days int) Date {
	return DateOf(d.T.AddDate(years, months, days))
}

func (d Date) MarshalJSON() ([]byte, error) {
	if d.T.IsZero() {
		return []byte("null"), nil
	}
	return json.Marshal(d.T.In(Shanghai).Format("2006-01-02"))
}

func (d Date) Value() (driver.Value, error) {
	if d.T.IsZero() {
		return nil, nil
	}
	return d.T.In(Shanghai).Format("2006-01-02"), nil
}

func (d *Date) Scan(value any) error {
	if d == nil {
		return fmt.Errorf("nil date")
	}
	if value == nil {
		d.T = time.Time{}
		return nil
	}
	switch v := value.(type) {
	case time.Time:
		*d = Date{T: time.Date(v.Year(), v.Month(), v.Day(), 0, 0, 0, 0, Shanghai)}
		return nil
	case string:
		parsed, err := ParseDate(v)
		if err != nil {
			return err
		}
		*d = parsed
		return nil
	case []byte:
		return d.Scan(string(v))
	default:
		return fmt.Errorf("cannot scan date from %T", value)
	}
}

func DatePtr(d Date) *Date {
	if d.IsZero() {
		return nil
	}
	copy := d
	return &copy
}

// Age matches PetDtos.PetView.ageOf.
func Age(birthday Date, today Date) string {
	if birthday.IsZero() {
		return "未知"
	}
	years := today.T.Year() - birthday.T.Year()
	months := int(today.T.Month()) - int(birthday.T.Month())
	days := today.T.Day() - birthday.T.Day()
	if days < 0 {
		months--
	}
	if months < 0 {
		years--
		months += 12
	}
	if years > 0 {
		return fmt.Sprintf("%d岁", years)
	}
	if months > 0 {
		return fmt.Sprintf("%d个月", months)
	}
	return "1个月以下"
}
