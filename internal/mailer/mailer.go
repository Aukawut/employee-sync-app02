// Package mailer emails sync reports through an SMTP relay.
package mailer

import (
	"bytes"
	"crypto/tls"
	"embed"
	"encoding/base64"
	"fmt"
	"html/template"
	"log"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"os"
	"strings"
	"time"

	"employee-sync/internal/config"
	"employee-sync/internal/syncer"
)

//go:embed report.html
var files embed.FS

var tmpl = template.Must(template.New("report.html").Funcs(template.FuncMap{
	"join": strings.Join,
	"fmtTime": func(t time.Time) string {
		return t.Format("02/01/2006 15:04:05")
	},
}).ParseFS(files, "report.html"))

// Mailer sends reports.
type Mailer struct {
	cfg            config.MailConfig
	loc            *time.Location
	sendOnNoChange bool
	host           string
}

// New creates a Mailer. loc is used for times shown in the mail.
func New(cfg config.MailConfig, loc *time.Location, sendOnNoChange bool) *Mailer {
	h, _ := os.Hostname()
	return &Mailer{cfg: cfg, loc: loc, sendOnNoChange: sendOnNoChange, host: h}
}

// Notify implements syncer.Notifier.
func (m *Mailer) Notify(r *syncer.Report) error {
	if m.cfg.Server == "" || len(m.cfg.Recipients) == 0 {
		log.Printf("mail not configured (MAIL_SERVER / MAIL_DEV_RECIPIENT), report not sent")
		return nil
	}
	if !m.sendOnNoChange && r.OK() && r.Inserted+r.Updated+r.SkippedCount == 0 {
		return nil
	}
	subject, body, err := m.Build(r)
	if err != nil {
		return err
	}
	return m.send(subject, body)
}

// Build renders the subject and HTML body.
func (m *Mailer) Build(r *syncer.Report) (string, string, error) {
	start := r.Start.In(m.loc)
	status := "✅ สำเร็จ"
	switch {
	case r.Err != "":
		status = "❌ ล้มเหลว"
	case r.FailedCount > 0:
		status = "⚠️ สำเร็จบางส่วน"
	}
	subject := fmt.Sprintf("%s Employee Sync APP02 | เพิ่ม %d · แก้ไข %d · ผิดพลาด %d | %s",
		status, r.Inserted, r.Updated, r.FailedCount, start.Format("02/01/2006 15:04"))
	if r.DryRun {
		subject = "[DRY RUN] " + subject
	}

	data := struct {
		R      *syncer.Report
		Status string
		Color  string
		Start  time.Time
		End    time.Time
		Host   string
	}{r, status, statusColor(r), start, r.End.In(m.loc), m.host}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", "", err
	}
	return subject, buf.String(), nil
}

func statusColor(r *syncer.Report) string {
	switch {
	case r.Err != "":
		return "#b42318"
	case r.FailedCount > 0:
		return "#b54708"
	default:
		return "#067647"
	}
}

func (m *Mailer) message(subject, body string) []byte {
	from := mail.Address{Name: m.cfg.FromName, Address: m.cfg.From}
	var b strings.Builder
	h := func(k, v string) { b.WriteString(k + ": " + v + "\r\n") }
	h("From", from.String())
	h("To", strings.Join(m.cfg.Recipients, ", "))
	h("Subject", mime.BEncoding.Encode("UTF-8", subject))
	h("Date", time.Now().Format(time.RFC1123Z))
	h("Message-ID", fmt.Sprintf("<%d.employee-sync@%s>", time.Now().UnixNano(), m.host))
	h("MIME-Version", "1.0")
	h("Content-Type", `text/html; charset="UTF-8"`)
	h("Content-Transfer-Encoding", "base64")
	b.WriteString("\r\n")
	enc := base64.StdEncoding.EncodeToString([]byte(body))
	for len(enc) > 76 {
		b.WriteString(enc[:76] + "\r\n")
		enc = enc[76:]
	}
	b.WriteString(enc + "\r\n")
	return []byte(b.String())
}

// send speaks SMTP directly: internal relays on port 25 often offer
// STARTTLS with a self-signed certificate, which net/smtp.SendMail would
// reject, so TLS is only used when MAIL_STARTTLS=true.
func (m *Mailer) send(subject, body string) error {
	addr := net.JoinHostPort(m.cfg.Server, fmt.Sprint(m.cfg.Port))
	conn, err := net.DialTimeout("tcp", addr, 15*time.Second)
	if err != nil {
		return err
	}
	conn.SetDeadline(time.Now().Add(60 * time.Second))
	c, err := smtp.NewClient(conn, m.cfg.Server)
	if err != nil {
		conn.Close()
		return err
	}
	defer c.Close()

	helo := m.host
	if helo == "" {
		helo = "localhost"
	}
	if err := c.Hello(helo); err != nil {
		return err
	}
	if m.cfg.StartTLS {
		if ok, _ := c.Extension("STARTTLS"); ok {
			// internal relay; certificate is usually self-signed
			if err := c.StartTLS(&tls.Config{ServerName: m.cfg.Server, InsecureSkipVerify: true}); err != nil {
				return err
			}
		}
	}
	if m.cfg.Username != "" {
		if err := c.Auth(smtp.PlainAuth("", m.cfg.Username, m.cfg.Password, m.cfg.Server)); err != nil {
			return err
		}
	}
	if err := c.Mail(m.cfg.From); err != nil {
		return err
	}
	for _, rcpt := range m.cfg.Recipients {
		if err := c.Rcpt(rcpt); err != nil {
			return fmt.Errorf("recipient %s: %w", rcpt, err)
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(m.message(subject, body)); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}
