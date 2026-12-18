package email

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sesv2/types"
)

const sesSendTimeout = 10 * time.Second

type sesv2Client interface {
	SendEmail(ctx context.Context, params *sesv2.SendEmailInput, optFns ...func(*sesv2.Options)) (*sesv2.SendEmailOutput, error)
}

// SESEmailSender sends transactional emails using Amazon SES v2 and standard AWS credential chain.
type SESEmailSender struct {
	client sesv2Client
	from   string
}

func NewSESEmailSender(ctx context.Context, region, from string) (*SESEmailSender, error) {
	trimmedFrom := strings.TrimSpace(from)
	if trimmedFrom == "" {
		return nil, errors.New("EMAIL_FROM is required when EMAIL_PROVIDER=ses")
	}

	opts := []func(*awsconfig.LoadOptions) error{}
	if strings.TrimSpace(region) != "" {
		opts = append(opts, awsconfig.WithRegion(strings.TrimSpace(region)))
	}

	awsCfg, err := awsconfig.LoadDefaultConfig(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("load AWS config for SES: %w", err)
	}

	return &SESEmailSender{
		client: sesv2.NewFromConfig(awsCfg),
		from:   trimmedFrom,
	}, nil
}

func (s *SESEmailSender) Send(ctx context.Context, message EmailMessage) error {
	to := strings.TrimSpace(message.To)
	if to == "" {
		return errors.New("recipient email is required")
	}

	sendCtx, cancel := context.WithTimeout(ctx, sesSendTimeout)
	defer cancel()

	input := &sesv2.SendEmailInput{
		FromEmailAddress: aws.String(s.from),
		Destination: &types.Destination{
			ToAddresses: []string{to},
		},
		Content: &types.EmailContent{
			Simple: &types.Message{
				Subject: &types.Content{
					Data:    aws.String(message.Subject),
					Charset: aws.String("UTF-8"),
				},
				Body: &types.Body{
					Html: &types.Content{
						Data:    aws.String(message.HTMLBody),
						Charset: aws.String("UTF-8"),
					},
					Text: &types.Content{
						Data:    aws.String(message.TextBody),
						Charset: aws.String("UTF-8"),
					},
				},
			},
		},
	}

	out, err := s.client.SendEmail(sendCtx, input)
	if err != nil {
		log.Printf("[email:ses] send failed to=%s subject=%q err=%v", maskEmail(to), message.Subject, err)
		return fmt.Errorf("send email via SES: %w", err)
	}

	msgID := ""
	if out != nil && out.MessageId != nil {
		msgID = *out.MessageId
	}
	log.Printf("[email:ses] sent email to=%s subject=%q message_id=%s", maskEmail(to), message.Subject, msgID)
	return nil
}
