package tools

import (
	"context"
	"fmt"
	"os"

	"github.com/alexchow/dialectic/internal/lsp"
	"github.com/alexchow/dialectic/internal/protocol"
	"github.com/alexchow/dialectic/internal/utilities"
)

// GoToDefinition finds the definition location of a symbol in a file.
// It uses the LSP textDocument/definition method to locate where a symbol is defined.
//
// Parameters:
//   - ctx: Context for the operation
//   - client: The LSP client to use
//   - filePath: Path to the file containing the symbol
//   - lineNumber: The 1-based line number where the symbol appears
//   - symbol: The symbol string to locate
//   - lineContentBeforeSymbol: The expected text content immediately preceding the symbol.
//     Used for context matching (exact or fuzzy).
//
// Returns:
//   - A protocol.Location containing the definition's location (file URI, range)
//   - An error if the definition cannot be found or if there are any issues
func GoToDefinition(
	ctx context.Context,
	client *lsp.Client,
	filePath string,
	lineNumber int,
	symbol string,
	lineContentBeforeSymbol string,
) (*protocol.Location, error) {
	// First locate the exact position of the symbol in the source file
	symbolLoc, err := utilities.LocateSymbol(filePath, lineNumber, symbol, lineContentBeforeSymbol, 0)
	if err != nil {
		return nil, fmt.Errorf("failed to locate symbol position: %w", err)
	}

	// Prepare the definition request
	params := protocol.DefinitionParams{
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

	// Request the definition from the LSP server
	result, err := client.Definition(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("LSP definition request failed: %w", err)
	}

	// Extract locations from the result
	var locations []protocol.Location

	// First check if the result is nil
	if result.Value == nil {
		return nil, fmt.Errorf("no definition found for symbol '%s' at line %d", symbol, lineNumber)
	}

	// Handle the different possible types
	switch v := result.Value.(type) {
	case protocol.Definition:
		// Definition is an alias for Or_Definition, so we need to handle its possible types
		switch def := v.Value.(type) {
		case protocol.Location:
			locations = []protocol.Location{def}
		case []protocol.Location:
			locations = def
		default:
			return nil, fmt.Errorf("unexpected definition type: %T", def)
		}
	case []protocol.DefinitionLink:
		// Convert DefinitionLinks to Locations
		locations = make([]protocol.Location, len(v))
		for i, link := range v {
			locations[i] = protocol.Location{
				URI:   link.TargetURI,
				Range: link.TargetSelectionRange,
			}
		}
	default:
		return nil, fmt.Errorf("unexpected definition result type: %T", v)
	}

	// Handle no definitions found
	if len(locations) == 0 {
		return nil, fmt.Errorf("no definition found for symbol '%s' at line %d", symbol, lineNumber)
	}

	// For multiple definitions, we'll take the first one but log a warning
	if len(locations) > 1 {
		fmt.Fprintf(os.Stderr, "Warning: Multiple definitions found for '%s', using the first one\n", symbol)
	}

	// Return the first location
	return &locations[0], nil
}
