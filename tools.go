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

	// Add the new find_references tool
	findReferences := mcp.NewTool("find_usages",
		mcp.WithDescription(
			"Finds all usages (references) of a specific symbol at a specific location in your code.\n\n"+
				"This is a wrapper around the LSP textDocument/references method that finds all references to a symbol.\n\n"+
				"Symbols include: functions, methods, classes, types, structs, interfaces, variables, constants, properties, fields, enums, packages, or any named entity in your code.\n\n"+
				"Since LLMs are not good at specifying exact column positions, this tool uses a more robust approach:\n"+
				"- Provide the file path and line number\n"+
				"- Instead of column position, provide the text that appears before the symbol on that line\n\n"+
				"Example:\n"+
				"Suppose you have this line in 'myfile.go' at line 10:\n"+
				"    fmt.Println(iface.Foo())\n"+
				"And you want to find all usages of 'Foo'. You would provide:\n"+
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
			mcp.Description("The exact name of the symbol you want to find usages for (e.g., 'MyFunction', 'UserModel', 'config')."),
		),
		mcp.WithString("lineContentBeforeSymbol",
			mcp.Required(),
			mcp.Description("The text content found on the line immediately *before* the symbolName instance. Used to pinpoint the exact symbol instance when multiple exist on nearby lines or have the same name."),
		),
	)

	s.mcpServer.AddTool(findReferences, func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		coreLogger.Debug("Processing find_usages request...")

		// Extract arguments
		filePath, ok := request.Params.Arguments["filePath"].(string)
		if !ok {
			coreLogger.Error("Invalid filePath argument type")
			return mcp.NewToolResultError("filePath must be a string"), nil
		}
		coreLogger.Debug("File path: %s", filePath)

		// Handle both float64 and int for lineNumber
		var lineNumber int
		switch v := request.Params.Arguments["lineNumber"].(type) {
		case float64:
			lineNumber = int(v)
		case int:
			lineNumber = v
		default:
			coreLogger.Error("Invalid lineNumber argument type")
			return mcp.NewToolResultError("lineNumber must be a number"), nil
		}
		coreLogger.Debug("Line number: %d", lineNumber)

		symbolName, ok := request.Params.Arguments["symbolName"].(string)
		if !ok {
			coreLogger.Error("Invalid symbolName argument type")
			return mcp.NewToolResultError("symbolName must be a string"), nil
		}
		coreLogger.Debug("Symbol name: %s", symbolName)

		lineContentBeforeSymbol, ok := request.Params.Arguments["lineContentBeforeSymbol"].(string)
		if !ok {
			coreLogger.Error("Invalid lineContentBeforeSymbol argument type")
			return mcp.NewToolResultError("lineContentBeforeSymbol must be a string"), nil
		}
		coreLogger.Debug("Line content before symbol: %s", lineContentBeforeSymbol)

		coreLogger.Debug("Executing find_usages for symbol '%s' in file %s near line %d", symbolName, filePath, lineNumber)

		locations, err := tools.FindReferences(s.ctx, s.lspClient, filePath, lineNumber, symbolName, lineContentBeforeSymbol)
		if err != nil {
			coreLogger.Error("Failed to find references at location: %v", err)
			return mcp.NewToolResultError(fmt.Sprintf("failed to find references: %v", err)), nil
		}

		coreLogger.Debug("Found %d references", len(locations))

		if len(locations) == 0 {
			coreLogger.Debug("No references found")
			return mcp.NewToolResultText(fmt.Sprintf("No usages (references) found for '%s' at the specified location in %s.", symbolName, filePath)), nil
		}

		// Format the result
		var resultBuilder strings.Builder
		fmt.Fprintf(&resultBuilder, "Found %d usages (references) for '%s' starting from %s:%d:\n", len(locations), symbolName, filePath, lineNumber)
		for i, loc := range locations {
			path := loc.URI.Path()
			if path == "" {
				path = string(loc.URI)
			}
			coreLogger.Debug("Reference %d: %s:%d:%d", i+1, path, loc.Range.Start.Line+1, loc.Range.Start.Character+1)
			fmt.Fprintf(&resultBuilder, "- %s:%d:%d\n", path, loc.Range.Start.Line+1, loc.Range.Start.Character+1)
		}

		return mcp.NewToolResultText(resultBuilder.String()), nil
	})

	// Add goto_definition tool
	gotoDefinition := mcp.NewTool("find_implementation",
		mcp.WithDescription(
			"Finds the implementation (definition) location of a symbol in your code.\n\n"+
				"This is a wrapper around the LSP textDocument/definition method that navigates to where a symbol is defined.\n\n"+
				"Symbols include: functions, methods, classes, types, structs, interfaces, variables, constants, properties, fields, enums, packages, or any named entity in your code.\n\n"+
				"Like find_usages, this tool uses a robust approach to locate the symbol:\n"+
				"- Provide the file path and line number where the symbol is used\n"+
				"- Instead of column position, provide the text that appears before the symbol\n\n"+
				"Example:\n"+
				"Suppose you have this line in 'consumer.go' at line 7:\n"+
				"    'message := HelperFunction()\n' "+
				"And you want to find where 'HelperFunction' is implemented. You would provide:\n"+
				"- filePath: 'consumer.go'\n"+
				"- lineNumber: 7\n"+
				"- symbol: 'HelperFunction'\n"+
				"- lineContentBeforeSymbol: 'message := '\n\n"+
				"The tool will return the exact location where HelperFunction is defined, including:\n"+
				"- The file path containing the definition\n"+
				"- The line and column numbers\n"+
				"- A preview of the definition line"),
		mcp.WithString("filePath",
			mcp.Required(),
			mcp.Description("The path to the file where the symbol is used."),
		),
		mcp.WithNumber("lineNumber",
			mcp.Required(),
			mcp.Description("The 1-indexed line number where the symbol appears."),
		),
		mcp.WithString("symbol",
			mcp.Required(),
			mcp.Description("The symbol name you want to find the implementation/source code for (e.g., 'processData', 'OrderService', 'MY_CONSTANT')."),
		),
		mcp.WithString("lineContentBeforeSymbol",
			mcp.Required(),
			mcp.Description("The text content that appears on the line before (not including) the symbol. Used to precisely locate the symbol when multiple instances exist."),
		),
	)

	s.mcpServer.AddTool(gotoDefinition, func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		coreLogger.Debug("Processing find_implementation request...")

		// Extract arguments
		filePath, ok := request.Params.Arguments["filePath"].(string)
		if !ok {
			coreLogger.Error("Invalid filePath argument type")
			return mcp.NewToolResultError("filePath must be a string"), nil
		}
		coreLogger.Debug("File path: %s", filePath)

		// Handle both float64 and int for lineNumber
		var lineNumber int
		switch v := request.Params.Arguments["lineNumber"].(type) {
		case float64:
			lineNumber = int(v)
		case int:
			lineNumber = v
		default:
			coreLogger.Error("Invalid lineNumber argument type")
			return mcp.NewToolResultError("lineNumber must be a number"), nil
		}
		coreLogger.Debug("Line number: %d", lineNumber)

		symbol, ok := request.Params.Arguments["symbol"].(string)
		if !ok {
			coreLogger.Error("Invalid symbol argument type")
			return mcp.NewToolResultError("symbol must be a string"), nil
		}
		coreLogger.Debug("Symbol: %s", symbol)

		lineContentBeforeSymbol, ok := request.Params.Arguments["lineContentBeforeSymbol"].(string)
		if !ok {
			coreLogger.Error("Invalid lineContentBeforeSymbol argument type")
			return mcp.NewToolResultError("lineContentBeforeSymbol must be a string"), nil
		}
		coreLogger.Debug("Line content before symbol: %s", lineContentBeforeSymbol)

		coreLogger.Debug("Executing find_implementation for symbol '%s' in file %s near line %d", symbol, filePath, lineNumber)

		location, err := tools.GoToDefinition(s.ctx, s.lspClient, filePath, lineNumber, symbol, lineContentBeforeSymbol)
		if err != nil {
			coreLogger.Error("Failed to find definition: %v", err)
			return mcp.NewToolResultError(fmt.Sprintf("failed to find definition: %v", err)), nil
		}

		if location == nil {
			coreLogger.Debug("No definition found")
			return mcp.NewToolResultText(fmt.Sprintf("No implementation (definition) found for '%s'.", symbol)), nil
		}

		// Format the result with the definition location
		path := location.URI.Path()
		if path == "" {
			path = string(location.URI)
		}

		coreLogger.Debug("Definition found at %s:%d:%d", path, location.Range.Start.Line+1, location.Range.Start.Character+1)

		// Add 1 to line and character for 1-based display
		result := fmt.Sprintf("Implementation (definition) found at %s:%d:%d\n",
			path,
			location.Range.Start.Line+1,
			location.Range.Start.Character+1)

		return mcp.NewToolResultText(result), nil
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

	// Add hover tool
	hover := mcp.NewTool("hover",
		mcp.WithDescription(
			"Gets hover information (type info, documentation, etc.) for a symbol in your code.\n\n"+
				"Like other symbol-based tools, this uses a robust approach to locate the symbol:\n"+
				"- Provide the file path and line number where the symbol appears\n"+
				"- Instead of column position, provide the text that appears before the symbol\n\n"+
				"Example 1 - Function hover:\n"+
				"Suppose you have this line in 'main.go' at line 15:\n"+
				"    result := json.Marshal(data)\n"+
				"To get hover info for 'Marshal', provide:\n"+
				"- filePath: 'main.go'\n"+
				"- lineNumber: 15\n"+
				"- symbol: 'Marshal'\n"+
				"- lineContentBeforeSymbol: 'result := json.'\n\n"+
				"Example 2 - Variable/Type hover:\n"+
				"For this line in 'types.go' at line 42:\n"+
				"    var client *http.Client\n"+
				"To get hover info for 'Client', provide:\n"+
				"- filePath: 'types.go'\n"+
				"- lineNumber: 42\n"+
				"- symbol: 'Client'\n"+
				"- lineContentBeforeSymbol: 'var client *http.'\n\n"+
				"The tool returns:\n"+
				"- Symbol type information\n"+
				"- Documentation comments\n"+
				"- Package information\n"+
				"- Related type definitions"),
		mcp.WithString("filePath",
			mcp.Required(),
			mcp.Description("The path to the file where the symbol appears."),
		),
		mcp.WithNumber("lineNumber",
			mcp.Required(),
			mcp.Description("The 1-indexed line number where the symbol appears."),
		),
		mcp.WithString("symbol",
			mcp.Required(),
			mcp.Description("The symbol name you want hover information for (e.g., 'Marshal', 'Client', 'ctx')."),
		),
		mcp.WithString("lineContentBeforeSymbol",
			mcp.Required(),
			mcp.Description("The text content that appears on the line before (not including) the symbol. Used to precisely locate the symbol when multiple instances exist."),
		),
	)

	s.mcpServer.AddTool(hover, func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		coreLogger.Debug("Processing hover request...")

		// Extract arguments
		filePath, ok := request.Params.Arguments["filePath"].(string)
		if !ok {
			coreLogger.Error("Invalid filePath argument type")
			return mcp.NewToolResultError("filePath must be a string"), nil
		}
		coreLogger.Debug("File path: %s", filePath)

		// Handle both float64 and int for lineNumber
		var lineNumber int
		switch v := request.Params.Arguments["lineNumber"].(type) {
		case float64:
			lineNumber = int(v)
		case int:
			lineNumber = v
		default:
			coreLogger.Error("Invalid lineNumber argument type")
			return mcp.NewToolResultError("lineNumber must be a number"), nil
		}
		coreLogger.Debug("Line number: %d", lineNumber)

		symbol, ok := request.Params.Arguments["symbol"].(string)
		if !ok {
			coreLogger.Error("Invalid symbol argument type")
			return mcp.NewToolResultError("symbol must be a string"), nil
		}
		coreLogger.Debug("Symbol: %s", symbol)

		lineContentBeforeSymbol, ok := request.Params.Arguments["lineContentBeforeSymbol"].(string)
		if !ok {
			coreLogger.Error("Invalid lineContentBeforeSymbol argument type")
			return mcp.NewToolResultError("lineContentBeforeSymbol must be a string"), nil
		}
		coreLogger.Debug("Line content before symbol: %s", lineContentBeforeSymbol)

		coreLogger.Debug("Executing hover for symbol '%s' in file %s near line %d", symbol, filePath, lineNumber)

		hoverInfo, err := tools.Hover(s.ctx, s.lspClient, filePath, lineNumber, symbol, lineContentBeforeSymbol)
		if err != nil {
			coreLogger.Error("Failed to get hover info: %v", err)
			return mcp.NewToolResultError(fmt.Sprintf("failed to get hover info: %v", err)), nil
		}

		if hoverInfo == "" {
			coreLogger.Debug("No hover information found")
			return mcp.NewToolResultText(fmt.Sprintf("No hover information found for '%s'.", symbol)), nil
		}

		coreLogger.Debug("Successfully retrieved hover information")
		return mcp.NewToolResultText(hoverInfo), nil
	})

	coreLogger.Info("Successfully registered all MCP tools")
	return nil
}
