// Package config loads service settings from environment variables.
package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// DBConfig describes one SQL Server connection and the table to sync.
type DBConfig struct {
	Server   string
	Port     int
	Name     string
	User     string
	Password string
	Schema   string
	Table    string
	Encrypt  string // go-mssqldb "encrypt" value: disable | false | true
}

// DSN builds a go-mssqldb connection string.
func (d DBConfig) DSN() string {
	q := url.Values{}
	q.Set("database", d.Name)
	q.Set("encrypt", d.Encrypt)
	q.Set("TrustServerCertificate", "true")
	q.Set("app name", "employee-sync")
	q.Set("dial timeout", "15")
	u := &url.URL{
		Scheme:   "sqlserver",
		User:     url.UserPassword(d.User, d.Password),
		Host:     fmt.Sprintf("%s:%d", d.Server, d.Port),
		RawQuery: q.Encode(),
	}
	return u.String()
}

// MailConfig describes the SMTP relay used for reports.
type MailConfig struct {
	Server     string
	Port       int
	From       string
	FromName   string
	Recipients []string
	StartTLS   bool
	Username   string
	Password   string
}

// Config is the full service configuration.
type Config struct {
	Source         DBConfig
	Target         DBConfig
	KeyColumn      string
	ExcludeColumns []string // never written to target
	Cron           string
	TZ             string
	HTTPAddr       string
	APIKey         string
	Mail           MailConfig
	MailOnNoChange bool
}

// Load reads configuration from the environment.
func Load() (Config, error) {
	var missing []string
	req := func(k string) string {
		v := strings.TrimSpace(os.Getenv(k))
		if v == "" {
			missing = append(missing, k)
		}
		return v
	}

	c := Config{
		Source: DBConfig{
			Server:   req("DB_SERVER_SRC"),
			Port:     intEnv("DB_PORT_SRC", 1433),
			Name:     req("DB_NAME_SRC"),
			User:     req("DB_USER_SRC"),
			Password: req("DB_PASSWORD_SRC"),
			Schema:   env("DB_SCHEMA_SRC", "dbo"),
			Table:    env("DB_TABLE_SRC", "TB_USER_EMPLOYEE"),
			Encrypt:  env("DB_ENCRYPT_SRC", "false"),
		},
		Target: DBConfig{
			Server:   req("DB_SERVER_TARGET"),
			Port:     intEnv("DB_PORT_TARGET", 1433),
			Name:     req("DB_NAME_TARGET"),
			User:     req("DB_USER_TARGET"),
			Password: req("DB_PASSWORD_TARGET"),
			Schema:   env("DB_SCHEMA_TARGET", "dbo"),
			Table:    env("DB_TABLE_TARGET", "tbl_HRS_Users"),
			// SQL Server 2005 only speaks TLS 1.0, which Go refuses.
			Encrypt: env("DB_ENCRYPT_TARGET", "disable"),
		},
		KeyColumn:      env("SYNC_KEY_COLUMN", "UHR_EmpCode"),
		ExcludeColumns: list(env("SYNC_EXCLUDE_COLUMNS", "")),
		Cron:           env("SYNC_CRON", "0 7 * * *"),
		TZ:             env("TZ", "Asia/Bangkok"),
		HTTPAddr:       ":" + env("HTTP_PORT", "8080"),
		APIKey:         req("API_KEY"),
		MailOnNoChange: boolEnv("MAIL_ON_NO_CHANGE", true),
		Mail: MailConfig{
			Server:     env("MAIL_SERVER", ""),
			Port:       intEnv("MAIL_PORT", 25),
			From:       env("MAIL_FROM", ""),
			FromName:   env("MAIL_FROM_NAME", "Employees Sync"),
			Recipients: list(env("MAIL_DEV_RECIPIENT", "")),
			StartTLS:   boolEnv("MAIL_STARTTLS", false),
			Username:   env("MAIL_USERNAME", ""),
			Password:   env("MAIL_PASSWORD", ""),
		},
	}
	if len(missing) > 0 {
		return Config{}, fmt.Errorf("missing required environment variables: %s", strings.Join(missing, ", "))
	}
	return c, nil
}

func env(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func intEnv(k string, def int) int {
	if n, err := strconv.Atoi(env(k, "")); err == nil {
		return n
	}
	return def
}

func boolEnv(k string, def bool) bool {
	if b, err := strconv.ParseBool(env(k, "")); err == nil {
		return b
	}
	return def
}

func list(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
