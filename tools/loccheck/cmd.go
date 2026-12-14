package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
)

func main() {
	// Flags:
	//   -root DIR    directory to scan (default ".")
	//   -limits PATH JSON limits file (default "loccheck.json")
	//   -format      "text" (default) or "json"
	//
	// Exit code 0 means every file is within the limits, 1 means at least
	// one violation was found, 2 means the tool itself failed.
	root := "."
	limitsPath := "loccheck.json"
	format := "text"

	args := os.Args[1:]
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-root":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "loccheck: -root needs a value")
				os.Exit(2)
			}
			i++
			root = args[i]
		case "-limits":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "loccheck: -limits needs a value")
				os.Exit(2)
			}
			i++
			limitsPath = args[i]
		case "-format":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "loccheck: -format needs a value")
				os.Exit(2)
			}
			i++
			format = args[i]
		case "-h", "--help":
			fmt.Println("usage: loccheck [-root DIR] [-limits PATH] [-format text|json]")
			return
		default:
			fmt.Fprintf(os.Stderr, "loccheck: unknown argument %q\n", args[i])
			os.Exit(2)
		}
	}

	limits, err := LoadLimits(limitsPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "loccheck:", err)
		os.Exit(2)
	}

	violations, err := Check(root, limits)
	if err != nil {
		fmt.Fprintln(os.Stderr, "loccheck:", err)
		os.Exit(2)
	}

	if format == "json" {
		if err := writeJSON(os.Stdout, violations); err != nil {
			fmt.Fprintln(os.Stderr, "loccheck:", err)
			os.Exit(2)
		}
	} else {
		writeText(os.Stdout, violations)
	}

	if len(violations) > 0 {
		os.Exit(1)
	}
}

// writeText prints the violations as human-readable lines.
func writeText(w io.Writer, violations []Violation) {
	if len(violations) == 0 {
		fmt.Fprintln(w, "loccheck: no size violations")
		return
	}
	for _, v := range violations {
		fmt.Fprintln(w, v.String())
	}
	fmt.Fprintf(w, "\n%d size violation(s)\n", len(violations))
}

// writeJSON prints the violations as a JSON array.
func writeJSON(w io.Writer, violations []Violation) error {
	items := make([]map[string]any, 0, len(violations))
	for _, v := range violations {
		items = append(items, map[string]any{
			"path":   v.Path,
			"line":   v.Line,
			"rule":   v.Rule,
			"detail": v.Detail,
		})
	}
	data, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return err
	}
	fmt.Fprintln(w, string(data))
	return nil
}
