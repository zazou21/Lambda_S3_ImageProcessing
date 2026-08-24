// Package main implements the image validation Lambda (Step 1).
//
// This function validates that the uploaded file is a genuine image by:
// 1. Checking the S3 object exists and is within size limits
// 2. Downloading the image header to detect format via Go's image.DecodeConfig
// 3. Extracting width/height dimensions
// 4. Returning validation results for downstream steps
package main

import (
	"context"
	"fmt"
	"image"
	// Register image format decoders
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	_ "golang.org/x/image/webp"
	"log"
	"strings"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

const maxImageSizeBytes = 25 * 1024 * 1024 // 25 MB

// input is the event from Step Functions.
type input struct {
	Bucket    string `json:"bucket"`
	Key       string `json:"key"`
	ImageID   string `json:"image_id"`
	Size      int64  `json:"size"`
	Timestamp string `json:"timestamp"`
}

// output is returned to Step Functions for downstream steps.
type output struct {
	Valid    bool   `json:"valid"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Format   string `json:"format"`
	SizeBytes int64 `json:"size_bytes"`
	Message  string `json:"message"`
}

var s3Client *s3.Client

func init() {
	cfg, err := config.LoadDefaultConfig(context.Background())
	if err != nil {
		panic(fmt.Sprintf("failed to load AWS config: %v", err))
	}
	s3Client = s3.NewFromConfig(cfg)
}

func handler(ctx context.Context, evt input) (output, error) {
	log.Printf("Validating image: bucket=%s key=%s imageId=%s", evt.Bucket, evt.Key, evt.ImageID)

	// Step 1: Check file size from the event metadata
	if evt.Size > maxImageSizeBytes {
		return output{
			Valid:   false,
			Message: fmt.Sprintf("File too large: %d bytes (max %d bytes)", evt.Size, maxImageSizeBytes),
		}, nil
	}

	// Step 2: Head the object to verify it exists and get metadata
	headResult, err := s3Client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(evt.Bucket),
		Key:    aws.String(evt.Key),
	})
	if err != nil {
		return output{}, fmt.Errorf("failed to head S3 object: %w", err)
	}

	contentType := ""
	if headResult.ContentType != nil {
		contentType = *headResult.ContentType
	}

	// Verify content type is an image
	if contentType != "" && !strings.HasPrefix(contentType, "image/") {
		return output{
			Valid:   false,
			Message: fmt.Sprintf("Invalid content type: %s (expected image/*)", contentType),
		}, nil
	}

	// Step 3: Download the image to decode its config (format + dimensions)
	getResult, err := s3Client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(evt.Bucket),
		Key:    aws.String(evt.Key),
	})
	if err != nil {
		return output{}, fmt.Errorf("failed to get S3 object: %w", err)
	}
	defer getResult.Body.Close()

	// image.DecodeConfig reads only the header — efficient for large files
	imgConfig, format, err := image.DecodeConfig(getResult.Body)
	if err != nil {
		return output{
			Valid:   false,
			Message: fmt.Sprintf("Not a valid image or unsupported format: %v", err),
		}, nil
	}

	// Validate dimensions (sanity check)
	if imgConfig.Width == 0 || imgConfig.Height == 0 {
		return output{
			Valid:   false,
			Message: "Image has zero-dimension width or height",
		}, nil
	}

	actualSize := int64(0)
	if headResult.ContentLength != nil {
		actualSize = *headResult.ContentLength
	}

	log.Printf("Validation passed: format=%s width=%d height=%d size=%d",
		format, imgConfig.Width, imgConfig.Height, actualSize)

	return output{
		Valid:     true,
		Width:     imgConfig.Width,
		Height:    imgConfig.Height,
		Format:    format,
		SizeBytes: actualSize,
		Message:   "Image is valid",
	}, nil
}

func main() {
	lambda.Start(handler)
}
