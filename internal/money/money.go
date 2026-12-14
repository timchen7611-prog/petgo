package money

import (
	"database/sql/driver"
	"fmt"

	"github.com/shopspring/decimal"
)

// Money is a decimal amount. JSON is a number, not a string, matching Jackson BigDecimal.
type Money struct {
	v decimal.Decimal
}

func FromString(s string) (Money, error) {
	d, err := decimal.NewFromString(s)
	if err != nil {
		return Money{}, err
	}
	return Money{v: d}, nil
}

func Must(s string) Money {
	m, err := FromString(s)
	if err != nil {
		panic(err)
	}
	return m
}

func FromDecimal(d decimal.Decimal) Money { return Money{v: d} }

func Zero() Money { return Money{v: decimal.Zero} }

func (m Money) Decimal() decimal.Decimal { return m.v }

func (m Money) IsZero() bool { return m.v.IsZero() }

func (m Money) IsNegative() bool { return m.v.IsNegative() }

func (m Money) Cmp(o Money) int { return m.v.Cmp(o.v) }

func (m Money) Equal(o Money) bool { return m.v.Equal(o.v) }

func (m Money) LessThan(o Money) bool { return m.v.LessThan(o.v) }

func (m Money) GreaterThan(o Money) bool { return m.v.GreaterThan(o.v) }

func (m Money) Add(o Money) Money { return Money{v: m.v.Add(o.v)} }

func (m Money) Sub(o Money) Money { return Money{v: m.v.Sub(o.v)} }

func (m Money) MulRate(rate decimal.Decimal) Money {
	return Money{v: m.v.Mul(rate).Round(2)}
}

func (m Money) Round2() Money { return Money{v: m.v.Round(2)} }

func (m Money) MaxZero() Money {
	if m.v.IsNegative() {
		return Zero()
	}
	return m
}

func (m Money) StringFixed2() string { return m.v.StringFixed(2) }

func (m Money) MarshalJSON() ([]byte, error) {
	return []byte(m.v.StringFixed(2)), nil
}

func (m *Money) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		return fmt.Errorf("null money")
	}
	s := string(b)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		s = s[1 : len(s)-1]
	}
	d, err := decimal.NewFromString(s)
	if err != nil {
		return err
	}
	m.v = d
	return nil
}

func (m Money) Value() (driver.Value, error) {
	return m.v.StringFixed(2), nil
}

func (m *Money) Scan(value any) error {
	if m == nil {
		return fmt.Errorf("nil money")
	}
	switch v := value.(type) {
	case nil:
		m.v = decimal.Zero
		return nil
	case string:
		d, err := decimal.NewFromString(v)
		if err != nil {
			return err
		}
		m.v = d
		return nil
	case []byte:
		return m.Scan(string(v))
	case float64:
		m.v = decimal.NewFromFloat(v)
		return nil
	case int64:
		m.v = decimal.NewFromInt(v)
		return nil
	default:
		return fmt.Errorf("cannot scan money from %T", value)
	}
}
