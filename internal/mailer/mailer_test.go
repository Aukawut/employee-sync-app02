package mailer

import (
	"bufio"
	"encoding/base64"
	"mime"
	"net"
	"strings"
	"testing"
	"time"

	"employee-sync/internal/config"
	"employee-sync/internal/syncer"
)

func sampleReport() *syncer.Report {
	start := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC) // 07:00 Bangkok
	return &syncer.Report{
		Trigger: "schedule", Start: start, End: start.Add(3 * time.Second),
		SourceCount: 10, TargetCount: 9, Inserted: 1, Updated: 1, Unchanged: 7, FailedCount: 1,
		Changes: []syncer.Change{{Key: "E1", Name: "<script>", Action: "update", Columns: []string{"UHR_Password"}}},
		Failed:  []syncer.RowIssue{{Key: "E9", Reason: "String or binary data would be truncated"}},
	}
}

func TestBuild(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Bangkok")
	m := New(config.MailConfig{}, loc, true)
	subj, body, err := m.Build(sampleReport())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(subj, "สำเร็จบางส่วน") || !strings.Contains(subj, "16/12/2026 07:00") {
		t.Fatalf("subject: %s", subj)
	}
	if strings.Contains(body, "<script>") || !strings.Contains(body, "&lt;script&gt;") {
		t.Fatal("name not escaped")
	}
	for _, want := range []string{"E9", "truncated", "UHR_Password", "แก้ไข"} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q", want)
		}
	}
}

// fakeSMTP accepts one message and returns its DATA section.
func fakeSMTP(t *testing.T) (port int, got chan string) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	got = make(chan string, 1)
	go func() {
		defer ln.Close()
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		r := bufio.NewReader(c)
		w := func(s string) { c.Write([]byte(s + "\r\n")) }
		w("220 fake")
		var data strings.Builder
		inData := false
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			if inData {
				if line == ".\r\n" {
					inData = false
					w("250 queued")
					got <- data.String()
					continue
				}
				data.WriteString(line)
				continue
			}
			switch cmd := strings.ToUpper(strings.TrimSpace(line)); {
			case strings.HasPrefix(cmd, "EHLO"):
				w("250-fake")
				w("250 8BITMIME")
			case cmd == "DATA":
				inData = true
				w("354 go")
			case cmd == "QUIT":
				w("221 bye")
				return
			default:
				w("250 ok")
			}
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, got
}

func TestNotifySends(t *testing.T) {
	port, got := fakeSMTP(t)
	m := New(config.MailConfig{
		Server: "127.0.0.1", Port: port, From: "it-system@example.com",
		FromName: "Employees Sync · IT Dev", Recipients: []string{"dev@example.com"},
	}, time.UTC, true)
	if err := m.Notify(sampleReport()); err != nil {
		t.Fatal(err)
	}
	msg := <-got
	head, body, _ := strings.Cut(msg, "\r\n\r\n")
	var subj string
	for _, l := range strings.Split(head, "\r\n") {
		if v, ok := strings.CutPrefix(l, "Subject: "); ok {
			subj, _ = new(mime.WordDecoder).DecodeHeader(v)
		}
	}
	if !strings.Contains(subj, "Employee Sync APP02") {
		t.Fatalf("subject %q", subj)
	}
	html, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(body, "\r\n", ""))
	if err != nil || !strings.Contains(string(html), "E9") {
		t.Fatalf("body decode: %v", err)
	}
}

func TestNotifySkipsWhenNothingChangedAndDisabled(t *testing.T) {
	m := New(config.MailConfig{Server: "127.0.0.1", Port: 1, Recipients: []string{"x@y"}}, time.UTC, false)
	r := &syncer.Report{Unchanged: 5}
	if err := m.Notify(r); err != nil {
		t.Fatalf("should skip without dialing, got %v", err)
	}
}
