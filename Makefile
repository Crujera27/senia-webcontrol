.PHONY: help build build-server build-runner build-debian test test-server test-runner lint fmt clean docker-up docker-down dev-server dev-runner control-status control-enable control-disable update-gomod2nix

help:
	@echo "Available targets:"
	@echo "  make build              - Build all components with Nix (use SERVER_URL=... for Debian package)"
	@echo "  make build-server-mariadb - Build only server Docker image + MariaDB compose file"
	@echo "  make clean              - Clean build artifacts"
	@echo ""
	@echo "Other targets:"
	@echo "  build-server       - Build server binary"
	@echo "  build-runner       - Build runner binary"
	@echo "  build-debian       - Build Debian package (use SERVER_URL=... to specify server)"
	@echo "  test               - Run all tests"
	@echo "  test-server        - Run server tests"
	@echo "  test-runner        - Run runner tests"
	@echo "  lint               - Run linters"
	@echo "  fmt                - Format code"
	@echo "  update-gomod2nix   - Update gomod2nix.toml files for server and runner"
	@echo "  clean              - Clean build artifacts"
	@echo "  docker-up          - Start docker-compose stack"
	@echo "  docker-down        - Stop docker-compose stack"
	@echo "  dev-server         - Enter server dev environment"
	@echo "  dev-runner         - Enter runner dev environment"
build:
	@echo "Building all components..."
	@if [ -z "$(SERVER_URL)" ]; then \
		echo "WARNING: SERVER_URL not specified, using default (http://172.20.191.207:8080) for Debian package"; \
		echo "         Set SERVER_URL environment variable to specify server location."; \
		echo "         Example: make build SERVER_URL=http://172.20.191.207:8080"; \
		nix build; \
	else \
		echo "Using SERVER_URL: $(SERVER_URL) for Debian package"; \
		SERVER_URL=$(SERVER_URL) nix build; \
	fi

build-server-mariadb:
	@echo "Building server Docker image + MariaDB compose file..."
	nix build .#server-mariadb

build-server:
	@echo "Generating templates..."
	cd server/internal/templates && go generate
	@echo "Building server..."
	nix build .#server

build-runner:
	nix build .#runner

build-debian:
	@echo "Building Debian package..."
	@if [ -z "$(SERVER_URL)" ]; then \
		echo "WARNING: SERVER_URL not specified, using default (http://127.0.0.1:8080)"; \
		echo "         Set SERVER_URL environment variable to specify server location."; \
		echo "         Example: make build-debian SERVER_URL=http://172.20.191.207:8080"; \
		nix build .#debian-package; \
	else \
		echo "Using SERVER_URL: $(SERVER_URL)"; \
		echo "Note: SERVER_URL will be configured during package installation."; \
		nix build .#debian-package; \
	fi

generate-certs:
	cd certificates && ./generate-ca.sh && ./generate-server-cert.sh

test: test-server test-runner
	@echo "All tests passed"

test-server:
	@echo "Running server tests..."
	cd server && go test -v ./...

test-runner:
	@echo "Running runner tests..."
	cd runner && go test -v ./...

test-coverage: test-coverage-server test-coverage-runner
	@echo "Coverage reports generated in coverage/"

test-coverage-server:
	@mkdir -p coverage
	@echo "Running server tests with coverage..."
	cd server && go test -v -coverprofile=../coverage/server.out ./...
	@go tool cover -func=coverage/server.out | tail -1
	@echo "HTML report: coverage/server.html"

test-coverage-runner:
	@mkdir -p coverage
	@echo "Running runner tests with coverage..."
	cd runner && go test -v -coverprofile=../coverage/runner.out ./...
	@go tool cover -func=coverage/runner.out | tail -1
	@echo "HTML report: coverage/runner.html"

test-coverage-html:
	@mkdir -p coverage
	@go tool cover -html=coverage/server.out -o coverage/server.html
	@go tool cover -html=coverage/runner.out -o coverage/runner.html
	@echo "HTML coverage reports generated"

test-race: test-race-server test-race-runner

test-race-server:
	@echo "Running server tests with race detector..."
	cd server && go test -race -v ./...

test-race-runner:
	@echo "Running runner tests with race detector..."
	cd runner && go test -race -v ./...

lint:
	cd server && go vet ./...
	cd runner && go vet ./...

fmt:
	cd server && go fmt ./...
	cd runner && go fmt ./...
	nixpkgs-fmt flake.nix

update-gomod2nix:
	@echo "Updating gomod2nix.toml for server..."
	nix run github:nix-community/gomod2nix -- generate --dir ./server
	@echo "Updating gomod2nix.toml for runner..."
	nix run github:nix-community/gomod2nix -- generate --dir ./runner

clean:
	@echo "Cleaning build artifacts and temporary files..."
	rm -rf result
	rm -rf build
	rm -rf coverage
	find server -name "*.ego.go" -type f -delete
	find runner -name "*.ego.go" -type f -delete
	rm -f server/cmd/server/server
	rm -f runner/cmd/runner/runner
	rm -f runner/cmd/senia-webcontrol/senia-webcontrol
	@echo "Clean complete"

clean-all: clean
	@echo "Deep cleaning including Docker volumes..."
	docker-compose down -v
	@echo "Deep clean complete"

docker-up:
	docker-compose up -d

docker-down:
	docker-compose down

docker-logs:
	docker-compose logs -f

docker-logs-server:
	docker-compose logs -f server

docker-logs-db:
	docker-compose logs -f mariadb

docker-shell-server:
	docker-compose exec server sh

docker-shell-db:
	docker-compose exec mariadb mysql -u swc -p swc

dev-server:
	nix develop .#server

dev-runner:
	nix develop .#runner

dev:
	nix develop

# Convenience targets for development
run-server-local:
	cd server && go run ./cmd/server/main.go

run-runner-local:
	cd runner && sudo go run ./cmd/runner/main.go

# Database operations
db-migrate:
	@echo "Migrations are handled by docker-entrypoint-initdb.d"
	@echo "See server/migrations/001_init_schema.sql"

db-shell:
	docker-compose exec mariadb mysql -u root -p

# Package targets
install-debian:
	@echo "Building Debian package..."
	nix build .#debian-package
	@echo "Install with: sudo dpkg -i result/*.deb"

reinstall-debian:
	@echo "Removing old package..."
	sudo dpkg -r swc || true
	@echo "Building and installing new package..."
	nix build .#debian-package
	sudo dpkg -i result/*.deb

remove-debian:
	sudo dpkg -r swc

status-runner:
	systemctl status swc

logs-runner:
	journalctl -u swc -f

# Control script targets (requires package installed)
control-status:
	@if command -v swc &> /dev/null; then \
		sudo swc status; \
	else \
		echo "Error: swc not found. Install deb package first."; \
		exit 1; \
	fi

control-enable:
	@if command -v swc &> /dev/null; then \
		sudo swc enable; \
	else \
		echo "Error: swc not found. Install deb package first."; \
		exit 1; \
	fi

control-disable:
	@if command -v swc &> /dev/null; then \
		sudo swc disable; \
	else \
		echo "Error: swc not found. Install deb package first."; \
		exit 1; \
	fi

control-help:
	swc help
watch-server:
	cd server && go run ./cmd/server/main.go & \
	watchexec -r 'go build ./cmd/server'

watch-runner:
	cd runner && go run ./cmd/runner/main.go & \
	watchexec -r 'go build ./cmd/runner'

check-server-health:
	curl http://localhost:8080/health

check-runner-health:
	curl http://127.0.0.1:9999/health

# Documentation
docs:
	@echo "See README.md for full documentation"
	@echo "See STRUCTURE.md for architecture details"
	@echo "See CHANGELOG.md for version history"

# CI/CD simulation
ci: lint test build

# Release workflow
release: clean build lint test
	@echo "Release ready!"
	@echo "Next: git tag v1.0.0 && git push --tags"
