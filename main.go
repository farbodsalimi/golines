package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"slices"
	"strings"

	kingpin "github.com/alecthomas/kingpin/v2"
	log "github.com/sirupsen/logrus"
	prefixed "github.com/x-cray/logrus-prefixed-formatter"
)

var (
	// these values are provided automatically by Goreleaser
	//   ref: https://goreleaser.com/customization/builds/
	version = "dev"
	commit  = "none"
	date    = "unknown"

	// Flags
	baseFormatterCmd = kingpin.Flag(
		"base-formatter",
		"Base formatter to use").Default("").String()
	chainSplitDots = kingpin.Flag(
		"chain-split-dots",
		"Split chained methods on the dots as opposed to the arguments").
		Default("true").Bool()
	debug = kingpin.Flag(
		"debug",
		"Show debug output").Short('d').Default("false").Bool()
	dotFile = kingpin.Flag(
		"dot-file",
		"Path to dot representation of AST graph").Default("").String()
	dryRun = kingpin.Flag(
		"dry-run",
		"Show diffs without writing anything").Default("false").Bool()
	ignoreGenerated = kingpin.Flag(
		"ignore-generated",
		"Ignore generated go files").Default("true").Bool()
	ignoredDirs = kingpin.Flag(
		"ignored-dirs",
		"Directories to ignore").Default("vendor", "node_modules", ".git").Strings()
	keepAnnotations = kingpin.Flag(
		"keep-annotations",
		"Keep shortening annotations in final output").Default("false").Bool()
	listFiles = kingpin.Flag(
		"list-files",
		"List files that would be reformatted by this tool").Short('l').Default("false").Bool()
	maxLen = kingpin.Flag(
		"max-len",
		"Target maximum line length").Short('m').Default("100").Int()
	profile = kingpin.Flag(
		"profile",
		"Path to profile output").Default("").String()
	reformatTags = kingpin.Flag(
		"reformat-tags",
		"Reformat struct tags").Default("true").Bool()
	shortenComments = kingpin.Flag(
		"shorten-comments",
		"Shorten single-line comments").Default("false").Bool()
	tabLen = kingpin.Flag(
		"tab-len",
		"Length of a tab").Short('t').Default("4").Int()
	versionFlag = kingpin.Flag(
		"version",
		"Print out version and exit").Default("false").Bool()
	writeOutput = kingpin.Flag(
		"write-output",
		"Write output to source instead of stdout").Short('w').Default("false").Bool()

	// Args
	paths = kingpin.Arg(
		"paths",
		"Paths to format",
	).Strings()
)

func main() {
	kingpin.Parse()
	if *debug {
		log.SetLevel(log.DebugLevel)
	} else {
		log.SetLevel(log.InfoLevel)
	}

	if *versionFlag {
		fmt.Printf("golines v%s\n\nbuild information:\n\tbuild date: %s\n\tgit commit ref: %s\n",
			version, date, commit)
		return
	}

	if *profile != "" {
		f, err := os.Create(*profile)
		if err != nil {
			log.Fatal(err)
		}
		pprof.StartCPUProfile(f)
		defer pprof.StopCPUProfile()
	}

	log.SetFormatter(&prefixed.TextFormatter{
		TimestampFormat: "2006-01-02 15:04:05",
		FullTimestamp:   true,
		ForceFormatting: true,
	})

	err := run()
	if err != nil {
		log.Fatal(err)
	}
}

func run() error {
	config := ShortenerConfig{
		MaxLen:           *maxLen,
		TabLen:           *tabLen,
		KeepAnnotations:  *keepAnnotations,
		ShortenComments:  *shortenComments,
		ReformatTags:     *reformatTags,
		IgnoreGenerated:  *ignoreGenerated,
		DotFile:          *dotFile,
		BaseFormatterCmd: *baseFormatterCmd,
		ChainSplitDots:   *chainSplitDots,
	}
	shortener := NewShortener(config)

	if len(*paths) == 0 {
		// Read input from stdin
		contents, err := io.ReadAll(os.Stdin)
		if err != nil {
			return err
		}

		result, err := shortener.Shorten(contents)
		if err != nil {
			return err
		}
		err = handleOutput("", contents, result)
		if err != nil {
			return err
		}
	} else {
		// Read inputs from paths provided in arguments. Gather every target
		// file first (cheap, I/O-bound walk), then shorten them concurrently.
		targets, err := gatherTargets(*paths)
		if err != nil {
			return err
		}
		return processTargets(shortener, targets)
	}

	return nil
}

// gatherTargets expands the provided paths into an ordered list of .go files to
// process, walking directories and skipping ignored dirs.
func gatherTargets(paths []string) ([]string, error) {
	var targets []string

	for _, path := range paths {
		switch info, err := os.Stat(path); {
		case err != nil:
			return nil, err
		case info.IsDir():
			err = filepath.Walk(
				path,
				func(subPath string, subInfo os.FileInfo, err error) error {
					if err != nil {
						return err
					}

					components := strings.SplitSeq(subPath, "/")
					for component := range components {
						if slices.Contains(*ignoredDirs, component) {
							return filepath.SkipDir
						}
					}

					if !subInfo.IsDir() && strings.HasSuffix(subPath, ".go") {
						targets = append(targets, subPath)
					}

					return nil
				},
			)
			if err != nil {
				return nil, err
			}
		default:
			targets = append(targets, path)
		}
	}

	return targets, nil
}

// processTargets shortens the given files concurrently across GOMAXPROCS
// workers while emitting output in the original path order, so stdout/list/
// dry-run results stay deterministic. The Shortener is safe for concurrent use.
//
// Output is streamed as each file completes rather than buffered to the end: a
// bounded look-ahead window caps how far the workers may run ahead of the
// writer, keeping peak memory proportional to the worker count instead of to
// the number of files.
func processTargets(shortener *Shortener, targets []string) error {
	n := len(targets)
	if n == 0 {
		return nil
	}

	type result struct {
		contents []byte
		output   []byte
		err      error
	}

	results := make([]result, n)
	done := make([]chan struct{}, n)
	for i := range done {
		done[i] = make(chan struct{})
	}

	workers := max(min(runtime.GOMAXPROCS(0), n), 1)
	sem := make(chan struct{}, workers)
	// Bounded look-ahead: workers may process at most 2*workers files beyond
	// the one the writer is currently waiting on before blocking.
	window := make(chan struct{}, workers*2)

	go func() {
		for i, path := range targets {
			window <- struct{}{}
			sem <- struct{}{}
			go func(i int, path string) {
				defer func() {
					<-sem
					close(done[i])
				}()

				contents, output, err := processFile(shortener, path)
				results[i] = result{contents: contents, output: output, err: err}
			}(i, path)
		}
	}()

	for i := range targets {
		<-done[i]
		r := results[i]
		results[i] = result{} // release for GC before moving on
		<-window

		if r.err != nil {
			return r.err
		}
		if err := handleOutput(targets[i], r.contents, r.output); err != nil {
			return err
		}
	}

	return nil
}

// processFile uses the provided Shortener instance to shorten the lines
// in a file. It returns the original contents (useful for debugging), the
// shortened version, and an error.
func processFile(shortener *Shortener, path string) ([]byte, []byte, error) {
	_, fileName := filepath.Split(path)
	if *ignoreGenerated && strings.HasPrefix(fileName, "generated_") {
		return nil, nil, nil
	}

	log.Debugf("processing file %s", path)

	contents, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}

	result, err := shortener.Shorten(contents)
	return contents, result, err
}

// handleOutput generates output according to the value of the tool's
// flags; depending on the latter, the output might be written over
// the source file, printed to stdout, etc.
func handleOutput(path string, contents []byte, result []byte) error {
	if contents == nil {
		return nil
	} else if *dryRun {
		return PrettyDiff(path, contents, result)
	} else if *listFiles {
		if !bytes.Equal(contents, result) {
			fmt.Println(path)
		}

		return nil
	} else if *writeOutput {
		if path == "" {
			return errors.New("no path to write out to")
		}

		info, err := os.Stat(path)
		if err != nil {
			return err
		}

		if bytes.Equal(contents, result) {
			log.Debugf("contents unchanged, skipping write")
			return nil
		}

		log.Debugf("contents changed, writing output to %s", path)
		return os.WriteFile(path, result, info.Mode())
	}

	fmt.Print(string(result))
	return nil

}
