# Serverless Event-Driven Image Processing Pipeline

An automated, serverless image processing system built with **Go** and **AWS**. The pipeline accepts high-resolution image uploads, orchestrates parallel transformations (validation, responsive resizing, watermarking, and cataloging), and delivers processed assets globally via a high-speed CDN.

---

## Solution Architecture

![Solution Architecture Diagram](Images/architecture.png)

```mermaid
flowchart LR
    classDef client fill:#3b82f6,stroke:#1d4ed8,stroke-width:2px,color:#ffffff;
    classDef compute fill:#ff9900,stroke:#d97706,stroke-width:2px,color:#ffffff;
    classDef storage fill:#22c55e,stroke:#15803d,stroke-width:2px,color:#ffffff;
    classDef integration fill:#a855f7,stroke:#7e22ce,stroke-width:2px,color:#ffffff;
    classDef database fill:#3b82f6,stroke:#1d4ed8,stroke-width:2px,color:#ffffff;
    classDef network fill:#06b6d4,stroke:#0e7490,stroke-width:2px,color:#ffffff;

    Client["fa:fa-user Client / Web App<br/>(User Browser)"]:::client

    subgraph AWSCloud ["AWS Cloud (Serverless Pipeline)"]
        style AWSCloud fill:#0f172a,stroke:#334155,color:#f8fafc

        subgraph IngestionTier ["1. Direct Upload & Ingestion Buffer"]
            style IngestionTier fill:#1e293b,stroke:#475569,color:#f8fafc
            APIGW["API Gateway<br/>(POST /upload)"]:::network
            LambdaPresign["Lambda: Presign<br/>(Generate S3 URL)"]:::compute
            S3Source["S3: Source Bucket<br/>(Raw Uploads)"]:::storage
            SQS["SQS: Processing Queue<br/>(Event Buffer)"]:::integration
            DLQ["SQS: Dead-Letter Queue<br/>(DLQ)"]:::integration
        end

        subgraph ProcessingTier ["2. Step Functions Workflow Orchestration"]
            style ProcessingTier fill:#1e293b,stroke:#475569,color:#f8fafc
            LambdaOrch["Lambda: Orchestrator<br/>(SQS Consumer)"]:::compute
            StepFunctions["AWS Step Functions<br/>(State Machine Engine)"]:::integration
            Validate["Lambda: Validate<br/>(Format & Dimensions)"]:::compute
            Resize["Lambda: Resize<br/>(Thumb & Medium)"]:::compute
            Watermark["Lambda: Watermark<br/>(Copyright Stamp)"]:::compute
            Store["Lambda: Store<br/>(Finalize & Catalog)"]:::compute
        end

        subgraph DeliveryTier ["3. Storage, Catalog & CDN Delivery"]
            style DeliveryTier fill:#1e293b,stroke:#475569,color:#f8fafc
            S3Dest["S3: Destination Bucket<br/>(Thumb / Med / Full)"]:::storage
            DynamoDB["DynamoDB Table<br/>(Image Metadata)"]:::database
            SNS["SNS Topic<br/>(Job Notifications)"]:::integration
            CloudFront["CloudFront CDN<br/>(Global Cache + OAC)"]:::network
        end
    end

    %% Client Interactions
    Client -->|1. Request Upload URL| APIGW
    APIGW --> LambdaPresign
    LambdaPresign -->|2. Pre-signed URL| Client
    Client -->|3. Direct PUT Upload| S3Source

    %% Ingestion to Queue & SFN
    S3Source -->|4. s3:ObjectCreated| SQS
    SQS -->|Max 3 Retries| DLQ
    SQS -->|5. Poll Batch| LambdaOrch
    LambdaOrch -->|6. Start Execution| StepFunctions

    %% Workflow Internal Branches
    StepFunctions --> Validate
    Validate -->|Parallel Branch 1| Resize
    Validate -->|Parallel Branch 2| Watermark
    Resize --> Store
    Watermark --> Store

    %% Storage, Metadata & Output Delivery
    Store -->|Save Processed Variants| S3Dest
    Store -->|Save Record Metadata| DynamoDB
    Store -->|Publish Status Alert| SNS
    S3Dest -->|Origin Access Control| CloudFront
    CloudFront -->|Deliver Cached Assets| Client
```

---

## AWS Diagram-as-Code (`awsdac`)

The architecture diagram is defined programmatically in YAML using **AWS Labs [Diagram-as-Code](https://github.com/awslabs/diagram-as-code)** (`awsdac`) under [`diagram/architecture.yaml`](diagram/architecture.yaml):

```yaml
# Generate diagram:
# awsdac diagram/architecture.yaml -o Images/architecture.png -f
Diagram:
  DefinitionFiles:
    - Type: URL
      Url: "https://raw.githubusercontent.com/awslabs/diagram-as-code/main/definitions/definition-for-aws-icons-light.yaml"

  Resources:
    Canvas:
      Type: AWS::Diagram::Canvas
      Direction: horizontal
      Children:
        - ClientApp
        - AWSCloud

    ClientApp:
      Type: AWS::IAM::User
      Title: "Client / Web App\n(User Browser)"

    AWSCloud:
      Type: AWS::Diagram::Cloud
      Title: "AWS Cloud (Serverless Image Pipeline)"
      Direction: horizontal
      Children:
        - IngestionLayer
        - ProcessingLayer
        - DeliveryLayer

    # -------------------------------------------------------------
    # Column 1: Ingestion & Upload Buffer
    # -------------------------------------------------------------
    IngestionLayer:
      Type: AWS::EC2::Subnet
      Title: "1. Direct Upload & SQS Buffer"
      Direction: vertical
      Children:
        - APIGateway
        - PresignLambda
        - SourceBucket
        - ProcessingQueue
        - DeadLetterQueue

    APIGateway:
      Type: AWS::ApiGateway
      Title: "API Gateway\n(POST /upload)"

    PresignLambda:
      Type: AWS::Lambda::Function
      Title: "Lambda: Presign\n(Generate S3 URL)"

    SourceBucket:
      Type: AWS::S3::Bucket
      Title: "S3: Source Bucket\n(Raw Uploads)"

    ProcessingQueue:
      Type: AWS::SQS::Queue
      Title: "SQS: Processing Queue\n(Event Buffer)"

    DeadLetterQueue:
      Type: AWS::SQS::Queue
      Title: "SQS: Dead-Letter Queue\n(DLQ)"

    # -------------------------------------------------------------
    # Column 2: Step Functions Orchestration & Parallel Workers
    # -------------------------------------------------------------
    ProcessingLayer:
      Type: AWS::EC2::Subnet
      Title: "2. Step Functions Workflow"
      Direction: vertical
      Children:
        - OrchestratorLambda
        - StepFunctions
        - ValidateLambda
        - ResizeLambda
        - WatermarkLambda
        - StoreLambda

    OrchestratorLambda:
      Type: AWS::Lambda::Function
      Title: "Lambda: Orchestrator\n(SQS Consumer)"

    StepFunctions:
      Type: AWS::StepFunctions
      Title: "AWS Step Functions\n(Workflow State Machine)"

    ValidateLambda:
      Type: AWS::Lambda::Function
      Title: "Lambda: Validate\n(Format & Dimensions)"

    ResizeLambda:
      Type: AWS::Lambda::Function
      Title: "Lambda: Resize\n(Thumbnail & Medium)"

    WatermarkLambda:
      Type: AWS::Lambda::Function
      Title: "Lambda: Watermark\n(Copyright Stamp)"

    StoreLambda:
      Type: AWS::Lambda::Function
      Title: "Lambda: Store\n(Finalize & Catalog)"

    # -------------------------------------------------------------
    # Column 3: Storage, Catalog, CDN & Notifications
    # -------------------------------------------------------------
    DeliveryLayer:
      Type: AWS::EC2::Subnet
      Title: "3. Storage, CDN & Notifications"
      Direction: vertical
      Children:
        - DestBucket
        - CloudFront
        - DynamoDB
        - SNSTopic

    DestBucket:
      Type: AWS::S3::Bucket
      Title: "S3: Destination Bucket\n(Thumb / Med / Full)"

    CloudFront:
      Type: AWS::CloudFront
      Title: "CloudFront CDN\n(Global Edge + OAC)"

    DynamoDB:
      Type: AWS::DynamoDB::Table
      Title: "DynamoDB Table\n(Image Metadata)"

    SNSTopic:
      Type: AWS::SNS::Topic
      Title: "SNS Topic\n(Job Notifications)"

  Links:
    # 1. Pre-signed URL generation flow
    - Source: ClientApp
      Target: APIGateway
    - Source: APIGateway
      Target: PresignLambda
    - Source: PresignLambda
      Target: ClientApp

    # 2. Direct upload to S3
    - Source: ClientApp
      Target: SourceBucket

    # 3. S3 event to SQS queue & Orchestrator trigger
    - Source: SourceBucket
      Target: ProcessingQueue
    - Source: ProcessingQueue
      Target: DeadLetterQueue
    - Source: ProcessingQueue
      Target: OrchestratorLambda
    - Source: OrchestratorLambda
      Target: StepFunctions

    # 4. Step Functions state machine execution
    - Source: StepFunctions
      Target: ValidateLambda
    - Source: ValidateLambda
      Target: ResizeLambda
    - Source: ValidateLambda
      Target: WatermarkLambda
    - Source: ResizeLambda
      Target: StoreLambda
    - Source: WatermarkLambda
      Target: StoreLambda

    # 5. Output storage, metadata, and delivery
    - Source: StoreLambda
      Target: DestBucket
    - Source: StoreLambda
      Target: DynamoDB
    - Source: StoreLambda
      Target: SNSTopic
    - Source: DestBucket
      Target: CloudFront
    - Source: CloudFront
      Target: ClientApp
```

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
