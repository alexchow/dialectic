package definition_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alexchow/dialectic/integrationtests/languages/go/internal"
	"github.com/alexchow/dialectic/internal/protocol"
	"github.com/alexchow/dialectic/internal/tools"
)

// TestGoToDefinition tests the GoToDefinition tool with Go symbols
// that have definitions across different files.
func TestGoToDefinition(t *testing.T) {
	suite := internal.GetTestSuite(t)

	ctx, cancel := context.WithTimeout(suite.Context, 10*time.Second)
	defer cancel()

	// Construct the file paths using the workspace directory
	helperPath := filepath.Join(suite.WorkspaceDir, "helper.go")
	typesPath := filepath.Join(suite.WorkspaceDir, "types.go")
	consumerPath := filepath.Join(suite.WorkspaceDir, "consumer.go")

	tests := []struct {
		name                string
		filePath            string             // File containing the reference
		lineNumber          int                // 1-based line number
		symbol              string             // Symbol to find definition for
		contextBeforeSymbol string             // Text before the symbol
		expectedDefinition  *protocol.Location // Expected definition location
	}{
		{
			name:                "Function definition",
			filePath:            consumerPath,
			lineNumber:          7, // Line where HelperFunction is called
			symbol:              "HelperFunction",
			contextBeforeSymbol: "message := ",
			expectedDefinition: &protocol.Location{
				URI: protocol.URIFromPath(helperPath),
				Range: protocol.Range{
					Start: protocol.Position{Line: 3, Character: 5}, // func HelperFunction
					End:   protocol.Position{Line: 3, Character: 18},
				},
			},
		},
		{
			name:                "Struct definition",
			filePath:            consumerPath,
			lineNumber:          11, // Line where SharedStruct is used
			symbol:              "SharedStruct",
			contextBeforeSymbol: "&",
			expectedDefinition: &protocol.Location{
				URI: protocol.URIFromPath(typesPath),
				Range: protocol.Range{
					Start: protocol.Position{Line: 5, Character: 5}, // type SharedStruct
					End:   protocol.Position{Line: 5, Character: 16},
				},
			},
		},
		{
			name:                "Interface method definition",
			filePath:            consumerPath,
			lineNumber:          24, // Line where GetName is called
			symbol:              "GetName",
			contextBeforeSymbol: "iface.",
			expectedDefinition: &protocol.Location{
				URI: protocol.URIFromPath(typesPath),
				Range: protocol.Range{
					Start: protocol.Position{Line: 20, Character: 1}, // GetName() string in interface
					End:   protocol.Position{Line: 20, Character: 7},
				},
			},
		},
		{
			name:                "Constant definition",
			filePath:            consumerPath,
			lineNumber:          15, // Line where SharedConstant is used
			symbol:              "SharedConstant",
			contextBeforeSymbol: "{",
			expectedDefinition: &protocol.Location{
				URI: protocol.URIFromPath(typesPath),
				Range: protocol.Range{
					Start: protocol.Position{Line: 24, Character: 6}, // const SharedConstant
					End:   protocol.Position{Line: 24, Character: 19},
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			location, err := tools.GoToDefinition(
				ctx,
				suite.Client,
				tc.filePath,
				tc.lineNumber,
				tc.symbol,
				tc.contextBeforeSymbol,
			)
			if err != nil {
				t.Fatalf("GoToDefinition failed: %v", err)
			}

			if location == nil {
				t.Fatal("Expected definition location but got nil")
			}

			// Verify the definition location matches expected
			if !locationMatches(*location, *tc.expectedDefinition) {
				var errorMsg strings.Builder
				errorMsg.WriteString(fmt.Sprintf("\n❌ Definition location mismatch for symbol '%s'\n\n", tc.symbol))

				// Show where we looked for the definition
				errorMsg.WriteString("📍 Search Location:\n")
				errorMsg.WriteString(fmt.Sprintf("  • File: %s\n", tc.filePath))
				errorMsg.WriteString(fmt.Sprintf("  • Line %d: %s%s\n\n",
					tc.lineNumber,
					tc.contextBeforeSymbol,
					tc.symbol,
				))

				// Show what we found
				errorMsg.WriteString("🔍 Found Definition:\n")
				errorMsg.WriteString(fmt.Sprintf("  • File: %s\n", location.URI))
				errorMsg.WriteString(fmt.Sprintf("  • Line %d, Col %d: %s\n",
					location.Range.Start.Line+1,
					location.Range.Start.Character+1,
					getLinePreview(*location),
				))

				// Show what we expected
				errorMsg.WriteString("\n💡 Expected Definition:\n")
				errorMsg.WriteString(fmt.Sprintf("  • File: %s\n", tc.expectedDefinition.URI))
				errorMsg.WriteString(fmt.Sprintf("  • Line %d, Col %d: %s\n",
					tc.expectedDefinition.Range.Start.Line+1,
					tc.expectedDefinition.Range.Start.Character+1,
					getLinePreview(*tc.expectedDefinition),
				))

				t.Error(errorMsg.String())
			}

			// Verify the location points to valid code
			if !isValidLocation(*location) {
				t.Errorf("\n❌ Invalid location returned:\n%+v\n", location)
			}
		})
	}
}

// locationMatches checks if two locations match within acceptable bounds
func locationMatches(actual, expected protocol.Location) bool {
	// URIs must match exactly
	if actual.URI != expected.URI {
		return false
	}

	// Line numbers must match exactly
	if actual.Range.Start.Line != expected.Range.Start.Line ||
		actual.Range.End.Line != expected.Range.End.Line {
		return false
	}

	// Character positions should be within a small tolerance
	// as different LSP servers might handle whitespace slightly differently
	const tolerance = 2
	return abs(int(actual.Range.Start.Character)-int(expected.Range.Start.Character)) <= tolerance &&
		abs(int(actual.Range.End.Character)-int(expected.Range.End.Character)) <= tolerance
}

// isValidLocation checks if a Location has valid Range values
func isValidLocation(loc protocol.Location) bool {
	if loc.URI == "" {
		return false
	}
	if loc.Range.End.Line < loc.Range.Start.Line {
		return false
	}
	if loc.Range.End.Line == loc.Range.Start.Line &&
		loc.Range.End.Character < loc.Range.Start.Character {
		return false
	}
	return true
}

// getLinePreview returns a preview of the line content for a given location
func getLinePreview(loc protocol.Location) string {
	// Convert URI to filepath
	filePath := string(loc.URI)
	filePath = strings.TrimPrefix(filePath, "file://")

	// Read the file content
	content, err := os.ReadFile(filePath)
	if err != nil {
		return fmt.Sprintf("<error reading file: %v>", err)
	}

	// Split into lines and get the target line
	lines := strings.Split(string(content), "\n")
	lineNum := int(loc.Range.Start.Line)
	if lineNum >= len(lines) {
		return "<line number out of range>"
	}

	line := lines[lineNum]

	// If the line is too long, trim it with ellipsis
	const maxPreviewLength = 100
	if len(line) > maxPreviewLength {
		// Try to center the relevant part
		charPos := int(loc.Range.Start.Character)
		start := charPos - maxPreviewLength/2
		if start < 0 {
			start = 0
		}
		end := start + maxPreviewLength
		if end > len(line) {
			end = len(line)
			start = end - maxPreviewLength
			if start < 0 {
				start = 0
			}
		}

		prefix := ""
		if start > 0 {
			prefix = "..."
		}
		suffix := ""
		if end < len(line) {
			suffix = "..."
		}

		return prefix + line[start:end] + suffix
	}

	return line
}

// abs returns the absolute value of x
func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
