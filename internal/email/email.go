// Package email builds and delivers support notification emails via SMTP.
package email

import (
	"crypto/tls"
	"fmt"
	"html"
	"log/slog"
	"net/smtp"
	"strings"
	"time"

	"github.com/aeemars/stock-sentinel/internal/config"
)

// SendResult describes the outcome of a support email dispatch.
type SendResult struct {
	Status    string `json:"status"`
	Provider  string `json:"provider,omitempty"`
	Simulated bool   `json:"simulated,omitempty"`
	Message   string `json:"message,omitempty"`
	Detail    string `json:"detail,omitempty"`
}

// BuildSupportEmailHTML renders an escaped HTML email body for support submissions.
func BuildSupportEmailHTML(username, userEmail, category, subject, message, timestampUTC string) string {
	escMsg := strings.ReplaceAll(html.EscapeString(message), "\n", "<br/>")
	escSubj := html.EscapeString(subject)
	escUser := html.EscapeString(username)
	escEmail := html.EscapeString(userEmail)
	escCat := html.EscapeString(strings.Title(strings.ToLower(category))) //nolint:staticcheck

	badgeColor := "#a78bfa"
	switch strings.ToLower(category) {
	case "bug":
		badgeColor = "#f87171"
	case "feature":
		badgeColor = "#60a5fa"
	case "question":
		badgeColor = "#fbbf24"
	case "feedback":
		badgeColor = "#34d399"
	}

	return fmt.Sprintf(`<!DOCTYPE html>
<html>
<head><meta charset="utf-8"/></head>
<body style="font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,sans-serif;background:#0b0e14;color:#e1e2ec;margin:0;padding:24px;">
  <div style="max-width:620px;margin:0 auto;background:#151821;border:1px solid #232733;border-radius:12px;overflow:hidden;">
    <div style="padding:24px;border-bottom:1px solid #232733;">
      <h2 style="margin:0 0 6px 0;color:#adc6ff;font-size:20px;">%s</h2>
      <p style="margin:0;color:#8c909f;font-size:13px;">Stock Sentinel Support Request &bull; %s UTC</p>
    </div>
    <div style="padding:24px;">
      <p style="margin:0 0 8px 0;font-size:14px;"><strong>From:</strong> %s &lt;%s&gt;</p>
      <p style="margin:0 0 16px 0;font-size:14px;"><strong>Category:</strong> <span style="padding:2px 8px;border-radius:9999px;background:%s22;color:%s;border:1px solid %s44;">%s</span></p>
      <div style="background:#0b0e14;border:1px solid #232733;border-radius:8px;padding:18px;font-size:14px;line-height:1.65;">%s</div>
    </div>
  </div>
</body>
</html>`, escSubj, html.EscapeString(timestampUTC), escUser, escEmail, badgeColor, badgeColor, badgeColor, escCat, escMsg)
}

// SendSupportEmail sends a support message over SMTP or logs a simulated send when unconfigured.
func SendSupportEmail(cfg *config.Config, username, userEmail, category, subject, message string) SendResult {
	if cfg == nil || cfg.SMTPUser == "" || cfg.SMTPPassword == "" {
		slog.Warn("SMTP credentials not configured; simulating support email", "user", username, "category", category, "subject", subject)
		return SendResult{
			Status:    "success",
			Simulated: true,
			Message:   "Message logged locally (no email credentials configured)",
		}
	}

	toEmail := cfg.DevNotificationEmail
	if toEmail == "" {
		toEmail = cfg.SMTPUser
	}
	nowUTC := time.Now().UTC().Format("2006-01-02 15:04:05")
	htmlBody := BuildSupportEmailHTML(username, userEmail, category, subject, message, nowUTC)

	cleanSubject := strings.NewReplacer("\r", "", "\n", "").Replace("Stock Sentinel Support - " + subject)
	cleanReplyTo := strings.NewReplacer("\r", "", "\n", "").Replace(userEmail)

	rawMsg := strings.Join([]string{
		fmt.Sprintf("From: %s", cfg.SMTPUser),
		fmt.Sprintf("To: %s", toEmail),
		fmt.Sprintf("Reply-To: %s", cleanReplyTo),
		fmt.Sprintf("Subject: %s", cleanSubject),
		"MIME-Version: 1.0",
		`Content-Type: text/html; charset="UTF-8"`,
		"",
		htmlBody,
	}, "\r\n")

	addr := fmt.Sprintf("%s:%d", cfg.SMTPHost, cfg.SMTPPort)
	auth := smtp.PlainAuth("", cfg.SMTPUser, cfg.SMTPPassword, cfg.SMTPHost)

	var lastErr error
	for attempt := 1; attempt <= 3; attempt++ {
		if err := sendSMTP(addr, cfg.SMTPHost, cfg.SMTPUseTLS, auth, cfg.SMTPUser, []string{toEmail}, []byte(rawMsg)); err != nil {
			lastErr = err
			slog.Warn("smtp send failed; retrying", "attempt", attempt, "err", err)
			time.Sleep(1500 * time.Millisecond)
			continue
		}
		return SendResult{Status: "success", Provider: "smtp"}
	}

	return SendResult{Status: "error", Provider: "smtp", Detail: lastErr.Error()}
}

func sendSMTP(addr, host string, useTLS bool, auth smtp.Auth, from string, to []string, msg []byte) error {
	if !useTLS {
		return smtp.SendMail(addr, auth, from, to, msg)
	}
	c, err := smtp.Dial(addr)
	if err != nil {
		return err
	}
	defer c.Close()

	if err := c.StartTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}); err != nil {
		return err
	}
	if err := c.Auth(auth); err != nil {
		return err
	}
	if err := c.Mail(from); err != nil {
		return err
	}
	for _, rcpt := range to {
		if err := c.Rcpt(rcpt); err != nil {
			return err
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}
