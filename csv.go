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

// normalize operates on disposable scanner or CSV field buffers. The digest
// already includes the original bytes, including any decimal commas.
func (c columns) normalize(s []byte) []byte {
	s = bytes.TrimSpace(s)
	if c.sep != ',' {
		for i, b := range s {
			if b == ',' {
				s[i] = '.'
			}
		}
	}
	return s
}

// For short unsigned decimals both the integer digits and the divisor fit
// exactly in float64. A single division rounds once, as in ParseFloat.
// Delegate signs, exponents, long decimals and invalid syntax to strconv.
func number(s []byte, scale float64) (float64, error) {
	if len(s) > 0 && len(s) <= 15 && s[0] >= '0' && s[0] <= '9' {
		var digits int64
		divisor := int64(1)
		point := false
		for _, b := range s {
			if b == '.' && !point {
				point = true
				continue
			}
			if b < '0' || b > '9' {
				return parseNumber(s, scale)
			}
			digits = digits*10 + int64(b-'0')
			if point {
				divisor *= 10
			}
		}
		return float64(digits) / float64(divisor) * scale, nil
	}
	return parseNumber(s, scale)
}

func parseNumber(s []byte, scale float64) (float64, error) {
	n, err := strconv.ParseFloat(string(s), 64)
	n *= scale
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || bytes.ContainsAny(s, "_xX") {
		return 0, fmt.Errorf("invalid numeric value %.48q", s)
	}
	return n, nil
}

// Keep the source decimal for marker edge comparisons. Absolute timestamps
// can lose significant fractional digits when rounded to float64.
type timestamp struct {
	value, scale float64
	text         []byte // valid only until the next Scan
}

func (c columns) parse(line []byte) (timestamp, float64, bool, error) {
	var a, b, bit []byte
	if bytes.IndexByte(line, '"') != -1 {
		fields, err := splitRecord(line, c.sep)
		if err != nil {
			return timestamp{}, 0, false, err
		}
		if len(fields) != c.count {
			return timestamp{}, 0, false, csv.ErrFieldCount
		}
		a, b = []byte(fields[c.time]), []byte(fields[c.current])
		if c.marker >= 0 {
			bit = []byte(fields[c.marker])
		}
	} else {
		// Avoid allocating an array of all digital channels for every sample.
		start, i := 0, 0
		for end := 0; end <= len(line); end++ {
			if end < len(line) && line[end] != c.sep {
				continue
			}
			field := line[start:end]
			if i == c.time {
				a = field
			}
			if i == c.current {
				b = field
			}
			if i == c.marker {
				bit = field
			}
			start = end + 1
			i++
		}
		if i != c.count {
			return timestamp{}, 0, false, csv.ErrFieldCount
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
		bit = bytes.TrimSpace(bit)
		if len(bit) != 1 || (bit[0] != '0' && bit[0] != '1') {
			return timestamp{}, 0, false, fmt.Errorf("marker column %d: expected 0 or 1, got %.48q", c.marker+1, bit)
		}
	}
	return timestamp{t, c.timeScale, a}, u, len(bit) == 1 && bit[0] == '1', nil
}

// These exports have no unit labels. Require explicit confirmation via
// Options.Keysight and match the observed single-channel layout exactly.
func keysightHeader(s *bufio.Scanner) (float64, error) {
	var period float64
	for row := 1; row <= 4; row++ {
		if !s.Scan() || s.Err() != nil {
			if err := s.Err(); err != nil {
				return 0, fmt.Errorf("line %d: %w", row, err)
			}
			return 0, fmt.Errorf("line %d: incomplete Keysight 14585A header", row)
		}
		line := strings.TrimSpace(s.Text())
		switch row {
		case 1:
			if strings.TrimPrefix(line, "\ufeff") != "14585A Exported Waveform" {
				return 0, errors.New("line 1: expected 14585A Exported Waveform")
			}
		case 2:
			value, ok := strings.CutPrefix(line, "Sampling Period:")
			n, err := number([]byte(strings.TrimSpace(value)), 1)
			if !ok || err != nil || n <= 0 {
				return 0, errors.New("line 2: expected positive finite Sampling Period in seconds")
			}
			period = n
		case 3:
			if date, ok := strings.CutPrefix(line, "Date:"); !ok || strings.TrimSpace(date) == "" {
				return 0, errors.New("line 3: expected Date metadata")
			}
		case 4:
			if line != "Time,File1 Instrument A Channel 2 Current Avg" {
				return 0, errors.New("line 4: expected only Time and File1 Instrument A Channel 2 Current Avg")
			}
		}
	}
	return period, nil
}

// The digest covers the original bytes before decoding or normalization.
type scanResult struct {
	digest                  []byte
	timeScale, currentScale float64
}

// scan presents elapsed seconds, microamps, preceding interval in seconds, marker level and source timestamp.
// Subtract raw timestamps before scaling so equal ticks have equal weights
// even late in the recording.
func scan(f io.ReadSeeker, opts Options, visit func(float64, float64, float64, bool, timestamp) error) (scanResult, error) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return scanResult{}, err
	}
	digest := sha256.New()
	s := bufio.NewScanner(io.TeeReader(f, digest))
	var c columns
	var origin, prev, prevRaw float64
	var row, n int
	var period float64
	if opts.Keysight {
		var err error
		period, err = keysightHeader(s)
		if err != nil {
			return scanResult{}, err
		}
		row = 4
		c = columns{sep: ',', count: 2, time: 0, current: 1, marker: -1, timeScale: 1, currentScale: 1e6}
	}
	// Scanner can return a final partial token after a read error, including
	// cancellation. Never parse or publish that token, even if it looks
	// complete. At ordinary EOF, Err is nil for a last row without a newline.
	for s.Scan() && s.Err() == nil {
		row++
		line := s.Bytes()
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		if c.count == 0 {
			var err error
			c, err = header(line, opts.Marker)
			if err != nil {
				return scanResult{}, fmt.Errorf("line %d: %w", row, err)
			}
			continue
		}
		raw, u, high, err := c.parse(line)
		if err != nil {
			return scanResult{}, fmt.Errorf("line %d: %w", row, err)
		}
		t := raw.value
		if n == 0 {
			origin, prevRaw = t, t
		}
		interval := (t - prevRaw) * c.timeScale
		prevRaw = t
		t = (t - origin) * c.timeScale
		if n > 0 && t <= prev {
			return scanResult{}, fmt.Errorf("line %d: timestamps must increase strictly; check export precision", row)
		}
		if period > 0 && n > 0 && (interval < period-period*1e-6 || interval > period+period*1e-6) {
			return scanResult{}, fmt.Errorf("line %d: interval %g s disagrees with Sampling Period %g s", row, interval, period)
		}
		if t > 1e9 {
			return scanResult{}, fmt.Errorf("line %d: duration exceeds 1e9 seconds", row)
		}
		if err := visit(t, u, interval, high, raw); err != nil {
			return scanResult{}, fmt.Errorf("line %d: %w", row, err)
		}
		n++
		prev = t
	}
	if err := s.Err(); err != nil {
		return scanResult{}, fmt.Errorf("line %d: %w", row+1, err)
	}
	if n < 2 {
		return scanResult{}, errors.New("need a header and at least two samples")
	}
	return scanResult{digest.Sum(nil), c.timeScale, c.currentScale}, nil
}
