package hover

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alexchow/dialectic/integrationtests/languages/go/internal"
	"github.com/alexchow/dialectic/internal/tools"
)

// TestHover tests the hover functionality with Go symbols
// that have hover information across different files.
func TestHover(t *testing.T) {
	suite := internal.GetTestSuite(t)

	ctx, cancel := context.WithTimeout(suite.Context, 10*time.Second)
	defer cancel()

	// Create test files
	helperPath := filepath.Join(suite.WorkspaceDir, "helper.go")
	consumerPath := filepath.Join(suite.WorkspaceDir, "consumer.go")
	typesPath := filepath.Join(suite.WorkspaceDir, "types.go")

	// Start the Go language server and wait for it to initialize
	client := suite.Client
	time.Sleep(2 * time.Second)

	// Test cases
	testCases := []struct {
		name                    string
		filePath                string
		lineNumber              int
		symbol                  string
		lineContentBeforeSymbol string
		expectedSubstrings      []string // List of substrings that should appear in the hover info
	}{
		{
			name:                    "Function hover",
			filePath:                helperPath,
			lineNumber:              3,
			symbol:                  "HelperFunction",
			lineContentBeforeSymbol: "func ",
			expectedSubstrings: []string{
				"func HelperFunction() string",
				"HelperFunction returns a string for testing",
			},
		},
		{
			name:                    "Constant hover",
			filePath:                consumerPath,
			lineNumber:              14,
			symbol:                  "SharedConstant",
			lineContentBeforeSymbol: "Constants: []string{",
			expectedSubstrings: []string{
				"const SharedConstant untyped string = \"shared value\"",
				"SharedConstant is used in multiple files",
			},
		},
		{
			name:                    "Interface hover",
			filePath:                consumerPath,
			lineNumber:              22,
			symbol:                  "SharedInterface",
			lineContentBeforeSymbol: "var iface ",
			expectedSubstrings: []string{
				"SharedInterface defines behavior implemented across files",
			},
		},
		{
			name:                    "Interface method hover",
			filePath:                consumerPath,
			lineNumber:              23,
			symbol:                  "GetName",
			lineContentBeforeSymbol: "fmt.Println(iface.",
			expectedSubstrings: []string{
				"func (SharedInterface) GetName() string",
			},
		},
		{
			name:                    "Struct hover",
			filePath:                typesPath,
			lineNumber:              14,
			symbol:                  "SharedStruct",
			lineContentBeforeSymbol: "func (s *",
			expectedSubstrings: []string{
				"type SharedStruct struct {",
				"ID        int",
				"Value     float64",
				"Constants []string",
				"}",
				"SharedStruct is a struct used across multiple files",
			},
		},
		{
			name:                    "Struct field hover",
			filePath:                typesPath,
			lineNumber:              15,
			symbol:                  "Name",
			lineContentBeforeSymbol: "return s.",
			expectedSubstrings: []string{
				"field Name string",
			},
		},
		{
			name:                    "Struct method hover",
			filePath:                consumerPath,
			lineNumber:              18,
			symbol:                  "Method",
			lineContentBeforeSymbol: "fmt.Println(s.",
			expectedSubstrings: []string{
				"func (s *SharedStruct) Method() string",
				"Method is a method of SharedStruct",
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// Get hover information
			hoverInfo, err := tools.Hover(
				ctx,
				client,
				tc.filePath,
				tc.lineNumber,
				tc.symbol,
				tc.lineContentBeforeSymbol,
			)

			// Verify results
			if err != nil {
				t.Fatalf("Failed to get hover information: %v", err)
			}

			// Track missing substrings
			var missingSubstrings []string
			for _, substr := range tc.expectedSubstrings {
				if !strings.Contains(hoverInfo, substr) {
					missingSubstrings = append(missingSubstrings, substr)
				}
			}

			if len(missingSubstrings) > 0 {
				// Get the line preview from the source file
				linePreview := getLinePreview(tc.filePath, tc.lineNumber-1) // Convert to 0-based for preview

				t.Errorf("\nHover information mismatch for %q at %s:%d\n"+
					"Symbol: %q\n"+
					"Context: %q\n"+
					"Line preview: %s\n"+
					"\nMissing expected content (%d items):\n%s\n"+
					"\nGot hover info:\n%s\n",
					tc.name,
					filepath.Base(tc.filePath), tc.lineNumber,
					tc.symbol,
					tc.lineContentBeforeSymbol,
					linePreview,
					len(missingSubstrings),
					formatMissingSubstrings(missingSubstrings),
					indent(hoverInfo))
			}
		})
	}
}

// getLinePreview returns a formatted preview of the line content from a file
func getLinePreview(filePath string, lineNumber int) string {
	content, err := os.ReadFile(filePath)
	if err != nil {
		return fmt.Sprintf("<error reading file: %v>", err)
	}

	lines := strings.Split(string(content), "\n")
	if lineNumber < 0 || lineNumber >= len(lines) {
		return "<line number out of range>"
	}

	line := lines[lineNumber]

	// If the line is too long, trim it
	const maxPreviewLength = 100
	if len(line) > maxPreviewLength {
		// Try to center the content
		start := len(line)/2 - maxPreviewLength/2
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

		if start > 0 {
			line = "..." + line[start:end] + "..."
		} else {
			line = line[:end] + "..."
		}
	}

	// Add line markers for whitespace visibility
	line = strings.ReplaceAll(line, "\t", "→   ")
	return line
}

// formatMissingSubstrings formats the list of missing substrings with bullet points
func formatMissingSubstrings(substrings []string) string {
	var result strings.Builder
	for _, substr := range substrings {
		result.WriteString(fmt.Sprintf("  • %q\n", substr))
	}
	return result.String()
}

// indent adds two spaces before each line of the input
func indent(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = "  " + line
	}
	return strings.Join(lines, "\n")
}
