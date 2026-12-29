package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
)

// plainWholeNumbers rewrites the whole numbers of a JSON body, such as 2.0 and
// 2e0, to plain integers: JSON Schema counts them as integers, while
// encoding/json refuses them for the integer fields of the generated types. It
// runs on bodies the validator accepted.
func plainWholeNumbers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		decoder := json.NewDecoder(request.Body)
		decoder.UseNumber()
		var body any
		if err := decoder.Decode(&body); err == nil {
			// A decoded JSON value always encodes.
			data, _ := json.Marshal(withPlainWholeNumbers(body))
			request.Body, request.ContentLength = io.NopCloser(bytes.NewReader(data)), int64(len(data))
		}
		next.ServeHTTP(response, request)
	})
}

func withPlainWholeNumbers(value any) any {
	switch value := value.(type) {
	case map[string]any:
		for key, item := range value {
			value[key] = withPlainWholeNumbers(item)
		}
	case []any:
		for i, item := range value {
			value[i] = withPlainWholeNumbers(item)
		}
	case json.Number:
		return plainWholeNumber(value)
	}
	return value
}

// maxExactInteger bounds the integers a float64 holds exactly.
const maxExactInteger = 1 << 53

func plainWholeNumber(number json.Number) json.Number {
	if !strings.ContainsAny(number.String(), ".eE") {
		return number
	}
	value, err := number.Float64()
	if err != nil || value != math.Trunc(value) || math.Abs(value) > maxExactInteger {
		return number
	}
	return json.Number(strconv.FormatInt(int64(value), 10))
}
