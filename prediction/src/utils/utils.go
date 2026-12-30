package utils

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/gonum/matrix/mat64"
)

var uuidRe = regexp.MustCompile("^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-4[a-fA-F0-9]{3}-[89aAbB][a-fA-F0-9]{3}-[a-fA-F0-9]{12}$")

// ParseMatrix parses a matrix written as "[a b c; d e f; g h i]".
// All rows must have the same number of numeric columns.
func ParseMatrix(str string) (*mat64.Dense, error) {
	str = strings.NewReplacer("[", "", "]", "").Replace(str)
	parts := strings.Split(str, ";")
	columns := len(strings.Fields(parts[0]))
	if columns == 0 {
		return nil, fmt.Errorf("empty matrix")
	}
	data := make([]float64, 0, len(parts)*columns)
	for _, row := range parts {
		fields := strings.Fields(row)
		if len(fields) != columns {
			return nil, fmt.Errorf("matrix rows have different length")
		}
		for _, f := range fields {
			v, err := strconv.ParseFloat(f, 64)
			if err != nil {
				return nil, fmt.Errorf("matrix value %q: %w", f, err)
			}
			data = append(data, v)
		}
	}
	return mat64.NewDense(len(parts), columns, data), nil
}

// IndexOf returns position of element in data or -1.
func IndexOf(element string, data []string) int {
	for k, v := range data {
		if element == v {
			return k
		}
	}
	return -1
}

// Sum returns sum of the integers.
func Sum(array []int) int {
	result := 0
	for _, v := range array {
		result += v
	}
	return result
}

// IsValidUUID checks the string is a version 4 UUID.
func IsValidUUID(uuid string) bool {
	return uuidRe.MatchString(uuid)
}
