#!/bin/bash
set -e

REPO_FILE="/etc/apt/sources.list.d/ubuntu-noble.list"
REPO_LINE="deb http://archive.ubuntu.com/ubuntu noble main universe"

if [ "$EUID" -ne 0 ]; then 
    echo "ERROR: Run with sudo" >&2
    exit 1
fi

if [ -f "$REPO_FILE" ] && grep -q "^deb.*noble.*main.*universe" "$REPO_FILE" 2>/dev/null; then
    echo "Ubuntu Noble repository already configured"
    exit 0
fi

echo "$REPO_LINE" > "$REPO_FILE"
apt-get update -qq
echo "Repository added successfully"
exit 0