---
id: WI-012
title: Implementar recuperación de contraseña con Amazon SES
type: feature
priority: high
status: ready
created: 2026-12-17
repos:
  - tryckers-backend
  - tryckers-frontend
modules:
  - core
  - frontend
domains:
  - Authentication
  - Email
  - Security
  - Infrastructure
---

# WI-012 — Implementar recuperación de contraseña con Amazon SES

## 1. Contexto y Hallazgos del Diagnóstico Inicial

- **Frontend (`tryckers-frontend`):** En `src/app/auth/pages/login-page/login-page.component.html:45`, el enlace `Forgot your password?` apunta actualmente a `#`. Las rutas `/auth/forgot-password` y `/auth/reset-password` no existen en `src/app/auth/auth.routes.ts`.
- **Backend (`tryckers-backend`):** Ya utiliza `github.com/aws/aws-sdk-go-v2` (para S3), migraciones versionadas en `src/internal/migrations/` y configuración productiva vía AWS SSM Parameter Store en `scripts/deploy.sh` + `docker-compose.prod.yml`.
- **Infraestructura Terraform:** `infra/netlify-dns.tf` ya gestiona la zona DNS autoritativa de `trycatch.tv` en Netlify (`data "netlify_dns_zone" "trycatch"`), e `infra/s3-media.tf` ya adjunta políticas IAM de mínimo privilegio al rol `aws_iam_role.ec2_role`.
- **Estado actual de Amazon SES (`us-west-2`, verificado 2026-12-17):**
  - `ProductionAccessEnabled: false` (**cuenta actualmente en SES Sandbox**, cuota `200/24h`, `1/s`).
  - Identidades actuales: `judlup.dev` (inactiva) y `info@domoteco.com` (activa). **`trycatch.tv` aún no está verificada en SES.**
  - **Prerrequisito de producción (AC-21):** Se debe tramitar la solicitud de salida de Sandbox en AWS SES (`us-west-2`) en paralelo a la implementación. En Sandbox se pueden probar envíos reales contra correos verificados.

## 2. Arquitectura y Decisiones Técnicas Refinadas

### 2.1. Seguridad del Token e Invalidación de Sesiones (Sin Redis / Sin Session Store)
1. **Generación y persistencia de tokens:**
   - 32 bytes aleatorios criptográficos (`crypto/rand`), codificados en `base64.RawURLEncoding` para el enlace de correo (`${APP_PUBLIC_URL}/auth/reset-password?token=<raw>`).
   - Almacenamiento exclusivo del hash `SHA-256` (hex) en tabla `password_reset_tokens` (`id`, `user_id` FK `ON DELETE CASCADE`, `token_hash` UNIQUE, `expires_at`, `used_at`, `created_at`) con índice en `(user_id, used_at)` y `expires_at`.
   - Vigencia por defecto: `PASSWORD_RESET_TTL_MINUTES=30`.
   - Al emitir un nuevo token para `user_id`, se invalidan los tokens previos no usados (`UPDATE password_reset_tokens SET used_at = NOW() WHERE user_id = ? AND used_at IS NULL`).
   - Consumo atómico en transacción SQL: `UPDATE password_reset_tokens SET used_at = NOW() WHERE id = ? AND used_at IS NULL AND expires_at > NOW()` verificando `RowsAffected == 1` (evita condiciones de carrera / reutilización concurrente).
2. **Invalidación de sesiones JWT anteriores (`AC-13`):**
   - Agregar columna nullable `password_changed_at TIMESTAMP WITH TIME ZONE` en `users` (migración idempotente).
   - Al completar `ResetPassword`, actualizar atómicamente `users.password` (bcrypt existente) y `users.password_changed_at = NOW()`.
   - Validar en `AuthMiddleware` y en `RefreshToken`: si el usuario tiene `password_changed_at != nil` y el claim `iat` del JWT es anterior (`iat < password_changed_at.Unix()`), rechazar con `HTTP 401`.
   - Estrategia 100% compatible con JWT actual sin añadir Redis ni gestión completa de sesiones.
3. **Protección contra abuso y enumeración (`AC-10`, `AC-11`):**
   - `POST /api/v1/auth/forgot-password` devuelve siempre `HTTP 200` con mensaje uniforme:
     `"Si existe una cuenta asociada a este correo, recibirás un enlace para restablecer tu contraseña."`
   - Rate limiter en memoria (ventana deslizante) por IP y por email normalizado en `forgot-password`, y por IP en `reset-password` (HTTP `429` cuando excede el umbral).
   - Nunca registrar tokens en claro, hashes ni contraseñas en logs.

### 2.2. Servicio de Correo Desacoplado (`src/internal/services/email/`)
- Interfaz `EmailSender`:
  ```go
  type EmailMessage struct {
      To       string
      Subject  string
      HTMLBody string
      TextBody string
  }

  type EmailSender interface {
      Send(ctx context.Context, message EmailMessage) error
  }
  ```
- Implementaciones:
  - `SESEmailSender`: `github.com/aws/aws-sdk-go-v2/service/sesv2`, timeout por contexto (10s), credenciales por cadena estándar AWS SDK (IAM Role en EC2, perfil AWS CLI en Dev).
  - `MockEmailSender`: para pruebas unitarias y desarrollo local sin conexión a SES (default cuando `EMAIL_PROVIDER=mock`).
- Plantillas HTML + texto plano con identidad Tryckers:
  1. **Recuperación:** asunto `Recupera tu contraseña de Tryckers` (enlace temporal, vigencia 30 min, aviso de ignorar si no se solicitó).
  2. **Confirmación:** asunto `Tu contraseña de Tryckers fue actualizada` (sin contraseña ni datos sensibles).

### 2.3. Infraestructura AWS — Terraform (`tryckers-backend/infra/`)
- Nuevo archivo `infra/ses.tf`:
  - `aws_sesv2_email_identity` para el dominio `var.root_domain` (`trycatch.tv`) con Easy DKIM.
  - Registros DNS en `netlify_dns_record` (`data.netlify_dns_zone.trycatch`):
    - 3 registros `CNAME` para DKIM (`<token>._domainkey.trycatch.tv`).
    - Subdominio MAIL FROM (`mail.trycatch.tv` con `MX` + `TXT` SPF), dejando intactos los registros TXT SPF y `_dmarc.trycatch.tv` existentes (Zoho/MailerLite/Brevo).
  - Política IAM `aws_iam_role_policy.ec2_ses_email` sobre `aws_iam_role.ec2_role` con `ses:SendEmail` / `ses:SendRawEmail` restringida a la identidad verificada y `Condition { StringEquals = { "ses:FromAddress" = "no-reply@trycatch.tv" } }`.
  - Parámetros AWS SSM: `/tryckers/email/provider`, `/tryckers/email/from`, `/tryckers/email/app-public-url`, `/tryckers/email/reset-ttl-minutes`.
- **Desarrollo local:** `EMAIL_PROVIDER=mock` por defecto, o `EMAIL_PROVIDER=ses` con perfil AWS CLI autorizado (sin infraestructura de cómputo adicional en AWS).

### 2.4. Frontend Angular (`tryckers-frontend`)
- Enlace en `login-page.component.html`: apuntar `Forgot your password?` a `routerLink="/auth/forgot-password"`.
- Nuevas rutas públicas en `src/app/auth/auth.routes.ts`:
  - `/auth/forgot-password` → `ForgotPasswordPageComponent`
  - `/auth/reset-password` → `ResetPasswordPageComponent` (lee `token` de `queryParams`)
- `AuthService`: agregar `forgotPassword(email: string)` y `resetPassword(token: string, password: string)`.
- `auth.interceptor.ts` y `error.interceptor.ts`: incluir `/auth/forgot-password` y `/auth/reset-password` como endpoints públicos de auth (sin Bearer ni refresh 401).
- Diseño responsivo, accesible y compatible con Light Mode y Dark Mode mediante variables `--ui-*`.

## 3. Plan de Implementación por Fases

1. **Fase 1 — Infraestructura Terraform + SES (`infra/ses.tf`, `variables.tf`, `outputs.tf`):** verificar TXT existentes en Netlify DNS, aplicar identidad SES + DKIM/SPF/DMARC + IAM + SSM; iniciar solicitud de salida de Sandbox en AWS SES (`us-west-2`).
2. **Fase 2 — Backend Core (`tryckers-backend`):**
   - Config (`EMAIL_PROVIDER`, `EMAIL_FROM`, `APP_PUBLIC_URL`, `PASSWORD_RESET_TTL_MINUTES`).
   - Migración (`password_reset_tokens` + `users.password_changed_at`).
   - Paquete `src/internal/services/email/` (`EmailSender`, `SESEmailSender`, `MockEmailSender`, plantillas HTML/TXT).
   - `PasswordResetRepository`, `PasswordResetService`, `PasswordResetHandler`, rate limiter middleware.
   - Verificación `password_changed_at` en `AuthMiddleware` y `RefreshToken`.
   - Rutas `POST /api/v1/auth/forgot-password` y `POST /api/v1/auth/reset-password`.
   - Actualización de `.env.example`, `docker-compose.prod.yml`, `scripts/deploy.sh`.
   - Pruebas unitarias e integración (expiración, reutilización, concurrencia, enumeración, fallo SES, rate limit, invalidación de JWT previos).
3. **Fase 3 — Frontend Angular (`tryckers-frontend`):**
   - `ForgotPasswordPageComponent` y `ResetPasswordPageComponent` (Light/Dark Mode + móvil).
   - Enlace desde Login, métodos en `AuthService`, exclusiones en interceptores.
   - Pruebas unitarias (Karma/ChromeHeadless) y `ng build`.
4. **Fase 4 — Despliegue y Verificación E2E:**
   - Despliegue backend (`Backend CD`) y frontend (Amplify).
   - Validación real de envío de correos vía Amazon SES y cierre de `WI-012` en `completed/`.

## 4. Criterios de Aceptación (AC-01 a AC-26)
- [ ] AC-01..AC-06: Frontend (`/auth/forgot-password`, `/auth/reset-password`, enlace login, validaciones, Light/Dark/móvil).
- [ ] AC-07..AC-14: Backend (endpoints, tokens seguros 32B SHA-256 30m single-use, sin enumeración, rate limit, bcrypt, invalidación de sesiones previas, login con nueva clave).
- [ ] AC-15..AC-21: Amazon SES (Terraform + Netlify DNS, IAM Role EC2, envío recuperación y confirmación, interfaz reutilizable, mock local + SES dev, salida de Sandbox en producción).
- [ ] AC-22..AC-26: Pruebas unitarias/integración, cero regresiones en login/register/refresh, verificación en producción y documentación en Kaddo.
