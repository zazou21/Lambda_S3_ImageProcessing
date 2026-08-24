// Package main implements a Lambda function that generates pre-signed S3 URLs

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/google/uuid"
)

// request represents the JSON body from the client.
type request struct {
	Filename    string `json:"filename"`
	ContentType string `json:"content_type"`
}

// response is the JSON body returned to the client.
type response struct {
	UploadURL string `json:"upload_url"`
	ImageID   string `json:"image_id"`
	Key       string `json:"key"`
	Bucket    string `json:"bucket"`
	ExpiresIn int    `json:"expires_in_seconds"`
}

var (
	s3Client      *s3.Client
	presignClient *s3.PresignClient
	sourceBucket  string
)

// init runs once during cold start — initializes AWS SDK clients.
func init() {
	sourceBucket = os.Getenv("SOURCE_BUCKET")

	cfg, err := config.LoadDefaultConfig(context.Background())
	if err != nil {
		panic(fmt.Sprintf("failed to load AWS config: %v", err))
	}

	s3Client = s3.NewFromConfig(cfg)
	presignClient = s3.NewPresignClient(s3Client)
}

// allowedContentTypes defines the image MIME types we accept.
var allowedContentTypes = map[string]bool{
	"image/jpeg": true,
	"image/png":  true,
	"image/webp": true,
	"image/gif":  true,
}

func handler(ctx context.Context, apiEvent events.APIGatewayProxyRequest) (events.APIGatewayProxyResponse, error) {
	// CORS headers applied to all responses
	headers := map[string]string{
		"Content-Type":                 "application/json",
		"Access-Control-Allow-Origin":  "*",
		"Access-Control-Allow-Headers": "Content-Type",
		"Access-Control-Allow-Methods": "POST,OPTIONS",
	}

	// Handle CORS preflight
	if apiEvent.HTTPMethod == "OPTIONS" {
		return events.APIGatewayProxyResponse{
			StatusCode: http.StatusOK,
			Headers:    headers,
		}, nil
	}

	// Parse request body
	var req request
	if err := json.Unmarshal([]byte(apiEvent.Body), &req); err != nil {
		return errorResponse(headers, http.StatusBadRequest, "Invalid request body: %v", err)
	}

	// Validate filename
	if req.Filename == "" {
		return errorResponse(headers, http.StatusBadRequest, "filename is required")
	}

	// Validate content type
	if req.ContentType == "" {
		req.ContentType = "image/jpeg" // default
	}
	if !allowedContentTypes[req.ContentType] {
		return errorResponse(headers, http.StatusBadRequest,
			"Unsupported content type: %s. Allowed: jpeg, png, webp, gif", req.ContentType)
	}

	// Generate unique image ID and S3 key
	imageID := uuid.New().String()
	ext := extensionFromContentType(req.ContentType)
	key := fmt.Sprintf("uploads/%s/%s%s", imageID, sanitizeFilename(req.Filename), ext)

	// Generate pre-signed PUT URL (15-minute expiry)
	presignResult, err := presignClient.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(sourceBucket),
		Key:         aws.String(key),
		ContentType: aws.String(req.ContentType),
	}, func(opts *s3.PresignOptions) {
		opts.Expires = 15 * time.Minute
	})
	if err != nil {
		return errorResponse(headers, http.StatusInternalServerError,
			"Failed to generate pre-signed URL: %v", err)
	}

	// Build response
	resp := response{
		UploadURL: presignResult.URL,
		ImageID:   imageID,
		Key:       key,
		Bucket:    sourceBucket,
		ExpiresIn: 900, // 15 minutes in seconds
	}

	body, _ := json.Marshal(resp)
	return events.APIGatewayProxyResponse{
		StatusCode: http.StatusOK,
		Headers:    headers,
		Body:       string(body),
	}, nil
}

// errorResponse builds a standardized error response.
func errorResponse(headers map[string]string, status int, format string, args ...interface{}) (events.APIGatewayProxyResponse, error) {
	msg := fmt.Sprintf(format, args...)
	body, _ := json.Marshal(map[string]string{"error": msg})
	return events.APIGatewayProxyResponse{
		StatusCode: status,
		Headers:    headers,
		Body:       string(body),
	}, nil
}

// extensionFromContentType maps MIME types to file extensions.
func extensionFromContentType(ct string) string {
	switch ct {
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	default:
		return ".jpg"
	}
}

// sanitizeFilename removes the extension and any path separators.
func sanitizeFilename(name string) string {
	// Remove extension
	if idx := strings.LastIndex(name, "."); idx != -1 {
		name = name[:idx]
	}
	// Replace path separators and spaces
	name = strings.ReplaceAll(name, "/", "_")
	name = strings.ReplaceAll(name, "\\", "_")
	name = strings.ReplaceAll(name, " ", "_")
	return name
}

func main() {
	lambda.Start(handler)
}
