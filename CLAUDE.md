# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

Golines is a Go code formatter that shortens long lines, in addition to the formatting fixes done by `gofmt`. The tool automatically shortens lines that exceed a configurable maximum length (default 100 columns) by adding strategic line breaks while preserving code functionality and readability.

This repo is a fork published as module `github.com/farbodsalimi/golines` (the original `segmentio/golines` is being archived).

## Core Architecture

The project follows a single-package structure with these key components:

- **main.go**: CLI entry point using kingpin for flag parsing, handles file processing and output formatting
- **shortener.go**: Core formatting engine that uses Dave Brophy's decorated syntax tree (DST) library to parse and modify Go AST while preserving comments and formatting
- **annotation.go**: Handles line length annotations that mark lines needing shortening
- **graph.go**: AST node relationship management for determining optimal line break placement
- **tags.go**: Struct tag alignment and reformatting functionality
- **diff.go**: Pretty-printing of differences for dry-run mode

The shortening algorithm:
1. Annotates lines exceeding max length
2. Parses code using DST library to preserve formatting
3. Performs depth-first AST traversal to find shortenable nodes
4. Applies line breaks strategically around method calls, function arguments, etc.
5. Iterates until no more improvements possible (max 20 rounds)
6. Runs base formatter (goimports/gofmt) on results

## Development Commands

### Building
```bash
make build          # Build using goreleaser
make all           # Build and test
```

### Testing
```bash
make test          # Run tests with coverage
make vet           # Run go vet
go test .          # Basic test run
go test -v .       # Verbose test output
```

### Code Quality
```bash
make format        # Format code using goimports
golangci-lint run  # Run linter (configured via .golangci.yml)
```

### Development Helpers
```bash
make regenerate    # Regenerate test fixture outputs
make graph         # Regenerate graph_generated.go from generate/graph.go
```

## Testing Strategy

The project uses fixture-based testing with before/after pairs in `_fixtures/` directory:
- `filename.go`: Input code
- `filename__exp.go`: Expected output after formatting

Test categories include:
- Binary operators
- Chained method calls  
- Function calls/declarations
- Conditionals and loops
- Struct tags
- Generics support
- Comments handling

To regenerate all test outputs: `REGENERATE_TEST_OUTPUTS=true go test .`

## Key Dependencies

- **github.com/dave/dst**: Decorated syntax tree library for Go AST manipulation with comment preservation
- **github.com/alecthomas/kingpin/v2**: Command-line flag parsing
- **github.com/sirupsen/logrus**: Structured logging
- **golang.org/x/tools**: Go tooling for imports/formatting

## Configuration Options

The tool supports extensive configuration via CLI flags:
- Line length (`-m`, default 100)
- Tab width (`-t`, default 4) 
- Chain method splitting behavior (`--chain-split-dots`)
- Comment shortening (`--shorten-comments`)
- Struct tag reformatting (`--reformat-tags`)
- Generated file handling (`--ignore-generated`)
- Base formatter selection (`--base-formatter`)

## Development Notes

- Generated files are ignored by default (prefixed with "generated_" or containing "do not edit")
- The tool preserves Go directives (//go:build, etc.)
- Minimum Go version is whatever `go.mod` declares (currently `go 1.27`); that version is authoritative over any number in the README
- Uses goreleaser for building and releasing
- Supports pre-commit hooks via `.pre-commit-hooks.yaml`