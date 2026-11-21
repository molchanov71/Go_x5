package utils

import (
	"net/http"
	"net/url"
	"strconv"
)

func ParsePagination(r *http.Request) (limit, offset int, ok bool) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return 0, 0, false
	}

	for name := range query {
		if name != "limit" && name != "offset" {
			return 0, 0, false
		}
	}

	limit, ok = parseDecimalQuery(query, "limit", 20)
	if !ok || limit < 1 || limit > 100 {
		return 0, 0, false
	}

	offset, ok = parseDecimalQuery(query, "offset", 0)
	if !ok {
		return 0, 0, false
	}

	return limit, offset, true
}

func parseDecimalQuery(query url.Values, name string, defaultValue int) (int, bool) {
	values, exists := query[name]
	if !exists {
		return defaultValue, true
	}

	if len(values) != 1 || values[0] == "" {
		return 0, false
	}

	for i := 0; i < len(values[0]); i++ {
		if values[0][i] < '0' || values[0][i] > '9' {
			return 0, false
		}
	}

	value, err := strconv.Atoi(values[0])
	if err != nil {
		return 0, false
	}

	return value, true
}
