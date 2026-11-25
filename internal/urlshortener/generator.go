// main service that generaetes the short code for the given URL

package urlshortener

import (
	"crypto/rand"
	"errors"
	"math/big"
	"strings"
)

const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

func GenerateShortCode(length int) (string, error) {

	if length <= 0 || length > 12 {
		return "", errors.New("invalid short code length")
	}

	var result strings.Builder
	result.Grow(length)

	for i := 0; i < length; i++ {

		index, err := rand.Int(
			rand.Reader,
			big.NewInt(int64(len(charset))),
		)

		if err != nil {
			return "", err
		}

		result.WriteByte(charset[index.Int64()])
	}

	return result.String(), nil
}
