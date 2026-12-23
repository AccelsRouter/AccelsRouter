package common

import (
	"bytes"
	"errors"
	"io"

	"github.com/MoeForge/moego/json"
)

// DecodeJSONWithNumbers preserves exact counters in untyped diagnostic data.
// As with DecodeJsonBody, accept exactly one JSON value.
func DecodeJSONWithNumbers(data []byte, dst any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	var extra struct{}
	if err := decoder.Decode(&extra); err != io.EOF {
		if err != nil {
			return err
		}
		return errors.New("multiple JSON values in request body")
	}
	return nil
}
