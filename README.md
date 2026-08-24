# Serverless Event-Driven Image Processing Pipeline

An automated, serverless image processing system built with **Go** and **AWS**. The pipeline accepts high-resolution image uploads, orchestrates parallel transformations (validation, responsive resizing, watermarking, and cataloging), and delivers processed assets globally via a high-speed CDN.

---

## Solution Architecture

![Solution Architecture Diagram](Images/architecture.png)



---

---

## Pipeline Execution & Test Console

The project includes an interactive web console for uploading images, visualizing real-time pipeline status, and previewing generated variants.

![Test Console Output](Images/UiOutput.png)

---

## AWS Services & Component Architecture

### 1. Amazon API Gateway & Upload Generator (`functions/presign`)
- **Role:** Exposes a secure `POST /upload` endpoint for clients.
- **Mechanism:** Generates time-limited (15-minute) S3 Pre-signed URLs with unique UUIDs. This enables direct client-to-S3 uploads, preventing heavy media files from bottlenecking compute layers.

### 2. Amazon S3 (Source & Destination Buckets)
- **Source Bucket (`uploads/`):** Receives client uploads. Configured with automated lifecycle rules (transitions to Standard-IA after 30 days and expires after 90 days) to minimize storage footprint.
- **Destination Bucket (`thumbnails/`, `medium/`, `full/`):** Stores transformed image variants. Access is locked down so only CloudFront Origin Access Control (OAC) can retrieve assets.

![S3 Buckets Overview](Images/S3Buckets.png)

![S3 Destination Bucket Items](Images/S3DestItems.png)

### 3. Amazon SQS (Message Decoupling & DLQ)
- **Processing Queue:** Buffers incoming S3 upload notifications to decouple ingestion from processing, protecting downstream Lambda functions during traffic spikes.
- **Dead-Letter Queue (DLQ):** Automatically isolates poison-pill messages after 3 failed attempts, retaining failed jobs for 14 days for debugging.

![SQS Queues](Images/Sqs.png)

### 4. AWS Lambda Compute Functions (Go)
Written in lightweight, high-performance Go running on ARM64 Graviton architecture:
- **`orchestrator`:** Polls SQS messages and triggers the Step Functions state machine execution.
- **`validate`:** Verifies image headers, magic numbers, dimensions, and supported formats (JPEG, PNG, WebP, GIF).
- **`resize`:** Creates cover-crop thumbnails (150×150 px) and medium-resolution images (800 px width) using Lanczos resampling.
- **`watermark`:** Applies a custom semi-transparent copyright overlay (`© PROCESSED`) on full-resolution images.
- **`store`:** Atomically moves processed variants into final bucket destinations and writes record metadata to DynamoDB.

### 5. AWS Step Functions (Workflow Orchestration)
- Coordinates the multi-step pipeline with native retry logic, exponential backoff, and error branches.
- Executes image resizing and watermarking in parallel branches (`Parallel` state) to minimize end-to-end processing latency.

### 6. Amazon DynamoDB (Metadata Store)
- Stores image catalogs in on-demand (`PAY_PER_REQUEST`) mode.
- Tracks Image IDs, upload timestamps, original dimensions, file sizes, variant paths, and direct CloudFront URLs.

![DynamoDB Items](Images/DynamoDbItems.png)

### 7. Amazon SNS (Notification Service)
- Dispatches automated email notifications upon pipeline completion or failure with full execution details and variant links.

![SNS Topic](Images/SnsTopic.png)

![SNS Subscription](Images/SnsSub.png)

![Email Notification](Images/EmailNotif.png)

### 8. Amazon CloudFront (Global CDN Distribution)
- Serves processed images globally with edge caching.
- Integrated with **Origin Access Control (OAC)** to ensure all traffic goes through the CDN rather than direct public bucket access.

---

## Directory Structure

```
├── Images/                          # System screenshots & architecture assets
│   ├── DynamoDbItems.png
│   ├── EmailNotif.png
│   ├── S3Buckets.png
│   ├── S3DestItems.png
│   ├── SnsSub.png
│   ├── SnsTopic.png
│   ├── Sqs.png
│   ├── UiOutput.png
│   └── architecture.png
├── diagram/                         # AWS Diagram-as-Code (awsdac)
│   └── architecture.yaml
├── functions/                       # Go Lambda functions
│   ├── orchestrator/                # SQS → Step Functions trigger
│   ├── presign/                     # Pre-signed S3 URL generator
│   ├── resize/                      # Thumbnail and medium image generator
│   ├── store/                       # S3 finalizer and DynamoDB writer
│   ├── validate/                    # Image validator (JPEG, PNG, WebP, GIF)
│   └── watermark/                   # Full-resolution text watermarker
├── statemachine/
│   └── image_processing.asl.json    # Step Functions workflow definition (ASL)
├── test-ui/                         # Frontend test console
│   ├── app.js                       # Upload handler & pipeline visualizer
│   ├── index.html                   # Test console interface
│   └── style.css                    # Dark-mode dashboard stylesheet
├── Makefile                         # Build utilities
└── README.md                        # Documentation
```

---

## Processing Workflow Summary

1. **Request Upload:** Client requests a pre-signed S3 URL from API Gateway.
2. **Direct Upload:** Client uploads the image directly to the Source S3 bucket.
3. **Queue Notification:** S3 emits an `ObjectCreated` event to the SQS processing queue.
4. **Workflow Execution:** Orchestrator Lambda consumes the message and triggers Step Functions.
5. **Validation:** Validates file size, integrity, and image headers.
6. **Parallel Processing:** Resizes thumbnail (150px) & medium (800px) while simultaneously watermarking the full image.
7. **Storage & Cataloging:** Moves variants into destination paths and writes metadata to DynamoDB.
8. **Notification & Delivery:** Publishes an SNS email notification, and assets become immediately available worldwide via CloudFront.
