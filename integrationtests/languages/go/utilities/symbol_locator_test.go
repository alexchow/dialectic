package utilities_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/alexchow/dialectic/integrationtests/languages/go/internal"
	"github.com/alexchow/dialectic/internal/utilities"
)

// TestSymbolLocator verifies the ability to locate symbols in source code files
func TestSymbolLocator(t *testing.T) {
	// Get the test suite which handles workspace setup
	suite := internal.GetTestSuite(t)

	// Create a timeout for the suite context if needed
	if suite.Cancel != nil {
		defer suite.Cancel()
	}

	// Construct the file paths using the workspace directory from the test suite
	consumerPath := filepath.Join(suite.WorkspaceDir, "consumer.go")
	anotherConsumerPath := filepath.Join(suite.WorkspaceDir, "another_consumer.go")

	// Verify the files exist
	if _, err := os.Stat(consumerPath); os.IsNotExist(err) {
		t.Fatalf("Test file not found: %s", consumerPath)
	}
	if _, err := os.Stat(anotherConsumerPath); os.IsNotExist(err) {
		t.Fatalf("Test file not found: %s", anotherConsumerPath)
	}

	t.Logf("Using consumer file: %s", consumerPath)
	t.Logf("Using another_consumer file: %s", anotherConsumerPath)

	tests := []struct {
		name                    string
		filePath                string
		lineNumber              int
		symbol                  string
		lineContentBeforeSymbol string
		expectedLineNumber      int
		expectedColumnPos       int
		fuzzyMatch              bool // If true, we expect some level of fuzzy matching to occur
		slightlyOffLine         bool // If true, the provided line number is slightly off
	}{
		// Exact matches from the examples provided
		{
			name:                    "Exact match - SharedStruct in another_consumer.go",
			filePath:                anotherConsumerPath,
			lineNumber:              11,
			symbol:                  "SharedStruct",
			lineContentBeforeSymbol: "s := &",
			expectedLineNumber:      11,
			expectedColumnPos:       11,
		},
		{
			name:                    "Exact match - GetName in another_consumer.go without whitespace",
			filePath:                anotherConsumerPath,
			lineNumber:              19,
			symbol:                  "GetName",
			lineContentBeforeSymbol: "if name := s.",
			expectedLineNumber:      19,
			expectedColumnPos:       18,
		},
		{
			name:                    "Exact match - GetName in another_consumer.go with whitespace",
			filePath:                anotherConsumerPath,
			lineNumber:              19,
			symbol:                  "GetName",
			lineContentBeforeSymbol: "	if name := s.",
			expectedLineNumber:      19,
			expectedColumnPos:       18,
		},

		// Fuzzy matching tests
		{
			name:                    "Fuzzy match - whitespace agnostic in SharedStruct",
			filePath:                anotherConsumerPath,
			lineNumber:              11,
			symbol:                  "SharedStruct",
			lineContentBeforeSymbol: "s:=&", // No spaces
			expectedLineNumber:      11,
			expectedColumnPos:       11,
			fuzzyMatch:              true,
		},
		{
			name:                    "Fuzzy match - case insensitive Symbol",
			filePath:                anotherConsumerPath,
			lineNumber:              11,
			symbol:                  "sharedstruct", // lowercase
			lineContentBeforeSymbol: "s := &",
			expectedLineNumber:      11,
			expectedColumnPos:       11,
			fuzzyMatch:              true,
		},
		{
			name:                    "Fuzzy match - different spacing in content",
			filePath:                anotherConsumerPath,
			lineNumber:              19,
			symbol:                  "GetName",
			lineContentBeforeSymbol: "if   name  :=  s.", // Extra spaces
			expectedLineNumber:      19,
			expectedColumnPos:       18,
			fuzzyMatch:              true,
		},

		// Slightly off line numbers
		{
			name:                    "Off by one line above - SharedStruct",
			filePath:                anotherConsumerPath,
			lineNumber:              10, // One line above
			symbol:                  "SharedStruct",
			lineContentBeforeSymbol: "s := &",
			expectedLineNumber:      11,
			expectedColumnPos:       11,
			slightlyOffLine:         true,
		},
		{
			name:                    "Off by one line below - SharedStruct",
			filePath:                anotherConsumerPath,
			lineNumber:              12, // One line below
			symbol:                  "SharedStruct",
			lineContentBeforeSymbol: "s := &",
			expectedLineNumber:      11,
			expectedColumnPos:       11,
			slightlyOffLine:         true,
		},
		{
			name:                    "Off by two lines - GetName",
			filePath:                anotherConsumerPath,
			lineNumber:              17, // Two lines off
			symbol:                  "GetName",
			lineContentBeforeSymbol: "if name := s.",
			expectedLineNumber:      19,
			expectedColumnPos:       18,
			slightlyOffLine:         true,
		},

		// Additional test cases for other symbols in both files
		{
			name:                    "Finding Method in consumer.go",
			filePath:                consumerPath,
			lineNumber:              18,
			symbol:                  "Method",
			lineContentBeforeSymbol: "fmt.Println(s.",
			expectedLineNumber:      18,
			expectedColumnPos:       14,
		},
		{
			name:                    "Finding Process in consumer.go",
			filePath:                consumerPath,
			lineNumber:              19,
			symbol:                  "Process",
			lineContentBeforeSymbol: "s.",
			expectedLineNumber:      19,
			expectedColumnPos:       3,
		},
		{
			name:                    "Finding HelperFunction in consumer.go",
			filePath:                consumerPath,
			lineNumber:              7,
			symbol:                  "HelperFunction",
			lineContentBeforeSymbol: "message := ",
			expectedLineNumber:      7,
			expectedColumnPos:       12,
		},
		{
			name:                    "Finding HelperFunction in another_consumer.go with fuzzy content",
			filePath:                anotherConsumerPath,
			lineNumber:              7,
			symbol:                  "HelperFunction",
			lineContentBeforeSymbol: "\"Another message:\"", // Not exactly what's there but close
			expectedLineNumber:      7,
			expectedColumnPos:       32,
			fuzzyMatch:              true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// We'll use a search radius of 5 for tests that involve slightly off lines
			searchRadius := 1
			if tc.slightlyOffLine {
				searchRadius = 5
			}

			location, err := utilities.LocateSymbol(tc.filePath, tc.lineNumber, tc.symbol, tc.lineContentBeforeSymbol, searchRadius)

			if err != nil {
				t.Fatalf("Failed to locate symbol: %v", err)
			}

			if location.LineNumber != tc.expectedLineNumber {
				t.Errorf("Expected line number %d, got %d", tc.expectedLineNumber, location.LineNumber)
			}

			if location.ColumnPos != tc.expectedColumnPos {
				t.Errorf("Expected column position %d, got %d", tc.expectedColumnPos, location.ColumnPos)
			}

			// Verify that the symbol is actually at that position in the line
			if len(location.LineText) <= location.ColumnPos ||
				location.LineText[location.ColumnPos:location.ColumnPos+len(tc.symbol)] != tc.symbol {
				// Only do exact check if not in fuzzy match mode
				if !tc.fuzzyMatch {
					t.Errorf("Expected symbol '%s' at position %d in line '%s', but found '%s'",
						tc.symbol,
						location.ColumnPos,
						location.LineText,
						location.LineText[location.ColumnPos:min(location.ColumnPos+len(tc.symbol), len(location.LineText))])
				}
			}
		})
	}

	// Test the case where the symbol isn't found
	t.Run("Symbol not found", func(t *testing.T) {
		_, err := utilities.LocateSymbol(anotherConsumerPath, 1, "NonExistentSymbol", "some context", 3)
		if err == nil {
			t.Error("Expected error for non-existent symbol, but got nil")
		}
	})
}

// Helper function to get minimum of two ints
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
