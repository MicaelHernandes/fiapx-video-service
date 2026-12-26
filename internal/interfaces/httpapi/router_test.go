package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"fiapx/video-service/internal/application"
	"fiapx/video-service/internal/interfaces/httpapi"
	"fiapx/video-service/internal/testdoubles"
)

const (
	secret = "test-secret"
	issuer = "fiapx-web"
)

type server struct {
	handler http.Handler
	repo    *testdoubles.VideoRepository
	storage *testdoubles.ObjectStorage
}

func newServer(maxUpload int64) server {
	repo := testdoubles.NewVideoRepository()
	storage := testdoubles.NewObjectStorage()
	cache := testdoubles.NewVideoListCache()
	clock := testdoubles.FixedClock{At: time.Now()}
	handlers := httpapi.NewHandlers(
		application.NewUploadVideo(repo, storage, cache, &testdoubles.SequentialIDs{}, clock),
		application.NewListVideos(repo, cache),
		application.NewDownloadZip(repo, storage),
		maxUpload,
	)
	return server{
		handler: httpapi.NewRouter(handlers, httpapi.NewJWTAuthenticator(secret, issuer)),
		repo:    repo,
		storage: storage,
	}
}

func token(t *testing.T, subject, signingSecret string, expiresIn time.Duration) string {
	t.Helper()
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": subject, "email": subject + "@fiapx.local", "iss": issuer,
		"exp": time.Now().Add(expiresIn).Unix(),
	}).SignedString([]byte(signingSecret))
	if err != nil {
		t.Fatal(err)
	}
	return signed
}

func (s server) do(t *testing.T, req *http.Request, user string) *httptest.ResponseRecorder {
	t.Helper()
	if user != "" {
		req.Header.Set("Authorization", "Bearer "+token(t, user, secret, time.Minute))
	}
	rec := httptest.NewRecorder()
	s.handler.ServeHTTP(rec, req)
	return rec
}

func uploadRequest(t *testing.T, names ...string) *http.Request {
	t.Helper()
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	for _, name := range names {
		part, err := writer.CreateFormFile("videos", name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = part.Write([]byte("fake video"))
	}
	_ = writer.Close()
	req := httptest.NewRequest(http.MethodPost, "/videos", body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return req
}

func TestUploadMultipleVideosAndList(t *testing.T) {
	s := newServer(1 << 20)

	rec := s.do(t, uploadRequest(t, "a.mp4", "b.mov"), "u1")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("upload status = %d body = %s", rec.Code, rec.Body)
	}

	rec = s.do(t, httptest.NewRequest(http.MethodGet, "/videos", nil), "u1")
	var videos []map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &videos)
	if rec.Code != http.StatusOK || len(videos) != 2 || videos[0]["status"] != "PENDING" {
		t.Errorf("list status = %d videos = %v", rec.Code, videos)
	}

	rec = s.do(t, httptest.NewRequest(http.MethodGet, "/videos", nil), "u2")
	if rec.Body.String() != "[]\n" {
		t.Errorf("other user should see nothing, got %s", rec.Body)
	}
}

func TestUploadValidation(t *testing.T) {
	s := newServer(1 << 20)

	if rec := s.do(t, uploadRequest(t, "notes.txt"), "u1"); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("unsupported format status = %d", rec.Code)
	}
	if rec := s.do(t, uploadRequest(t), "u1"); rec.Code != http.StatusBadRequest {
		t.Errorf("no files status = %d", rec.Code)
	}
	req := httptest.NewRequest(http.MethodPost, "/videos", bytes.NewBufferString("plain"))
	if rec := s.do(t, req, "u1"); rec.Code != http.StatusBadRequest {
		t.Errorf("not multipart status = %d", rec.Code)
	}
}

func TestUploadRejectsFilesAboveLimit(t *testing.T) {
	s := newServer(10)

	if rec := s.do(t, uploadRequest(t, "a.mp4"), "u1"); rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d", rec.Code)
	}
}

func TestUploadStorageFailureReturns500(t *testing.T) {
	s := newServer(1 << 20)
	s.storage.FailWith = testdoubles.ErrBoom

	if rec := s.do(t, uploadRequest(t, "a.mp4"), "u1"); rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d", rec.Code)
	}
}

func TestListFailureReturns500(t *testing.T) {
	s := newServer(1 << 20)
	s.repo.FailWith = testdoubles.ErrBoom

	if rec := s.do(t, httptest.NewRequest(http.MethodGet, "/videos", nil), "u1"); rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d", rec.Code)
	}
}

func TestDownload(t *testing.T) {
	s := newServer(1 << 20)
	s.do(t, uploadRequest(t, "trip.mp4"), "u1")
	video := s.repo.Videos["id-1"]

	rec := s.do(t, httptest.NewRequest(http.MethodGet, "/videos/id-1/download", nil), "u1")
	if rec.Code != http.StatusConflict {
		t.Errorf("not ready status = %d", rec.Code)
	}

	_ = video.Complete("zips/id-1.zip", 3, time.Now())
	s.repo.Videos[video.ID] = video
	s.storage.Objects["zips/id-1.zip"] = []byte("PK")

	rec = s.do(t, httptest.NewRequest(http.MethodGet, "/videos/id-1/download", nil), "u1")
	body, _ := io.ReadAll(rec.Body)
	if rec.Code != http.StatusOK || string(body) != "PK" || rec.Header().Get("Content-Disposition") != `attachment; filename="trip_frames.zip"` {
		t.Errorf("download status = %d headers = %v", rec.Code, rec.Header())
	}

	if rec := s.do(t, httptest.NewRequest(http.MethodGet, "/videos/id-1/download", nil), "u2"); rec.Code != http.StatusNotFound {
		t.Errorf("other user status = %d", rec.Code)
	}
}

func TestAuthentication(t *testing.T) {
	s := newServer(1 << 20)
	cases := map[string]string{
		"missing token": "",
		"wrong secret":  "Bearer " + token(t, "u1", "other", time.Minute),
		"expired":       "Bearer " + token(t, "u1", secret, -time.Minute),
		"no subject":    "Bearer " + token(t, "", secret, time.Minute),
		"not bearer":    "Basic abc",
	}
	for name, header := range cases {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/videos", nil)
			req.Header.Set("Authorization", header)
			if rec := s.do(t, req, ""); rec.Code != http.StatusUnauthorized {
				t.Errorf("status = %d", rec.Code)
			}
		})
	}
}

func TestHealthAndMetrics(t *testing.T) {
	s := newServer(1 << 20)

	if rec := s.do(t, httptest.NewRequest(http.MethodGet, "/health", nil), ""); rec.Code != http.StatusOK {
		t.Errorf("health = %d", rec.Code)
	}
	if rec := s.do(t, httptest.NewRequest(http.MethodGet, "/metrics", nil), ""); rec.Code != http.StatusOK {
		t.Errorf("metrics = %d", rec.Code)
	}
}
