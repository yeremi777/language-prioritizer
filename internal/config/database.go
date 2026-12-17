package config

import (
	"fmt"
	"strconv"
	"strings"
)

type Database struct {
	Host     string
	Port     int
	Name     string
	User     string
	Password string
	SSLMode  string
}

func LoadDatabase(lookup func(string) (string, bool)) (Database, error) {
	required := func(key string) (string, error) {
		value, ok := lookup(key)
		if !ok || value == "" {
			return "", fmt.Errorf("%s is not set", key)
		}
		return value, nil
	}
	var d Database
	var err error
	if d.Host, err = required("DB_HOST"); err != nil {
		return Database{}, err
	}
	port, err := required("DB_PORT")
	if err != nil {
		return Database{}, err
	}
	d.Port, err = strconv.Atoi(port)
	if err != nil || d.Port < 1 || d.Port > 65535 {
		return Database{}, fmt.Errorf("DB_PORT must be a valid port")
	}
	if d.Name, err = required("DB_NAME"); err != nil {
		return Database{}, err
	}
	if d.User, err = required("DB_USERNAME"); err != nil {
		return Database{}, err
	}
	if d.SSLMode, err = required("DB_SSLMODE"); err != nil {
		return Database{}, err
	}
	d.Password, _ = lookup("DB_PASSWORD")
	return d, nil
}

func (d Database) DSN() string {
	return fmt.Sprintf("host=%s port=%d dbname=%s user=%s password=%s sslmode=%s", quote(d.Host), d.Port, quote(d.Name), quote(d.User), quote(d.Password), quote(d.SSLMode))
}

func quote(value string) string {
	return "'" + strings.ReplaceAll(strings.ReplaceAll(value, `\`, `\\`), `'`, `\'`) + "'"
}
