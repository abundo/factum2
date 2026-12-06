package worker

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/abundo/factum2/internal/mail"
	"github.com/abundo/factum2/internal/peering"
	"github.com/abundo/factum2/internal/util"
)

// SetIRRQuery replaces the live IRR lookup. A nil query uses the network.
func (m *RemoteManager) SetIRRQuery(q peering.QueryFunc) {
	m.irrQuery = q
}

// runPeeringIRR expands IRR prefix-lists on the primary. It writes a
// pending change and may send mail. It does not replace accepted prefixes
// and it does not open a device session.
func (m *RemoteManager) runPeeringIRR(taskID string, jobTaskPK uint) {
	exitCode := 0
	errMsg := ""
	defer func() {
		if r := recover(); r != nil {
			exitCode = -1
			errMsg = fmt.Sprintf("panic: %v", r)
			slog.Error("worker hub: peering-irr panic", "err", errMsg)
		}
		m.finishJobTask(LogMsg{
			ID:       taskID,
			Command:  PeeringIRRTarget,
			Stream:   StreamExit,
			ExitCode: exitCode,
			Err:      errMsg,
		})
	}()

	opts := peering.RunOptions{Query: m.irrQuery}
	settings, err := util.GetOrCreateSettings(m.db)
	if err != nil {
		slog.Error("worker hub: peering-irr load settings", "err", err)
	} else {
		opts.Recipients = mail.ParseRecipients(settings.PeeringNotifyTo)
		cfg := util.WithSMTP(util.NewCommonConfig(settings), settings)
		if cfg.SmtpHost != "" && cfg.EmailSender != "" {
			opts.Send = func(to, subject, body string) error {
				return mail.Send(cfg, cfg.EmailSender, to, subject, body)
			}
		}
	}

	result, err := peering.Run(context.Background(), m.db, opts)
	if err != nil {
		exitCode = 1
		errMsg = err.Error()
		m.recordLocalJobEvent(jobTaskPK, taskID, PeeringIRRTarget, "error", err.Error())
		return
	}
	for _, event := range result.Events {
		m.recordLocalJobEvent(jobTaskPK, taskID, PeeringIRRTarget, event.Level, event.Message)
	}
	if result.Failed {
		exitCode = 1
		errMsg = "one or more prefix-lists failed"
	}
}
