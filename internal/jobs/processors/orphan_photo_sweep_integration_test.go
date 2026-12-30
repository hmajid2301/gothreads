package processors_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/metric/noop"

	"gothreads/internal/config"
	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	appstore "gothreads/internal/store"
	"gothreads/internal/store/db"
	"gothreads/internal/store/s3"
)

func TestIntegrationOrphanPhotoSweep(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		delete      bool
		aged        bool
		setup       func(t *testing.T, f *sweepFixture) (kept, gone []string)
		wantFound   int
		wantDeleted int
	}{
		{
			name:   "a photo a row uses is kept",
			delete: true, aged: true,
			setup: func(t *testing.T, f *sweepFixture) ([]string, []string) {
				key := f.put(t, service.ItemImageKey(f.env.userID, ".png"))
				item, err := f.env.svc.CreateItem(f.env.ctx, f.env.userID, service.CreateItemInput{Name: "Oxford shirt", Category: "Tops"})
				require.NoError(t, err)
				_, err = gothreadstest.OwnerPool(t, f.env.pool).Exec(t.Context(), `UPDATE items SET image_url = $2 WHERE id = $1`, item.ID, proxied(key))
				require.NoError(t, err)
				return []string{key}, nil
			},
		},
		{
			name:   "a photo an upload job still holds is kept",
			delete: true, aged: true,
			setup: func(t *testing.T, f *sweepFixture) ([]string, []string) {
				key := f.put(t, service.ItemImageKey(f.env.userID, ".png"))
				jobID := createProcessorJob(t, f.env.ctx, db.New(f.env.pool), f.env.userID, service.ItemAnalyzeUploadJobKind, "shirt.png")
				_, err := gothreadstest.OwnerPool(t, f.env.pool).Exec(t.Context(),
					`UPDATE jobs SET status = 'processing', payload = jsonb_build_object('source_image_key', $2::text) WHERE id = $1`, jobID, key)
				require.NoError(t, err)
				return []string{key}, nil
			},
		},
		{
			name: "an old unused photo is reported and kept in report mode",
			aged: true,
			setup: func(t *testing.T, f *sweepFixture) ([]string, []string) {
				return []string{f.put(t, service.OutfitPhotoKey(uuid.Must(uuid.NewV7()), ".png"))}, nil
			},
			wantFound: 1,
		},
		{
			name:   "an old unused photo and its thumbnail are deleted when deletes are on",
			delete: true, aged: true,
			setup: func(t *testing.T, f *sweepFixture) ([]string, []string) {
				key := f.put(t, service.CalendarPhotoKey(time.Now(), ".png"))
				thumb := f.put(t, fmt.Sprintf("%s.thumb480", key))
				return nil, []string{key, thumb}
			},
			wantFound:   2,
			wantDeleted: 2,
		},
		{
			name:   "a young unused photo is kept",
			delete: true,
			setup: func(t *testing.T, f *sweepFixture) ([]string, []string) {
				return []string{f.put(t, service.ItemImageKey(f.env.userID, ".png"))}, nil
			},
		},
		{
			name:   "og cards, import zips and backups are never touched",
			delete: true, aged: true,
			setup: func(t *testing.T, f *sweepFixture) ([]string, []string) {
				return []string{
					f.put(t, fmt.Sprintf("og/%s/%s/v1.png", f.env.userID, uuid.Must(uuid.NewV7()))),
					f.put(t, fmt.Sprintf("imports/%s/%s.zip", f.env.userID, uuid.Must(uuid.NewV7()))),
					f.put(t, fmt.Sprintf("backups/%s/%s.zip", f.env.userID, uuid.Must(uuid.NewV7()))),
				}, nil
			},
		},
		{
			name:   "deletes stop at the cap",
			delete: true, aged: true,
			setup: func(t *testing.T, f *sweepFixture) ([]string, []string) {
				for range service.OrphanPhotoDeleteCap + 3 {
					f.put(t, service.ItemImageKey(f.env.userID, ".png"))
				}
				return nil, nil
			},
			wantFound:   service.OrphanPhotoDeleteCap + 3,
			wantDeleted: service.OrphanPhotoDeleteCap,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newOwnershipEnv(t)
			f := &sweepFixture{env: env, bucket: newSweepBucket(t)}
			kept, gone := tt.setup(t, f)
			now := time.Now()
			if tt.aged {
				now = now.Add(service.OrphanPhotoMinAge + 24*time.Hour)
			}
			sweep, err := service.NewOrphanSweep(service.NewOrphanSweepInput{
				Store: appstore.NewUploadObjectStore(env.pool), Objects: f.bucket, Logger: slog.New(slog.DiscardHandler),
				Meter: noop.NewMeterProvider().Meter("test"), Delete: tt.delete, Now: func() time.Time { return now },
			})
			require.NoError(t, err)

			before := f.photoCount(t)

			result, err := sweep.Run(t.Context())
			require.NoError(t, err)

			require.Equal(t, tt.wantFound, result.Found)
			require.Equal(t, tt.wantDeleted, result.Deleted)
			require.Equal(t, before-tt.wantDeleted, f.photoCount(t))
			for _, key := range kept {
				require.True(t, f.exists(t, key), key)
			}
			for _, key := range gone {
				require.False(t, f.exists(t, key), key)
			}
		})
	}
}

type sweepFixture struct {
	env    *ownershipEnv
	bucket *s3.S3Client
}

func (f *sweepFixture) put(t *testing.T, key string) string {
	t.Helper()
	require.NoError(t, f.bucket.PutImage(t.Context(), key, []byte("photo"), "image/png"))
	return key
}

func (f *sweepFixture) exists(t *testing.T, key string) bool {
	t.Helper()
	_, _, err := f.bucket.GetImage(t.Context(), key)
	return err == nil
}

func (f *sweepFixture) photoCount(t *testing.T) int {
	t.Helper()
	n := 0
	for _, prefix := range service.ImagePrefixes {
		objects, err := f.bucket.ListObjects(t.Context(), prefix)
		require.NoError(t, err)
		n += len(objects)
	}
	return n
}

func newSweepBucket(t *testing.T) *s3.S3Client {
	t.Helper()
	gothreadstest.SetTestEnvDefaults()
	conf, err := config.LoadConfig(t.Context())
	require.NoError(t, err)
	conf.S3.Bucket = fmt.Sprintf("orphan-sweep-%s", uuid.Must(uuid.NewV4()))
	client, err := s3.NewS3Client(conf.S3, slog.New(slog.NewTextHandler(io.Discard, nil)))
	require.NoError(t, err)
	require.NoError(t, client.EnsureBucket(t.Context()))
	t.Cleanup(func() { dropSweepBucket(t, conf.S3, client) })
	return client
}

func dropSweepBucket(t *testing.T, conf config.S3, client *s3.S3Client) {
	t.Helper()
	ctx := context.WithoutCancel(t.Context())
	for _, prefix := range []string{"items/", "outfit-photos/", "outfit-days/", "og/", "imports/", "backups/"} {
		_, _ = client.DeletePrefix(ctx, prefix)
	}
	awsCfg, err := awsconfig.LoadDefaultConfig(ctx, awsconfig.WithRegion(conf.Region),
		awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(conf.AccessKey, conf.SecretKey, "")))
	require.NoError(t, err)
	raw := awss3.NewFromConfig(awsCfg, func(o *awss3.Options) {
		o.BaseEndpoint = aws.String(conf.Endpoint)
		o.UsePathStyle = true
	})
	_, err = raw.DeleteBucket(ctx, &awss3.DeleteBucketInput{Bucket: aws.String(conf.Bucket)})
	require.NoError(t, err)
}
