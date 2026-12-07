package mail

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sesv2/types"

	"github.com/sdedovic/wgsltoy/internal/domain"
)

// SESMailer sends emails through Amazon SES. Credentials and region come from the standard AWS_*
// environment variables.
type SESMailer struct {
	client *sesv2.Client
	from   string
	tmpl   *Templates
}

var _ domain.Mailer = (*SESMailer)(nil)

func NewSESMailer(ctx context.Context, from string, tmpl *Templates) (*SESMailer, error) {
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed loading AWS config: %w", err)
	}
	return &SESMailer{sesv2.NewFromConfig(cfg), from, tmpl}, nil
}

func (m *SESMailer) SendVerification(ctx context.Context, to domain.Email, username domain.Username, link string) error {
	msg, err := m.tmpl.verification(string(username), link)
	if err != nil {
		return err
	}
	return m.send(ctx, string(to), msg)
}

func (m *SESMailer) send(ctx context.Context, to string, msg message) error {
	content := func(s string) *types.Content {
		return &types.Content{Data: aws.String(s), Charset: aws.String("UTF-8")}
	}
	_, err := m.client.SendEmail(ctx, &sesv2.SendEmailInput{
		FromEmailAddress: aws.String(m.from),
		Destination:      &types.Destination{ToAddresses: []string{to}},
		Content: &types.EmailContent{
			Simple: &types.Message{
				Subject: content(msg.Subject),
				Body:    &types.Body{Html: content(msg.HTML), Text: content(msg.Text)},
			},
		},
	})
	if err != nil {
		return fmt.Errorf("failed sending email through SES: %w", err)
	}
	return nil
}
