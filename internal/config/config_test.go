package config

import (
	"strings"
	"testing"
)

func setRequired(t *testing.T) {
	for k, v := range map[string]string{
		"DB_SERVER_SRC": "10.0.0.1", "DB_NAME_SRC": "SRC", "DB_USER_SRC": "u", "DB_PASSWORD_SRC": "p@ss;word",
		"DB_SERVER_TARGET": "10.0.0.2", "DB_NAME_TARGET": "DST", "DB_USER_TARGET": "u", "DB_PASSWORD_TARGET": "x",
		"API_KEY": "k",
	} {
		t.Setenv(k, v)
	}
}

func TestLoadDefaults(t *testing.T) {
	setRequired(t)
	t.Setenv("MAIL_DEV_RECIPIENT", "a@x.com, b@x.com")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Cron != "0 7 * * *" || c.TZ != "Asia/Bangkok" || c.KeyColumn != "UHR_EmpCode" {
		t.Fatalf("bad defaults: %+v", c)
	}
	if c.Source.Table != "TB_USER_EMPLOYEE" || c.Target.Table != "tbl_HRS_Users" {
		t.Fatalf("bad tables: %s %s", c.Source.Table, c.Target.Table)
	}
	if !strings.Contains(c.Target.DSN(), "encrypt=disable") {
		t.Fatalf("target DSN must disable encryption: %s", c.Target.DSN())
	}
	if len(c.Mail.Recipients) != 2 {
		t.Fatalf("recipients: %v", c.Mail.Recipients)
	}
}

func TestLoadMissing(t *testing.T) {
	setRequired(t)
	t.Setenv("API_KEY", "")
	t.Setenv("DB_NAME_TARGET", "")
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "API_KEY") || !strings.Contains(err.Error(), "DB_NAME_TARGET") {
		t.Fatalf("expected missing vars error, got %v", err)
	}
}
