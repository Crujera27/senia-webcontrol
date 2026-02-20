#!/bin/bash

# Script to update Docker images for Senia Web Control
# This script stops the current stack, removes old images, loads new ones, and restarts

set -e

echo "Stopping Docker Compose stack..."
docker-compose down

echo "Removing old Docker images..."
# Remove images if they exist
docker rmi swc-server:1.0.0 2>/dev/null || true
docker rmi swc-runner:1.0.0 2>/dev/null || true
docker rmi swc-server:latest 2>/dev/null || true
docker rmi swc-runner:latest 2>/dev/null || true

echo "Loading new Docker images..."
# Load the new images from the Nix build result
if [ -f "result/docker/swc-server.tar.gz" ]; then
    echo "Loading swc-server image..."
    docker load < result/docker/swc-server.tar.gz
else
    echo "Warning: result/docker/swc-server.tar.gz not found. Make sure to run 'make build' first."
fi

if [ -f "result/docker/swc-runner.tar.gz" ]; then
    echo "Loading swc-runner image..."
    docker load < result/docker/swc-runner.tar.gz
else
    echo "Warning: result/docker/swc-runner.tar.gz not found. Make sure to run 'make build' first."
fi

echo "Starting Docker Compose stack..."
docker-compose up -d

echo "Docker images updated successfully!"
echo "You can check the status with: docker-compose ps"