package symbols

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alexchow/dialectic/integrationtests/languages/go/internal"
	"github.com/alexchow/dialectic/internal/protocol"
	"github.com/alexchow/dialectic/internal/tools"
)

// TestRenameSymbol tests the rename functionality from different perspectives
func TestRenameSymbol(t *testing.T) {
	suite := internal.GetTestSuite(t)

	ctx, cancel := context.WithTimeout(suite.Context, 30*time.Second)
	defer cancel()

	// Get file paths
	helperPath := filepath.Join(suite.WorkspaceDir, "helper.go")
	consumerPath := filepath.Join(suite.WorkspaceDir, "consumer.go")
	anotherConsumerPath := filepath.Join(suite.WorkspaceDir, "another_consumer.go")

	// Store original contents for restoration between tests
	helperContent, err := suite.ReadFile("helper.go")
	if err != nil {
		t.Fatalf("Failed to read helper.go: %v", err)
	}
	consumerContent, err := suite.ReadFile("consumer.go")
	if err != nil {
		t.Fatalf("Failed to read consumer.go: %v", err)
	}
	anotherConsumerContent, err := suite.ReadFile("another_consumer.go")
	if err != nil {
		t.Fatalf("Failed to read another_consumer.go: %v", err)
	}

	// Helper function to restore original file contents and notify LSP
	restoreFiles := func() {
		filesToRestore := map[string]string{
			"helper.go":           helperContent,
			"consumer.go":         consumerContent,
			"another_consumer.go": anotherConsumerContent,
		}

		for filename, content := range filesToRestore {
			filePath := filepath.Join(suite.WorkspaceDir, filename)
			if err := suite.WriteFile(filename, content); err != nil {
				t.Fatalf("Failed to restore %s: %v", filename, err)
			}
			// Send DidSave notification
			params := protocol.DidSaveTextDocumentParams{
				TextDocument: protocol.TextDocumentIdentifier{URI: protocol.URIFromPath(filePath)},
				// Text is optional for DidSave
			}
			if err := suite.Client.DidSave(ctx, params); err != nil {
				t.Logf("Warning: Failed to send DidSave for %s: %v", filename, err)
				// Continue even if DidSave fails, but log it
			}
		}

		// Wait longer for LSP to process the changes
		time.Sleep(2 * time.Second)
	}

	// Helper function to get a preview of the line containing a string
	getLinePreview := func(content, str string) string {
		lines := strings.Split(content, "\n")
		for _, line := range lines {
			if strings.Contains(line, str) {
				// Trim whitespace but preserve indentation
				leadingSpaces := len(line) - len(strings.TrimLeft(line, " \t"))
				trimmed := strings.TrimSpace(line)
				return fmt.Sprintf("%*s%s", leadingSpaces, "", trimmed)
			}
		}
		return "[line not found]"
	}

	// Helper function to verify file contents after rename
	verifyRename := func(t *testing.T, oldName, newName string) {
		// Read updated contents
		helperNew, err := suite.ReadFile("helper.go")
		if err != nil {
			t.Fatalf("❌ Failed to read helper.go after rename: %v", err)
		}
		consumerNew, err := suite.ReadFile("consumer.go")
		if err != nil {
			t.Fatalf("❌ Failed to read consumer.go after rename: %v", err)
		}
		anotherConsumerNew, err := suite.ReadFile("another_consumer.go")
		if err != nil {
			t.Fatalf("❌ Failed to read another_consumer.go after rename: %v", err)
		}

		// Build a detailed error message if verification fails
		var errorMsg strings.Builder

		// Verify each file
		checkFile := func(filename, content string) {
			if strings.Contains(content, oldName) {
				line := getLinePreview(content, oldName)
				fmt.Fprintf(&errorMsg, "\n❌ %s still contains old name %q\n   Line preview: %s", filename, oldName, line)
			}
			if !strings.Contains(content, newName) {
				fmt.Fprintf(&errorMsg, "\n❌ %s does not contain new name %q", filename, newName)
			}
		}

		checkFile("helper.go", helperNew)
		checkFile("consumer.go", consumerNew)
		checkFile("another_consumer.go", anotherConsumerNew)

		if errorMsg.Len() > 0 {
			t.Errorf("\nRename verification failed:%s\n", errorMsg.String())
		}
	}

	// Helper function to open a file in LSP and notify DidSave
	openFile := func(t *testing.T, filePath string) {
		content, err := suite.ReadFile(filepath.Base(filePath))
		if err != nil {
			t.Fatalf("Failed to read %s: %v", filePath, err)
		}

		// Send DidOpen
		openParams := protocol.DidOpenTextDocumentParams{
			TextDocument: protocol.TextDocumentItem{
				URI:        protocol.URIFromPath(filePath),
				LanguageID: "go",
				Version:    0, // Initial version
				Text:       content,
			},
		}
		if err := suite.Client.DidOpen(ctx, openParams); err != nil {
			t.Fatalf("Failed to open %s in LSP: %v", filePath, err)
		}

		// Send DidSave immediately after DidOpen
		saveParams := protocol.DidSaveTextDocumentParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: protocol.URIFromPath(filePath)},
		}
		if err := suite.Client.DidSave(ctx, saveParams); err != nil {
			t.Logf("Warning: Failed to send DidSave after DidOpen for %s: %v", filePath, err)
		}
	}

	// Ensure LSP has time to initialize and index files
	time.Sleep(5 * time.Second)

	t.Run("Rename from definition", func(t *testing.T) {
		t.Log("\n=== 🔄 Testing rename from definition file ===")
		defer restoreFiles() // Restore files after test

		// First ensure the file is opened in LSP
		openFile(t, helperPath)
		time.Sleep(1 * time.Second) // Give LSP time to process the file

		result, err := tools.RenameSymbol(
			ctx,
			suite.Client,
			helperPath,
			4, // Line number in helper.go where HelperFunction is defined
			"HelperFunction",
			"GetMessage",
			"func ",
		)

		if err != nil {
			t.Fatalf("❌ Failed to rename symbol: %v", err)
		}

		// Format and display the result nicely
		t.Logf("\n✨ Rename operation result:\n%s", formatRenameResult(result))

		verifyRename(t, "HelperFunction", "GetMessage")
		t.Log("✅ Successfully verified rename from definition")
	})

	t.Run("Rename from consumer", func(t *testing.T) {
		t.Log("\n=== 🔄 Testing rename from consumer file ===")
		defer restoreFiles() // Restore files after test

		openFile(t, consumerPath)
		time.Sleep(1 * time.Second)

		result, err := tools.RenameSymbol(
			ctx,
			suite.Client,
			consumerPath,
			7,
			"HelperFunction",
			"GetMessage",
			"message := ",
		)

		if err != nil {
			t.Fatalf("❌ Failed to rename symbol: %v", err)
		}

		t.Logf("\n✨ Rename operation result:\n%s", formatRenameResult(result))

		verifyRename(t, "HelperFunction", "GetMessage")
		t.Log("✅ Successfully verified rename from consumer")
	})

	t.Run("Rename from another consumer", func(t *testing.T) {
		t.Log("\n=== 🔄 Testing rename from another consumer file ===")
		defer restoreFiles() // Restore files after test

		openFile(t, anotherConsumerPath)
		time.Sleep(1 * time.Second)

		result, err := tools.RenameSymbol(
			ctx,
			suite.Client,
			anotherConsumerPath,
			8, // Line number in another_consumer.go where HelperFunction is used
			"HelperFunction",
			"GetMessage",
			"Another message: ", // Corrected context with trailing space
		)

		if err != nil {
			t.Fatalf("❌ Failed to rename symbol: %v", err)
		}

		t.Logf("\n✨ Rename operation result:\n%s", formatRenameResult(result))

		verifyRename(t, "HelperFunction", "GetMessage")
		t.Log("✅ Successfully verified rename from another consumer")
	})

	t.Run("Invalid rename location", func(t *testing.T) {
		t.Log("\n=== ❌ Testing invalid rename location ===")
		defer restoreFiles()

		_, err := tools.RenameSymbol(
			ctx,
			suite.Client,
			consumerPath,
			1,
			"HelperFunction",
			"GetMessage",
			"does not exist",
		)

		if err == nil {
			t.Error("❌ Expected error for invalid rename location, got nil")
		} else {
			t.Logf("✅ Got expected error: %v", err)
		}
	})

	t.Run("Non-existent symbol", func(t *testing.T) {
		t.Log("\n=== ❌ Testing non-existent symbol ===")
		defer restoreFiles()

		_, err := tools.RenameSymbol(
			ctx,
			suite.Client,
			consumerPath,
			7,
			"NonExistentFunction",
			"NewName",
			"message := ",
		)

		if err == nil {
			t.Error("❌ Expected error for non-existent symbol, got nil")
		} else {
			t.Logf("✅ Got expected error: %v", err)
		}
	})
}

// formatRenameResult formats the rename operation result string for better readability
func formatRenameResult(result string) string {
	lines := strings.Split(result, "\n")
	var formatted strings.Builder

	for _, line := range lines {
		if strings.Contains(line, "Successfully renamed") {
			fmt.Fprintf(&formatted, "  ✅ %s\n", line)
		} else if strings.Contains(line, "Files modified:") {
			fmt.Fprintf(&formatted, "  📝 %s\n", line)
		} else if strings.Contains(line, "Total changes:") {
			fmt.Fprintf(&formatted, "  🔄 %s\n", line)
		} else if strings.Contains(line, "Changes by file:") {
			fmt.Fprintf(&formatted, "  📄 %s\n", line)
		} else if strings.HasPrefix(line, "•") {
			fmt.Fprintf(&formatted, "    %s\n", line)
		} else {
			fmt.Fprintf(&formatted, "  %s\n", line)
		}
	}

	return formatted.String()
}
