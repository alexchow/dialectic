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
	// First locate the exact position of the symbol in the source file
	symbolLoc, err := utilities.LocateSymbol(filePath, lineNumber, symbol, lineContentBeforeSymbol, 0)
	if err != nil {
		return "", fmt.Errorf("failed to locate symbol position: %w", err)
	}

	// Prepare the hover request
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
	result, err := client.Hover(ctx, params)
	if err != nil {
		return "", fmt.Errorf("LSP hover request failed: %w", err)
	}

	// Handle no hover information case
	if result.Contents.Value == "" {
		return "", fmt.Errorf("no hover information found for symbol '%s' at line %d", symbol, lineNumber)
	}

	// Extract the hover content
	return result.Contents.Value, nil
}
