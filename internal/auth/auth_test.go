package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"strconv"
	"testing"
	"time"
)

func TestValidateTelegram(t *testing.T) {
	now := time.Unix(1_770_000_000, 0)
	const token = "1:sample_token"
	sign := func(date time.Time) string {
		stamp := strconv.FormatInt(date.Unix(), 10)
		user := `{"id":123,"first_name":"Тест"}`
		secret := hmac.New(sha256.New, []byte("WebAppData"))
		secret.Write([]byte(token))
		hash := hmac.New(sha256.New, secret.Sum(nil))
		hash.Write([]byte("auth_date=" + stamp + "\nuser=" + user))
		return url.Values{"user": {user}, "auth_date": {stamp}, "hash": {hex.EncodeToString(hash.Sum(nil))}}.Encode()
	}
	valid := sign(now)
	if id, err := ValidateTelegram(valid, token, now, time.Hour); err != nil || id != 123 {
		t.Fatalf("valid data rejected: id=%d err=%v", id, err)
	}
	for name, raw := range map[string]string{
		"tampered":    valid + "&bad=1",
		"duplicate":   valid + "&user=%7B%22id%22%3A1%7D",
		"past":        sign(now.Add(-time.Hour - time.Second)),
		"future":      sign(now.Add(time.Minute + time.Second)),
		"absent hash": "user=%7B%22id%22%3A123%7D",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ValidateTelegram(raw, token, now, time.Hour); err == nil {
				t.Fatal("invalid data accepted")
			}
		})
	}
}

func TestLoginLimiter(t *testing.T) {
	var limiter LoginLimiter
	now := time.Unix(1_770_000_000, 0)
	for ip := 0; ip < 4; ip++ {
		for attempt := 0; attempt < 5; attempt++ {
			if !limiter.Allow(strconv.Itoa(ip), now) {
				t.Fatalf("attempt %d from IP %d rejected", attempt, ip)
			}
		}
		if limiter.Allow(strconv.Itoa(ip), now) {
			t.Fatal("per-IP limit not enforced")
		}
	}
	if limiter.Allow("new IP", now) {
		t.Fatal("global limit not enforced")
	}
	if !limiter.Allow("0", now.Add(time.Minute)) {
		t.Fatal("login window did not reset")
	}
}
