// Package main implements the image resize Lambda (Step 2).
//
// This function generates two image variants from the uploaded original:
// - Thumbnail: 150×150 cover crop (centered, fills the square)
// - Medium: 800px wide, maintains aspect ratio
//
// Both variants are encoded as JPEG at quality 85 and uploaded to the
// destination bucket under a processing/ prefix for the Store step to finalize.
package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	_ "golang.org/x/image/webp"
	"log"
	"os"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/disintegration/imaging"
)

const (
	thumbnailWidth  = 150
	thumbnailHeight = 150
	mediumWidth     = 800
	jpegQuality     = 85
)

// input from Step Functions (same shape as orchestrator output).
type input struct {
	Bucket    string `json:"bucket"`
	Key       string `json:"key"`
	ImageID   string `json:"image_id"`
	Size      int64  `json:"size"`
	Timestamp string `json:"timestamp"`
}

// output returned to Step Functions.
type output struct {
	ThumbnailKey string `json:"thumbnail_key"`
	MediumKey    string `json:"medium_key"`
	ImageID      string `json:"image_id"`
	DestBucket   string `json:"dest_bucket"`
}

var (
	s3Client   *s3.Client
	srcBucket  string
	destBucket string
)

func init() {
	srcBucket = os.Getenv("SOURCE_BUCKET")
	destBucket = os.Getenv("DEST_BUCKET")

	cfg, err := config.LoadDefaultConfig(context.Background())
	if err != nil {
		panic(fmt.Sprintf("failed to load AWS config: %v", err))
	}
	s3Client = s3.NewFromConfig(cfg)
}

func handler(ctx context.Context, evt input) (output, error) {
	log.Printf("Resizing image: bucket=%s key=%s imageId=%s", evt.Bucket, evt.Key, evt.ImageID)

	// Download the original image from S3
	getResult, err := s3Client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(evt.Bucket),
		Key:    aws.String(evt.Key),
	})
	if err != nil {
		return output{}, fmt.Errorf("failed to download source image: %w", err)
	}
	defer getResult.Body.Close()

	// Decode the image
	srcImage, _, err := image.Decode(getResult.Body)
	if err != nil {
		return output{}, fmt.Errorf("failed to decode image: %w", err)
	}

	log.Printf("Source image decoded: %dx%d", srcImage.Bounds().Dx(), srcImage.Bounds().Dy())

	// --- Generate Thumbnail (150×150 cover crop) ---
	thumbnail := imaging.Fill(srcImage, thumbnailWidth, thumbnailHeight, imaging.Center, imaging.Lanczos)
	thumbnailKey := fmt.Sprintf("processing/%s/thumbnail.jpg", evt.ImageID)
	if err := uploadImage(ctx, thumbnail, destBucket, thumbnailKey); err != nil {
		return output{}, fmt.Errorf("failed to upload thumbnail: %w", err)
	}
	log.Printf("Thumbnail uploaded: %s", thumbnailKey)

	// --- Generate Medium (800px wide, maintain aspect ratio) ---
	medium := imaging.Resize(srcImage, mediumWidth, 0, imaging.Lanczos)
	mediumKey := fmt.Sprintf("processing/%s/medium.jpg", evt.ImageID)
	if err := uploadImage(ctx, medium, destBucket, mediumKey); err != nil {
		return output{}, fmt.Errorf("failed to upload medium: %w", err)
	}
	log.Printf("Medium uploaded: %s", mediumKey)

	return output{
		ThumbnailKey: thumbnailKey,
		MediumKey:    mediumKey,
		ImageID:      evt.ImageID,
		DestBucket:   destBucket,
	}, nil
}

// uploadImage encodes an image as JPEG and uploads it to S3.
func uploadImage(ctx context.Context, img image.Image, bucket, key string) error {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: jpegQuality}); err != nil {
		return fmt.Errorf("failed to encode JPEG: %w", err)
	}

	_, err := s3Client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(bucket),
		Key:         aws.String(key),
		Body:        bytes.NewReader(buf.Bytes()),
		ContentType: aws.String("image/jpeg"),
	})
	return err
}

func main() {
	lambda.Start(handler)
}
