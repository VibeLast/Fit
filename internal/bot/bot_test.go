package bot

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	telegram "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"workout-assistant/internal/auth"
	"workout-assistant/internal/store"
)

type capturedBot struct {
	messages []*telegram.SendMessageParams
	menus    []*telegram.SetChatMenuButtonParams
}

func (b *capturedBot) SendMessage(_ context.Context, input *telegram.SendMessageParams) (*models.Message, error) {
	b.messages = append(b.messages, input)
	return &models.Message{}, nil
}

func (b *capturedBot) SetChatMenuButton(_ context.Context, input *telegram.SetChatMenuButtonParams) (bool, error) {
	b.menus = append(b.menus, input)
	return true, nil
}

func TestPrivateCommandsAndAdminAccess(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "test.db"), 1, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	sender := &capturedBot{}
	handler := commands{store: db, adminID: 1, origin: "https://gym.example.com", log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	command := func(userID int64, chatType models.ChatType, command string) {
		handler.handle(ctx, sender, &models.Message{Text: command, From: &models.User{ID: userID},
			Chat: models.Chat{ID: userID, Type: chatType}})
	}

	command(1, models.ChatTypeGroup, "/allow 2")
	command(2, models.ChatTypePrivate, "/start")
	if len(sender.messages) != 0 || len(sender.menus) != 0 {
		t.Fatal("bot answered in a group or to an account without access")
	}
	command(1, models.ChatTypePrivate, "/allow 999999999999999999999")
	command(1, models.ChatTypePrivate, "/allow 2 Анна")
	users, err := db.Users(ctx)
	if err != nil || len(users) != 2 || users[1].ID != 2 || users[1].Label != "Анна" {
		t.Fatalf("access not granted correctly: %+v %v", users, err)
	}
	for _, privateCommand := range []string{"/allow 3", "/revoke 2", "/users"} {
		command(2, models.ChatTypePrivate, privateCommand)
		if !strings.Contains(sender.messages[len(sender.messages)-1].Text, "доступна администратору") {
			t.Fatalf("non-admin command accepted: %s", privateCommand)
		}
	}
	command(2, models.ChatTypePrivate, "/start")
	last := sender.messages[len(sender.messages)-1]
	markup, ok := last.ReplyMarkup.(models.InlineKeyboardMarkup)
	if !ok || markup.InlineKeyboard[0][0].WebApp.URL != handler.origin || len(sender.menus) != 1 {
		t.Fatal("start omitted the Mini App buttons")
	}
	command(2, models.ChatTypePrivate, "/pwa")
	code := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(sender.messages[len(sender.messages)-1].Text)
	session, _, err := db.ExchangeCode(ctx, auth.Hash(code), "", time.Now(), time.Hour)
	if len(code) != 6 || err != nil || session.UserID != 2 {
		t.Fatalf("bot did not issue a usable PWA code: %v", err)
	}
	command(1, models.ChatTypePrivate, "/users")
	if !strings.Contains(sender.messages[len(sender.messages)-1].Text, "Анна") {
		t.Fatal("admin list omitted the allowed user")
	}
	command(1, models.ChatTypePrivate, "/revoke 1")
	command(1, models.ChatTypePrivate, "/revoke 2")
	users, err = db.Users(ctx)
	if err != nil || len(users) != 1 || users[0].ID != 1 || !users[0].IsAdmin {
		t.Fatalf("revocation affected wrong account: %+v %v", users, err)
	}
}
