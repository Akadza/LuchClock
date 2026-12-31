// Executed from a temporary package inside server to use its real v1 validators.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"

	"github.com/Akadza/LuchClock/server/internal/deviceproto"
)

func main() {
	scanner := bufio.NewScanner(os.Stdin)
	count := 0
	for scanner.Scan() {
		decoder := json.NewDecoder(bytes.NewReader(scanner.Bytes()))
		decoder.DisallowUnknownFields()
		if count == 0 {
			var h deviceproto.Hello
			if err := decoder.Decode(&h); err != nil || !h.Valid() {
				panic("invalid hello")
			}
		} else {
			var x deviceproto.Exchange
			if err := decoder.Decode(&x); err != nil {
				panic(err)
			}
			if err := x.Validate(); err != nil {
				panic(err)
			}
			if x.Sequence != uint64(count) {
				panic("bad sequence")
			}
		}
		count++
	}
	if scanner.Err() != nil || count != 6 {
		panic("incomplete exchange")
	}
	fmt.Println("PASS S3 frames validated by server/internal/deviceproto")
}
