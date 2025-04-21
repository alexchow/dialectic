package tools

import (
	"context"
	"fmt"

	"github.com/alexchow/dialectic/internal/lsp"
	"github.com/alexchow/dialectic/internal/protocol"
	"github.com/alexchow/dialectic/internal/utilities"
)

// RenameSymbol renames a symbol at a specific location to a new name.
// It uses the LSP textDocument/rename method to perform the rename operation
// across all relevant files.
//
// Parameters:
//   - ctx: Context for the operation
//   - client: The LSP client to use
//   - filePath: Path to the file containing the symbol
//   - lineNumber: The 1-based line number where the symbol appears
//   - symbol: The current symbol name to rename
//   - newName: The new name for the symbol
//   - lineContentBeforeSymbol: The expected text content immediately preceding the symbol.
//     Used for context matching (exact or fuzzy).
//
// Returns:
//   - A string describing the changes made (files affected, etc.)
//   - An error if the rename operation fails or if there are any issues
func RenameSymbol(
	ctx context.Context,
	client *lsp.Client,
	filePath string,
	lineNumber int,
	symbol string,
	newName string,
	lineContentBeforeSymbol string,
) (string, error) {
	// First locate the exact position of the symbol in the source file
	symbolLoc, err := utilities.LocateSymbol(filePath, lineNumber, symbol, lineContentBeforeSymbol, 0)
	if err != nil {
		return "", fmt.Errorf("failed to locate symbol position: %w", err)
	}

	// Prepare the rename request
	params := protocol.RenameParams{
		TextDocument: protocol.TextDocumentIdentifier{
			URI: protocol.URIFromPath(filePath),
		},
		Position: protocol.Position{
			Line:      uint32(symbolLoc.LineNumber),
			Character: uint32(symbolLoc.ColumnPosCharUtf16),
		},
		NewName: newName,
	}

	// Request the rename operation from the LSP server
	workspaceEdit, err := client.Rename(ctx, params)
	if err != nil {
		return "", fmt.Errorf("LSP rename request failed: %w", err)
	}

	// Check if we got any changes
	if len(workspaceEdit.Changes) == 0 {
		return "", fmt.Errorf("no changes returned for renaming '%s' to '%s'", symbol, newName)
	}

	// Apply the workspace edit
	if err := utilities.ApplyWorkspaceEdit(workspaceEdit); err != nil {
		return "", fmt.Errorf("failed to apply rename changes: %w", err)
	}

	// Generate a summary of the changes
	var summary string
	totalChanges := 0
	for uri, edits := range workspaceEdit.Changes {
		totalChanges += len(edits)
		summary += fmt.Sprintf("• %s: %d changes\n", uri, len(edits))
	}

	return fmt.Sprintf("Successfully renamed '%s' to '%s'\n"+
		"Files modified: %d\n"+
		"Total changes: %d\n"+
		"Changes by file:\n%s",
		symbol, newName,
		len(workspaceEdit.Changes),
		totalChanges,
		summary), nil
}
