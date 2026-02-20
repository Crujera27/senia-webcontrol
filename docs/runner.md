# Runner Component

## Overview

The runner is a lightweight agent installed on client machines. It enforces DNS-based domain blocking, synchronizes with the server, and reports incidents. It is designed for resilience, minimal resource usage, and offline operation.

## Directory Structure
| Path                          | Purpose                                 |
|-------------------------------|-----------------------------------------|
| runner/cmd/runner/            | Main entrypoint for runner binary       |
| runner/internal/dns/          | DNS management (dnsmasq integration)    |
| runner/internal/models/       | Data models for runner                  |
| runner/internal/sync/         | Server sync logic                       |
| runner/internal/auth/         | Device authentication                   |
| runner/internal/sqlite/       | Local state storage (sqlite)            |

## Build Instructions

### Prerequisites
- Go 1.25.5
- Nix Flakes

### Build with Nix
```sh
make build-runner
```
- Builds the runner binary using Nix.
- To update Go dependencies for Nix:
```sh
make update-gomod2nix
```
- This updates `gomod2nix.toml` after changing Go dependencies.

### Build Debian Package
```sh
make build-debian SERVER_URL=http://your-server:8080
```
- Builds a .deb package for client installation. `SERVER_URL` is required for correct configuration.

### Install on Client
```sh
sudo SERVER_URL="http://your-server:8080" apt install -y ./webcontrol.deb
```