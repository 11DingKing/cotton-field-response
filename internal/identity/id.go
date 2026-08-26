package identity

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"
)

func New(prefix string) string {
	var data [10]byte
	if _, err := rand.Read(data[:]); err != nil {
		panic(fmt.Sprintf("secure random source unavailable: %v", err))
	}
	return fmt.Sprintf("%s_%x_%s", prefix, time.Now().UTC().UnixMilli(), hex.EncodeToString(data[:]))
}

func Validate(value, prefix string) bool {
	if len(value) < len(prefix)+16 {
		return false
	}
	return value[:len(prefix)+1] == prefix+"_"
}
