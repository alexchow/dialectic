#!/bin/bash
set -e

echo "Setting up dependencies for Dialectic..."

# Install Go dependencies
go mod download

# Install gopls using the correct path
echo "Installing gopls..."
go install golang.org/x/tools/gopls@latest

# Install other development tools declared in go.mod
echo "Installing other development tools declared in go.mod..."
cat go.mod | grep -A 10 "^tool" | grep -v "^tool" | grep -v "gopls" | tr -d '()' | xargs -n1 go install

# Verify gopls is installed
if ! command -v gopls &> /dev/null; then
  echo "Warning: gopls is not in your PATH. It should have been installed in $(go env GOPATH)/bin"
  echo "Make sure $(go env GOPATH)/bin is in your PATH to use the LSP functionality in tests."
  
  # Add the Go bin directory to PATH if it's not already there
  if ! echo "$PATH" | grep -q "$(go env GOPATH)/bin"; then
    echo "Adding $(go env GOPATH)/bin to your PATH for this session"
    export PATH="$PATH:$(go env GOPATH)/bin"
    
    # Suggest adding to shell profile
    echo ""
    echo "For permanent installation, add the following to your shell profile:"
    echo "export PATH=\"\$PATH:\$(go env GOPATH)/bin\""
    echo ""
  fi
fi

echo "Setup complete! Required tools are now installed." 