package auth

import (
	"errors"
	"fmt"
	"io"
)

func readRandom(r io.Reader, size int) ([]byte, error) {
	if r == nil {
		return nil, errors.New("random source is not configured")
	}
	if size <= 0 {
		return nil, fmt.Errorf("random size must be positive, got %d", size)
	}

	buf := make([]byte, size)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	return buf, nil
}
