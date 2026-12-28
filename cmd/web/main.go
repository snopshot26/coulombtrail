//go:build js && wasm

package main

import (
	"encoding/json"
	"errors"
	"io"
	"syscall/js"

	ct "github.com/snopshot26/coulombtrail"
)

// Each source supplies read(offset, length), executed synchronously in a Web
// Worker. Never retain a browser buffer after copying the current chunk.
type capture struct {
	source       js.Value
	size, offset int64
	chunk        []byte
}

func (c *capture) Seek(offset int64, whence int) (int64, error) {
	if whence != io.SeekStart || offset != 0 {
		return c.offset, errors.New("only rewind is supported")
	}
	c.chunk = nil
	c.offset = 0
	return 0, nil
}

func (c *capture) Read(p []byte) (int, error) {
	if c.offset == c.size {
		return 0, io.EOF
	}
	if len(p) == 0 {
		return 0, nil
	}
	if len(c.chunk) == 0 {
		size := min(c.size-c.offset, 512*1024)
		block := c.source.Call("read", float64(c.offset), int(size))
		if block.Type() != js.TypeObject || block.Length() != int(size) {
			return 0, io.ErrUnexpectedEOF
		}
		c.chunk = make([]byte, size)
		js.CopyBytesToGo(c.chunk, block)
	}
	n := copy(p, c.chunk)
	c.chunk = c.chunk[n:]
	c.offset += int64(n)
	return n, nil
}

func compare(_ js.Value, args []js.Value) any {
	var captures [2]capture
	for i := range captures {
		captures[i] = capture{source: args[i], size: int64(args[i].Get("size").Float())}
	}
	var opts ct.Options
	if args[2].Type() == js.TypeNumber {
		budget := args[2].Float()
		opts.BudgetUA = &budget
	}
	if len(args) > 3 && args[3].Type() == js.TypeString {
		opts.Marker = args[3].String()
	}
	if len(args) > 4 && args[4].Type() == js.TypeNumber {
		budget := args[4].Float()
		opts.BudgetUC = &budget
	}
	if len(args) > 5 && args[5].Type() == js.TypeBoolean {
		opts.GroupByAmplitude = args[5].Bool()
	}
	if len(args) > 6 && args[6].Type() == js.TypeObject {
		checks := args[6]
		if n := checks.Get("expect_operations"); n.Type() == js.TypeNumber {
			opts.ExpectOperations = n.Int()
		}
		if lower := checks.Get("min_operation_us"); lower.Type() == js.TypeNumber {
			opts.MinOperationUS = lower.Float()
		}
		if upper := checks.Get("max_operation_us"); upper.Type() == js.TypeNumber {
			opts.MaxOperationUS = upper.Float()
		}
	}
	if len(args) > 7 && args[7].Type() == js.TypeBoolean {
		opts.Keysight = args[7].Bool()
	}
	report, err := ct.CompareStreams(&captures[0], &captures[1], args[0].Get("name").String(), args[1].Get("name").String(), opts)
	if err != nil {
		return map[string]any{"error": err.Error()}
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
