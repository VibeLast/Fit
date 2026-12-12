package httpapi

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"workout-assistant/internal/auth"
	"workout-assistant/internal/config"
	"workout-assistant/internal/store"
)

type Server struct {
	config config.Config
	store  *store.Store
	log    *slog.Logger
	now    func() time.Time
	cross  *http.CrossOriginProtection
	limit  auth.LoginLimiter
}

func New(cfg config.Config, db *store.Store, log *slog.Logger) *Server {
	return &Server{config: cfg, store: db, log: log, now: time.Now, cross: http.NewCrossOriginProtection()}
}

func (s *Server) Handler() http.Handler {
	api := http.NewServeMux()
	api.Handle("/api/auth/me", s.method(http.MethodGet, s.withUser(s.me)))
	api.Handle("/api/auth/pwa-login", s.method(http.MethodPost, s.pwaLogin))
	api.Handle("/api/auth/logout", s.method(http.MethodPost, s.withUser(s.logout)))
	api.Handle("/api/state", s.method(http.MethodGet, s.withUser(s.state)))
	api.Handle("/api/history", s.method(http.MethodGet, s.withUser(s.history)))
	api.Handle("/api/sync", s.method(http.MethodPost, s.withUser(s.sync)))
	api.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		fail(w, http.StatusNotFound, "not_found", "Эндпоинт не найден.", nil)
	})
	apiHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		jsonHeaders(w)
		limit := int64(32 << 10)
		if r.URL.Path == "/api/sync" && r.Method == http.MethodPost {
			limit = 256 << 10
		}
		if r.ContentLength > limit {
			fail(w, http.StatusRequestEntityTooLarge, "payload_too_large", "Запрос слишком большой.", nil)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		if r.URL.Path != r.URL.EscapedPath() || strings.Contains(r.URL.Path, "//") ||
			strings.Contains(r.URL.Path+"/", "/../") || strings.Contains(r.URL.Path+"/", "/./") {
			fail(w, http.StatusNotFound, "not_found", "Эндпоинт не найден.", nil)
			return
		}
		api.ServeHTTP(w, r)
	})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := s.store.Ping(r.Context()); err != nil {
			s.internal(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	files := http.FileServer(http.Dir(s.config.WebDir))
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			apiHandler.ServeHTTP(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func (s *Server) method(method string, handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != method {
			w.Header().Set("Allow", method)
			fail(w, http.StatusMethodNotAllowed, "invalid_request", "Метод не поддерживается.", nil)
			return
		}
		handler(w, r)
	}
}

func clientIP(r *http.Request, behindCaddy bool) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, _ := netip.ParseAddr(host)
	if behindCaddy && peer.IsLoopback() {
		if address, err := netip.ParseAddr(r.Header.Get("X-Workout-Client-IP")); err == nil {
			return address.Unmap().String()
		}
	}
	return peer.Unmap().String()
}

func jsonHeaders(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	jsonHeaders(w)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func data(w http.ResponseWriter, value any) {
	writeJSON(w, http.StatusOK, map[string]any{"data": value})
}

func fail(w http.ResponseWriter, status int, code, message string, fields map[string]string) string {
	requestID := "req_" + rand.Text()
	detail := map[string]any{"code": code, "message": message}
	if len(fields) > 0 {
		detail["fields"] = fields
	}
	writeJSON(w, status, map[string]any{"error": detail, "requestId": requestID})
	return requestID
}

func (s *Server) internal(w http.ResponseWriter, err error) {
	id := fail(w, http.StatusInternalServerError, "internal_error", "Ошибка сервера. Попробуйте позже.", nil)
	s.log.Error("HTTP API", "request_id", id, "error", err)
}

func readJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		fail(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "Ожидается application/json.", nil)
		return false
	}
	if err := decode(r.Body, target); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			fail(w, http.StatusRequestEntityTooLarge, "payload_too_large", "Запрос слишком большой.", nil)
		} else {
			fail(w, http.StatusBadRequest, "invalid_request", "Некорректный JSON.", nil)
		}
		return false
	}
	return true
}

func unauthenticated(w http.ResponseWriter) {
	fail(w, http.StatusUnauthorized, "unauthenticated", "Войдите заново.", nil)
}

func forbidden(w http.ResponseWriter) {
	fail(w, http.StatusForbidden, "forbidden", "Доступ запрещён.", nil)
}
