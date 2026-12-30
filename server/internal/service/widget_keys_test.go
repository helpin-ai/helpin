package service

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"testing"
)

// Give the isolated test databases their own process-local keys.
func TestMain(m *testing.M) {
	for _, name := range []string{"WIDGET_SECRET_ENCRYPTION_KEY", "WIDGET_OTP_SECRET"} {
		var key [32]byte
		if _, err := rand.Read(key[:]); err != nil {
			panic(err)
		}
		if err := os.Setenv(name, hex.EncodeToString(key[:])); err != nil {
			panic(err)
		}
	}
	os.Exit(m.Run())
}
