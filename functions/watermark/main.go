// Package main implements the image watermark Lambda (Step 3).

package main

import (
	"bytes"
	"context"
	"fmt"
	_ "golang.org/x/image/webp"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"log"
	"os"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

const (
	watermarkText = "\u00a9 PROCESSED" // © PROCESSED
	jpegQuality   = 90
	// Padding from the bottom-right corner
	paddingRight  = 20
	paddingBottom = 20
)

// input from Step Functions.
type input struct {
	Bucket    string `json:"bucket"`
	Key       string `json:"key"`
	ImageID   string `json:"image_id"`
	Size      int64  `json:"size"`
	Timestamp string `json:"timestamp"`
}

// output returned to Step Functions.
type output struct {
	WatermarkedKey string `json:"watermarked_key"`
	ImageID        string `json:"image_id"`
	DestBucket     string `json:"dest_bucket"`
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
	log.Printf("Watermarking image: bucket=%s key=%s imageId=%s", evt.Bucket, evt.Key, evt.ImageID)

	// Download the original image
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

	bounds := srcImage.Bounds()
	log.Printf("Source image: %dx%d", bounds.Dx(), bounds.Dy())

	// Create an RGBA canvas and draw the source image onto it
	canvas := image.NewRGBA(bounds)
	draw.Draw(canvas, bounds, srcImage, bounds.Min, draw.Src)

	// Apply the text watermark
	applyWatermark(canvas, watermarkText)

	// Encode the watermarked image as JPEG
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, canvas, &jpeg.Options{Quality: jpegQuality}); err != nil {
		return output{}, fmt.Errorf("failed to encode watermarked image: %w", err)
	}

	// Upload to destination bucket
	watermarkedKey := fmt.Sprintf("processing/%s/full.jpg", evt.ImageID)
	_, err = s3Client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(destBucket),
		Key:         aws.String(watermarkedKey),
		Body:        bytes.NewReader(buf.Bytes()),
		ContentType: aws.String("image/jpeg"),
	})
	if err != nil {
		return output{}, fmt.Errorf("failed to upload watermarked image: %w", err)
	}

	log.Printf("Watermarked image uploaded: %s", watermarkedKey)

	return output{
		WatermarkedKey: watermarkedKey,
		ImageID:        evt.ImageID,
		DestBucket:     destBucket,
	}, nil
}

// applyWatermark draws semi-transparent white text with a dark shadow
// in the bottom-right corner of the image.
func applyWatermark(img *image.RGBA, text string) {
	bounds := img.Bounds()
	face := basicfont.Face7x13

	// Measure text width (7px per character in basicfont)
	textWidth := len(text) * 7
	textHeight := 13

	// Calculate position: bottom-right with padding
	// Draw the text multiple times (scaled up) for visibility on high-res images
	scales := []int{1, 2, 3}
	for _, scale := range scales {
		offsetY := bounds.Max.Y - paddingBottom - (scale-1)*(textHeight+5)
		offsetX := bounds.Max.X - paddingRight - textWidth

		if offsetX < 0 || offsetY < 0 {
			continue
		}

		// Draw shadow (dark, semi-transparent)
		drawText(img, face, offsetX+1, offsetY+1, text, color.RGBA{0, 0, 0, 180})

		// Draw main text (white, semi-transparent)
		drawText(img, face, offsetX, offsetY, text, color.RGBA{255, 255, 255, 200})
	}
}

// drawText renders text at the given position using the specified font face and color.
func drawText(img *image.RGBA, face font.Face, x, y int, text string, col color.RGBA) {
	d := &font.Drawer{
		Dst:  img,
		Src:  image.NewUniform(col),
		Face: face,
		Dot:  fixed.Point26_6{X: fixed.I(x), Y: fixed.I(y)},
	}
	d.DrawString(text)
}

func main() {
	lambda.Start(handler)
}
