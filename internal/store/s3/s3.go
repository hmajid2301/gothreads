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
	"gothreads/internal/service"
	"gothreads/internal/service/imageprocessing"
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

func (s *S3Client) PutImage(ctx context.Context, key string, data []byte, contentType string) error {
	return s.UploadImage(ctx, uuid.Nil, data, key, contentType)
}

func (s *S3Client) PutFile(ctx context.Context, key string, body io.ReadSeeker, contentType string) error {
	size, err := body.Seek(0, io.SeekEnd)
	if err != nil {
		return fmt.Errorf("failed to size %s: %w", key, err)
	}
	if _, err := body.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("failed to rewind %s: %w", key, err)
	}
	_, err = s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(s.bucket),
		Key:           aws.String(key),
		Body:          body,
		ContentLength: aws.Int64(size),
		ContentType:   aws.String(contentType),
	})
	if err != nil {
		return fmt.Errorf("failed to put object %s: %w", key, err)
	}
	return nil
}

func (s *S3Client) OpenObject(ctx context.Context, key string) (io.ReadCloser, error) {
	resp, err := s.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to get object %s: %w", key, notFound(err))
	}
	return resp.Body, nil
}

func (s *S3Client) GetImage(ctx context.Context, key string) ([]byte, string, error) {
	resp, err := s.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return nil, "", fmt.Errorf("failed to get object %s: %w", key, notFound(err))
	}
	defer func() { _ = resp.Body.Close() }()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", fmt.Errorf("failed to read object %s: %w", key, err)
	}

	return data, aws.ToString(resp.ContentType), nil
}

func notFound(err error) error {
	var missing *types.NoSuchKey
	if errors.As(err, &missing) {
		return fmt.Errorf("%w: %w", service.ErrNotFound, err)
	}
	return err
}

func (s *S3Client) DeleteImage(ctx context.Context, key string) error {
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return fmt.Errorf("failed to delete object %s: %w", key, err)
	}

	for _, thumbKey := range imageprocessing.ThumbnailKeys(key, imageprocessing.ThumbnailWidth) {
		if _, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{
			Bucket: aws.String(s.bucket),
			Key:    aws.String(thumbKey),
		}); err != nil {
			s.logger.WarnContext(ctx, "failed to delete thumbnail", "key", thumbKey, "error", err)
		}
	}

	s.logger.DebugContext(ctx, "deleted image", "key", key)
	return nil
}

func (s *S3Client) DeleteKeys(ctx context.Context, keys []string) (int, error) {
	if len(keys) == 0 {
		return 0, nil
	}

	const batchSize = 1000
	deleted := 0
	for i := 0; i < len(keys); i += batchSize {
		end := min(i+batchSize, len(keys))
		objects := make([]types.ObjectIdentifier, 0, end-i)
		for _, key := range keys[i:end] {
			objects = append(objects, types.ObjectIdentifier{Key: aws.String(key)})
		}
		out, err := s.client.DeleteObjects(ctx, &s3.DeleteObjectsInput{
			Bucket: aws.String(s.bucket),
			Delete: &types.Delete{Objects: objects, Quiet: aws.Bool(true)},
		})
		if err != nil {
			return deleted, fmt.Errorf("failed to delete %d objects: %w", len(objects), err)
		}
		var failed []types.Error
		for _, e := range out.Errors {
			if aws.ToString(e.Code) != "NoSuchKey" {
				failed = append(failed, e)
			}
		}
		if len(failed) > 0 {
			first := failed[0]
			return deleted, fmt.Errorf("failed to delete %d objects, first %s: %s %s", len(failed), aws.ToString(first.Key), aws.ToString(first.Code), aws.ToString(first.Message))
		}
		deleted += len(objects) - len(out.Errors)
	}

	s.logger.DebugContext(ctx, "deleted objects", "count", deleted)
	return deleted, nil
}

func (s *S3Client) ListObjects(ctx context.Context, prefix string) ([]service.StoredObject, error) {
	var objects []service.StoredObject
	paginator := s3.NewListObjectsV2Paginator(s.client, &s3.ListObjectsV2Input{
		Bucket: aws.String(s.bucket),
		Prefix: aws.String(prefix),
	})
	for paginator.HasMorePages() {
		page, err := paginator.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to list objects under %s: %w", prefix, err)
		}
		for _, obj := range page.Contents {
			objects = append(objects, service.StoredObject{
				Key: aws.ToString(obj.Key), Size: aws.ToInt64(obj.Size), LastModified: aws.ToTime(obj.LastModified),
			})
		}
	}
	return objects, nil
}

func (s *S3Client) DeletePrefix(ctx context.Context, prefix string) (int, error) {
	if prefix == "" {
		return 0, fmt.Errorf("failed to delete prefix: prefix is empty")
	}

	deleted := 0
	paginator := s3.NewListObjectsV2Paginator(s.client, &s3.ListObjectsV2Input{
		Bucket: aws.String(s.bucket),
		Prefix: aws.String(prefix),
	})
	for paginator.HasMorePages() {
		page, err := paginator.NextPage(ctx)
		if err != nil {
			return deleted, fmt.Errorf("failed to list objects under %s: %w", prefix, err)
		}
		if len(page.Contents) == 0 {
			continue
		}

		objects := make([]types.ObjectIdentifier, 0, len(page.Contents))
		for _, obj := range page.Contents {
			objects = append(objects, types.ObjectIdentifier{Key: obj.Key})
		}
		out, err := s.client.DeleteObjects(ctx, &s3.DeleteObjectsInput{
			Bucket: aws.String(s.bucket),
			Delete: &types.Delete{Objects: objects, Quiet: aws.Bool(true)},
		})
		if err != nil {
			return deleted, fmt.Errorf("failed to delete objects under %s: %w", prefix, err)
		}
		if len(out.Errors) > 0 {
			first := out.Errors[0]
			return deleted, fmt.Errorf("failed to delete %d objects under %s, first %s: %s", len(out.Errors), prefix, aws.ToString(first.Key), aws.ToString(first.Message))
		}
		deleted += len(objects)
	}

	s.logger.DebugContext(ctx, "deleted objects by prefix", "prefix", prefix, "count", deleted)
	return deleted, nil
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
