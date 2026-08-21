package repair

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

var ErrInvalid = errors.New("invalid repair domain value")

func validateID(name, value string) error {
	if value == "" || strings.TrimSpace(value) != value || strings.ContainsAny(value, "\x00\r\n") {
		return fmt.Errorf("%w: %s", ErrInvalid, name)
	}
	return nil
}

func validateHash(name, value string) error {
	if len(value) != sha256.Size*2 {
		return fmt.Errorf("%w: %s must be a sha256 hash", ErrInvalid, name)
	}
	_, err := hex.DecodeString(value)
	if err != nil || strings.ToLower(value) != value {
		return fmt.Errorf("%w: %s must be lowercase hexadecimal", ErrInvalid, name)
	}
	return nil
}

func canonicalHash(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

func canonicalStrings(values []string) ([]string, error) {
	result := append([]string(nil), values...)
	for _, value := range result {
		if err := validateID("set member", value); err != nil {
			return nil, err
		}
	}
	slices.Sort(result)
	for index := 1; index < len(result); index++ {
		if result[index] == result[index-1] {
			return nil, fmt.Errorf("%w: duplicate %q", ErrInvalid, result[index])
		}
	}
	return result, nil
}
