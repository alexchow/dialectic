package tools

import (
	"context"
	"fmt"

	"github.com/alexchow/dialectic/internal/lsp"
	"github.com/alexchow/dialectic/internal/protocol"
	"github.com/alexchow/dialectic/internal/utilities"
)

// Hover retrieves hover information for a symbol in a file.
// It uses the LSP textDocument/hover method to get detailed information about the symbol.
//
// Parameters:
//   - ctx: Context for the operation
//   - client: The LSP client to use
//   - filePath: Path to the file containing the symbol
//   - lineNumber: The 1-based line number where the symbol appears
//   - symbol: The symbol string to get hover information for
//   - lineContentBeforeSymbol: The expected text content immediately preceding the symbol.
//     Used for context matching (exact or fuzzy).
//
// Returns:
//   - A string containing the hover information (documentation, type info, etc.)
//   - An error if the hover information cannot be retrieved or if there are any issues
func Hover(
	ctx context.Context,
	client *lsp.Client,
	filePath string,
	lineNumber int,
	symbol string,
	lineContentBeforeSymbol string,
) (string, error) {
	toolsLogger.Debug("Starting hover request for symbol '%s' in file %s near line %d", symbol, filePath, lineNumber)
	toolsLogger.Debug("Context before symbol: '%s'", lineContentBeforeSymbol)

	// First locate the exact position of the symbol in the source file
	toolsLogger.Debug("Attempting to locate exact symbol position")
	symbolLoc, err := utilities.LocateSymbol(filePath, lineNumber, symbol, lineContentBeforeSymbol, 0)
	if err != nil {
		toolsLogger.Error("Failed to locate symbol: %v", err)
		return "", fmt.Errorf("failed to locate symbol position: %w", err)
	}

	toolsLogger.Debug("Symbol located at line %d, column %d (UTF-16)",
		symbolLoc.LineNumber+1, symbolLoc.ColumnPosCharUtf16+1)

	// Prepare the hover request
	toolsLogger.Debug("Preparing LSP Hover request")
	params := protocol.HoverParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{
				URI: protocol.URIFromPath(filePath),
			},
			Position: protocol.Position{
				Line:      uint32(symbolLoc.LineNumber),
				Character: uint32(symbolLoc.ColumnPosCharUtf16),
			},
		},
	}

	// Request hover information from the LSP server
	toolsLogger.Debug("Calling LSP Hover method")
	result, err := client.Hover(ctx, params)
	if err != nil {
		toolsLogger.Error("LSP Hover request failed: %v", err)
		return "", fmt.Errorf("LSP hover request failed: %w", err)
	}

	// Handle no hover information case
	if result.Contents.Value == "" {
		toolsLogger.Debug("No hover information returned from LSP")
		return "", fmt.Errorf("no hover information found for symbol '%s' at line %d", symbol, lineNumber)
	}

	toolsLogger.Debug("Successfully retrieved hover information (length: %d characters)", len(result.Contents.Value))
	// Extract the hover content
	return result.Contents.Value, nil
}
