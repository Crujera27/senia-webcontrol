# Server Component

## Overview

The server is the central authority for policy management, user authentication, domain blocklists, incident logging, and real-time dashboards. It exposes HTTP and WebSocket APIs and serves the web UI.

## Directory Structure
| Path                        | Purpose                                 |
|-----------------------------|-----------------------------------------|
| server/cmd/server/          | Main entrypoint for server binary       |
| server/internal/handlers/   | HTTP and WebSocket handlers             |
| server/internal/database/   | Repository interface and DB logic       |
| server/internal/models/     | Data models and metadata                |
| server/internal/config/     | Environment/config loader               |
| server/public/              | Static assets (CSS, JS)                 |
| server/templates/           | HTML templates (ego)                    |
| server/migrations/          | SQL migrations for MariaDB              |

## Build Instructions

### Prerequisites
- Go 1.25.5
- Nix Flakes
- Docker

### Build with Nix
```sh
make build-server
```
- Generates templates and builds the server binary using Nix.
- To update Go dependencies for Nix:
```sh
make update-gomod2nix
```
- This updates `gomod2nix.toml` after changing Go dependencies.

### Build Docker Image
```sh
make build-server-mariadb
```
- Builds the server Docker image and MariaDB compose file.

### Run Locally (Dev)
```sh
make dev-server
```
- Enters a Nix shell with all dependencies for development.

### Database Migrations
- SQL files in `server/migrations/` are applied automatically on container start.

## Environment Variables
See `/docs/internal-logic.md` for a full table. All configuration is via environment variables.
