package utilities

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"unicode"
)

// SymbolLocation represents the exact location of a symbol in a file
type SymbolLocation struct {
	FilePath   string // Path to the file
	LineNumber int    // 1-based line number
	ColumnPos  int    // 0-based column position
	Symbol     string // The symbol that was located
	LineText   string // The full text of the line where the symbol was found
}

// LocateSymbol attempts to find the exact position of a symbol in a file.
// It uses a multi-step approach to locate the symbol:
// 1. Try exact match at the given line
// 2. Try fuzzy match at the given line
// 3. Expand search to lines above and below, up to maxSearchRadius
func LocateSymbol(filePath string, lineNumber int, symbol string, lineContentBeforeSymbol string, maxSearchRadius int) (*SymbolLocation, error) {
	// Read the file
	file, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to open file: %w", err)
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)

	// Read all lines in the file
	var lines []string
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("error reading file: %w", err)
	}

	// If lineNumber is out of bounds, clamp it to the range of lines
	if lineNumber <= 0 {
		lineNumber = 1
	} else if lineNumber > len(lines) {
		lineNumber = len(lines)
	}

	// Convert to 0-based indexing for internal calculations
	lineIndex := lineNumber - 1

	// First try: exact match at the specified line
	if location := findSymbolInLine(lines[lineIndex], symbol, lineContentBeforeSymbol, false); location >= 0 {
		return &SymbolLocation{
			FilePath:   filePath,
			LineNumber: lineNumber,
			ColumnPos:  location,
			Symbol:     symbol,
			LineText:   lines[lineIndex],
		}, nil
	}

	// Second try: fuzzy match at the specified line
	if location := findSymbolInLine(lines[lineIndex], symbol, lineContentBeforeSymbol, true); location >= 0 {
		return &SymbolLocation{
			FilePath:   filePath,
			LineNumber: lineNumber,
			ColumnPos:  location,
			Symbol:     symbol,
			LineText:   lines[lineIndex],
		}, nil
	}

	// Set the search radius (default to 10 if maxSearchRadius <= 0)
	radius := 10
	if maxSearchRadius > 0 {
		radius = maxSearchRadius
	}

	// Iteratively expand search to nearby lines
	for offset := 1; offset <= radius; offset++ {
		// Try line above
		aboveIdx := lineIndex - offset
		if aboveIdx >= 0 {
			// Try exact match
			if location := findSymbolInLine(lines[aboveIdx], symbol, lineContentBeforeSymbol, false); location >= 0 {
				return &SymbolLocation{
					FilePath:   filePath,
					LineNumber: aboveIdx + 1, // Convert back to 1-based
					ColumnPos:  location,
					Symbol:     symbol,
					LineText:   lines[aboveIdx],
				}, nil
			}

			// Try fuzzy match
			if location := findSymbolInLine(lines[aboveIdx], symbol, lineContentBeforeSymbol, true); location >= 0 {
				return &SymbolLocation{
					FilePath:   filePath,
					LineNumber: aboveIdx + 1, // Convert back to 1-based
					ColumnPos:  location,
					Symbol:     symbol,
					LineText:   lines[aboveIdx],
				}, nil
			}
		}

		// Try line below
		belowIdx := lineIndex + offset
		if belowIdx < len(lines) {
			// Try exact match
			if location := findSymbolInLine(lines[belowIdx], symbol, lineContentBeforeSymbol, false); location >= 0 {
				return &SymbolLocation{
					FilePath:   filePath,
					LineNumber: belowIdx + 1, // Convert back to 1-based
					ColumnPos:  location,
					Symbol:     symbol,
					LineText:   lines[belowIdx],
				}, nil
			}

			// Try fuzzy match
			if location := findSymbolInLine(lines[belowIdx], symbol, lineContentBeforeSymbol, true); location >= 0 {
				return &SymbolLocation{
					FilePath:   filePath,
					LineNumber: belowIdx + 1, // Convert back to 1-based
					ColumnPos:  location,
					Symbol:     symbol,
					LineText:   lines[belowIdx],
				}, nil
			}
		}
	}

	// If we've searched everywhere and still can't find it, try a more aggressive fuzzy search
	location := findSymbolAnywhere(lines, symbol, maxLinesInFile(len(lines), 100))
	if location != nil {
		return location, nil
	}

	return nil, fmt.Errorf("symbol '%s' not found in file %s", symbol, filePath)
}

// findSymbolInLine tries to locate a symbol in a given line of text
// If exactMatch is true, it requires the lineContentBeforeSymbol to match exactly
// If exactMatch is false, it allows for fuzzy matching of the content
// Returns the column position (0-based) or -1 if not found
func findSymbolInLine(line, symbol, lineContentBeforeSymbol string, fuzzyMatch bool) int {
	// Case 1: We have content and we're looking for exact match
	if lineContentBeforeSymbol != "" && !fuzzyMatch {
		searchPattern := lineContentBeforeSymbol + symbol
		index := strings.Index(line, searchPattern)
		if index >= 0 {
			return index + len(lineContentBeforeSymbol)
		}
	}

	// Case 2: We have content and we're doing fuzzy matching
	if lineContentBeforeSymbol != "" && fuzzyMatch {
		// Try with simplified content (remove whitespace variations)
		simplifiedLine := simplifyString(line)
		simplifiedContent := simplifyString(lineContentBeforeSymbol)
		simplifiedSymbol := simplifyString(symbol)

		// First look for the combined pattern
		searchPattern := simplifiedContent + simplifiedSymbol
		index := strings.Index(simplifiedLine, searchPattern)
		if index >= 0 {
			// Find the original position by counting non-whitespace characters
			return findOriginalPosition(line, len(simplifiedContent), index)
		}

		// If that fails, try just finding the symbol on its own
		// but verify it appears after something similar to the content
		symIndex := strings.Index(simplifiedLine, simplifiedSymbol)
		if symIndex >= 0 && symIndex > len(simplifiedContent)/2 {
			// Do a fuzzy check on the content
			contentStart := symIndex - len(simplifiedContent)
			if contentStart < 0 {
				contentStart = 0
			}

			// Calculate similarity between expected content and actual preceding text
			actualContent := simplifiedLine[contentStart:symIndex]
			if stringSimilarity(actualContent, simplifiedContent) > 0.6 { // 60% similarity threshold
				return findOriginalPosition(line, 0, symIndex)
			}
		}
	}

	// Case 3: Just look for the symbol on its own
	// This checks for the symbol as a complete word, not just as a substring
	return findSymbolAsWord(line, symbol)
}

// findSymbolAsWord looks for a symbol as a complete word, not just a substring
// Returns the column position (0-based) or -1 if not found
func findSymbolAsWord(line, symbol string) int {
	lineLen := len(line)
	symLen := len(symbol)

	for i := 0; i <= lineLen-symLen; i++ {
		// Check if we have a potential match
		if line[i:i+symLen] == symbol {
			// Check if this is a word boundary
			isWordStart := i == 0 || !isAlphaNumeric(rune(line[i-1]))
			isWordEnd := i+symLen == lineLen || !isAlphaNumeric(rune(line[i+symLen]))

			if isWordStart && isWordEnd {
				return i
			}
		}
	}

	return -1
}

// findSymbolAnywhere performs a more aggressive search through all lines
// Returns a SymbolLocation or nil if not found
func findSymbolAnywhere(lines []string, symbol string, maxLines int) *SymbolLocation {
	// Limit the number of lines to search to avoid excessive searching in huge files
	searchLimit := maxLines
	if len(lines) < searchLimit {
		searchLimit = len(lines)
	}

	for i := 0; i < searchLimit; i++ {
		pos := findSymbolAsWord(lines[i], symbol)
		if pos >= 0 {
			return &SymbolLocation{
				LineNumber: i + 1, // Convert to 1-based line number
				ColumnPos:  pos,
				Symbol:     symbol,
				LineText:   lines[i],
			}
		}
	}

	return nil
}

// Helper functions

// simplifyString removes all whitespace and converts to lowercase
func simplifyString(s string) string {
	var result strings.Builder
	for _, c := range s {
		if !unicode.IsSpace(c) {
			result.WriteRune(unicode.ToLower(c))
		}
	}
	return result.String()
}

// findOriginalPosition maps a position in the simplified string back to the original string
func findOriginalPosition(original string, contextLen, simplifiedPos int) int {
	// Count non-whitespace characters until we reach the simplifiedPos
	nonWhitespaceCount := 0
	for i, c := range original {
		if !unicode.IsSpace(c) {
			if nonWhitespaceCount == simplifiedPos+contextLen {
				return i
			}
			nonWhitespaceCount++
		}
	}
	return -1
}

// stringSimilarity calculates a simple similarity ratio between strings
// Returns a value between 0.0 (completely different) and 1.0 (identical)
func stringSimilarity(a, b string) float64 {
	if len(a) == 0 && len(b) == 0 {
		return 1.0
	}

	// Implement a simple Levenshtein distance calculation
	// (or use a more sophisticated algorithm if needed)
	distance := levenshteinDistance(a, b)
	maxLen := max(len(a), len(b))

	return 1.0 - float64(distance)/float64(maxLen)
}

// levenshteinDistance calculates the edit distance between two strings
func levenshteinDistance(a, b string) int {
	if len(a) == 0 {
		return len(b)
	}
	if len(b) == 0 {
		return len(a)
	}

	// Create a matrix of size (len(a)+1) x (len(b)+1)
	matrix := make([][]int, len(a)+1)
	for i := range matrix {
		matrix[i] = make([]int, len(b)+1)
		matrix[i][0] = i
	}
	for j := range matrix[0] {
		matrix[0][j] = j
	}

	// Fill the matrix
	for i := 1; i <= len(a); i++ {
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			matrix[i][j] = min(
				matrix[i-1][j]+1,      // deletion
				matrix[i][j-1]+1,      // insertion
				matrix[i-1][j-1]+cost, // substitution
			)
		}
	}

	return matrix[len(a)][len(b)]
}

// isAlphaNumeric checks if a character is alphanumeric or underscore
func isAlphaNumeric(c rune) bool {
	return unicode.IsLetter(c) || unicode.IsDigit(c) || c == '_'
}

// min returns the minimum of multiple integers
func min(values ...int) int {
	result := values[0]
	for _, v := range values[1:] {
		if v < result {
			result = v
		}
	}
	return result
}

// max returns the maximum of multiple integers
func max(values ...int) int {
	result := values[0]
	for _, v := range values[1:] {
		if v > result {
			result = v
		}
	}
	return result
}

// maxLinesInFile returns the smaller of the file line count and the specified max
func maxLinesInFile(fileLines, maxLines int) int {
	if fileLines < maxLines {
		return fileLines
	}
	return maxLines
}
