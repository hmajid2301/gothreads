package processors_test

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/store/db"
)

func queueTestJob(t *testing.T, pool *pgxpool.Pool) (context.Context, service.CreateJobInput) {
	t.Helper()
	owner := createProcessorUser(t, pool)
	return identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true}),
		service.CreateJobInput{UserID: owner, Label: "test", Payload: []byte(`{}`)}
}

type storedProcessorJob struct {
	Status string
	Result []byte
}

type integrationOutfitSuggester struct{}

type integrationOutfitRater struct{}

type integrationImageDescriber struct{}

type integrationBgRemover struct{}

type integrationMemoryPhotoStorage struct {
	mu           sync.Mutex
	objects      map[string]storedProcessorObject
	deletedKeys  []string
	uploadedKeys []string
}

type storedProcessorObject struct {
	data        []byte
	contentType string
}

func (integrationOutfitSuggester) SuggestOutfit(_ context.Context, input ai.SuggestOutfitInput) (ai.OutfitSuggestion, error) {
	occasion, items := strings.Join(input.Tags, ", "), input.Items
	return ai.OutfitSuggestion{
		Name:        fmt.Sprintf("%s Fit", occasion),
		Description: fmt.Sprintf("Picked for %s", occasion),
		Items: []ai.SuggestedItem{
			{ID: items[0].ID, Name: items[0].Name, Category: items[0].Category, Reason: "Sharp base"},
			{ID: items[1].ID, Name: items[1].Name, Category: items[1].Category, Reason: "Balances look"},
		},
		Reasoning: "Works well together",
	}, nil
}

func (integrationOutfitRater) RateOutfit(_ context.Context, in ai.RateOutfitInput) (ai.OutfitRating, error) {
	return ai.OutfitRating{
		Score:        8,
		Feedback:     "Strong outfit",
		Strengths:    []string{in.Items[0].Name},
		Improvements: []string{"Add accessory"},
	}, nil
}

func (integrationImageDescriber) AnalyzeImage(context.Context, string) (ai.AnalyzeResult, error) {
	return ai.AnalyzeResult{
		Name:        "Queued Shirt",
		Description: "Analyzed in processor",
		Category:    "Tops",
		Brand:       "TestBrand",
		Color:       "Blue",
		Formality:   "smart",
		Pattern:     "stripes",
	}, nil
}

func (integrationBgRemover) RemoveBackground(context.Context, []byte) ([]byte, error) {
	return []byte("clean-png"), nil
}

func newIntegrationMemoryPhotoStorage() *integrationMemoryPhotoStorage {
	return &integrationMemoryPhotoStorage{objects: make(map[string]storedProcessorObject)}
}

func (s *integrationMemoryPhotoStorage) UploadImage(_ context.Context, _ uuid.UUID, data []byte, key string, contentType string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	copied := append([]byte(nil), data...)
	s.objects[key] = storedProcessorObject{data: copied, contentType: contentType}
	s.uploadedKeys = append(s.uploadedKeys, key)
	return nil
}

func (s *integrationMemoryPhotoStorage) GetImage(_ context.Context, key string) ([]byte, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	obj, ok := s.objects[key]
	if !ok {
		return nil, "", fmt.Errorf("image %q not found", key)
	}

	return append([]byte(nil), obj.data...), obj.contentType, nil
}

func (s *integrationMemoryPhotoStorage) DeleteImage(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.objects, key)
	s.deletedKeys = append(s.deletedKeys, key)
	return nil
}

func (s *integrationMemoryPhotoStorage) deleted(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	return slices.Contains(s.deletedKeys, key)
}

func createProcessorUser(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()

	id := uuid.Must(uuid.NewV7())
	_, err := pool.Exec(
		t.Context(),
		`INSERT INTO users (id, email, name, oauth_subject, oauth_provider) VALUES ($1, $2, $3, $4, $5)`,
		id,
		fmt.Sprintf("%s@test.com", id.String()),
		"Test User",
		fmt.Sprintf("test-sub-%s", id.String()),
		"test",
	)
	require.NoError(t, err)

	return id
}

func createProcessorJob(t *testing.T, ctx context.Context, queries *db.Queries, userID uuid.UUID, kind string, label string) uuid.UUID {
	t.Helper()

	job, err := queries.CreateJob(ctx, db.CreateJobParams{
		UserID:  userID,
		Kind:    kind,
		Label:   label,
		Status:  db.JobStatusPending,
		Payload: []byte(`{}`),
	})
	require.NoError(t, err)

	return job.ID
}

func fetchProcessorJob(t *testing.T, ctx context.Context, pool *pgxpool.Pool, jobID uuid.UUID) storedProcessorJob {
	t.Helper()

	var job storedProcessorJob
	err := pool.QueryRow(ctx, `SELECT status::text, result FROM jobs WHERE id = $1`, jobID).Scan(&job.Status, &job.Result)
	require.NoError(t, err)

	return job
}

func mustCreateProcessorTestPNG(t *testing.T) []byte {
	t.Helper()

	var buf []byte
	writer := new(bytesBuffer)
	img := image.NewRGBA(image.Rect(0, 0, 10, 10))
	require.NoError(t, png.Encode(writer, img))
	buf = append(buf, writer.Bytes()...)
	return buf
}

func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()

	b, err := json.Marshal(v)
	require.NoError(t, err)
	return b
}

type bytesBuffer struct {
	data []byte
}

func (b *bytesBuffer) Write(p []byte) (int, error) {
	b.data = append(b.data, p...)
	return len(p), nil
}

func (b *bytesBuffer) Bytes() []byte {
	return append([]byte(nil), b.data...)
}
