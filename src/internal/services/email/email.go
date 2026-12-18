package email

import (
	"context"
	"fmt"
	"html"
	"log"
	"strings"
	"sync"

	"github.com/Trycatch-tv/tryckers-backend/src/internal/config"
)

// EmailMessage represents a transactional email payload with HTML and plain-text bodies.
type EmailMessage struct {
	To       string
	Subject  string
	HTMLBody string
	TextBody string
}

// EmailSender decouples transactional email delivery from domain services and handlers.
type EmailSender interface {
	Send(ctx context.Context, message EmailMessage) error
}

// NewEmailSenderFromConfig instantiates the configured EmailSender ("ses" or "mock").
func NewEmailSenderFromConfig(ctx context.Context, cfg config.Config) (EmailSender, error) {
	provider := strings.ToLower(strings.TrimSpace(cfg.EmailProvider))
	switch provider {
	case "", "mock":
		return NewMockEmailSender(), nil
	case "ses":
		return NewSESEmailSender(ctx, cfg.AWSRegion, cfg.EmailFrom)
	default:
		return nil, fmt.Errorf("unsupported EMAIL_PROVIDER %q (expected 'ses' or 'mock')", cfg.EmailProvider)
	}
}

// MockEmailSender records messages in memory and logs non-sensitive metadata for local dev/tests.
type MockEmailSender struct {
	mu       sync.Mutex
	Messages []EmailMessage
	SendErr  error
}

func NewMockEmailSender() *MockEmailSender {
	return &MockEmailSender{}
}

func (m *MockEmailSender) Send(_ context.Context, message EmailMessage) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.SendErr != nil {
		return m.SendErr
	}
	m.Messages = append(m.Messages, message)
	log.Printf("[email:mock] queued transactional email to=%s subject=%q", maskEmail(message.To), message.Subject)
	return nil
}

func (m *MockEmailSender) LastMessage() (EmailMessage, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.Messages) == 0 {
		return EmailMessage{}, false
	}
	return m.Messages[len(m.Messages)-1], true
}

func maskEmail(addr string) string {
	parts := strings.Split(strings.TrimSpace(addr), "@")
	if len(parts) != 2 || len(parts[0]) == 0 {
		return "***"
	}
	local := parts[0]
	if len(local) <= 2 {
		return local[:1] + "***@" + parts[1]
	}
	return local[:2] + "***@" + parts[1]
}

// BuildPasswordResetEmail builds HTML and plain-text versions of the recovery email.
func BuildPasswordResetEmail(to, displayName, resetURL string, ttlMinutes int) EmailMessage {
	greeting := "Hola,"
	if trimmed := strings.TrimSpace(displayName); trimmed != "" {
		greeting = fmt.Sprintf("Hola %s,", trimmed)
	}
	safeGreeting := html.EscapeString(greeting)
	safeURL := html.EscapeString(resetURL)

	htmlBody := fmt.Sprintf(`<!DOCTYPE html>
<html lang="es">
<head><meta charset="UTF-8"><title>Recupera tu contraseña de Tryckers</title></head>
<body style="margin:0;padding:0;background-color:#0f172a;font-family:system-ui,-apple-system,Segoe UI,Roboto,sans-serif;color:#0f172a;">
  <table role="presentation" width="100%%" cellspacing="0" cellpadding="0" style="padding:32px 16px;background-color:#f8fafc;">
    <tr>
      <td align="center">
        <table role="presentation" width="100%%" style="max-width:560px;background-color:#ffffff;border:1px solid #e2e8f0;border-radius:12px;overflow:hidden;">
          <tr>
            <td style="padding:24px 28px;background-color:#0f172a;color:#f8fafc;">
              <strong style="font-size:20px;letter-spacing:1px;">TRYCKERS</strong>
            </td>
          </tr>
          <tr>
            <td style="padding:28px;">
              <p style="margin:0 0 16px;font-size:16px;line-height:1.5;">%s</p>
              <p style="margin:0 0 20px;font-size:15px;line-height:1.6;color:#334155;">
                Recibimos una solicitud para restablecer la contraseña de tu cuenta en Tryckers.
                Haz clic en el siguiente botón para crear una nueva contraseña:
              </p>
              <p style="margin:0 0 24px;text-align:center;">
                <a href="%s" style="display:inline-block;padding:12px 24px;background-color:#2563eb;color:#ffffff;text-decoration:none;font-weight:600;border-radius:8px;font-size:15px;">
                  Restablecer contraseña
                </a>
              </p>
              <p style="margin:0 0 12px;font-size:13px;line-height:1.5;color:#64748b;">
                Este enlace es de un solo uso y expirará en <strong>%d minutos</strong>.
              </p>
              <p style="margin:0 0 16px;font-size:13px;line-height:1.5;color:#64748b;">
                Si no solicitaste este cambio, puedes ignorar este mensaje de forma segura. Tu contraseña actual seguirá intacta.
              </p>
              <p style="margin:0;font-size:12px;line-height:1.5;color:#94a3b8;word-break:break-all;">
                Si el botón no funciona, copia y pega este enlace en tu navegador:<br/>%s
              </p>
            </td>
          </tr>
        </table>
      </td>
    </tr>
  </table>
</body>
</html>`, safeGreeting, safeURL, ttlMinutes, safeURL)

	textBody := fmt.Sprintf(`%s

Recibimos una solicitud para restablecer la contraseña de tu cuenta en Tryckers.

Abre el siguiente enlace para crear una nueva contraseña (válido por %d minutos y de un solo uso):
%s

Si no solicitaste este cambio, puedes ignorar este mensaje. Tu contraseña actual seguirá intacta.

— Equipo Tryckers`, greeting, ttlMinutes, resetURL)

	return EmailMessage{
		To:       to,
		Subject:  "Recupera tu contraseña de Tryckers",
		HTMLBody: htmlBody,
		TextBody: textBody,
	}
}

// BuildPasswordChangedEmail builds the confirmation email sent after a successful password reset.
func BuildPasswordChangedEmail(to, displayName string) EmailMessage {
	greeting := "Hola,"
	if trimmed := strings.TrimSpace(displayName); trimmed != "" {
		greeting = fmt.Sprintf("Hola %s,", trimmed)
	}
	safeGreeting := html.EscapeString(greeting)

	htmlBody := fmt.Sprintf(`<!DOCTYPE html>
<html lang="es">
<head><meta charset="UTF-8"><title>Tu contraseña de Tryckers fue actualizada</title></head>
<body style="margin:0;padding:0;background-color:#f8fafc;font-family:system-ui,-apple-system,Segoe UI,Roboto,sans-serif;color:#0f172a;">
  <table role="presentation" width="100%%" cellspacing="0" cellpadding="0" style="padding:32px 16px;background-color:#f8fafc;">
    <tr>
      <td align="center">
        <table role="presentation" width="100%%" style="max-width:560px;background-color:#ffffff;border:1px solid #e2e8f0;border-radius:12px;overflow:hidden;">
          <tr>
            <td style="padding:24px 28px;background-color:#0f172a;color:#f8fafc;">
              <strong style="font-size:20px;letter-spacing:1px;">TRYCKERS</strong>
            </td>
          </tr>
          <tr>
            <td style="padding:28px;">
              <p style="margin:0 0 16px;font-size:16px;line-height:1.5;">%s</p>
              <p style="margin:0 0 16px;font-size:15px;line-height:1.6;color:#334155;">
                Te confirmamos que la contraseña de tu cuenta en Tryckers fue actualizada correctamente y que las sesiones anteriores fueron cerradas por seguridad.
              </p>
              <p style="margin:0;font-size:13px;line-height:1.5;color:#64748b;">
                Si no reconoces esta actividad, restablece tu contraseña nuevamente de inmediato o contacta al equipo de Tryckers.
              </p>
            </td>
          </tr>
        </table>
      </td>
    </tr>
  </table>
</body>
</html>`, safeGreeting)

	textBody := fmt.Sprintf(`%s

Te confirmamos que la contraseña de tu cuenta en Tryckers fue actualizada correctamente y que las sesiones anteriores fueron cerradas por seguridad.

Si no reconoces esta actividad, restablece tu contraseña nuevamente de inmediato o contacta al equipo de Tryckers.

— Equipo Tryckers`, greeting)

	return EmailMessage{
		To:       to,
		Subject:  "Tu contraseña de Tryckers fue actualizada",
		HTMLBody: htmlBody,
		TextBody: textBody,
	}
}
