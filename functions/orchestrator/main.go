// Package main implements the SQS → Step Functions orchestrator Lambda.
//

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/sfn"
)

// stepFunctionInput is the input passed to the Step Functions execution.
type stepFunctionInput struct {
	Bucket    string `json:"bucket"`
	Key       string `json:"key"`
	ImageID   string `json:"image_id"`
	Size      int64  `json:"size"`
	Timestamp string `json:"timestamp"`
}

var (
	sfnClient       *sfn.Client
	stateMachineArn string
)

func init() {
	stateMachineArn = os.Getenv("STATE_MACHINE_ARN")
	if stateMachineArn == "" {
		panic("STATE_MACHINE_ARN environment variable is required")
	}

	cfg, err := config.LoadDefaultConfig(context.Background())
	if err != nil {
		panic(fmt.Sprintf("failed to load AWS config: %v", err))
	}

	sfnClient = sfn.NewFromConfig(cfg)
}

func handler(ctx context.Context, sqsEvent events.SQSEvent) error {
	for _, record := range sqsEvent.Records {
		if err := processRecord(ctx, record); err != nil {
			// Returning an error causes the message to become visible again
			// in SQS after the visibility timeout, enabling automatic retry.
			// After maxReceiveCount (3) failures, it moves to the DLQ.
			return fmt.Errorf("failed to process SQS record %s: %w", record.MessageId, err)
		}
	}
	return nil
}

func processRecord(ctx context.Context, record events.SQSMessage) error {
	log.Printf("Processing SQS message: %s", record.MessageId)

	// Parse the S3 event notification from the SQS message body.
	// S3 sends events wrapped in an SNS-style envelope when going through SQS.
	var s3Event events.S3Event
	if err := json.Unmarshal([]byte(record.Body), &s3Event); err != nil {
		return fmt.Errorf("failed to parse S3 event from SQS body: %w", err)
	}

	// Process each S3 record (usually just one per event)
	for _, s3Record := range s3Event.Records {
		bucket := s3Record.S3.Bucket.Name
		key := s3Record.S3.Object.Key
		size := s3Record.S3.Object.Size
		eventTime := s3Record.EventTime.String()

		// Extract image ID from the key: "uploads/{image_id}/{filename}.ext"
		imageID := extractImageID(key)
		if imageID == "" {
			log.Printf("WARN: Could not extract image ID from key: %s, using key as ID", key)
			imageID = key
		}

		log.Printf("Starting Step Functions execution for image: bucket=%s key=%s imageId=%s size=%d",
			bucket, key, imageID, size)

		// Build the input for Step Functions
		input := stepFunctionInput{
			Bucket:    bucket,
			Key:       key,
			ImageID:   imageID,
			Size:      size,
			Timestamp: eventTime,
		}

		inputJSON, err := json.Marshal(input)
		if err != nil {
			return fmt.Errorf("failed to marshal Step Functions input: %w", err)
		}

		// Start the Step Functions execution
		executionName := fmt.Sprintf("img-%s", imageID)
		_, err = sfnClient.StartExecution(ctx, &sfn.StartExecutionInput{
			StateMachineArn: aws.String(stateMachineArn),
			Name:            aws.String(executionName),
			Input:           aws.String(string(inputJSON)),
		})
		if err != nil {
			return fmt.Errorf("failed to start Step Functions execution: %w", err)
		}

		log.Printf("Successfully started execution: %s", executionName)
	}

	return nil
}

// extractImageID extracts the UUID from the S3 key pattern "uploads/{uuid}/{filename}".
func extractImageID(key string) string {
	parts := strings.Split(key, "/")
	if len(parts) >= 2 {
		// Key format: "uploads/{image_id}/{filename}"
		return parts[1]
	}
	return ""
}

func main() {
	lambda.Start(handler)
}
