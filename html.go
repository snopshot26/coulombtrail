package coulombtrail

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

//go:embed internal/report.html
var page string

// WriteHTML writes a standalone report with script-safe JSON.
func WriteHTML(w io.Writer, r *Report) error {
	const token = "__REPORT_JSON__"
	if strings.Count(page, token) != 1 {
		return fmt.Errorf("expected one report data placeholder")
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = io.WriteString(w, strings.Replace(page, token, string(b), 1))
	return err
}
