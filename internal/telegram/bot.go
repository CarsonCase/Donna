package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"donna/internal/config"
	"donna/internal/db"
	"donna/internal/modules"
	"donna/internal/report"
)

const apiBase = "https://api.telegram.org/bot"

type Bot struct {
	token      string
	chatID     string
	cfg        *config.AppConfig
	db         *db.DB
	focusStore *config.FocusStore
	moduleMgr  *modules.Manager
	reportGen  *report.Generator
	httpClient *http.Client
	offset     int
	stopCh     chan struct{}
	onDeploy   func(token string) // callback for /deploy
}

func NewBot(cfg *config.AppConfig, database *db.DB, focusStore *config.FocusStore, moduleMgr *modules.Manager, reportGen *report.Generator) *Bot {
	return &Bot{
		token:      cfg.Secrets.TelegramBotToken,
		chatID:     cfg.Config.TelegramChatID,
		cfg:        cfg,
		db:         database,
		focusStore: focusStore,
		moduleMgr:  moduleMgr,
		reportGen:  reportGen,
		httpClient: &http.Client{Timeout: 60 * time.Second},
		stopCh:     make(chan struct{}),
	}
}

func (b *Bot) SetDeployHandler(fn func(string)) {
	b.onDeploy = fn
}

func (b *Bot) Start() {
	go b.poll()
}

func (b *Bot) Stop() {
	close(b.stopCh)
}

// SendMessage sends a text message to the configured chat.
func (b *Bot) SendMessage(text string) error {
	params := url.Values{
		"chat_id":    {b.chatID},
		"text":       {text},
		"parse_mode": {"Markdown"},
	}
	_, err := b.apiCall("sendMessage", params)
	return err
}

// SendDocument sends a file (as bytes) to the configured chat.
func (b *Bot) SendDocument(filename string, content []byte, caption string) error {
	body := &strings.Builder{}
	boundary := "----DonnaBoundary"

	// chat_id field
	fmt.Fprintf(body, "--%s\r\n", boundary)
	fmt.Fprintf(body, "Content-Disposition: form-data; name=\"chat_id\"\r\n\r\n%s\r\n", b.chatID)

	// caption field
	if caption != "" {
		fmt.Fprintf(body, "--%s\r\n", boundary)
		fmt.Fprintf(body, "Content-Disposition: form-data; name=\"caption\"\r\n\r\n%s\r\n", caption)
	}

	// document field
	fmt.Fprintf(body, "--%s\r\n", boundary)
	fmt.Fprintf(body, "Content-Disposition: form-data; name=\"document\"; filename=\"%s\"\r\n", filename)
	fmt.Fprintf(body, "Content-Type: text/markdown\r\n\r\n")
	body.Write(content)
	fmt.Fprintf(body, "\r\n--%s--\r\n", boundary)

	reqURL := apiBase + b.token + "/sendDocument"
	req, err := http.NewRequest("POST", reqURL, strings.NewReader(body.String()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "multipart/form-data; boundary="+boundary)

	resp, err := b.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("sendDocument failed (status %d): %s", resp.StatusCode, string(respBody))
	}

	return nil
}

func (b *Bot) poll() {
	for {
		select {
		case <-b.stopCh:
			return
		default:
		}

		updates, err := b.getUpdates()
		if err != nil {
			log.Printf("[telegram] poll error: %v", err)
			time.Sleep(5 * time.Second)
			continue
		}

		for _, u := range updates {
			if u.UpdateID >= b.offset {
				b.offset = u.UpdateID + 1
			}
			b.handleUpdate(u)
		}
	}
}

type update struct {
	UpdateID int `json:"update_id"`
	Message  *struct {
		Chat struct {
			ID int64 `json:"id"`
		} `json:"chat"`
		Text string `json:"text"`
	} `json:"message"`
}

func (b *Bot) getUpdates() ([]update, error) {
	params := url.Values{
		"offset":  {strconv.Itoa(b.offset)},
		"timeout": {"30"},
	}
	data, err := b.apiCall("getUpdates", params)
	if err != nil {
		return nil, err
	}

	var result struct {
		OK     bool     `json:"ok"`
		Result []update `json:"result"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, err
	}
	return result.Result, nil
}

func (b *Bot) handleUpdate(u update) {
	if u.Message == nil || u.Message.Text == "" {
		return
	}

	chatID := strconv.FormatInt(u.Message.Chat.ID, 10)
	if chatID != b.chatID {
		log.Printf("[telegram] ignoring message from unauthorized chat: %s", chatID)
		return
	}

	text := strings.TrimSpace(u.Message.Text)
	if !strings.HasPrefix(text, "/") {
		return
	}

	parts := strings.SplitN(text, " ", 2)
	cmd := strings.ToLower(parts[0])
	arg := ""
	if len(parts) > 1 {
		arg = parts[1]
	}

	var reply string
	switch cmd {
	case "/help":
		reply = b.cmdHelp()
	case "/focusprompts":
		reply = b.cmdFocusPrompts()
	case "/newfocus":
		reply = b.cmdNewFocus(arg)
	case "/removefocus":
		reply = b.cmdRemoveFocus(arg)
	case "/modules":
		reply = b.cmdModules()
	case "/usemodule":
		reply = b.cmdUseModule(arg)
	case "/clearmodules":
		reply = b.cmdClearModules(arg)
	case "/forcereport":
		reply = b.cmdForceReport()
	case "/rawreport":
		b.cmdRawReport()
		return
	case "/deploy":
		reply = b.cmdDeploy(arg)
	default:
		reply = "Unknown command. Use /help to see available commands."
	}

	if reply != "" {
		if err := b.SendMessage(reply); err != nil {
			log.Printf("[telegram] error sending reply: %v", err)
		}
	}
}

func (b *Bot) cmdHelp() string {
	return `*Donna Commands*
/help — Show this help message
/focusPrompts — List all focus prompts
/newFocus <text> — Add a new focus prompt
/removeFocus <id> — Remove a focus prompt
/modules — List available script modules
/useModule <id> "<command>" — Add a module call to a focus prompt
/clearModules <id> — Remove all module calls from a focus prompt`
}

func (b *Bot) cmdFocusPrompts() string {
	prompts := b.focusStore.GetAll()
	if len(prompts) == 0 {
		return "No focus prompts configured."
	}

	var sb strings.Builder
	sb.WriteString("*Focus Prompts*\n")
	for _, p := range prompts {
		fmt.Fprintf(&sb, "\n*ID %d:* %s", p.ID, p.Prompt)
		if len(p.ModuleCalls) > 0 {
			fmt.Fprintf(&sb, "\n  Modules: %s", strings.Join(p.ModuleCalls, ", "))
		}
		if p.Model != "" {
			fmt.Fprintf(&sb, "\n  Model: %s", p.Model)
		}
	}
	return sb.String()
}

func (b *Bot) cmdNewFocus(arg string) string {
	if arg == "" {
		return "Usage: /newFocus <prompt text>"
	}
	fp, err := b.focusStore.Add(arg)
	if err != nil {
		return fmt.Sprintf("Error: %v", err)
	}
	return fmt.Sprintf("Added focus prompt %d.", fp.ID)
}

func (b *Bot) cmdRemoveFocus(arg string) string {
	id, err := strconv.Atoi(strings.TrimSpace(arg))
	if err != nil {
		return "Usage: /removeFocus <id>"
	}
	if err := b.focusStore.Remove(id); err != nil {
		return fmt.Sprintf("Error: %v", err)
	}
	return fmt.Sprintf("Removed focus prompt %d.", id)
}

func (b *Bot) cmdModules() string {
	mods, err := b.moduleMgr.ListModules()
	if err != nil {
		return fmt.Sprintf("Error listing modules: %v", err)
	}
	if len(mods) == 0 {
		return "No modules found in modules directory."
	}
	return "*Available Modules*\n" + strings.Join(mods, "\n")
}

func (b *Bot) cmdUseModule(arg string) string {
	// Parse: <id> "<command>"
	parts := strings.SplitN(arg, " ", 2)
	if len(parts) < 2 {
		return `Usage: /useModule <id> "<command>"`
	}

	id, err := strconv.Atoi(parts[0])
	if err != nil {
		return `Usage: /useModule <id> "<command>"`
	}

	command := strings.Trim(parts[1], `"`)
	if command == "" {
		return `Usage: /useModule <id> "<command>"`
	}

	if err := b.focusStore.AddModuleCall(id, command); err != nil {
		return fmt.Sprintf("Error: %v", err)
	}
	return fmt.Sprintf("Added module call %q to focus prompt %d.", command, id)
}

func (b *Bot) cmdClearModules(arg string) string {
	id, err := strconv.Atoi(strings.TrimSpace(arg))
	if err != nil {
		return "Usage: /clearModules <id>"
	}
	if err := b.focusStore.ClearModuleCalls(id); err != nil {
		return fmt.Sprintf("Error: %v", err)
	}
	return fmt.Sprintf("Cleared module calls for focus prompt %d.", id)
}

func (b *Bot) cmdForceReport() string {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()

		if err := b.SendMessage("Generating report..."); err != nil {
			log.Printf("[telegram] error sending status: %v", err)
		}

		reportMD, _, err := b.reportGen.Generate(ctx)
		if err != nil {
			b.SendMessage(fmt.Sprintf("Report generation failed: %v", err))
			return
		}

		timestamp := time.Now().Format("2006-01-02_15-04")
		filename := fmt.Sprintf("donna_report_%s.txt", timestamp)

		if err := b.SendDocument(filename, []byte(reportMD), "Donna Report"); err != nil {
			log.Printf("[telegram] error sending report: %v", err)
			// Fall back to text message if file send fails
			if len(reportMD) > 4000 {
				reportMD = reportMD[:4000] + "\n\n...(truncated)"
			}
			b.SendMessage(reportMD)
		}
	}()
	return ""
}

func (b *Bot) cmdRawReport() {
	raw, err := b.db.GetLatestRawData()
	if err != nil || raw == "" {
		b.SendMessage("No raw report data available.")
		return
	}

	timestamp := time.Now().Format("2006-01-02_15-04")
	filename := fmt.Sprintf("donna_raw_%s.txt", timestamp)

	if err := b.SendDocument(filename, []byte(raw), "Raw Report Data"); err != nil {
		log.Printf("[telegram] error sending raw report: %v", err)
		b.SendMessage("Error sending raw report file.")
	}
}

func (b *Bot) cmdDeploy(arg string) string {
	token := strings.TrimSpace(arg)
	if token == "" || token != b.cfg.Secrets.DeployToken {
		return "" // Silent ignore for invalid deploy tokens
	}

	if b.onDeploy != nil {
		go b.onDeploy(token)
	}
	return "Deploying..."
}

func (b *Bot) apiCall(method string, params url.Values) ([]byte, error) {
	reqURL := apiBase + b.token + "/" + method + "?" + params.Encode()
	resp, err := b.httpClient.Get(reqURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(resp.Body)
}

// GenerateAndSend triggers a report and sends it via Telegram. Used by the scheduler.
func (b *Bot) GenerateAndSend() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	reportMD, _, err := b.reportGen.Generate(ctx)
	if err != nil {
		log.Printf("[report] generation failed: %v", err)
		b.SendMessage(fmt.Sprintf("Scheduled report failed: %v", err))
		return
	}

	timestamp := time.Now().Format("2006-01-02_15-04")
	filename := fmt.Sprintf("donna_report_%s.txt", timestamp)

	if err := b.SendDocument(filename, []byte(reportMD), "Donna Report"); err != nil {
		log.Printf("[telegram] error sending scheduled report: %v", err)
		if len(reportMD) > 4000 {
			reportMD = reportMD[:4000] + "\n\n...(truncated)"
		}
		b.SendMessage(reportMD)
	}
}
