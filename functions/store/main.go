// Package main implements the store & metadata Lambda (Step 4 — final step).
//
// This function:
// 1. Copies processed images from processing/ to their final paths
//    (thumbnails/, medium/, full/)
// 2. Cleans up the temporary processing/ prefix
// 3. Writes comprehensive metadata to DynamoDB
// 4. Returns the complete record including CloudFront URLs
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// input from Step Functions — merges outputs from Parallel branches.
// The Parallel state returns an array: [resizeOutput, watermarkOutput].
// Step Functions places this under $.processing, so our input includes
// the original fields plus the processing results.
type input struct {
	Bucket     string        `json:"bucket"`
	Key        string        `json:"key"`
	ImageID    string        `json:"image_id"`
	Size       int64         `json:"size"`
	Timestamp  string        `json:"timestamp"`
	Validation validationOut `json:"validation"`
	Processing []interface{} `json:"processing"`
}

type validationOut struct {
	Valid     bool   `json:"valid"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	Format    string `json:"format"`
	SizeBytes int64  `json:"size_bytes"`
}

// imageMetadata is the DynamoDB record structure.
type imageMetadata struct {
	ImageId         string            `dynamodbav:"ImageId"`
	UploadTimestamp string            `dynamodbav:"UploadTimestamp"`
	OriginalKey     string            `dynamodbav:"OriginalKey"`
	OriginalBucket  string            `dynamodbav:"OriginalBucket"`
	Format          string            `dynamodbav:"Format"`
	OriginalWidth   int               `dynamodbav:"OriginalWidth"`
	OriginalHeight  int               `dynamodbav:"OriginalHeight"`
	OriginalSize    int64             `dynamodbav:"OriginalSize"`
	Variants        map[string]string `dynamodbav:"Variants"`
	CloudFrontURLs  map[string]string `dynamodbav:"CloudFrontURLs"`
	Status          string            `dynamodbav:"Status"`
	ProcessedAt     string            `dynamodbav:"ProcessedAt"`
	ExpiresAt       int64             `dynamodbav:"ExpiresAt,omitempty"`
}

// output returned to Step Functions (and included in SNS notification).
type output struct {
	ImageID        string            `json:"image_id"`
	Status         string            `json:"status"`
	Variants       map[string]string `json:"variants"`
	CloudFrontURLs map[string]string `json:"cloudfront_urls"`
}

var (
	s3Client        *s3.Client
	dynamoClient    *dynamodb.Client
	destBucket      string
	metadataTable   string
	cloudfrontDomain string
)

func init() {
	destBucket = os.Getenv("DEST_BUCKET")
	metadataTable = os.Getenv("METADATA_TABLE")
	cloudfrontDomain = os.Getenv("CLOUDFRONT_DOMAIN")

	cfg, err := config.LoadDefaultConfig(context.Background())
	if err != nil {
		panic(fmt.Sprintf("failed to load AWS config: %v", err))
	}

	s3Client = s3.NewFromConfig(cfg)
	dynamoClient = dynamodb.NewFromConfig(cfg)
}

// variant defines a processing/ source key → final destination key mapping.
type variant struct {
	name    string
	srcKey  string
	destKey string
}

func handler(ctx context.Context, evt input) (output, error) {
	log.Printf("Storing results for image: %s", evt.ImageID)

	// Define the variants to move from processing/ to final paths
	variants := []variant{
		{
			name:    "thumbnail",
			srcKey:  fmt.Sprintf("processing/%s/thumbnail.jpg", evt.ImageID),
			destKey: fmt.Sprintf("thumbnails/%s.jpg", evt.ImageID),
		},
		{
			name:    "medium",
			srcKey:  fmt.Sprintf("processing/%s/medium.jpg", evt.ImageID),
			destKey: fmt.Sprintf("medium/%s.jpg", evt.ImageID),
		},
		{
			name:    "full",
			srcKey:  fmt.Sprintf("processing/%s/full.jpg", evt.ImageID),
			destKey: fmt.Sprintf("full/%s.jpg", evt.ImageID),
		},
	}

	variantPaths := make(map[string]string)
	cfURLs := make(map[string]string)

	for _, v := range variants {
		// Copy from processing/ to final path (within the same bucket)
		copySource := fmt.Sprintf("%s/%s", destBucket, v.srcKey)
		_, err := s3Client.CopyObject(ctx, &s3.CopyObjectInput{
			Bucket:     aws.String(destBucket),
			Key:        aws.String(v.destKey),
			CopySource: aws.String(copySource),
		})
		if err != nil {
			return output{}, fmt.Errorf("failed to copy %s to %s: %w", v.srcKey, v.destKey, err)
		}

		// Delete the temporary processing/ object
		_, _ = s3Client.DeleteObject(ctx, &s3.DeleteObjectInput{
			Bucket: aws.String(destBucket),
			Key:    aws.String(v.srcKey),
		})

		variantPaths[v.name] = v.destKey
		cfURLs[v.name] = fmt.Sprintf("https://%s/%s", cloudfrontDomain, v.destKey)

		log.Printf("Moved %s → %s", v.srcKey, v.destKey)
	}

	// Build the DynamoDB metadata record
	now := time.Now().UTC()
	metadata := imageMetadata{
		ImageId:         evt.ImageID,
		UploadTimestamp: evt.Timestamp,
		OriginalKey:     evt.Key,
		OriginalBucket:  evt.Bucket,
		Format:          evt.Validation.Format,
		OriginalWidth:   evt.Validation.Width,
		OriginalHeight:  evt.Validation.Height,
		OriginalSize:    evt.Validation.SizeBytes,
		Variants:        variantPaths,
		CloudFrontURLs:  cfURLs,
		Status:          "COMPLETED",
		ProcessedAt:     now.Format(time.RFC3339),
	}

	// Marshal to DynamoDB attribute values
	item, err := attributevalue.MarshalMap(metadata)
	if err != nil {
		return output{}, fmt.Errorf("failed to marshal DynamoDB item: %w", err)
	}

	// Write to DynamoDB
	_, err = dynamoClient.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(metadataTable),
		Item:      item,
	})
	if err != nil {
		return output{}, fmt.Errorf("failed to write metadata to DynamoDB: %w", err)
	}

	log.Printf("Metadata written to DynamoDB: table=%s imageId=%s", metadataTable, evt.ImageID)

	return output{
		ImageID:        evt.ImageID,
		Status:         "COMPLETED",
		Variants:       variantPaths,
		CloudFrontURLs: cfURLs,
	}, nil
}

func main() {
	lambda.Start(handler)
}
