package alert

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/abundo/factum2/internal/mail"
	"github.com/abundo/factum2/internal/util"
	"github.com/abundo/factum2/models"
)

// HTTPClient is used by webhook delivery (overridable in tests).
var HTTPClient = &http.Client{Timeout: 15 * time.Second}

// Deliver sends one outbox row via email or webhook.
func Deliver(ctx context.Context, row models.MonitorOutbox, settings *models.Settings) error {
	switch row.Channel {
	case models.OutboxChannelEmail:
		return deliverEmail(ctx, row, settings)
	case models.OutboxChannelWebhook:
		return deliverWebhook(ctx, row, settings)
	default:
		return fmt.Errorf("unknown outbox channel %q", row.Channel)
	}
}

func deliverEmail(_ context.Context, row models.MonitorOutbox, settings *models.Settings) error {
	if settings == nil {
		return fmt.Errorf("no settings for email delivery")
	}
	recipients := mail.ParseRecipients(settings.NotificationEmailTo)
	if len(recipients) == 0 {
		return fmt.Errorf("notification_email_to is empty")
	}
	from := strings.TrimSpace(settings.EmailSender)
	if from == "" {
		from = "factum2-monitor@localhost"
	}
	subject := fmt.Sprintf("[factum2] %s %s", strings.ToUpper(row.EventType), row.Fingerprint)
	body := fmt.Sprintf(
		"<p><b>%s</b></p><pre>%s</pre><p>delivery_key=%s</p>",
		htmlEscape(subject), htmlEscape(row.Payload), htmlEscape(row.DeliveryKey),
	)
	cfg := util.CommonConfig{
		SmtpHost:    settings.SmtpHost,
		SmtpPort:    settings.SmtpPort,
		SmtpUser:    settings.SmtpUser,
		SmtpPass:    settings.SmtpPass,
		SmtpTLSMode: settings.SmtpTLSMode,
	}
	var first error
	for _, to := range recipients {
		if err := mail.Send(cfg, from, to, subject, body); err != nil {
			if first == nil {
				first = err
			}
		}
	}
	return first
}

func deliverWebhook(ctx context.Context, row models.MonitorOutbox, settings *models.Settings) error {
	if settings == nil || strings.TrimSpace(settings.NotificationWebhookURL) == "" {
		return fmt.Errorf("notification_webhook_url is empty")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, settings.NotificationWebhookURL, bytes.NewBufferString(row.Payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Factum-Delivery-Key", row.DeliveryKey)
	req.Header.Set("X-Factum-Event-Type", row.EventType)
	resp, err := HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("webhook status %d", resp.StatusCode)
	}
	return nil
}

func htmlEscape(s string) string {
	r := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
	)
	return r.Replace(s)
}
