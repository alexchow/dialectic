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
// It uses a multi-step, prioritized approach to locate the symbol:
// 1. Try variations (context/case) at the given line (lineNumber).
// 2. Try variations (context/case) at nearby lines (within maxSearchRadius).
// 3. Fallback to a broader, context-free search if necessary.
//
// Parameters:
//   - filePath: Path to the file to search.
//   - lineNumber: The *1-based* line number around which to center the search.
//   - symbol: The symbol string to locate.
//   - lineContentBeforeSymbol: The expected text content immediately preceding the symbol.
//     Used for context matching (exact or fuzzy).
//   - maxSearchRadius: The maximum number of lines above and below lineNumber to search
//     if the symbol is not found on the initial line.
//
// Returns:
//   - A *SymbolLocation struct containing the 0-based line and UTF-16 column position,
//     byte position, the located symbol, and the full line text.
//   - An error if the file cannot be opened/read or if the symbol is not found
//     after all search attempts.
//
// Search Strategy Details:
//   - The search prioritizes stricter matches first.
//   - On each line (target line, then nearby lines), it attempts:
//     1. Exact context match, case-sensitive symbol match.
//     2. Exact context match, case-insensitive symbol match.
//     3. Fuzzy context match (similarity > 0.8), case-sensitive symbol match.
//     4. Fuzzy context match (similarity > 0.8), case-insensitive symbol match.
//   - Leading whitespace on lines is handled correctly for position calculation but ignored
//     during the symbol search itself.
//   - Context matching (`lineContentBeforeSymbol`) uses either exact (whitespace-sensitive prefix)
//     or fuzzy (whitespace-agnostic suffix) comparison.
//   - The final fallback search (`findSymbolAnywhere`) ignores context and performs
//     case-sensitive then case-insensitive matching across the file (up to a limit).
//
// Note: lineNumber is 1-based in the input, but 0-based internally and in the output.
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

	// Try different matching strategies on the target line first
	strategies := []struct {
		matchContextFuzzily bool
		caseSensitiveSymbol bool
	}{
		{false, true},  // Exact context, case-sensitive symbol
		{false, false}, // Exact context, case-insensitive symbol
		{true, true},   // Fuzzy context, case-sensitive symbol
		{true, false},  // Fuzzy context, case-insensitive symbol
	}

	for _, s := range strategies {
		bytePos := findSymbolInLine(lines[lineIndex], symbol, lineContentBeforeSymbol, s.matchContextFuzzily, s.caseSensitiveSymbol)
		if bytePos >= 0 {
			foundLineIndex = lineIndex
			foundBytePos = bytePos
			break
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
				for _, s := range strategies {
					bytePos := findSymbolInLine(lines[aboveIdx], symbol, lineContentBeforeSymbol, s.matchContextFuzzily, s.caseSensitiveSymbol)
					if bytePos >= 0 {
						foundLineIndex = aboveIdx
						foundBytePos = bytePos
						break
					}
				}
				if foundLineIndex != -1 {
					break
				}
			}

			// Try line below
			belowIdx := lineIndex + offset
			if belowIdx < len(lines) {
				for _, s := range strategies {
					bytePos := findSymbolInLine(lines[belowIdx], symbol, lineContentBeforeSymbol, s.matchContextFuzzily, s.caseSensitiveSymbol)
					if bytePos >= 0 {
						foundLineIndex = belowIdx
						foundBytePos = bytePos
						break
					}
				}
				if foundLineIndex != -1 {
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
// It checks context based on matchContextFuzzily and symbol case based on caseSensitiveSymbol.
// Returns the byte position (0-based) of the first valid occurrence, or -1 if not found.
func findSymbolInLine(line, symbol, lineContentBeforeSymbol string, matchContextFuzzily, caseSensitiveSymbol bool) int {
	// First count the leading whitespace in UTF-16 code units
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
	trimmedLine := line[leadingWhitespaceBytes:] // Use slicing instead of TrimLeft

	// Prepare strings for matching based on case sensitivity
	symbolToMatch := symbol
	lineToMatch := trimmedLine
	if !caseSensitiveSymbol {
		symbolToMatch = strings.ToLower(symbol)
		lineToMatch = strings.ToLower(trimmedLine) // Match on lowercase line
	}

	// Iterate through the lineToMatch to find potential starting positions of the symbol
	for i := 0; i <= len(lineToMatch)-len(symbolToMatch); {
		// Find next occurrence in lineToMatch
		nextOccurrence := strings.Index(lineToMatch[i:], symbolToMatch)
		if nextOccurrence == -1 {
			break
		}
		symbolBytePosInTrimmed := i + nextOccurrence

		// Check word boundaries *on the original trimmedLine* using original symbol length
		isWordStart := symbolBytePosInTrimmed == 0 || !isAlphaNumeric(rune(trimmedLine[symbolBytePosInTrimmed-1]))
		// Ensure boundary check uses original symbol length, not potentially different lowercase length
		isWordEnd := symbolBytePosInTrimmed+len(symbol) >= len(trimmedLine) || !isAlphaNumeric(rune(trimmedLine[symbolBytePosInTrimmed+len(symbol)]))

		if isWordStart && isWordEnd {
			// --- Context Check --- //
			if lineContentBeforeSymbol == "" {
				return symbolBytePosInTrimmed + leadingWhitespaceBytes
			}
			actualContentBefore := trimmedLine[:symbolBytePosInTrimmed]

			if !matchContextFuzzily {
				// Exact Context Match Mode (Whitespace Sensitive for prefix, suffix trimmed)
				trimmedActual := strings.TrimRight(actualContentBefore, " \t")
				trimmedExpected := strings.TrimRight(lineContentBeforeSymbol, " \t")
				if strings.HasSuffix(trimmedActual, trimmedExpected) {
					return symbolBytePosInTrimmed + leadingWhitespaceBytes
				}
			} else {
				// Fuzzy Context Match Mode (Whitespace Agnostic)
				simplifiedActualBefore := simplifyString(actualContentBefore)
				simplifiedExpectedBefore := simplifyString(lineContentBeforeSymbol)

				// Take a suffix of the actual content roughly the length of the expected content
				suffixStart := 0
				if len(simplifiedActualBefore) > len(simplifiedExpectedBefore) {
					suffixStart = len(simplifiedActualBefore) - len(simplifiedExpectedBefore)
				}
				actualSuffixToCompare := simplifiedActualBefore[suffixStart:]

				// Using the 0.8 threshold you added
				if stringSimilarity(actualSuffixToCompare, simplifiedExpectedBefore) > 0.8 {
					return symbolBytePosInTrimmed + leadingWhitespaceBytes
				}
			}
		}
		// Move past this occurrence
		i = symbolBytePosInTrimmed + 1
	}

	// If we finish the loop without returning, no suitable match was found
	return -1
}

// findSymbolAnywhere performs a more aggressive search through all lines
// Returns a SymbolLocation or nil if not found
// Calculates both byte and UTF-16 positions.
func findSymbolAnywhere(lines []string, symbol string, maxLines int) *SymbolLocation {
	// First try case-sensitive search
	if location := findSymbolAnywhereWithCase(lines, symbol, maxLines, true); location != nil {
		return location
	}
	// If not found, try case-insensitive search
	return findSymbolAnywhereWithCase(lines, symbol, maxLines, false)
}

// findSymbolAnywhereWithCase is a helper that searches for a symbol with specified case sensitivity
func findSymbolAnywhereWithCase(lines []string, symbol string, maxLines int, caseSensitive bool) *SymbolLocation {
	searchLimit := maxLines
	if len(lines) < searchLimit {
		searchLimit = len(lines)
	}

	// For case-insensitive search, convert the symbol to lowercase once
	var symbolToMatch string
	if !caseSensitive {
		symbolToMatch = strings.ToLower(symbol)
	} else {
		symbolToMatch = symbol
	}

	for i := 0; i < searchLimit; i++ {
		line := lines[i]
		// For case-insensitive search, convert the line to lowercase
		lineToMatch := line
		if !caseSensitive {
			lineToMatch = strings.ToLower(line)
		}

		// Find all occurrences of the symbol in this line
		for j := 0; j <= len(lineToMatch)-len(symbolToMatch); j++ {
			if lineToMatch[j:j+len(symbolToMatch)] == symbolToMatch {
				// Check word boundaries using the original line
				isWordStart := j == 0 || !isAlphaNumeric(rune(line[j-1]))
				isWordEnd := j+len(symbolToMatch) == len(line) || !isAlphaNumeric(rune(line[j+len(symbolToMatch)]))

				if isWordStart && isWordEnd {
					utf16Pos := byteToUtf16Pos(line, j)
					return &SymbolLocation{
						// FilePath will be set by the caller
						LineNumber:         i, // Keep as 0-based
						ColumnPosCharUtf16: utf16Pos,
						ColumnPosByte:      j,
						Symbol:             symbol,
						LineText:           line,
					}
				}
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
