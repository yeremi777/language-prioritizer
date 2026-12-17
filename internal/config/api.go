package config

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

type Config struct {
	Database           Database
	Port               int
	MaxActiveLanguages int
	JWTSecret          []byte
}

func Load(lookup func(string) (string, bool)) (Config, error) {
	var c Config
	var err error
	if c.Database, err = LoadDatabase(lookup); err != nil {
		return Config{}, err
	}
	secret, _ := lookup("JWT_SECRET")
	if len(secret) < 32 {
		return Config{}, fmt.Errorf("JWT_SECRET must be at least 32 bytes")
	}
	c.JWTSecret = []byte(secret)
	c.Port = 8080
	if value, ok := lookup("APP_PORT"); ok {
		c.Port, err = strconv.Atoi(value)
		if err != nil || c.Port < 1 || c.Port > 65535 {
			return Config{}, fmt.Errorf("APP_PORT must be a valid port")
		}
	}
	c.MaxActiveLanguages = 5
	if value, ok := lookup("MAX_ACTIVE_LANGUAGES"); ok {
		if value == "" || strings.TrimSpace(value) != value || strings.Trim(value, "0123456789") != "" {
			return Config{}, fmt.Errorf("MAX_ACTIVE_LANGUAGES must be a non-negative integer")
		}
		parsed, parseErr := strconv.ParseUint(value, 10, 64)
		if parseErr != nil || parsed > uint64(math.MaxInt) {
			return Config{}, fmt.Errorf("MAX_ACTIVE_LANGUAGES must be a non-negative integer")
		}
		c.MaxActiveLanguages = int(parsed)
	}
	return c, nil
}
