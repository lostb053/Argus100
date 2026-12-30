// Package alert tells people about problems through a service they chose: ntfy,
// Telegram or a webhook. All of them are off until somebody sets them up.
package alert

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lostb053/Argus100/agent/internal/health"
)

// The channels that messages can go through.
const (
	Ntfy     = "ntfy"
	Telegram = "telegram"
	Webhook  = "webhook"
)

// Kinds lists them in the order they are shown.
var Kinds = []string{Ntfy, Telegram, Webhook}

// NtfyServer is the public server of ntfy.
const NtfyServer = "https://ntfy.sh"

// telegramServer is changed by tests.
var telegramServer = "https://api.telegram.org"

const (
	sendTimeout = 20 * time.Second
	// maxText fits everywhere: Discord takes 2000 characters, the others more.
	maxText   = 1900
	maxAnswer = 256 << 10
)

// Channel is how one of them is set up. Only the fields of its kind are used.
type Channel struct {
	On bool `json:"on"`
	// Server is where ntfy runs, and Topic what the phone subscribes to there.
	Server string `json:"server,omitempty"`
	Topic  string `json:"topic,omitempty"`
	// Token is the bot's for Telegram, and an optional access token for ntfy.
	Token string `json:"token,omitempty"`
	// Chat is the ID of the chat that the bot writes to.
	Chat string `json:"chat,omitempty"`
	// URL is where a webhook goes. It often holds a secret itself.
	URL string `json:"url,omitempty"`
}

var (
	topic    = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	botToken = regexp.MustCompile(`^[0-9]+:[A-Za-z0-9_-]+$`)
	chatID   = regexp.MustCompile(`^(-?[0-9]+|@[A-Za-z0-9_]+)$`)
)

func (c *Channel) tidy(kind string) error {
	c.Topic = strings.TrimSpace(c.Topic)
	c.Token, c.Chat, c.URL = strings.TrimSpace(c.Token), strings.TrimSpace(c.Chat), strings.TrimSpace(c.URL)
	switch kind {
	case Ntfy:
		c.Server = c.server()
		*c = Channel{On: c.On, Server: c.Server, Topic: c.Topic, Token: c.Token}
		if !webAddress(c.Server) {
			return errors.New("the server has to be an address such as " + NtfyServer)
		}
		if !topic.MatchString(c.Topic) {
			return errors.New("a topic has up to 64 letters, digits, - and _")
		}
	case Telegram:
		*c = Channel{On: c.On, Token: c.Token, Chat: c.Chat}
		if !botToken.MatchString(c.Token) {
			return errors.New("give the bot's token, as BotFather shows it")
		}
		if c.Chat != "" && !chatID.MatchString(c.Chat) {
			return errors.New("a chat is a number, or a channel's name with an @")
		}
	case Webhook:
		*c = Channel{On: c.On, URL: c.URL}
		if !webAddress(c.URL) {
			return errors.New("the address has to begin with https:// or http://")
		}
	default:
		return ErrUnknown
	}
	return nil
}

func (c *Channel) server() string {
	return cmp.Or(strings.TrimRight(strings.TrimSpace(c.Server), "/"), NtfyServer)
}

// keepToken fills in the saved token when none was typed, unless it would then
// be sent to another server.
func (c *Channel) keepToken(kind string, old Channel) {
	if strings.TrimSpace(c.Token) == "" && (kind != Ntfy || c.server() == old.server()) {
		c.Token = old.Token
	}
}

func webAddress(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != ""
}

// Message is what is sent.
type Message struct {
	// State is "problem" when something is new, "ok" when something is well
	// again and nothing is new, and "test".
	State string       `json:"state"`
	Level health.Level `json:"level"`
	Title string       `json:"title"`
	// Lines say what happened, one thing each.
	Lines []string `json:"lines"`
	// Agent is the name of the computer that sends it.
	Agent string    `json:"agent"`
	At    time.Time `json:"at"`
}

// body is the message below its title, cut where it gets too long.
func (m Message) body() string {
	text := ""
	for i, l := range m.Lines {
		next := strings.TrimPrefix(text+"\n"+l, "\n")
		if more := fmt.Sprintf("\nand %d more", len(m.Lines)-i); len(next)+len(more) > maxText-200 {
			return strings.TrimPrefix(text+more, "\n")
		}
		text = next
	}
	return text
}

func (m Message) text() string {
	t := strings.TrimSpace(m.Title + "\n" + m.body())
	for len(t) > maxText { // only a very long title gets here
		_, n := utf8.DecodeLastRuneInString(t)
		t = t[:len(t)-n]
	}
	return t
}

// sender sends messages. Its errors never hold an address: those have secrets.
type sender struct{ http *http.Client }

func newSender() sender {
	return sender{&http.Client{
		Timeout: sendTimeout,
		// A message and its token go where somebody said, and nowhere else.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (s sender) send(ctx context.Context, kind string, c Channel, m Message) error {
	switch kind {
	case Ntfy:
		in := map[string]any{"topic": c.Topic, "title": m.Title, "message": cmp.Or(m.body(), "From the agent on "+m.Agent), "priority": priority(m), "tags": []string{tag(m)}}
		auth := ""
		if c.Token != "" {
			auth = "Bearer " + c.Token
		}
		return s.post(ctx, c.Server, auth, in, nil)
	case Telegram:
		return s.telegram(ctx, c.Token, "sendMessage", map[string]any{"chat_id": c.Chat, "text": m.text(), "disable_notification": m.State == stateOK}, nil)
	case Webhook:
		return s.post(ctx, c.URL, "", struct {
			Message
			Text    string `json:"text"`    // what Slack and Mattermost show
			Content string `json:"content"` // likewise Discord
		}{m, m.text(), m.text()}, nil)
	}
	return ErrUnknown
}

func priority(m Message) int {
	switch {
	case m.State == stateProblem && m.Level >= health.Crit:
		return 4
	case m.State == stateOK:
		return 2
	}
	return 3
}

func tag(m Message) string {
	switch {
	case m.State == stateOK:
		return "white_check_mark"
	case m.State == stateProblem && m.Level >= health.Crit:
		return "red_circle"
	case m.State == stateProblem:
		return "warning"
	}
	return "eyes"
}

// refusal is what ntfy and Telegram say when they don't take something.
type refusal struct {
	Error       string `json:"error"`
	Description string `json:"description"`
}

func (s sender) post(ctx context.Context, to, auth string, in, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, to, bytes.NewReader(b))
	if err != nil {
		return errors.New("the address is not valid")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Argus-Agent")
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	res, err := s.http.Do(req)
	if err != nil {
		var u *url.Error
		if errors.As(err, &u) {
			err = u.Err // without the address
		}
		return err
	}
	defer func() { _ = res.Body.Close() }()
	answer, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer))
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		if err != nil || out == nil {
			return err
		}
		return json.Unmarshal(answer, out)
	}
	var why refusal
	_ = json.Unmarshal(answer, &why) // whatever else it is says nothing to people
	if said := cmp.Or(why.Description, why.Error); said != "" {
		return fmt.Errorf("it answered %d: %.200s", res.StatusCode, said)
	}
	return fmt.Errorf("it answered %s", res.Status)
}

func (s sender) telegram(ctx context.Context, token, method string, in, out any) error {
	return s.post(ctx, telegramServer+"/bot"+token+"/"+method, "", in, out)
}

// findChat returns the chat that somebody wrote to the bot in, and with whom. It
// doesn't guess between several: anybody can write to a bot.
func (s sender) findChat(ctx context.Context, token string) (id, name string, err error) {
	var in struct {
		Result []struct {
			Message *struct {
				Chat struct {
					ID              int64
					Title, Username string
					First           string `json:"first_name"`
				}
			}
		}
	}
	if err := s.telegram(ctx, token, "getUpdates", map[string]any{"timeout": 0}, &in); err != nil {
		return "", "", err
	}
	for _, u := range in.Result {
		if u.Message == nil {
			continue
		}
		c := u.Message.Chat
		its := strconv.FormatInt(c.ID, 10)
		if id != "" && id != its {
			return "", "", errors.New("more than one chat wrote to the bot, so type the number of yours")
		}
		id, name = its, cmp.Or(c.Title, c.First, c.Username)
	}
	if id == "" {
		return "", "", errors.New("write any message to your bot in Telegram first, then try again")
	}
	return id, name, nil
}
