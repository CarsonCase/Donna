# Donna AI Assistant - Makefile

# Load environment variables from .env file
ifneq (,$(wildcard ./.env))
    include .env
    export
endif

# Default values
VPS_HOST ?= your.vps.hostname
VPS_USER ?= your_username
VPS_PATH ?= /home/$(VPS_USER)/donna
VPS_SSH_KEY ?= ~/.ssh/id_rsa

SSH_CMD = ssh -i $(VPS_SSH_KEY) $(VPS_USER)@$(VPS_HOST)
SCP_CMD = scp -i $(VPS_SSH_KEY)

BINARY = donna
BUILD_FLAGS = GOOS=linux GOARCH=amd64

.PHONY: help build clean run deploy deploy-first deploy-secrets setup-service logs restart stop status

help:
	@echo "Donna AI Assistant - Available Commands"
	@echo ""
	@echo "Development:"
	@echo "  make run          - Run locally"
	@echo "  make build        - Cross-compile Linux binary"
	@echo "  make clean        - Remove build artifacts"
	@echo ""
	@echo "Deployment:"
	@echo "  make deploy       - Deploy update to VPS (binary + config)"
	@echo "  make deploy-first - First-time full deployment"
	@echo "  make deploy-secrets - Update secrets.json on VPS"
	@echo "  make setup-service - Install/update systemd service"
	@echo ""
	@echo "VPS Management:"
	@echo "  make logs         - Tail logs on VPS"
	@echo "  make logs-recent  - Show last 100 log lines"
	@echo "  make restart      - Restart on VPS"
	@echo "  make stop         - Stop on VPS"
	@echo "  make status       - Check service status"
	@echo ""
	@echo "Configuration:"
	@echo "  Copy .env.example to .env and fill in your values"

# ============= Development =============

run:
	go run .

build:
	$(BUILD_FLAGS) go build -o $(BINARY) .

clean:
	rm -f $(BINARY)

# ============= Deployment =============

# First-time deployment - creates directory, copies everything, installs service
deploy-first: build
	@echo "Creating directory on VPS..."
	$(SSH_CMD) 'mkdir -p $(VPS_PATH)/data $(VPS_PATH)/modules $(VPS_PATH)/scripts'
	@echo "Copying binary and config..."
	$(SCP_CMD) $(BINARY) $(VPS_USER)@$(VPS_HOST):$(VPS_PATH)/
	$(SCP_CMD) config.json $(VPS_USER)@$(VPS_HOST):$(VPS_PATH)/
	$(SCP_CMD) secrets.json $(VPS_USER)@$(VPS_HOST):$(VPS_PATH)/
	$(SCP_CMD) scripts/donna-push $(VPS_USER)@$(VPS_HOST):$(VPS_PATH)/scripts/
	@echo "Copying modules..."
	$(SCP_CMD) -r modules/ $(VPS_USER)@$(VPS_HOST):$(VPS_PATH)/
	@echo "Setting permissions..."
	$(SSH_CMD) 'chmod +x $(VPS_PATH)/$(BINARY) $(VPS_PATH)/scripts/* $(VPS_PATH)/modules/* 2>/dev/null; true'
	@echo "Installing systemd service..."
	@sed 's|$${VPS_USER}|$(VPS_USER)|g; s|$${VPS_PATH}|$(VPS_PATH)|g' donna.service.template > /tmp/donna.service
	$(SCP_CMD) /tmp/donna.service $(VPS_USER)@$(VPS_HOST):/tmp/
	$(SSH_CMD) 'sudo mv /tmp/donna.service /etc/systemd/system/ && sudo systemctl daemon-reload && sudo systemctl enable donna && sudo systemctl start donna'
	@rm -f /tmp/donna.service
	@echo ""
	@echo "Deployment complete! Check status with: make logs"

# Update deployment - rebuilds binary, copies it, restarts
deploy: build
	@echo "Deploying update to VPS..."
	$(SCP_CMD) $(BINARY) $(VPS_USER)@$(VPS_HOST):$(VPS_PATH)/
	$(SCP_CMD) config.json $(VPS_USER)@$(VPS_HOST):$(VPS_PATH)/
	$(SSH_CMD) 'chmod +x $(VPS_PATH)/$(BINARY) && sudo systemctl restart donna'
	@echo "Deployed and restarted!"

# Deploy with updated modules
deploy-full: build
	@echo "Full deployment to VPS..."
	$(SCP_CMD) $(BINARY) $(VPS_USER)@$(VPS_HOST):$(VPS_PATH)/
	$(SCP_CMD) config.json $(VPS_USER)@$(VPS_HOST):$(VPS_PATH)/
	$(SCP_CMD) scripts/donna-push $(VPS_USER)@$(VPS_HOST):$(VPS_PATH)/scripts/
	$(SCP_CMD) -r modules/ $(VPS_USER)@$(VPS_HOST):$(VPS_PATH)/
	$(SSH_CMD) 'chmod +x $(VPS_PATH)/$(BINARY) $(VPS_PATH)/scripts/* $(VPS_PATH)/modules/* 2>/dev/null; sudo systemctl restart donna'
	@echo "Deployed and restarted!"

# Update secrets on VPS
deploy-secrets:
	$(SCP_CMD) secrets.json $(VPS_USER)@$(VPS_HOST):$(VPS_PATH)/
	$(SSH_CMD) 'sudo systemctl restart donna'
	@echo "Secrets updated and restarted!"

# Update systemd service file
setup-service:
	@sed 's|$${VPS_USER}|$(VPS_USER)|g; s|$${VPS_PATH}|$(VPS_PATH)|g' donna.service.template > /tmp/donna.service
	$(SCP_CMD) /tmp/donna.service $(VPS_USER)@$(VPS_HOST):/tmp/
	$(SSH_CMD) 'sudo mv /tmp/donna.service /etc/systemd/system/ && sudo systemctl daemon-reload && sudo systemctl restart donna'
	@rm -f /tmp/donna.service
	@echo "Service updated and restarted!"

# ============= VPS Management =============

logs:
	$(SSH_CMD) 'sudo journalctl -u donna -f'

logs-recent:
	$(SSH_CMD) 'sudo journalctl -u donna -n 100'

restart:
	$(SSH_CMD) 'sudo systemctl restart donna'
	@echo "Restarted!"

stop:
	$(SSH_CMD) 'sudo systemctl stop donna'
	@echo "Stopped!"

status:
	$(SSH_CMD) 'sudo systemctl status donna'
