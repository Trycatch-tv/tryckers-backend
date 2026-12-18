output "amplify_app_id" {
  value = aws_amplify_app.frontend.id
}

output "db_endpoint" {
  value = aws_db_instance.database.endpoint
}

output "ecr_repository_url" {
  value = aws_ecr_repository.backend_repo.repository_url
}

output "ec2_public_ip" {
  value       = aws_eip.backend_eip.public_ip
  description = "Static Elastic IP of the EC2 backend instance"
}

output "ec2_instance_id" {
  value       = aws_instance.backend.id
  description = "EC2 Instance ID for SSM deployment"
}

output "deploy_role_arn" {
  value       = aws_iam_role.github_deploy_role.arn
  description = "IAM Role ARN for GitHub Actions OIDC deploy"
}

output "api_base_url" {
  value       = local.api_base_url
  description = "Public backend API URL"
}

output "frontend_origin" {
  value       = local.frontend_origin
  description = "Public origin of the frontend"
}

output "cloudfront_domain_name" {
  value       = aws_cloudfront_distribution.api_distribution.domain_name
  description = "CloudFront HTTPS domain name for the backend API"
}

output "netlify_zone_id" {
  value       = data.netlify_dns_zone.trycatch.id
  description = "Reused Netlify DNS zone ID for trycatch.tv"
}

output "acm_certificate_arn" {
  value       = aws_acm_certificate.api.arn
  description = "ACM certificate ARN (us-east-1) for backend custom domain"
}

output "media_bucket_name" {
  value       = aws_s3_bucket.media_storage.bucket
  description = "Production S3 media storage bucket name"
}

output "media_public_base_url" {
  value       = local.effective_api_origin
  description = "Public CloudFront base URL for S3 media delivery"
}

output "ses_domain_identity_arn" {
  value       = aws_sesv2_email_identity.domain.arn
  description = "Amazon SES domain identity ARN for trycatch.tv"
}

output "ses_mail_from_domain" {
  value       = local.ses_mail_from_domain
  description = "Custom MAIL FROM subdomain configured for Amazon SES"
}

output "ses_email_from" {
  value       = var.email_from
  description = "Authorized sender email address for Amazon SES"
}



