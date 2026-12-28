package coulombtrail

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"unicode"
)

type columns struct {
	sep                          byte
	count, time, current, marker int
	timeScale, currentScale      float64
}

func splitRecord(line []byte, sep byte) ([]string, error) {
	r := csv.NewReader(bytes.NewReader(line))
	r.Comma = rune(sep)
	// A tab is itself whitespace. Trimming it would shift subsequent columns
	// left whenever a TSV field is empty, including in the header.
	r.TrimLeadingSpace = sep != '\t'
	return r.Read()
}

func header(line []byte, marker string) (columns, error) {
	line = bytes.TrimPrefix(line, []byte("\xef\xbb\xbf"))
	for _, sep := range []byte{',', ';', '\t'} {
		fields, err := splitRecord(line, sep)
		if err != nil || len(fields) < 2 {
			continue
		}
		c := columns{sep: sep, count: len(fields), time: -1, current: -1, marker: -1}
		for i, field := range fields {
			s := strings.Map(func(r rune) rune {
				switch {
				case unicode.IsSpace(r), strings.ContainsRune("_()[]", r):
					return -1
				case r == 'µ' || r == 'μ':
					return 'u'
				}
				return r
			}, field)
			// SI prefixes are case sensitive. In particular MA is not mA.
			if strings.Contains(s, "MA") || strings.HasSuffix(s, "Ms") {
				continue
			}
			s = strings.ToLower(s)
			for _, prefix := range []string{"timestamp", "time", "current"} {
				unit, ok := strings.CutPrefix(s, prefix)
				if !ok {
					continue
				}
				if prefix == "current" {
					scale := map[string]float64{"a": 1e6, "ma": 1e3, "ua": 1, "na": 1e-3}[unit]
					if scale == 0 {
						continue
					}
					if c.current != -1 {
						return c, errors.New("ambiguous current columns")
					}
					c.current, c.currentScale = i, scale
				} else {
					scale := map[string]float64{"s": 1, "ms": 1e-3, "us": 1e-6, "ns": 1e-9}[unit]
					if scale == 0 {
						continue
					}
					if c.time != -1 {
						return c, errors.New("ambiguous time columns")
					}
					c.time, c.timeScale = i, scale
				}
				break
			}
		}
		if c.time >= 0 && c.current >= 0 {
			if marker != "" {
				for i, name := range fields {
					if strings.TrimSpace(name) != marker {
						continue
					}
					if i == c.time || i == c.current {
						return c, fmt.Errorf("marker %q must be separate from time and current", marker)
					}
					if c.marker >= 0 {
						return c, fmt.Errorf("ambiguous marker column %q", marker)
					}
					c.marker = i
				}
				if c.marker < 0 {
					return c, fmt.Errorf("missing marker column %q", marker)
				}
			}
			return c, nil
		}
	}
	return columns{}, errors.New("expected Time or Timestamp with s/ms/us/ns and Current with A/mA/uA/nA, e.g. Timestamp(ms),Current(µA)")
}

func (c columns) normalize(s string) string {
	s = strings.TrimSpace(s)
	if c.sep != ',' {
		s = strings.ReplaceAll(s, ",", ".")
	}
	return s
}

func number(s string, scale float64) (float64, error) {
	n, err := strconv.ParseFloat(s, 64)
	n *= scale
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || strings.ContainsAny(s, "_xX") {
		return 0, fmt.Errorf("invalid numeric value %.48q", s)
	}
	return n, nil
}

// Keep the source decimal for marker edge comparisons. Absolute timestamps
// can lose significant fractional digits when rounded to float64.
type timestamp struct {
	value, scale float64
	text         string
}

func (c columns) parse(line []byte) (timestamp, float64, bool, error) {
	var a, b, bit string
	if bytes.IndexByte(line, '"') != -1 {
		fields, err := splitRecord(line, c.sep)
		if err != nil {
			return timestamp{}, 0, false, err
		}
		if len(fields) != c.count {
			return timestamp{}, 0, false, csv.ErrFieldCount
		}
		a, b = fields[c.time], fields[c.current]
		if c.marker >= 0 {
			bit = fields[c.marker]
		}
	} else {
		// Avoid allocating an array of all digital channels for every sample.
		for i := 0; i < c.count; i++ {
			field, rest, more := bytes.Cut(line, []byte{c.sep})
			if more != (i+1 < c.count) {
				return timestamp{}, 0, false, csv.ErrFieldCount
			}
			if i == c.time {
				a = string(field)
			}
			if i == c.current {
				b = string(field)
			}
			if i == c.marker {
				bit = string(field)
			}
			line = rest
		}
	}
	a = c.normalize(a)
	t, err := number(a, 1)
	if err != nil {
		return timestamp{}, 0, false, fmt.Errorf("time: %w", err)
	}
	u, err := number(c.normalize(b), c.currentScale)
	if err != nil {
		return timestamp{}, 0, false, fmt.Errorf("current: %w", err)
	}
	if math.Abs(u) > 1e12 {
		return timestamp{}, 0, false, errors.New("current exceeds supported magnitude (1 MA)")
	}
	if c.marker >= 0 {
		bit = strings.TrimSpace(bit)
		if bit != "0" && bit != "1" {
			return timestamp{}, 0, false, fmt.Errorf("marker column %d: expected 0 or 1, got %.48q", c.marker+1, bit)
		}
	}
	return timestamp{t, c.timeScale, a}, u, bit == "1", nil
}

// scan presents elapsed seconds, microamps, preceding interval in seconds, marker level and source timestamp.
// Subtract raw timestamps before scaling so equal ticks have equal weights
// even late in the recording.
func scan(f io.ReadSeeker, marker string, visit func(float64, float64, float64, bool, timestamp) error) ([]byte, error) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	digest := sha256.New()
	s := bufio.NewScanner(io.TeeReader(f, digest))
	var c columns
	var origin, prev, prevRaw float64
	var row, n int
	for s.Scan() {
		row++
		line := s.Bytes()
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		if c.count == 0 {
			var err error
			c, err = header(line, marker)
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", row, err)
			}
			continue
		}
		raw, u, high, err := c.parse(line)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", row, err)
		}
		t := raw.value
		if n == 0 {
			origin, prevRaw = t, t
		}
		interval := (t - prevRaw) * c.timeScale
		prevRaw = t
		t = (t - origin) * c.timeScale
		if n > 0 && t <= prev {
			return nil, fmt.Errorf("line %d: timestamps must increase strictly; check export precision", row)
		}
		if t > 1e9 {
			return nil, fmt.Errorf("line %d: duration exceeds 1e9 seconds", row)
		}
		if err := visit(t, u, interval, high, raw); err != nil {
			return nil, fmt.Errorf("line %d: %w", row, err)
		}
		n++
		prev = t
	}
	if err := s.Err(); err != nil {
		return nil, fmt.Errorf("line %d: %w", row+1, err)
	}
	if n < 2 {
		return nil, errors.New("need a header and at least two samples")
	}
	return digest.Sum(nil), nil
}
