# Amazon SES Domain Identity, Custom MAIL FROM (mail.trycatch.tv), Netlify DNS, IAM, and SSM (WI-012)
# Note: Existing root SPF and _dmarc TXT records on trycatch.tv (Zoho/MailerLite/Brevo) are intentionally
# left untouched. SPF alignment for SES is handled cleanly via the dedicated MAIL FROM subdomain mail.trycatch.tv.

locals {
  ses_mail_from_domain = "${var.ses_mail_from_subdomain}.${var.root_domain}"
}

resource "aws_sesv2_email_identity" "domain" {
  email_identity = var.root_domain

  dkim_signing_attributes {
    next_signing_key_length = "RSA_2048_BIT"
  }

  tags = {
    Project     = var.project_name
    Environment = "prod"
    ManagedBy   = "terraform"
    WorkItem    = "WI-012"
  }
}

resource "aws_sesv2_email_identity_mail_from_attributes" "domain" {
  email_identity         = aws_sesv2_email_identity.domain.email_identity
  behavior_on_mx_failure = "USE_DEFAULT_VALUE"
  mail_from_domain       = local.ses_mail_from_domain
}

# Easy DKIM CNAME records in Netlify DNS (AWS SES Easy DKIM always provisions 3 tokens)
resource "netlify_dns_record" "ses_dkim" {
  count = 3

  zone_id  = data.netlify_dns_zone.trycatch.id
  type     = "CNAME"
  hostname = "${aws_sesv2_email_identity.domain.dkim_signing_attributes[0].tokens[count.index]}._domainkey.${var.root_domain}"
  value    = "${aws_sesv2_email_identity.domain.dkim_signing_attributes[0].tokens[count.index]}.dkim.amazonses.com"
  ttl      = 3600
}

# Custom MAIL FROM MX record for bounces/complaints (mail.trycatch.tv)
resource "netlify_dns_record" "ses_mail_from_mx" {
  zone_id  = data.netlify_dns_zone.trycatch.id
  type     = "MX"
  hostname = local.ses_mail_from_domain
  value    = "feedback-smtp.${var.aws_region}.amazonses.com"
  priority = 10
  ttl      = 3600
}

# Custom MAIL FROM SPF TXT record (mail.trycatch.tv)
resource "netlify_dns_record" "ses_mail_from_spf" {
  zone_id  = data.netlify_dns_zone.trycatch.id
  type     = "TXT"
  hostname = local.ses_mail_from_domain
  value    = "v=spf1 include:amazonses.com ~all"
  ttl      = 3600
}

# Least-privilege SES send policy attached to the existing EC2 backend role
resource "aws_iam_role_policy" "ec2_ses_email" {
  name = "${var.project_name}-ec2-ses-email"
  role = aws_iam_role.ec2_role.name

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Sid    = "AllowSendTransactionalEmailFromVerifiedDomain"
        Effect = "Allow"
        Action = [
          "ses:SendEmail",
          "ses:SendRawEmail"
        ]
        Resource = aws_sesv2_email_identity.domain.arn
        Condition = {
          StringEquals = {
            "ses:FromAddress" = var.email_from
          }
        }
      }
    ]
  })
}

# SSM Parameter Store configuration for production backend rollout
resource "aws_ssm_parameter" "email_provider" {
  name      = "/${var.project_name}/email/provider"
  type      = "String"
  value     = "ses"
  overwrite = true

  tags = {
    Project     = var.project_name
    Environment = "prod"
    ManagedBy   = "terraform"
  }
}

resource "aws_ssm_parameter" "email_from" {
  name      = "/${var.project_name}/email/from"
  type      = "String"
  value     = var.email_from
  overwrite = true

  tags = {
    Project     = var.project_name
    Environment = "prod"
    ManagedBy   = "terraform"
  }
}

resource "aws_ssm_parameter" "app_public_url" {
  name      = "/${var.project_name}/email/app-public-url"
  type      = "String"
  value     = local.frontend_origin
  overwrite = true

  tags = {
    Project     = var.project_name
    Environment = "prod"
    ManagedBy   = "terraform"
  }
}

resource "aws_ssm_parameter" "password_reset_ttl_minutes" {
  name      = "/${var.project_name}/email/reset-ttl-minutes"
  type      = "String"
  value     = tostring(var.password_reset_ttl_minutes)
  overwrite = true

  tags = {
    Project     = var.project_name
    Environment = "prod"
    ManagedBy   = "terraform"
  }
}
