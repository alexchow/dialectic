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
	// 1. Use SymbolLocator to find the exact location
	const maxSearchRadius = 5 // Use a reasonable search radius
	symbolLocation, err := utilities.LocateSymbol(filePath, lineNumber, symbolName, lineContentBeforeSymbol, maxSearchRadius)
	if err != nil {
		// Wrap the error for context, return nil slice for locations
		return nil, fmt.Errorf("symbol locator failed for '%s' near line %d in %s: %w", symbolName, lineNumber, filePath, err)
	}
	if symbolLocation == nil {
		// Symbol not found by locator, return nil slice and a specific error
		return nil, fmt.Errorf("could not locate symbol '%s' near line %d in %s with context '%s'",
			symbolName, lineNumber, filePath, lineContentBeforeSymbol)
	}

	// 2. Prepare LSP References request using the precise location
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
	refs, err := client.References(ctx, refsParams)
	if err != nil {
		// LSP call failed, return nil slice and wrap the error
		return nil, fmt.Errorf("LSP references request failed for '%s' at %s:%d:%d: %w",
			symbolName, filePath, symbolLocation.LineNumber+1, symbolLocation.ColumnPosCharUtf16+1, err)
	}

	// 4. Return the raw locations
	// If refs is empty (len=0), this correctly returns an empty slice (or nil depending on LSP client implementation)
	// We return nil explicitly if locator fails or LSP fails.
	// If LSP succeeds but finds no references, it should return an empty slice refs, which we pass through.
	if refs == nil {
		// Ensure we return an empty slice, not nil, if LSP technically succeeded but found nothing
		// Although client.References likely returns empty slice anyway, this makes it explicit.
		return []protocol.Location{}, nil
	}

	return refs, nil
}
