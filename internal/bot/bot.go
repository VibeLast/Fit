package bot

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	telegram "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"workout-assistant/internal/auth"
	"workout-assistant/internal/config"
	"workout-assistant/internal/store"
)

type sender interface {
	SendMessage(context.Context, *telegram.SendMessageParams) (*models.Message, error)
	SetChatMenuButton(context.Context, *telegram.SetChatMenuButtonParams) (bool, error)
}

type commands struct {
	store   *store.Store
	adminID int64
	origin  string
	log     *slog.Logger
}

func New(cfg config.Config, db *store.Store, log *slog.Logger) (*telegram.Bot, error) {
	handler := commands{store: db, adminID: cfg.AdminID, origin: cfg.Origin, log: log}
	client, err := telegram.New(cfg.BotToken,
		telegram.WithCheckInitTimeout(8*time.Second),
		telegram.WithNotAsyncHandlers(),
		telegram.WithWorkers(1),
		telegram.WithAllowedUpdates(telegram.AllowedUpdates{"message"}),
		telegram.WithErrorsHandler(func(error) { log.Warn("Ошибка опроса Telegram Bot API") }),
		telegram.WithDefaultHandler(func(ctx context.Context, bot *telegram.Bot, update *models.Update) {
			handler.handle(ctx, bot, update.Message)
		}),
	)
	if err != nil {
		return nil, errors.New("Telegram Bot API недоступен или токен недействителен")
	}
	return client, nil
}

func (c commands) handle(ctx context.Context, bot sender, message *models.Message) {
	if message == nil || message.From == nil || message.Chat.Type != models.ChatTypePrivate {
		return
	}
	args := strings.Fields(message.Text)
	if len(args) == 0 || !strings.HasPrefix(args[0], "/") {
		return
	}
	id, chat := message.From.ID, message.Chat.ID
	ok, err := c.store.Allowed(ctx, id)
	if err != nil {
		c.log.Error("Проверка доступа бота", "error", err)
		return
	}
	if !ok {
		c.log.Info("Бот отказал в доступе", "user_id", id)
		return
	}
	command, _, _ := strings.Cut(args[0], "@")
	if id != c.adminID && (command == "/allow" || command == "/revoke" || command == "/users") {
		c.send(ctx, bot, chat, "Эта команда доступна администратору.")
		return
	}
	switch command {
	case "/start":
		c.start(ctx, bot, chat)
	case "/pwa":
		c.issueCode(ctx, bot, chat, id)
	case "/allow", "/revoke":
		c.manageAccess(ctx, bot, chat, command, args[1:])
	case "/users":
		c.listUsers(ctx, bot, chat)
	}
}

func (c commands) send(ctx context.Context, bot sender, chat int64, text string) {
	if _, err := bot.SendMessage(ctx, &telegram.SendMessageParams{ChatID: chat, Text: text}); err != nil {
		c.log.Warn("Telegram не принял сообщение")
	}
}

func (c commands) start(ctx context.Context, bot sender, chat int64) {
	const title = "Открыть тренировки"
	link := models.WebAppInfo{URL: c.origin}
	_, err := bot.SendMessage(ctx, &telegram.SendMessageParams{
		ChatID: chat,
		Text:   "Откройте помощник по тренировкам. Для входа в приложение с домашнего экрана используйте /pwa.",
		ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
			{{Text: title, WebApp: &link}},
		}},
	})
	if err != nil {
		c.log.Warn("Telegram не принял сообщение /start")
	}
	_, err = bot.SetChatMenuButton(ctx, &telegram.SetChatMenuButtonParams{ChatID: chat,
		MenuButton: models.MenuButtonWebApp{Type: models.MenuButtonTypeWebApp, Text: title, WebApp: link}})
	if err != nil {
		c.log.Warn("Telegram не обновил меню чата")
	}
}

func (c commands) issueCode(ctx context.Context, bot sender, chat, id int64) {
	for range 5 {
		code, err := auth.LoginCode()
		if err != nil {
			break
		}
		err = c.store.SaveCode(ctx, id, auth.Hash(code), time.Now())
		if errors.Is(err, store.ErrConflict) {
			continue
		}
		if errors.Is(err, store.ErrForbidden) {
			return
		}
		if err != nil {
			c.log.Error("Создание кода PWA", "error", err)
			break
		}
		c.send(ctx, bot, chat, fmt.Sprintf("Ваш код: %s\nОткройте %s в браузере и введите его в течение 5 минут. Код действует один раз.", code, c.origin))
		return
	}
	c.send(ctx, bot, chat, "Не удалось создать код. Повторите /pwa.")
}

func (c commands) manageAccess(ctx context.Context, bot sender, chat int64, command string, args []string) {
	var id int64
	var parseErr error
	if len(args) > 0 {
		id, parseErr = strconv.ParseInt(args[0], 10, 64)
	}
	if parseErr != nil || id <= 0 || (command == "/revoke" && len(args) != 1) {
		c.send(ctx, bot, chat, "Формат команд: /allow <id> [имя] или /revoke <id>. ID должен быть положительным целым.")
		return
	}
	var err error
	if command == "/allow" {
		label := strings.Join(args[1:], " ")
		if utf8.RuneCountInString(label) > 100 {
			c.send(ctx, bot, chat, "Имя должно содержать до 100 символов.")
			return
		}
		err = c.store.Allow(ctx, c.adminID, id, label)
	} else {
		if id == c.adminID {
			c.send(ctx, bot, chat, "Доступ главного администратора сохраняется.")
			return
		}
		err = c.store.Revoke(ctx, id)
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		c.send(ctx, bot, chat, "Этого пользователя уже нет в списке.")
	case err != nil:
		c.log.Error("Изменение списка доступа", "error", err)
		c.send(ctx, bot, chat, "Не удалось изменить список доступа.")
	case command == "/allow":
		c.send(ctx, bot, chat, fmt.Sprintf("Доступ открыт для %d.", id))
	default:
		c.send(ctx, bot, chat, fmt.Sprintf("Доступ закрыт для %d.", id))
	}
}

func (c commands) listUsers(ctx context.Context, bot sender, chat int64) {
	users, err := c.store.Users(ctx)
	if err != nil {
		c.log.Error("Чтение списка доступа", "error", err)
		c.send(ctx, bot, chat, "Не удалось прочитать список.")
		return
	}
	var page strings.Builder
	page.WriteString("Доступ к тренировкам\n")
	for _, user := range users {
		role := ""
		if user.IsAdmin {
			role = " · админ"
		}
		line := fmt.Sprintf("\n%d%s · %s", user.ID, role, strings.SplitN(user.CreatedAt, "T", 2)[0])
		if user.Label != "" {
			line += " · " + user.Label
		}
		if page.Len()+len(line) > 3500 {
			c.send(ctx, bot, chat, page.String())
			page.Reset()
		}
		page.WriteString(line)
	}
	c.send(ctx, bot, chat, strings.TrimSpace(page.String()))
}
