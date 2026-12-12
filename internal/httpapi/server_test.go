package httpapi

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"workout-assistant/internal/auth"
	"workout-assistant/internal/config"
	"workout-assistant/internal/domain"
	"workout-assistant/internal/store"
)

const fakeToken = "1:sample"

func testServer(t *testing.T) (*Server, http.Handler) {
	t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"), 1, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	s := New(config.Config{
		Env: "prod", BotToken: fakeToken, AdminID: 1, InitDataAge: time.Hour,
		SessionTTL: 90 * 24 * time.Hour, Origin: "https://gym.example.com", WebDir: t.TempDir(),
	}, db, slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.now = func() time.Time { return time.Unix(1_770_000_000, 0) }
	return s, s.Handler()
}

func telegramHeader(id int, now time.Time) string {
	date := strconv.FormatInt(now.Unix(), 10)
	user := fmt.Sprintf(`{"id":%d}`, id)
	secret := hmac.New(sha256.New, []byte("WebAppData"))
	secret.Write([]byte(fakeToken))
	raw := hmac.New(sha256.New, secret.Sum(nil))
	raw.Write([]byte("auth_date=" + date + "\nuser=" + user))
	return "tma " + url.Values{"auth_date": {date}, "user": {user}, "hash": {hex.EncodeToString(raw.Sum(nil))}}.Encode()
}

func call(handler http.Handler, method, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "https://gym.example.com"+path, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		r.Header.Set(key, value)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w
}

func expectCode(t *testing.T, response *httptest.ResponseRecorder, code int) {
	t.Helper()
	if response.Code != code {
		t.Fatalf("status %d, want %d: %s", response.Code, code, response.Body)
	}
	if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("incorrect API response headers: %v", response.Header())
	}
}

func TestTelegramAccessAndRevocation(t *testing.T) {
	s, handler := testServer(t)
	ctx := context.Background()
	if err := s.store.Allow(ctx, 1, 2, "Друг"); err != nil {
		t.Fatal(err)
	}
	header := map[string]string{"Authorization": telegramHeader(2, s.now())}
	expectCode(t, call(handler, "GET", "/api/auth/me", "", header), 200)
	expectCode(t, call(handler, "GET", "/api/auth/me", "", map[string]string{"Authorization": telegramHeader(3, s.now())}), 403)
	expectCode(t, call(handler, "GET", "/api/auth/me", "", map[string]string{"Authorization": telegramHeader(2, s.now().Add(-2*time.Hour))}), 401)
	expectCode(t, call(handler, "GET", "/api/auth/me", "", map[string]string{"Authorization": header["Authorization"] + "bad"}), 401)

	id := auth.UUID()
	name := "Жим"
	body := fmt.Sprintf(`{"operations":[{"opId":%q,"type":"exercise_upsert","payload":{"id":%q,"name":%q,"isArchived":false}}]}`, auth.UUID(), id, name)
	first := call(handler, "POST", "/api/sync", body, header)
	expectCode(t, first, 200)
	second := call(handler, "POST", "/api/sync", body, header)
	expectCode(t, second, 200)
	if !bytes.Equal(first.Body.Bytes(), second.Body.Bytes()) {
		t.Fatalf("duplicate batch response changed: %s, %s", first.Body, second.Body)
	}
	admin := map[string]string{"Authorization": telegramHeader(1, s.now())}
	isolated := call(handler, "GET", "/api/state", "", admin)
	expectCode(t, isolated, 200)
	if strings.Contains(isolated.Body.String(), id) {
		t.Fatal("admin saw another user's exercise")
	}
	remove := fmt.Sprintf(`{"operations":[{"opId":%q,"type":"exercise_delete","payload":{"id":%q}}]}`, auth.UUID(), id)
	expectCode(t, call(handler, "POST", "/api/sync", remove, admin), 404)

	cookie, csrf := login(t, s, handler, 2, "012345")
	if err := s.store.Revoke(ctx, 2); err != nil {
		t.Fatal(err)
	}
	expectCode(t, call(handler, "GET", "/api/state", "", header), 403)
	expectCode(t, call(handler, "GET", "/api/state", "", map[string]string{"Cookie": cookie, "X-CSRF-Token": csrf}), 401)
	if err := s.store.Allow(ctx, 1, 2, "Друг"); err != nil {
		t.Fatal(err)
	}
	restored := call(handler, "GET", "/api/state", "", header)
	expectCode(t, restored, 200)
	if !strings.Contains(restored.Body.String(), id) {
		t.Fatal("previous data was lost")
	}
}

func login(t *testing.T, s *Server, handler http.Handler, userID int64, code string) (string, string) {
	t.Helper()
	if err := s.store.SaveCode(context.Background(), userID, auth.Hash(code), s.now()); err != nil {
		t.Fatal(err)
	}
	response := call(handler, "POST", "/api/auth/pwa-login", fmt.Sprintf(`{"code":%q}`, code), nil)
	expectCode(t, response, 200)
	cookies := response.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatal("missing session cookie")
	}
	cookie := cookies[0]
	if cookie.Name != "__Host-session" || !cookie.Secure || !cookie.HttpOnly || cookie.Domain != "" ||
		cookie.Path != "/" || cookie.SameSite != http.SameSiteLaxMode || cookie.MaxAge != 90*86400 {
		t.Fatalf("incorrect cookie attributes: %s", cookie.Name)
	}
	var data struct{ Data meDTO }
	if err := json.Unmarshal(response.Body.Bytes(), &data); err != nil || data.Data.CSRFToken == nil ||
		data.Data.UserID != strconv.FormatInt(userID, 10) || data.Data.AuthMode != "pwa" {
		t.Fatalf("invalid PWA session response: %v", err)
	}
	return cookie.Name + "=" + cookie.Value, *data.Data.CSRFToken
}

func TestPWACookieCSRFAndOneTimeCode(t *testing.T) {
	s, handler := testServer(t)
	cookie, csrf := login(t, s, handler, 1, "123456")
	expectCode(t, call(handler, "POST", "/api/auth/pwa-login", `{"code":"123456"}`, nil), 401)
	update := fmt.Sprintf(`{"operations":[{"opId":%q,"type":"settings_update","payload":{"restSeconds":120}}]}`, auth.UUID())
	expectCode(t, call(handler, "POST", "/api/sync", update, map[string]string{"Cookie": cookie}), 403)
	expectCode(t, call(handler, "POST", "/api/sync", update, map[string]string{"Cookie": cookie, "X-CSRF-Token": auth.Token()}), 403)
	headers := map[string]string{"Cookie": cookie, "X-CSRF-Token": csrf, "Origin": "https://another.example"}
	expectCode(t, call(handler, "POST", "/api/sync", update, headers), 403)
	headers["Origin"] = "https://gym.example.com"
	headers["X-Workout-User-ID"] = "2"
	expectCode(t, call(handler, "POST", "/api/sync", update, headers), 401)
	delete(headers, "X-Workout-User-ID")
	expectCode(t, call(handler, "POST", "/api/sync", update, headers), 200)
	expectCode(t, call(handler, "POST", "/api/auth/logout", "", headers), 200)
	expectCode(t, call(handler, "GET", "/api/state", "", headers), 401)
}

func TestPWACodeExpiresAndIsConsumedByFailedAttempts(t *testing.T) {
	s, handler := testServer(t)
	ctx := context.Background()
	if err := s.store.SaveCode(ctx, 1, auth.Hash("654321"), s.now().Add(-5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	expectCode(t, call(handler, "POST", "/api/auth/pwa-login", `{"code":"654321"}`, nil), 401)
	s.limit = auth.LoginLimiter{}
	if err := s.store.SaveCode(ctx, 1, auth.Hash("654321"), s.now()); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		expectCode(t, call(handler, "POST", "/api/auth/pwa-login", `{"code":"111111"}`, nil), 401)
	}
	limited := call(handler, "POST", "/api/auth/pwa-login", `{"code":"654321"}`, nil)
	expectCode(t, limited, 429)
	if limited.Header().Get("Retry-After") != "60" {
		t.Fatal("missing Retry-After")
	}
	s.limit = auth.LoginLimiter{}
	expectCode(t, call(handler, "POST", "/api/auth/pwa-login", `{"code":"654321"}`, nil), 401)
}

func TestStrictJSONAndRequestLimits(t *testing.T) {
	s, handler := testServer(t)
	header := map[string]string{"Authorization": telegramHeader(1, s.now())}
	expectCode(t, call(handler, "POST", "/api/sync", `{"operations":[],"extra":1}`, header), 400)
	expectCode(t, call(handler, "POST", "/api/sync", `{"operations":[]} {}`, header), 400)
	expectCode(t, call(handler, "POST", "/api/sync", `{"operations":[]}`, map[string]string{
		"Authorization": header["Authorization"], "Content-Type": "text/plain",
	}), 415)
	expectCode(t, call(handler, "POST", "/api/sync", `{"operations":[]}`+strings.Repeat(" ", 256<<10), header), 413)
	expectCode(t, call(handler, "POST", "/api/auth/pwa-login", `{"code":"111111"}`+strings.Repeat(" ", 32<<10), nil), 413)
	exercise := domain.Exercise{ID: auth.UUID(), Name: " "}
	invalid := fmt.Sprintf(`{"operations":[{"opId":%q,"type":"exercise_upsert","payload":{"id":%q,"name":%q}}]}`, auth.UUID(), exercise.ID, exercise.Name)
	expectCode(t, call(handler, "POST", "/api/sync", invalid, header), 422)
}

func TestHistoryBeyondCachedWorkouts(t *testing.T) {
	s, handler := testServer(t)
	ctx := context.Background()
	lift := domain.Exercise{ID: auth.UUID(), Name: "Жим"}
	operations := []store.Mutation{{ID: auth.UUID(), Type: "exercise_upsert", Payload: lift}}
	var oldestID string
	for index := range 201 {
		started := s.now().Add(time.Duration(index-201) * time.Hour)
		draft := domain.Draft{
			ID: auth.UUID(), TitleSnapshot: "День А", WorkoutDate: started.Format(domain.DateLayout), StartedAt: started,
			Exercises: []domain.WorkoutExercise{{ExerciseID: lift.ID, Sets: []domain.Set{{Completed: true, Reps: 8, WeightKg: 80}}}},
		}
		if index == 0 {
			oldestID = draft.ID
		}
		operations = append(operations, store.Mutation{
			ID: auth.UUID(), Type: "workout_complete", Payload: domain.Completion{Draft: draft, FinishedAt: started.Add(time.Minute)},
		})
	}
	_, state, err := s.store.Sync(ctx, 1, operations, s.now())
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Workouts) != 200 {
		t.Fatalf("snapshot has %d workouts", len(state.Workouts))
	}
	boundary := state.Workouts[len(state.Workouts)-1]
	cursor := strings.Join([]string{boundary.WorkoutDate, boundary.StartedAt.Format(time.RFC3339Nano), boundary.ID}, ",")
	path := "/api/history?before=" + url.QueryEscape(cursor)
	header := map[string]string{"Authorization": telegramHeader(1, s.now())}
	response := call(handler, "GET", path, "", header)
	expectCode(t, response, 200)
	var page struct {
		Data struct {
			Workouts []domain.Workout
			More     bool
		}
	}
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil || len(page.Data.Workouts) != 1 ||
		page.Data.Workouts[0].ID != oldestID || page.Data.More {
		t.Fatalf("incorrect earlier history: %v", err)
	}
	if err := s.store.Allow(ctx, 1, 2, "Друг"); err != nil {
		t.Fatal(err)
	}
	other := call(handler, "GET", path, "", map[string]string{"Authorization": telegramHeader(2, s.now())})
	expectCode(t, other, 200)
	if strings.Contains(other.Body.String(), oldestID) {
		t.Fatal("foreign history visible")
	}
	edit := domain.WorkoutEdit{ID: oldestID, WorkoutDate: "2026-01-01", Exercises: page.Data.Workouts[0].Exercises}
	body, err := json.Marshal(map[string]any{"operations": []map[string]any{
		{"opId": auth.UUID(), "type": "workout_update_completed", "payload": edit},
	}})
	if err != nil {
		t.Fatal(err)
	}
	expectCode(t, call(handler, "POST", "/api/sync", string(body), header), 200)
	response = call(handler, "GET", path, "", header)
	expectCode(t, response, 200)
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil || len(page.Data.Workouts) != 1 ||
		page.Data.Workouts[0].WorkoutDate != edit.WorkoutDate {
		t.Fatalf("earlier workout could not be edited: %v", err)
	}
}
