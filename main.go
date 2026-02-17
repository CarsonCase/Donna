package main

import (
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"

	"donna/internal/config"
	"donna/internal/db"
	"donna/internal/llm"
	"donna/internal/modules"
	"donna/internal/report"
	"donna/internal/scheduler"
	"donna/internal/telegram"
)

func main() {
	log.SetFlags(log.Ldate | log.Ltime | log.Lshortfile)

	// Determine base directory (where config files live)
	baseDir, err := os.Getwd()
	if err != nil {
		log.Fatalf("failed to get working directory: %v", err)
	}

	// Load config
	cfg, err := config.Load(baseDir)
	if err != nil {
		log.Fatalf("failed to load config: %v", err)
	}
	log.Println("[donna] config loaded")

	// Ensure data directory exists
	if err := os.MkdirAll(cfg.Config.DataDir, 0755); err != nil {
		log.Fatalf("failed to create data dir: %v", err)
	}

	// Open database
	database, err := db.Open(cfg.Config.DataDir)
	if err != nil {
		log.Fatalf("failed to open database: %v", err)
	}
	defer database.Close()
	log.Println("[donna] database ready")

	// Load focus prompts
	focusStore, err := config.NewFocusStore(baseDir)
	if err != nil {
		log.Fatalf("failed to load focus prompts: %v", err)
	}
	log.Printf("[donna] loaded %d focus prompts", len(focusStore.GetAll()))

	// Initialize LLM provider
	llmProvider := llm.NewClaude(cfg.Secrets.AnthropicAPIKey)

	// Initialize module manager
	moduleMgr := modules.NewManager(cfg.Config.ModulesDir)

	// Initialize report generator
	reportGen := report.NewGenerator(cfg, database, llmProvider, moduleMgr, focusStore)

	// Initialize Telegram bot
	bot := telegram.NewBot(cfg, database, focusStore, moduleMgr, reportGen)

	// Set up deploy handler
	bot.SetDeployHandler(func(token string) {
		log.Println("[deploy] starting deployment...")
		deploy(baseDir)
	})

	// Start push modules
	for _, mod := range cfg.Config.PushModules {
		if err := moduleMgr.StartPush(mod); err != nil {
			log.Printf("[donna] failed to start push module %s: %v", mod, err)
		}
	}

	// Start scheduler
	sched, err := scheduler.New(cfg.Config.ReportTimes, cfg.Config.Timezone, bot.GenerateAndSend)
	if err != nil {
		log.Fatalf("failed to create scheduler: %v", err)
	}
	sched.Start()
	log.Printf("[donna] scheduler started for times: %v", cfg.Config.ReportTimes)

	// Start Telegram bot
	bot.Start()
	log.Println("[donna] telegram bot started")
	log.Println("[donna] ready")

	// Wait for shutdown signal
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig

	log.Println("[donna] shutting down...")
	bot.Stop()
	sched.Stop()
	moduleMgr.StopAll()
	log.Println("[donna] goodbye")
}

func deploy(baseDir string) {
	// git pull
	cmd := exec.Command("git", "pull", "origin", "main")
	cmd.Dir = baseDir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		log.Printf("[deploy] git pull failed: %v", err)
		return
	}

	// go build
	binaryPath := filepath.Join(baseDir, "donna")
	cmd = exec.Command("go", "build", "-o", binaryPath, ".")
	cmd.Dir = baseDir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		log.Printf("[deploy] build failed: %v", err)
		return
	}

	// Restart via systemd
	cmd = exec.Command("systemctl", "restart", "donna")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		log.Printf("[deploy] restart failed: %v", err)
	}
}
