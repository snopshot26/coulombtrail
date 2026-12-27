//go:build js && wasm

// The browser worker and the native CLI share the same two-pass analyzer.
package main

import (
	"encoding/json"
	"syscall/js"

	ct "github.com/snopshot26/coulombtrail"
)

func compare(_ js.Value, args []js.Value) any {
	var captures [2][]byte
	for i := range captures {
		data := args[i]
		captures[i] = make([]byte, data.Length())
		js.CopyBytesToGo(captures[i], data)
	}
	var opts ct.Options
	if args[2].Type() == js.TypeNumber {
		budget := args[2].Float()
		opts.BudgetUA = &budget
	}
	report, err := ct.CompareBytes(captures[0], captures[1], opts)
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	if len(args) >= 5 {
		report.Before.Name = args[3].String()
		report.After.Name = args[4].String()
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	return map[string]any{"report": string(encoded)}
}

func main() {
	js.Global().Set("compareCaptures", js.FuncOf(compare))
	select {}
}
