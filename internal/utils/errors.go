package utils

import "strings"

func IsDuplicateError(err error) bool {
	return strings.Contains(err.Error(), "Duplicate entry")
}