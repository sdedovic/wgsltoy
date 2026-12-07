package mail

import (
	"context"

	"go.uber.org/zap"

	"github.com/sdedovic/wgsltoy/internal/domain"
)

// LogMailer writes emails to the log instead of sending them, for development.
type LogMailer struct {
	tmpl *Templates
	log  *zap.Logger
}

var _ domain.Mailer = (*LogMailer)(nil)

func NewLogMailer(tmpl *Templates, log *zap.Logger) *LogMailer {
	return &LogMailer{tmpl, log}
}

func (m *LogMailer) SendVerification(_ context.Context, to domain.Email, username domain.Username, link string) error {
	// rendered anyway, so a broken template shows up in development
	msg, err := m.tmpl.verification(string(username), link)
	if err != nil {
		return err
	}
	m.log.Info("email not sent, mail.provider is log",
		zap.String("to", string(to)), zap.String("subject", msg.Subject), zap.String("link", link))
	return nil
}
