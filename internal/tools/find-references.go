package tools

import (
	"context"
	"fmt"

	"github.com/alexchow/dialectic/internal/lsp"
	"github.com/alexchow/dialectic/internal/protocol"
	"github.com/alexchow/dialectic/internal/utilities"
)

// FindReferences uses the SymbolLocator to find the precise location of a symbol
// based on potentially approximate input (line number, context) and then
// queries the LSP server for references to that symbol.
// It returns a slice of protocol.Location, mimicking the LSP response format,
// or an error if the process fails.
func FindReferences(
	ctx context.Context,
	client *lsp.Client,
	filePath string,
	lineNumber int, // 1-based line number from the caller
	symbolName string,
	lineContentBeforeSymbol string,
	// showLineNumbers bool, // No longer needed as we return raw locations
) ([]protocol.Location, error) { // Changed return type
	toolsLogger.Debug("Starting search for symbol '%s' in file %s near line %d", symbolName, filePath, lineNumber)
	toolsLogger.Debug("Context before symbol: '%s'", lineContentBeforeSymbol)

	// 1. Use SymbolLocator to find the exact location
	const maxSearchRadius = 5 // Use a reasonable search radius
	toolsLogger.Debug("Using SymbolLocator with search radius %d", maxSearchRadius)
	symbolLocation, err := utilities.LocateSymbol(filePath, lineNumber, symbolName, lineContentBeforeSymbol, maxSearchRadius)
	if err != nil {
		toolsLogger.Error("SymbolLocator failed: %v", err)
		// Wrap the error for context, return nil slice for locations
		return nil, fmt.Errorf("symbol locator failed for '%s' near line %d in %s: %w", symbolName, lineNumber, filePath, err)
	}
	if symbolLocation == nil {
		toolsLogger.Debug("Symbol not found by locator")
		// Symbol not found by locator, return nil slice and a specific error
		return nil, fmt.Errorf("could not locate symbol '%s' near line %d in %s with context '%s'",
			symbolName, lineNumber, filePath, lineContentBeforeSymbol)
	}

	toolsLogger.Debug("Symbol located at line %d, column %d (UTF-16)",
		symbolLocation.LineNumber+1, symbolLocation.ColumnPosCharUtf16+1)

	// 2. Prepare LSP References request using the precise location
	toolsLogger.Debug("Preparing LSP References request")
	refsParams := protocol.ReferenceParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{
				URI: protocol.URIFromPath(filePath),
			},
			Position: protocol.Position{
				Line:      uint32(symbolLocation.LineNumber),         // 0-based
				Character: uint32(symbolLocation.ColumnPosCharUtf16), // 0-based UTF-16
			},
		},
		Context: protocol.ReferenceContext{
			IncludeDeclaration: true, // Often useful to include the declaration
		},
	}

	// 3. Call LSP References
	toolsLogger.Debug("Calling LSP References method")
	refs, err := client.References(ctx, refsParams)
	if err != nil {
		toolsLogger.Error("LSP References request failed: %v", err)
		// LSP call failed, return nil slice and wrap the error
		return nil, fmt.Errorf("LSP references request failed for '%s' at %s:%d:%d: %w",
			symbolName, filePath, symbolLocation.LineNumber+1, symbolLocation.ColumnPosCharUtf16+1, err)
	}

	// 4. Process results
	if refs == nil {
		toolsLogger.Debug("LSP returned nil references, converting to empty slice")
		return []protocol.Location{}, nil
	}

	toolsLogger.Debug("Found %d references", len(refs))
	for i, ref := range refs {
		toolsLogger.Debug("Reference %d: %s:%d:%d",
			i+1, ref.URI, ref.Range.Start.Line+1, ref.Range.Start.Character+1)
	}

	return refs, nil
}
