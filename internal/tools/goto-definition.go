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
	toolsLogger.Debug("Starting search for symbol '%s' in file %s near line %d", symbol, filePath, lineNumber)
	toolsLogger.Debug("Context before symbol: '%s'", lineContentBeforeSymbol)

	// First locate the exact position of the symbol in the source file
	toolsLogger.Debug("Attempting to locate exact symbol position")
	symbolLoc, err := utilities.LocateSymbol(filePath, lineNumber, symbol, lineContentBeforeSymbol, 0)
	if err != nil {
		toolsLogger.Error("Failed to locate symbol: %v", err)
		return nil, fmt.Errorf("failed to locate symbol position: %w", err)
	}

	toolsLogger.Debug("Symbol located at line %d, column %d (UTF-16)",
		symbolLoc.LineNumber+1, symbolLoc.ColumnPosCharUtf16+1)

	// Prepare the definition request
	toolsLogger.Debug("Preparing LSP Definition request")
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
	toolsLogger.Debug("Calling LSP Definition method")
	result, err := client.Definition(ctx, params)
	if err != nil {
		toolsLogger.Error("LSP Definition request failed: %v", err)
		return nil, fmt.Errorf("LSP definition request failed: %w", err)
	}

	// Extract locations from the result
	var locations []protocol.Location

	// First check if the result is nil
	if result.Value == nil {
		toolsLogger.Debug("LSP returned nil result")
		return nil, fmt.Errorf("no definition found for symbol '%s' at line %d", symbol, lineNumber)
	}

	toolsLogger.Debug("Processing definition result of type %T", result.Value)

	// Handle the different possible types
	switch v := result.Value.(type) {
	case protocol.Definition:
		toolsLogger.Debug("Result is a Definition type")
		// Definition is an alias for Or_Definition, so we need to handle its possible types
		switch def := v.Value.(type) {
		case protocol.Location:
			toolsLogger.Debug("Definition contains a single Location")
			locations = []protocol.Location{def}
		case []protocol.Location:
			toolsLogger.Debug("Definition contains multiple Locations (%d)", len(def))
			locations = def
		default:
			toolsLogger.Error("Unexpected definition value type: %T", def)
			return nil, fmt.Errorf("unexpected definition type: %T", def)
		}
	case []protocol.DefinitionLink:
		toolsLogger.Debug("Result contains DefinitionLinks (%d)", len(v))
		// Convert DefinitionLinks to Locations
		locations = make([]protocol.Location, len(v))
		for i, link := range v {
			locations[i] = protocol.Location{
				URI:   link.TargetURI,
				Range: link.TargetSelectionRange,
			}
			toolsLogger.Debug("Converted DefinitionLink %d to Location: %s:%d:%d",
				i+1, link.TargetURI, link.TargetSelectionRange.Start.Line+1, link.TargetSelectionRange.Start.Character+1)
		}
	default:
		toolsLogger.Error("Unexpected result type: %T", v)
		return nil, fmt.Errorf("unexpected definition result type: %T", v)
	}

	// Handle no definitions found
	if len(locations) == 0 {
		toolsLogger.Debug("No definitions found")
		return nil, fmt.Errorf("no definition found for symbol '%s' at line %d", symbol, lineNumber)
	}

	// For multiple definitions, we'll take the first one but log a warning
	if len(locations) > 1 {
		toolsLogger.Warn("Multiple definitions found (%d), using first one", len(locations))
		fmt.Fprintf(os.Stderr, "Warning: Multiple definitions found for '%s', using the first one\n", symbol)
	}

	toolsLogger.Debug("Returning definition at %s:%d:%d",
		locations[0].URI, locations[0].Range.Start.Line+1, locations[0].Range.Start.Character+1)

	// Return the first location
	return &locations[0], nil
}
