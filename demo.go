package coulombtrail

import (
	"bufio"
	"fmt"
	"io"
)

// WriteDemo writes one deterministic ten-second synthetic capture. The new
// firmware adds one microcoulomb every half second to the existing workload.
func WriteDemo(w io.Writer, after bool) error {
	b := bufio.NewWriter(w)
	fmt.Fprintln(b, "Timestamp(ms),Current(µA),D0")
	for i := 0; i <= 100000; i++ {
		ua := 3
		if i%10000 >= 1000 && i%10000 < 1020 {
			ua += 4000
		}
		if after && i%5000 >= 3000 && i%5000 < 3010 {
			ua += 1000
		}
		if _, err := fmt.Fprintf(b, "%d.%d,%d,0\n", i/10, i%10, ua); err != nil {
			return err
		}
	}
	return b.Flush()
}
