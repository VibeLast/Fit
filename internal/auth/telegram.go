package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

var ErrInitData = errors.New("invalid Telegram initData")

func ValidateTelegram(raw, token string, now time.Time, maxAge time.Duration) (int64, error) {
	values, err := url.ParseQuery(raw)
	if err != nil {
		return 0, ErrInitData
	}
	hash, err := hex.DecodeString(values.Get("hash"))
	if err != nil || len(hash) != sha256.Size {
		return 0, ErrInitData
	}
	keys := make([]string, 0, len(values))
	for key, value := range values {
		if len(value) != 1 || key == "" {
			return 0, ErrInitData
		}
		if key != "hash" {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	pairs := make([]string, 0, len(keys))
	for _, key := range keys {
		pairs = append(pairs, key+"="+values.Get(key))
	}
	secret := hmac.New(sha256.New, []byte("WebAppData"))
	secret.Write([]byte(token))
	sig := hmac.New(sha256.New, secret.Sum(nil))
	sig.Write([]byte(strings.Join(pairs, "\n")))
	if !hmac.Equal(hash, sig.Sum(nil)) {
		return 0, ErrInitData
	}
	seconds, err := strconv.ParseInt(values.Get("auth_date"), 10, 64)
	if err != nil || seconds < now.Add(-maxAge).Unix() || seconds > now.Add(time.Minute).Unix() {
		return 0, ErrInitData
	}
	var user struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal([]byte(values.Get("user")), &user); err != nil || user.ID <= 0 {
		return 0, ErrInitData
	}
	return user.ID, nil
}
