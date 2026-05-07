package s3

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/gofrs/uuid/v5"

	cfg "gothreads/internal/config"
)

type S3Client struct {
	client    *s3.Client
	bucket    string
	publicURL string
	logger    *slog.Logger
}

func NewS3Client(s3Cfg cfg.S3, logger *slog.Logger) (*S3Client, error) {
	awsCfg, err := awsconfig.LoadDefaultConfig(context.Background(),
		awsconfig.WithRegion(s3Cfg.Region),
		awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(
			s3Cfg.AccessKey,
			s3Cfg.SecretKey,
			"",
		)),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to load aws config: %w", err)
	}

	client := s3.NewFromConfig(awsCfg, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(s3Cfg.Endpoint)
		o.UsePathStyle = true
	})

	return &S3Client{
		client:    client,
		bucket:    s3Cfg.Bucket,
		publicURL: s3Cfg.PublicURL,
		logger:    logger,
	}, nil
}

func (s *S3Client) UploadImage(ctx context.Context, userID uuid.UUID, data []byte, key string, contentType string) error {
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(s.bucket),
		Key:         aws.String(key),
		Body:        bytes.NewReader(data),
		ContentType: aws.String(contentType),
	})
	if err != nil {
		return fmt.Errorf("failed to put object %s: %w", key, err)
	}

	s.logger.DebugContext(ctx, "uploaded image", "key", key, "size", len(data))
	return nil
}

func (s *S3Client) GetImage(ctx context.Context, key string) ([]byte, string, error) {
	resp, err := s.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return nil, "", fmt.Errorf("failed to get object %s: %w", key, err)
	}
	defer func() { _ = resp.Body.Close() }()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", fmt.Errorf("failed to read object %s: %w", key, err)
	}

	return data, aws.ToString(resp.ContentType), nil
}

func (s *S3Client) DeleteImage(ctx context.Context, key string) error {
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return fmt.Errorf("failed to delete object %s: %w", key, err)
	}

	s.logger.DebugContext(ctx, "deleted image", "key", key)
	return nil
}

func (s *S3Client) EnsureBucket(ctx context.Context) error {
	_, err := s.client.HeadBucket(ctx, &s3.HeadBucketInput{
		Bucket: aws.String(s.bucket),
	})
	if err == nil {
		s.logger.InfoContext(ctx, "bucket already exists", "bucket", s.bucket)
		return nil
	}

	_, err = s.client.CreateBucket(ctx, &s3.CreateBucketInput{
		Bucket: aws.String(s.bucket),
	})
	if err != nil {
		var bae *types.BucketAlreadyExists
		if errors.As(err, &bae) {
			s.logger.InfoContext(ctx, "bucket already exists", "bucket", s.bucket)
			return nil
		}
		var boe *types.BucketAlreadyOwnedByYou
		if errors.As(err, &boe) {
			s.logger.InfoContext(ctx, "bucket already exists", "bucket", s.bucket)
			return nil
		}
		return fmt.Errorf("failed to create bucket %s: %w", s.bucket, err)
	}

	s.logger.InfoContext(ctx, "bucket created", "bucket", s.bucket)
	return nil
}

func GenerateItemKey(userID uuid.UUID, suffix string) string {
	id := uuid.Must(uuid.NewV7())
	return fmt.Sprintf("items/%s/%s_%s", userID.String(), id.String(), suffix)
}

func ImageURL(publicURL, bucket, key string) string {
	return fmt.Sprintf("%s/%s/%s", publicURL, bucket, key)
}