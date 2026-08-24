# Serverless Image Processing Pipeline

A production-grade, event-driven image processing pipeline built with **AWS SAM** and **Go**. Uploads to an S3 source bucket publish events to an SQS queue. A Lambda function polls the queue and starts a Step Functions workflow that validates, resizes, watermarks, and stores images. CloudFront serves the processed images globally.

## Architecture

```
Client → API Gateway → Lambda (Presign) → S3 Source Bucket
                                              ↓
                                         SQS Queue ←→ DLQ
                                              ↓
                                    Lambda (Orchestrator)
                                              ↓
                                       Step Functions
                                     ┌────────┴────────┐
                                     ↓                  ↓
                              Validate Image     ╔══════════════╗
                                     ↓           ║   Parallel   ║
                                     ↓           ╠══════════════╣
                              ┌──────┴──────┐    ║ Resize       ║
                              │  Resize     │    ║ Watermark    ║
                              │  Watermark  │    ╚══════════════╝
                              └──────┬──────┘
                                     ↓
                              Store + DynamoDB
                                     ↓
                              SNS Notification
                                     ↓
                     S3 Dest Bucket → CloudFront → Client
```

## AWS Services Used

| Service | Purpose |
|---------|---------|
| **S3** (source) | Upload target with lifecycle rules (→ IA 30d → expire 90d) |
| **S3** (destination) | Processed images, OAC-restricted to CloudFront |
| **SQS + DLQ** | Decouples events from processing; DLQ after 3 retries |
| **Lambda** (×6) | Presign, Orchestrator, Validate, Resize, Watermark, Store |
| **Step Functions** | Orchestrates validate → parallel(resize, watermark) → store |
| **API Gateway** | REST endpoint for pre-signed URL generation |
| **DynamoDB** | Image metadata store (dimensions, paths, status, timestamps) |
| **CloudFront** | Global CDN with OAC for secure S3 access |
| **SNS** | Email notifications on job completion or failure |

## Prerequisites

- [AWS SAM CLI](https://docs.aws.amazon.com/serverless-application-model/latest/developerguide/install-sam-cli.html)
- [Go 1.24+](https://go.dev/dl/)
- [AWS CLI](https://aws.amazon.com/cli/) configured with valid credentials
- [Docker](https://www.docker.com/) (for `sam local` testing)

## Quick Start

```bash
# 1. Tidy dependencies and build
make build

# 2. Validate the template
make validate

# 3. Deploy (first time — interactive)
make deploy-guided

# 4. Deploy (subsequent — uses saved config)
make deploy
```

## Local Testing

```bash
# Start local API Gateway
make local-api

# Test pre-signed URL generation
curl -X POST http://localhost:3000/upload \
  -H "Content-Type: application/json" \
  -d '{"filename": "photo.jpg", "content_type": "image/jpeg"}'

# Invoke a specific function
make test-presign
make test-validate
```

## Usage Flow

1. **Get upload URL**: `POST /upload` with `{ "filename": "photo.jpg", "content_type": "image/jpeg" }`
2. **Upload image**: `PUT` to the returned pre-signed URL
3. **Automatic processing**: S3 → SQS → Lambda → Step Functions (validate → resize + watermark → store)
4. **Access images**: Via CloudFront URLs returned in the DynamoDB metadata

## Project Structure

```
├── template.yaml                    # SAM template (all infrastructure)
├── samconfig.toml                   # Deploy configuration
├── Makefile                         # Build & deploy shortcuts
├── statemachine/
│   └── image_processing.asl.json    # Step Functions workflow (ASL)
├── functions/
│   ├── presign/                     # Pre-signed URL generator
│   ├── orchestrator/                # SQS → Step Functions bridge
│   ├── validate/                    # Image format/size validator
│   ├── resize/                      # Thumbnail + medium generator
│   ├── watermark/                   # Text watermark applicator
│   └── store/                       # Final storage + DynamoDB writer
└── events/                          # Test event payloads
```

## Configuration

Edit `samconfig.toml` to customize:
- `stack_name` — CloudFormation stack name
- `region` — AWS region
- `NotificationEmail` — SNS notification recipient

## Cleanup

```bash
# Delete the entire stack and all resources
make destroy
```
