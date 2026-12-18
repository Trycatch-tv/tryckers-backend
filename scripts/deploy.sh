#!/usr/bin/env bash
set -euo pipefail

# Deploy script for Tryckers Backend on EC2 via SSM or local execution
# Usage: ./scripts/deploy.sh <IMAGE_TAG> [ECR_REPOSITORY_URL] [AWS_REGION]

IMAGE_TAG="${1:-latest}"
AWS_REGION="${3:-${AWS_REGION:-us-west-2}}"
ECR_REPOSITORY_URL="${2:-${ECR_REPOSITORY_URL:-570743710918.dkr.ecr.${AWS_REGION}.amazonaws.com/tryckers-backend}}"
DEPLOY_DIR="/opt/tryckers"

echo "=== Starting Tryckers Backend Deployment ==="
echo "Target Image: ${ECR_REPOSITORY_URL}:${IMAGE_TAG}"
echo "Region: ${AWS_REGION}"

# Ensure Docker is installed and running
if ! command -v docker &> /dev/null; then
  echo "Installing Docker..."
  sudo yum update -y
  sudo amazon-linux-extras install docker -y || sudo yum install docker -y
  sudo systemctl enable docker
  sudo systemctl start docker
  sudo usermod -aG docker ec2-user || true
fi

# Ensure Docker Compose plugin or binary is available
if ! docker compose version &> /dev/null; then
  echo "Installing Docker Compose..."
  sudo mkdir -p /usr/local/lib/docker/cli-plugins
  sudo curl -SL "https://github.com/docker/compose/releases/download/v2.24.5/docker-compose-linux-x86_64" -o /usr/local/lib/docker/cli-plugins/docker-compose
  sudo chmod +x /usr/local/lib/docker/cli-plugins/docker-compose
  sudo ln -sf /usr/local/lib/docker/cli-plugins/docker-compose /usr/bin/docker-compose || true
fi

# Ensure deployment directory exists
sudo mkdir -p "${DEPLOY_DIR}"
sudo chown -R $(whoami):$(whoami) "${DEPLOY_DIR}"

# Copy compose configuration if running from repo or create it
if [ -f "docker-compose.prod.yml" ]; then
  cp docker-compose.prod.yml "${DEPLOY_DIR}/docker-compose.prod.yml"
fi

cd "${DEPLOY_DIR}"

# Login to Amazon ECR using instance IAM credentials
echo "Logging into Amazon ECR..."
ECR_REGISTRY="${ECR_REPOSITORY_URL%%/*}"
aws ecr get-login-password --region "${AWS_REGION}" | docker login --username AWS --password-stdin "${ECR_REGISTRY}"

# Fetch database URL from SSM Parameter Store if not present
if [ -z "${DATABASE_URL:-}" ]; then
  echo "Retrieving Database URL from SSM Parameter Store..."
  DATABASE_URL=$(aws ssm get-parameter --name "/tryckers/database/url" --with-decryption --region "${AWS_REGION}" --query "Parameter.Value" --output text 2>/dev/null || true)
  export DATABASE_URL
fi

# Fetch JWT secret from SSM Parameter Store if not present
if [ -z "${JWT_SECRET:-}" ]; then
  echo "Retrieving JWT Secret from SSM Parameter Store..."
  JWT_SECRET=$(aws ssm get-parameter --name "/tryckers/jwt/secret" --with-decryption --region "${AWS_REGION}" --query "Parameter.Value" --output text 2>/dev/null || true)
  export JWT_SECRET
fi

# Fetch Frontend Origin from SSM Parameter Store if not present
if [ -z "${FRONTEND_URL:-}" ]; then
  echo "Retrieving Frontend Origin from SSM Parameter Store..."
  FRONTEND_URL=$(aws ssm get-parameter --name "/tryckers/frontend/origin" --region "${AWS_REGION}" --query "Parameter.Value" --output text 2>/dev/null || true)
  export FRONTEND_URL
fi

# Fetch Storage configuration from SSM Parameter Store
if [ -z "${STORAGE_DRIVER:-}" ]; then
  STORAGE_DRIVER=$(aws ssm get-parameter --name "/tryckers/storage/driver" --region "${AWS_REGION}" --query "Parameter.Value" --output text 2>/dev/null || echo "s3")
  export STORAGE_DRIVER
fi

if [ -z "${S3_BUCKET:-}" ]; then
  echo "Retrieving S3 Bucket from SSM Parameter Store..."
  S3_BUCKET=$(aws ssm get-parameter --name "/tryckers/storage/s3-bucket" --region "${AWS_REGION}" --query "Parameter.Value" --output text 2>/dev/null || true)
  export S3_BUCKET
fi

if [ -z "${MEDIA_PUBLIC_BASE_URL:-}" ]; then
  echo "Retrieving Media Public Base URL from SSM Parameter Store..."
  MEDIA_PUBLIC_BASE_URL=$(aws ssm get-parameter --name "/tryckers/storage/media-public-base-url" --region "${AWS_REGION}" --query "Parameter.Value" --output text 2>/dev/null || true)
  export MEDIA_PUBLIC_BASE_URL
fi

# Fetch Email / SES configuration from SSM Parameter Store
if [ -z "${EMAIL_PROVIDER:-}" ]; then
  EMAIL_PROVIDER=$(aws ssm get-parameter --name "/tryckers/email/provider" --region "${AWS_REGION}" --query "Parameter.Value" --output text 2>/dev/null || echo "ses")
  export EMAIL_PROVIDER
fi

if [ -z "${EMAIL_FROM:-}" ]; then
  echo "Retrieving Email From address from SSM Parameter Store..."
  EMAIL_FROM=$(aws ssm get-parameter --name "/tryckers/email/from" --region "${AWS_REGION}" --query "Parameter.Value" --output text 2>/dev/null || true)
  export EMAIL_FROM
fi

if [ -z "${APP_PUBLIC_URL:-}" ]; then
  APP_PUBLIC_URL=$(aws ssm get-parameter --name "/tryckers/email/app-public-url" --region "${AWS_REGION}" --query "Parameter.Value" --output text 2>/dev/null || echo "${FRONTEND_URL}")
  export APP_PUBLIC_URL
fi

if [ -z "${PASSWORD_RESET_TTL_MINUTES:-}" ]; then
  PASSWORD_RESET_TTL_MINUTES=$(aws ssm get-parameter --name "/tryckers/email/reset-ttl-minutes" --region "${AWS_REGION}" --query "Parameter.Value" --output text 2>/dev/null || echo "30")
  export PASSWORD_RESET_TTL_MINUTES
fi

# Validate mandatory production variables
if [ -z "${DATABASE_URL:-}" ]; then
  echo "ERROR: DATABASE_URL is not set and could not be retrieved from SSM parameter /tryckers/database/url"
  exit 1
fi

if [ -z "${JWT_SECRET:-}" ]; then
  echo "ERROR: JWT_SECRET is not set and could not be retrieved from SSM parameter /tryckers/jwt/secret"
  exit 1
fi

if [ -z "${FRONTEND_URL:-}" ]; then
  echo "ERROR: FRONTEND_URL is not set and could not be retrieved from SSM parameter /tryckers/frontend/origin"
  exit 1
fi

if [ "${EMAIL_PROVIDER}" = "ses" ] && [ -z "${EMAIL_FROM:-}" ]; then
  echo "ERROR: EMAIL_FROM is required when EMAIL_PROVIDER=ses (SSM /tryckers/email/from)"
  exit 1
fi

# Reclaim disk space from previous unused images before pulling the new image
echo "Pruning unused Docker resources before pull..."
docker container prune -f || true
docker image prune -af || true

# Pull the new image
echo "Pulling Docker image ${ECR_REPOSITORY_URL}:${IMAGE_TAG}..."
docker pull "${ECR_REPOSITORY_URL}:${IMAGE_TAG}"

# Deploy container
export ECR_REPOSITORY_URL
export IMAGE_TAG
export DATABASE_URL
export JWT_SECRET
export FRONTEND_URL
export STORAGE_DRIVER
export AWS_REGION
export S3_BUCKET
export MEDIA_PUBLIC_BASE_URL
export EMAIL_PROVIDER
export EMAIL_FROM
export APP_PUBLIC_URL
export PASSWORD_RESET_TTL_MINUTES
echo "Updating container with Docker Compose..."
docker compose -f docker-compose.prod.yml up -d --no-deps api

# Health check verification
echo "Validating health check..."
MAX_ATTEMPTS=15
ATTEMPT=1
HEALTHY=false

while [ $ATTEMPT -le $MAX_ATTEMPTS ]; do
  if curl -sf http://localhost:8080/health > /dev/null; then
    echo "Health check passed on attempt ${ATTEMPT}!"
    HEALTHY=true
    break
  fi
  echo "Waiting for backend to be healthy (attempt ${ATTEMPT}/${MAX_ATTEMPTS})..."
  sleep 3
  ATTEMPT=$((ATTEMPT + 1))
done

if [ "$HEALTHY" = false ]; then
  echo "ERROR: Health check failed after ${MAX_ATTEMPTS} attempts!"
  docker compose -f docker-compose.prod.yml logs api --tail=50
  exit 1
fi

# Prune old replaced images after healthy rollout to save disk space
echo "Pruning unused images..."
docker image prune -af || true

echo "=== Deployment Successfully Completed ==="
echo "Deployed Image: ${ECR_REPOSITORY_URL}:${IMAGE_TAG}"
