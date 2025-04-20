package references_test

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

// TestFindReferences tests the FindReferences tool with Go symbols
// that have references across different files. Unlike FindSymbolReferences,
// this test verifies the raw LSP Location results rather than formatted output.
func TestFindReferences(t *testing.T) {
	suite := internal.GetTestSuite(t)

	ctx, cancel := context.WithTimeout(suite.Context, 10*time.Second)
	defer cancel()

	// Construct the file paths using the workspace directory
	helperPath := filepath.Join(suite.WorkspaceDir, "helper.go")
	typesPath := filepath.Join(suite.WorkspaceDir, "types.go")
	consumerPath := filepath.Join(suite.WorkspaceDir, "consumer.go")
	anotherConsumerPath := filepath.Join(suite.WorkspaceDir, "another_consumer.go")

	tests := []struct {
		name                 string
		filePath             string
		lineNumber           int // 1-based line number
		symbolName           string
		contextBeforeSymbol  string
		expectedFoundInFiles map[string][]protocol.Location
	}{
		{
			name:                "Function reference across files",
			filePath:            helperPath,
			lineNumber:          4, // Line where HelperFunction is defined
			symbolName:          "HelperFunction",
			contextBeforeSymbol: "func ",
			expectedFoundInFiles: map[string][]protocol.Location{
				consumerPath: {
					{
						URI: protocol.URIFromPath(consumerPath),
						Range: protocol.Range{
							Start: protocol.Position{Line: 6, Character: 12}, // message := HelperFunction()
							End:   protocol.Position{Line: 6, Character: 25},
						},
					},
				},
				anotherConsumerPath: {
					{
						URI: protocol.URIFromPath(anotherConsumerPath),
						Range: protocol.Range{
							Start: protocol.Position{Line: 7, Character: 33}, // fmt.Println("Another message:", HelperFunction())
							End:   protocol.Position{Line: 7, Character: 46},
						},
					},
				},
			},
		},
		{
			name:                "Struct reference across files",
			filePath:            typesPath,
			lineNumber:          6, // Line where SharedStruct is defined
			symbolName:          "SharedStruct",
			contextBeforeSymbol: "type ",
			expectedFoundInFiles: map[string][]protocol.Location{
				consumerPath: {
					{
						URI: protocol.URIFromPath(consumerPath),
						Range: protocol.Range{
							Start: protocol.Position{Line: 10, Character: 7}, // s := &SharedStruct{
							End:   protocol.Position{Line: 10, Character: 18},
						},
					},
				},
				anotherConsumerPath: {
					{
						URI: protocol.URIFromPath(anotherConsumerPath),
						Range: protocol.Range{
							Start: protocol.Position{Line: 10, Character: 7}, // s := &SharedStruct{
							End:   protocol.Position{Line: 10, Character: 18},
						},
					},
					{
						URI: protocol.URIFromPath(anotherConsumerPath),
						Range: protocol.Range{
							Start: protocol.Position{Line: 24, Character: 2}, // SharedStruct in CustomImplementor struct
							End:   protocol.Position{Line: 24, Character: 13},
						},
					},
				},
			},
		},
		{
			name:                "Interface method reference",
			filePath:            typesPath,
			lineNumber:          20, // Line where GetName is defined in interface
			symbolName:          "GetName",
			contextBeforeSymbol: "\t",
			expectedFoundInFiles: map[string][]protocol.Location{
				typesPath: {
					{
						URI: protocol.URIFromPath(typesPath),
						// We are finding references to the GetName method in the interface,
						// which will not include the implementation in the struct.
						Range: protocol.Range{
							Start: protocol.Position{Line: 20, Character: 1}, // Implementation
							End:   protocol.Position{Line: 20, Character: 8},
						},
					},
				},
				consumerPath: {
					{
						URI: protocol.URIFromPath(consumerPath),
						Range: protocol.Range{
							Start: protocol.Position{Line: 23, Character: 19}, // fmt.Println(iface.GetName())
							End:   protocol.Position{Line: 23, Character: 25},
						},
					},
				},
				anotherConsumerPath: {
					{
						URI: protocol.URIFromPath(anotherConsumerPath),
						Range: protocol.Range{
							Start: protocol.Position{Line: 18, Character: 14}, // if name := s.GetName()
							End:   protocol.Position{Line: 18, Character: 21},
						},
					},
				},
			},
		},
		{
			name:                "Constant reference across files",
			filePath:            typesPath,
			lineNumber:          23, // Line where SharedConstant is defined
			symbolName:          "SharedConstant",
			contextBeforeSymbol: "const ",
			expectedFoundInFiles: map[string][]protocol.Location{
				consumerPath: {
					{
						URI: protocol.URIFromPath(consumerPath),
						Range: protocol.Range{
							Start: protocol.Position{Line: 14, Character: 21}, // Constants: []string{SharedConstant}
							End:   protocol.Position{Line: 14, Character: 34},
						},
					},
				},
				anotherConsumerPath: {
					{
						URI: protocol.URIFromPath(anotherConsumerPath),
						Range: protocol.Range{
							Start: protocol.Position{Line: 14, Character: 21}, // Constants: []string{SharedConstant, "extra"}
							End:   protocol.Position{Line: 14, Character: 34},
						},
					},
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			locations, err := tools.FindReferences(
				ctx,
				suite.Client,
				tc.filePath,
				tc.lineNumber,
				tc.symbolName,
				tc.contextBeforeSymbol,
			)
			if err != nil {
				t.Fatalf("FindReferences failed: %v", err)
			}

			// Create a map to group actual locations by file
			actualByFile := make(map[protocol.DocumentUri][]protocol.Location)
			for _, loc := range locations {
				actualByFile[loc.URI] = append(actualByFile[loc.URI], loc)
			}

			// Verify we found all expected files
			for expectedFile, expectedLocs := range tc.expectedFoundInFiles {
				actualLocs, found := actualByFile[protocol.URIFromPath(expectedFile)]
				if !found {
					t.Errorf("Expected to find references in %s but found none", expectedFile)
					continue
				}

				// Verify we found at least the expected number of locations in this file
				if len(actualLocs) < len(expectedLocs) {
					t.Errorf("In %s: expected at least %d locations, got %d",
						expectedFile, len(expectedLocs), len(actualLocs))
					continue
				}

				// Track missing and extra locations
				var missingLocs []protocol.Location
				var extraLocs []protocol.Location

				// Find missing locations (expected but not found)
				for _, expected := range expectedLocs {
					found := false
					for _, actual := range actualLocs {
						if locationMatches(actual, expected) {
							found = true
							break
						}
					}
					if !found {
						missingLocs = append(missingLocs, expected)
					}
				}

				// Find extra locations (found but not expected)
				for _, actual := range actualLocs {
					expected := false
					for _, exp := range expectedLocs {
						if locationMatches(actual, exp) {
							expected = true
							break
						}
					}
					if !expected {
						extraLocs = append(extraLocs, actual)
					}
				}

				// If we found any discrepancies, format and print a clear error message
				if len(missingLocs) > 0 || len(extraLocs) > 0 {
					var errorMsg strings.Builder
					errorMsg.WriteString(fmt.Sprintf("\nReference verification failed in %s\n", expectedFile))

					if len(missingLocs) > 0 {
						errorMsg.WriteString("\n🔍 Missing References (expected but not found):\n")
						for _, loc := range missingLocs {
							errorMsg.WriteString(fmt.Sprintf("  • Line %d, Col %d: %s\n    %s\n",
								loc.Range.Start.Line+1, // Convert to 1-based for readability
								loc.Range.Start.Character+1,
								loc.URI,
								getLinePreview(loc),
							))
						}
					}

					if len(extraLocs) > 0 {
						errorMsg.WriteString("\n❌ Extra References (found but not expected):\n")
						for _, loc := range extraLocs {
							errorMsg.WriteString(fmt.Sprintf("  • Line %d, Col %d: %s\n    %s\n",
								loc.Range.Start.Line+1, // Convert to 1-based for readability
								loc.Range.Start.Character+1,
								loc.URI,
								getLinePreview(loc),
							))
						}
					}

					t.Error(errorMsg.String())
				}
			}

			// Verify all locations have valid ranges
			for i, loc := range locations {
				if !isValidLocation(loc) {
					t.Errorf("Invalid location at index %d: %+v", i, loc)
				}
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
	if loc.Range.Start.Line < 0 || loc.Range.Start.Character < 0 {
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

// abs returns the absolute value of x
func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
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
