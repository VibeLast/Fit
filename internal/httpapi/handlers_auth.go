package httpapi

import (
	"crypto/hmac"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"workout-assistant/internal/auth"
	"workout-assistant/internal/store"
)

type identity struct {
	id          int64
	mode        string
	csrf        *string
	sessionHash []byte
}

type meDTO struct {
	UserID    string  `json:"userId"`
	IsAdmin   bool    `json:"isAdmin"`
	AuthMode  string  `json:"authMode"`
	CSRFToken *string `json:"csrfToken"`
}

func (s *Server) meData(user identity) meDTO {
	return meDTO{UserID: strconv.FormatInt(user.id, 10), IsAdmin: s.config.AdminID == user.id,
		AuthMode: user.mode, CSRFToken: user.csrf}
}

func (s *Server) withUser(next func(http.ResponseWriter, *http.Request, identity)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := s.authenticate(w, r)
		if !ok {
			return
		}
		if expected := r.Header.Get("X-Workout-User-ID"); expected != "" && expected != strconv.FormatInt(user.id, 10) {
			unauthenticated(w)
			return
		}
		if user.sessionHash != nil && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if s.cross.Check(r) != nil || !hmac.Equal([]byte(r.Header.Get("X-CSRF-Token")), []byte(*user.csrf)) {
				forbidden(w)
				return
			}
		}
		next(w, r, user)
	}
}

func (s *Server) authenticate(w http.ResponseWriter, r *http.Request) (identity, bool) {
	if authorization := r.Header.Values("Authorization"); len(authorization) > 0 {
		if len(authorization) != 1 || !strings.HasPrefix(authorization[0], "tma ") {
			unauthenticated(w)
			return identity{}, false
		}
		id, err := auth.ValidateTelegram(strings.TrimPrefix(authorization[0], "tma "), s.config.BotToken, s.now(), s.config.InitDataAge)
		if err != nil {
			unauthenticated(w)
			return identity{}, false
		}
		ok, err := s.store.Allowed(r.Context(), id)
		if err != nil {
			s.internal(w, err)
			return identity{}, false
		}
		if !ok {
			forbidden(w)
			return identity{}, false
		}
		return identity{id: id, mode: "tma"}, true
	}

	cookie, err := r.Cookie(s.cookieName())
	if errors.Is(err, http.ErrNoCookie) && s.config.DevBypass && r.Header.Get("Cookie") == "" {
		return identity{id: s.config.AdminID, mode: "pwa"}, true
	}
	if err != nil || len(cookie.Value) != 43 {
		unauthenticated(w)
		return identity{}, false
	}
	hash := auth.Hash(cookie.Value)
	session, err := s.store.Session(r.Context(), hash, s.now())
	if errors.Is(err, store.ErrNotFound) {
		unauthenticated(w)
		return identity{}, false
	}
	if err != nil {
		s.internal(w, err)
		return identity{}, false
	}
	return identity{id: session.UserID, mode: "pwa", csrf: &session.CSRFToken, sessionHash: hash}, true
}

func (s *Server) cookieName() string {
	if s.config.Env == "prod" {
		return "__Host-session"
	}
	return "dev_session"
}

func (s *Server) cookie(token string, age int, now time.Time) *http.Cookie {
	expires := now.Add(time.Duration(age) * time.Second)
	if age < 0 {
		expires = time.Unix(1, 0)
	}
	return &http.Cookie{Name: s.cookieName(), Value: token, Path: "/", MaxAge: age, Expires: expires.UTC(),
		HttpOnly: true, Secure: s.config.Env == "prod", SameSite: http.SameSiteLaxMode}
}

func (s *Server) me(w http.ResponseWriter, _ *http.Request, user identity) {
	data(w, s.meData(user))
}

func (s *Server) pwaLogin(w http.ResponseWriter, r *http.Request) {
	if s.cross.Check(r) != nil {
		forbidden(w)
		return
	}
	now := s.now()
	if !s.limit.Allow(clientIP(r, s.config.Origin != ""), now) {
		w.Header().Set("Retry-After", "60")
		fail(w, http.StatusTooManyRequests, "rate_limited", "Слишком много попыток. Повторите через минуту.", nil)
		return
	}
	var input struct {
		Code string `json:"code"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	if !pwaCode.MatchString(input.Code) {
		fail(w, http.StatusUnprocessableEntity, "validation_failed", "Введите 6 цифр из сообщения бота.", map[string]string{"code": "invalid"})
		return
	}
	session, token, err := s.store.ExchangeCode(r.Context(), auth.Hash(input.Code), r.UserAgent(), now, s.config.SessionTTL)
	if errors.Is(err, store.ErrCode) {
		fail(w, http.StatusUnauthorized, "unauthenticated", "Код неверный или уже истёк. Получите новый в боте.", nil)
		return
	}
	if err != nil {
		s.internal(w, err)
		return
	}
	http.SetCookie(w, s.cookie(token, int(s.config.SessionTTL/time.Second), now))
	data(w, s.meData(identity{id: session.UserID, mode: "pwa", csrf: &session.CSRFToken}))
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request, user identity) {
	if user.sessionHash == nil {
		forbidden(w)
		return
	}
	if r.ContentLength != 0 {
		var input struct{}
		if !readJSON(w, r, &input) {
			return
		}
	}
	if err := s.store.DeleteSession(r.Context(), user.id, user.sessionHash); err != nil {
		s.internal(w, err)
		return
	}
	http.SetCookie(w, s.cookie("", -1, s.now()))
	data(w, map[string]bool{"ok": true})
}
