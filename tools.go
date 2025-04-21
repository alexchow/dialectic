package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/alexchow/dialectic/internal/tools"
	"github.com/mark3labs/mcp-go/mcp"
)

func (s *mcpServer) registerTools() error {
	coreLogger.Debug("Registering MCP tools")

	applyTextEditTool := mcp.NewTool("apply_text_edit",
		mcp.WithDescription("Apply multiple text edits to a file."),
		mcp.WithObject("edits",
			mcp.Required(),
			mcp.Description("List of edits to apply"),
		),
		mcp.WithString("filePath",
			mcp.Required(),
			mcp.Description("Path to the file to edit"),
		),
	)

	s.mcpServer.AddTool(applyTextEditTool, func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		// Extract arguments
		filePath, ok := request.Params.Arguments["filePath"].(string)
		if !ok {
			return mcp.NewToolResultError("filePath must be a string"), nil
		}

		// Extract edits array
		editsArg, ok := request.Params.Arguments["edits"]
		if !ok {
			return mcp.NewToolResultError("edits is required"), nil
		}

		// Type assert and convert the edits
		editsArray, ok := editsArg.([]interface{})
		if !ok {
			return mcp.NewToolResultError("edits must be an array"), nil
		}

		var edits []tools.TextEdit
		for _, editItem := range editsArray {
			editMap, ok := editItem.(map[string]interface{})
			if !ok {
				return mcp.NewToolResultError("each edit must be an object"), nil
			}

			startLine, ok := editMap["startLine"].(float64)
			if !ok {
				return mcp.NewToolResultError("startLine must be a number"), nil
			}

			endLine, ok := editMap["endLine"].(float64)
			if !ok {
				return mcp.NewToolResultError("endLine must be a number"), nil
			}

			newText, _ := editMap["newText"].(string) // newText can be empty

			edits = append(edits, tools.TextEdit{
				StartLine: int(startLine),
				EndLine:   int(endLine),
				NewText:   newText,
			})
		}

		coreLogger.Debug("Executing apply_text_edit for file: %s", filePath)
		response, err := tools.ApplyTextEdits(s.ctx, s.lspClient, filePath, edits)
		if err != nil {
			coreLogger.Error("Failed to apply edits: %v", err)
			return mcp.NewToolResultError(fmt.Sprintf("failed to apply edits: %v", err)), nil
		}
		return mcp.NewToolResultText(response), nil
	})

	readDefinitionTool := mcp.NewTool("read_definition",
		mcp.WithDescription("Read the source code definition of a symbol (function, type, constant, etc.) from the codebase. Returns the complete implementation code where the symbol is defined."),
		mcp.WithString("symbolName",
			mcp.Required(),
			mcp.Description("The name of the symbol whose definition you want to find (e.g. 'mypackage.MyFunction', 'MyType.MyMethod')"),
		),
		mcp.WithBoolean("showLineNumbers",
			mcp.Description("Include line numbers in the returned source code"),
			mcp.DefaultBool(true),
		),
	)

	s.mcpServer.AddTool(readDefinitionTool, func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		// Extract arguments
		symbolName, ok := request.Params.Arguments["symbolName"].(string)
		if !ok {
			return mcp.NewToolResultError("symbolName must be a string"), nil
		}

		showLineNumbers := true // default value
		if showLineNumbersArg, ok := request.Params.Arguments["showLineNumbers"].(bool); ok {
			showLineNumbers = showLineNumbersArg
		}

		coreLogger.Debug("Executing read_definition for symbol: %s", symbolName)
		text, err := tools.ReadDefinition(s.ctx, s.lspClient, symbolName, showLineNumbers)
		if err != nil {
			coreLogger.Error("Failed to get definition: %v", err)
			return mcp.NewToolResultError(fmt.Sprintf("failed to get definition: %v", err)), nil
		}
		return mcp.NewToolResultText(text), nil
	})

	findSymbolReferencesTool := mcp.NewTool("find_all_symbol_references",
		mcp.WithDescription("Finds ALL occurrences of a symbol NAME across the entire project and lists the references for EACH occurrence. Does NOT start from a specific location. Use 'find_references' to find references starting from a specific instance of a symbol."),
		mcp.WithString("symbolName",
			mcp.Required(),
			mcp.Description("The name of the symbol to search for (e.g. 'mypackage.MyFunction', 'MyType')"),
		),
		mcp.WithBoolean("showLineNumbers",
			mcp.Description("Include line numbers when showing where the symbol is used"),
			mcp.DefaultBool(true),
		),
	)

	s.mcpServer.AddTool(findSymbolReferencesTool, func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		// Extract arguments
		symbolName, ok := request.Params.Arguments["symbolName"].(string)
		if !ok {
			return mcp.NewToolResultError("symbolName must be a string"), nil
		}

		showLineNumbers := true // default value
		if showLineNumbersArg, ok := request.Params.Arguments["showLineNumbers"].(bool); ok {
			showLineNumbers = showLineNumbersArg
		}

		coreLogger.Debug("Executing find_symbol_references for symbol: %s", symbolName)
		text, err := tools.FindSymbolReferences(s.ctx, s.lspClient, symbolName, showLineNumbers)
		if err != nil {
			coreLogger.Error("Failed to find symbol references: %v", err)
			return mcp.NewToolResultError(fmt.Sprintf("failed to find symbol references: %v", err)), nil
		}
		return mcp.NewToolResultText(text), nil
	})

	// Add the new find_references tool
	findReferences := mcp.NewTool("find_references",
		mcp.WithDescription(
			"Finds all references to a specific symbol at a specific location in your code.\n\n"+
				"Since LLMs are not good at specifying exact column positions, this tool uses a more robust approach:\n"+
				"- Provide the file path and line number\n"+
				"- Instead of column position, provide the text that appears before the symbol on that line\n\n"+
				"Example:\n"+
				"Suppose you have this line in 'myfile.go' at line 10:\n"+
				"    fmt.Println(iface.Foo())\n"+
				"And you want to find all references to 'Foo'. You would provide:\n"+
				"- filePath: 'myfile.go'\n"+
				"- lineNumber: 10\n"+
				"- symbolName: 'Foo'\n"+
				"- lineContentBeforeSymbol: 'fmt.Println(iface.'"),
		mcp.WithString("filePath",
			mcp.Required(),
			mcp.Description("The path to the file."),
		),
		mcp.WithNumber("lineNumber",
			mcp.Required(),
			mcp.Description("The 1-index-based line number where the symbol instance appears. The tool can tolerate minor inaccuracies."),
		),
		mcp.WithString("symbolName",
			mcp.Required(),
			mcp.Description("The exact name of the symbol instance (e.g., 'MyFunction', 'myVariable')."),
		),
		mcp.WithString("lineContentBeforeSymbol",
			mcp.Required(),
			mcp.Description("The text content found on the line immediately *before* the symbolName instance. Used to pinpoint the exact symbol instance when multiple exist on nearby lines or have the same name."),
		),
	)

	s.mcpServer.AddTool(findReferences, func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		// Extract arguments
		filePath, ok := request.Params.Arguments["filePath"].(string)
		if !ok {
			return mcp.NewToolResultError("filePath must be a string"), nil
		}

		// Handle both float64 and int for lineNumber
		var lineNumber int
		switch v := request.Params.Arguments["lineNumber"].(type) {
		case float64:
			lineNumber = int(v)
		case int:
			lineNumber = v
		default:
			return mcp.NewToolResultError("lineNumber must be a number"), nil
		}

		symbolName, ok := request.Params.Arguments["symbolName"].(string)
		if !ok {
			return mcp.NewToolResultError("symbolName must be a string"), nil
		}

		lineContentBeforeSymbol, ok := request.Params.Arguments["lineContentBeforeSymbol"].(string)
		if !ok {
			return mcp.NewToolResultError("lineContentBeforeSymbol must be a string"), nil
		}

		coreLogger.Debug("Executing find_references_at_location for symbol '%s' in file %s near line %d", symbolName, filePath, lineNumber)

		locations, err := tools.FindReferences(s.ctx, s.lspClient, filePath, lineNumber, symbolName, lineContentBeforeSymbol)
		if err != nil {
			coreLogger.Error("Failed to find references at location: %v", err)
			return mcp.NewToolResultError(fmt.Sprintf("failed to find references: %v", err)), nil
		}

		if len(locations) == 0 {
			return mcp.NewToolResultText(fmt.Sprintf("No references found for '%s' at the specified location in %s.", symbolName, filePath)), nil
		}

		// Format the result
		var resultBuilder strings.Builder
		fmt.Fprintf(&resultBuilder, "Found %d references for '%s' starting from %s:%d:\n", len(locations), symbolName, filePath, lineNumber)
		for _, loc := range locations {
			// Attempt to get a clean path, fallback to raw URI
			path := loc.URI.Path()
			if path == "" {
				path = string(loc.URI) // Use raw URI if Path() returned empty or failed silently
			}

			// Add 1 to line and character for 1-based display
			fmt.Fprintf(&resultBuilder, "- %s:%d:%d\n", path, loc.Range.Start.Line+1, loc.Range.Start.Character+1)
		}

		return mcp.NewToolResultText(resultBuilder.String()), nil
	})

	getDiagnosticsTool := mcp.NewTool("get_diagnostics",
		mcp.WithDescription("Get diagnostic information for a specific file from the language server."),
		mcp.WithString("filePath",
			mcp.Required(),
			mcp.Description("The path to the file to get diagnostics for"),
		),
		mcp.WithBoolean("includeContext",
			mcp.Description("Include additional context for each diagnostic. Prefer false."),
			mcp.DefaultBool(false),
		),
		mcp.WithBoolean("showLineNumbers",
			mcp.Description("If true, adds line numbers to the output"),
			mcp.DefaultBool(true),
		),
	)

	s.mcpServer.AddTool(getDiagnosticsTool, func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		// Extract arguments
		filePath, ok := request.Params.Arguments["filePath"].(string)
		if !ok {
			return mcp.NewToolResultError("filePath must be a string"), nil
		}

		includeContext := false // default value
		if includeContextArg, ok := request.Params.Arguments["includeContext"].(bool); ok {
			includeContext = includeContextArg
		}

		showLineNumbers := true // default value
		if showLineNumbersArg, ok := request.Params.Arguments["showLineNumbers"].(bool); ok {
			showLineNumbers = showLineNumbersArg
		}

		coreLogger.Debug("Executing get_diagnostics for file: %s", filePath)
		text, err := tools.GetDiagnosticsForFile(s.ctx, s.lspClient, filePath, includeContext, showLineNumbers)
		if err != nil {
			coreLogger.Error("Failed to get diagnostics: %v", err)
			return mcp.NewToolResultError(fmt.Sprintf("failed to get diagnostics: %v", err)), nil
		}
		return mcp.NewToolResultText(text), nil
	})

	getCodeLensTool := mcp.NewTool("get_codelens",
		mcp.WithDescription("Get code lens hints for a given file from the language server."),
		mcp.WithString("filePath",
			mcp.Required(),
			mcp.Description("The path to the file to get code lens information for"),
		),
	)

	s.mcpServer.AddTool(getCodeLensTool, func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		// Extract arguments
		filePath, ok := request.Params.Arguments["filePath"].(string)
		if !ok {
			return mcp.NewToolResultError("filePath must be a string"), nil
		}

		coreLogger.Debug("Executing get_codelens for file: %s", filePath)
		text, err := tools.GetCodeLens(s.ctx, s.lspClient, filePath)
		if err != nil {
			coreLogger.Error("Failed to get code lens: %v", err)
			return mcp.NewToolResultError(fmt.Sprintf("failed to get code lens: %v", err)), nil
		}
		return mcp.NewToolResultText(text), nil
	})

	executeCodeLensTool := mcp.NewTool("execute_codelens",
		mcp.WithDescription("Execute a code lens command for a given file and lens index."),
		mcp.WithString("filePath",
			mcp.Required(),
			mcp.Description("The path to the file containing the code lens to execute"),
		),
		mcp.WithNumber("index",
			mcp.Required(),
			mcp.Description("The index of the code lens to execute (from get_codelens output), 1 indexed"),
		),
	)

	s.mcpServer.AddTool(executeCodeLensTool, func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		// Extract arguments
		filePath, ok := request.Params.Arguments["filePath"].(string)
		if !ok {
			return mcp.NewToolResultError("filePath must be a string"), nil
		}

		// Handle both float64 and int for index due to JSON parsing
		var index int
		switch v := request.Params.Arguments["index"].(type) {
		case float64:
			index = int(v)
		case int:
			index = v
		default:
			return mcp.NewToolResultError("index must be a number"), nil
		}

		coreLogger.Debug("Executing execute_codelens for file: %s index: %d", filePath, index)
		text, err := tools.ExecuteCodeLens(s.ctx, s.lspClient, filePath, index)
		if err != nil {
			coreLogger.Error("Failed to execute code lens: %v", err)
			return mcp.NewToolResultError(fmt.Sprintf("failed to execute code lens: %v", err)), nil
		}
		return mcp.NewToolResultText(text), nil
	})

	coreLogger.Info("Successfully registered all MCP tools")
	return nil
}
