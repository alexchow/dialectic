package utilities

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"
)

// SymbolLocation represents the exact location of a symbol in a file
type SymbolLocation struct {
	FilePath           string // Path to the file
	LineNumber         int    // 0-based line number (LSP style)
	ColumnPosCharUtf16 int    // 0-based UTF-16 code unit position (LSP style)
	ColumnPosByte      int    // 0-based byte position
	Symbol             string // The symbol that was located
	LineText           string // The full text of the line where the symbol was found
}

// LocateSymbol attempts to find the exact position of a symbol in a file.
// It uses a multi-step approach to locate the symbol:
// 1. Try exact match at the given line
// 2. Try fuzzy match at the given line
// 3. Expand search to lines above and below, up to maxSearchRadius
// It returns the location with both byte and UTF-16 character positions.
// Note: lineNumber is 1-based in the input, but 0-based internally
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
	// Convert from 1-based input to 0-based internal
	lineIndex := lineNumber - 1
	if lineIndex < 0 {
		lineIndex = 0
	} else if lineIndex >= len(lines) {
		lineIndex = len(lines) - 1
	}

	// Define variables to store the result
	foundLineIndex := -1
	foundBytePos := -1

	// --- Search Logic --- //

	// First try: exact match at the specified line
	bytePos := findSymbolInLine(lines[lineIndex], symbol, lineContentBeforeSymbol, false)
	if bytePos >= 0 {
		foundLineIndex = lineIndex
		foundBytePos = bytePos
	} else {
		// Second try: fuzzy match at the specified line
		bytePos = findSymbolInLine(lines[lineIndex], symbol, lineContentBeforeSymbol, true)
		if bytePos >= 0 {
			foundLineIndex = lineIndex
			foundBytePos = bytePos
		}
	}

	// If not found yet, iteratively expand search to nearby lines
	if foundLineIndex == -1 {
		radius := 10 // Default radius
		if maxSearchRadius > 0 {
			radius = maxSearchRadius
		}

		for offset := 1; offset <= radius; offset++ {
			// Try line above
			aboveIdx := lineIndex - offset
			if aboveIdx >= 0 {
				// Try exact match
				bytePos = findSymbolInLine(lines[aboveIdx], symbol, lineContentBeforeSymbol, false)
				if bytePos >= 0 {
					foundLineIndex = aboveIdx
					foundBytePos = bytePos
					break
				}
				// Try fuzzy match
				bytePos = findSymbolInLine(lines[aboveIdx], symbol, lineContentBeforeSymbol, true)
				if bytePos >= 0 {
					foundLineIndex = aboveIdx
					foundBytePos = bytePos
					break
				}
			}

			// Try line below
			belowIdx := lineIndex + offset
			if belowIdx < len(lines) {
				// Try exact match
				bytePos = findSymbolInLine(lines[belowIdx], symbol, lineContentBeforeSymbol, false)
				if bytePos >= 0 {
					foundLineIndex = belowIdx
					foundBytePos = bytePos
					break
				}
				// Try fuzzy match
				bytePos = findSymbolInLine(lines[belowIdx], symbol, lineContentBeforeSymbol, true)
				if bytePos >= 0 {
					foundLineIndex = belowIdx
					foundBytePos = bytePos
					break
				}
			}
			// Break outer loop if found
			if foundLineIndex != -1 {
				break
			}
		}
	}

	// Fallback: Try aggressive fuzzy search if still not found
	if foundLineIndex == -1 {
		location := findSymbolAnywhere(lines, symbol, maxLinesInFile(len(lines), 100))
		if location != nil {
			// Note: findSymbolAnywhere already returns SymbolLocation with CharPos calculated
			// but we need to ensure the FilePath is set correctly if it was missing.
			location.FilePath = filePath
			return location, nil
		}
	}

	// --- Result Processing --- //

	// Check if we found the symbol
	if foundLineIndex == -1 || foundBytePos == -1 {
		searchRadiusToReport := 10 // Use the default if not found
		if maxSearchRadius > 0 {
			searchRadiusToReport = maxSearchRadius
		}
		return nil, fmt.Errorf("symbol '%s' not found in file %s after searching %d lines around line %d", symbol, filePath, searchRadiusToReport, lineNumber)
	}

	// Convert byte position to UTF-16 code unit position
	lineText := lines[foundLineIndex]
	utf16Pos := byteToUtf16Pos(lineText, foundBytePos)

	// Return the result with 0-based line number
	return &SymbolLocation{
		FilePath:           filePath,
		LineNumber:         foundLineIndex, // Keep as 0-based
		ColumnPosCharUtf16: utf16Pos,
		ColumnPosByte:      foundBytePos,
		Symbol:             symbol,
		LineText:           lineText,
	}, nil
}

// findSymbolInLine tries to locate a symbol in a given line of text.
// It iterates through all occurrences of the symbol (as a whole word) on the line.
// For each occurrence, it checks if the preceding text matches lineContentBeforeSymbol,
// either exactly (ignoring whitespace variations) or fuzzily based on the fuzzyMatch flag.
// Returns the byte position (0-based) of the first valid occurrence, or -1 if not found.
func findSymbolInLine(line, symbol, lineContentBeforeSymbol string, fuzzyMatch bool) int {
	// First count the leading whitespace in UTF-16 code units
	// In LSP, each ASCII whitespace (including tab) counts as 1 code unit
	leadingWhitespaceBytes := 0
	for i := 0; i < len(line); {
		r, size := utf8.DecodeRuneInString(line[i:])
		if !unicode.IsSpace(r) {
			break
		}
		leadingWhitespaceBytes += size
		i += size
	}

	// Trim the leading whitespace for matching
	trimmedLine := strings.TrimLeft(line, " \t")
	lineLen := len(trimmedLine)
	symLen := len(symbol)

	// Iterate through the trimmed line to find potential starting positions of the symbol
	for i := 0; i <= lineLen-symLen; {
		// Find the next occurrence of the symbol as a whole word
		symbolBytePos := findSymbolAsWord(trimmedLine[i:], symbol)
		if symbolBytePos == -1 {
			break // No more occurrences found from this point
		}
		// Adjust index to be relative to the start of the trimmed line
		symbolBytePos += i

		// --- Context Check --- //
		// If no context is provided, the first word match is sufficient
		if lineContentBeforeSymbol == "" {
			// Add back the leading whitespace bytes to the position
			return symbolBytePos + leadingWhitespaceBytes
		}

		// Extract the actual text preceding this symbol occurrence
		actualContentBefore := trimmedLine[:symbolBytePos]

		if !fuzzyMatch {
			// Exact Match Mode (Whitespace Insensitive for comparison)
			simplifiedActualBefore := simplifyString(actualContentBefore)
			simplifiedExpectedBefore := simplifyString(lineContentBeforeSymbol)
			if strings.HasSuffix(simplifiedActualBefore, simplifiedExpectedBefore) {
				// Add back the leading whitespace bytes to the position
				return symbolBytePos + leadingWhitespaceBytes
			}
		} else {
			// Fuzzy Match Mode
			simplifiedActualBefore := simplifyString(actualContentBefore)
			simplifiedExpectedBefore := simplifyString(lineContentBeforeSymbol)

			// Take a suffix of the actual content roughly the length of the expected content
			suffixStart := 0
			if len(simplifiedActualBefore) > len(simplifiedExpectedBefore) {
				suffixStart = len(simplifiedActualBefore) - len(simplifiedExpectedBefore)
			}
			actualSuffixToCompare := simplifiedActualBefore[suffixStart:]

			if stringSimilarity(actualSuffixToCompare, simplifiedExpectedBefore) > 0.6 {
				// Add back the leading whitespace bytes to the position
				return symbolBytePos + leadingWhitespaceBytes
			}
		}

		// --- Move to next potential match --- //
		// Advance the starting search position past the current symbol found
		i = symbolBytePos + 1 // Start searching after the current find
	}

	// If we finish the loop without returning, no suitable match was found
	return -1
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
// Calculates both byte and UTF-16 positions.
func findSymbolAnywhere(lines []string, symbol string, maxLines int) *SymbolLocation {
	searchLimit := maxLines
	if len(lines) < searchLimit {
		searchLimit = len(lines)
	}

	for i := 0; i < searchLimit; i++ {
		bytePos := findSymbolAsWord(lines[i], symbol)
		if bytePos >= 0 {
			utf16Pos := byteToUtf16Pos(lines[i], bytePos)
			return &SymbolLocation{
				// FilePath will be set by the caller
				LineNumber:         i, // Keep as 0-based
				ColumnPosCharUtf16: utf16Pos,
				ColumnPosByte:      bytePos,
				Symbol:             symbol,
				LineText:           lines[i],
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

// findOriginalPosition maps a position in the simplified string back to the original string's byte index
// simplifiedTargetIndex is the 0-based index in the string *after* simplification (whitespace removed)
func findOriginalPosition(original string, simplifiedTargetIndex int) int {
	nonWhitespaceRuneCount := 0
	for i, r := range original {
		if !unicode.IsSpace(r) {
			if nonWhitespaceRuneCount == simplifiedTargetIndex {
				return i // Return the byte index where the target non-whitespace rune starts
			}
			nonWhitespaceRuneCount++
		}
	}
	// Handle case where the target is effectively after the last non-whitespace char
	if simplifiedTargetIndex == nonWhitespaceRuneCount {
		return len(original)
	}
	return -1 // Index out of bounds or error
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
	// Allow dot for qualified names like s.Method, but treat it as part of the word boundary check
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

// checkWordBoundary checks if the substring at the given position and length
// in the original string has word boundaries around it.
func checkWordBoundary(line string, pos int, length int) bool {
	if pos < 0 || pos > len(line) || pos+length > len(line) {
		return false // Basic bounds check
	}

	// Check character before the symbol
	isWordStart := true
	if pos > 0 {
		// Get the rune immediately before the start position
		// Need to be careful with multi-byte runes
		lastRune, _ := utf8.DecodeLastRuneInString(line[:pos])
		isWordStart = !isAlphaNumeric(lastRune)
	}

	// Check character after the symbol
	isWordEnd := true
	if pos+length < len(line) {
		// Get the rune immediately after the end position
		firstRune, _ := utf8.DecodeRuneInString(line[pos+length:])
		isWordEnd = !isAlphaNumeric(firstRune)
	}

	return isWordStart && isWordEnd
}

// Convert byte position to UTF-16 code unit position
func byteToUtf16Pos(text string, bytePos int) int {
	// Count UTF-16 code units up to the byte position
	utf16Pos := 0
	for i := 0; i < bytePos; {
		r, size := utf8.DecodeRuneInString(text[i:])
		// Each tab or other ASCII whitespace is 1 UTF-16 code unit
		if r <= 0x7F {
			utf16Pos++
		} else if r <= 0xFFFF {
			// BMP characters are 1 UTF-16 code unit
			utf16Pos++
		} else {
			// Supplementary characters need surrogate pairs (2 UTF-16 code units)
			utf16Pos += 2
		}
		i += size
	}
	return utf16Pos
}
